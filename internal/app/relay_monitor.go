package app

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/angelmsger/wecom-chat-cli/internal/config"
	"github.com/angelmsger/wecom-chat-cli/internal/monitor"
	"github.com/angelmsger/wecom-chat-cli/internal/relay"
	e "github.com/angelmsger/wecom-chat-cli/pkg/errors"
	"github.com/spf13/cobra"
)

type relayMonitorDeps struct {
	queryUnit    func(context.Context, string) (monitor.UnitStatus, error)
	queryBroker  func(context.Context, string, string, string) monitor.BrokerStatus
	monotonicNow func() (float64, error)
	now          func() time.Time
}

func defaultRelayMonitorDeps() relayMonitorDeps {
	return relayMonitorDeps{
		queryUnit:    monitor.QuerySystemdUnit,
		queryBroker:  monitor.QueryBrokerStatus,
		monotonicNow: monitor.MonotonicSeconds,
		now:          time.Now,
	}
}

func (s *relayApp) relayCheckCommand() *cobra.Command {
	defaults := monitor.DefaultOptions()
	var instance, unitName, statePath, alertStatePath, outboxDir string
	var single bool
	opts := defaults

	cmd := &cobra.Command{
		Use:   "check",
		Short: "Check one expected systemd relay listener and queue edge-triggered alert events",
		Args:  cobra.NoArgs,
		Long: "Read-only host probe for one expected systemd relay service. Evaluates unit\n" +
			"liveness, local sender state (including reply_expires_at queue urgency), and\n" +
			"— when operator --socket, --bot-id, and --deployment (or a named context) are\n" +
			"supplied — real broker WebSocket connectivity via operator `status.connected`.\n" +
			"Exits 0 when healthy, 11 (LISTENER_UNHEALTHY) when unhealthy, and other non-zero\n" +
			"codes only on probe errors. With --alert-state and --outbox, immutable events\n" +
			"are queued only on threshold crossing, escalation, and genuine recovery.",
		Example: "  wecom-chat-cli relay check --single --socket /run/wecom-chat-operator/bridge.sock --bot-id BOT_ID --deployment support\n" +
			"  wecom-chat-cli relay check --single --allow-writes --alert-state /var/lib/wecom-chat-health-relay/probe-state.json --outbox /var/lib/wecom-chat-health-relay/outbox",
	}

	f := cmd.Flags()
	f.StringVar(&instance, "instance", "", "Expected relay instance name (alphanumeric, _, -; defaults to 'default' with --single)")
	f.BoolVar(&single, "single", false, "Check standalone wecom-chat-relay.service and /var/lib/wecom-chat-relay/state.json")
	f.StringVar(&unitName, "unit", "", "Optional systemd unit name override")
	f.StringVar(&statePath, "state", "", "Optional private relay state.json path override")
	f.BoolVar(&opts.Paused, "paused", false, "Expect the relay service to be deliberately inactive")
	f.DurationVar(&opts.FreshnessThreshold, "freshness-threshold", defaults.FreshnessThreshold, "Freshness alert threshold for active listeners (scan_stale, and default for scan_outage)")
	f.DurationVar(&opts.Outage, "outage", 0, "Optional sustained scan-failure threshold override (0 inherits --freshness-threshold)")
	f.DurationVar(&opts.HardFailureThreshold, "hard-failure-threshold", 0, "Optional delay before alerting on hard failures (0 alerts on first observation)")
	f.DurationVar(&opts.Interval, "interval", defaults.Interval, "Minimum scan interval floor")
	f.DurationVar(&opts.ScanTimeout, "scan-timeout", defaults.ScanTimeout, "Single scan request deadline used for scan cycle floor")
	f.DurationVar(&opts.Grace, "grace", defaults.Grace, "Monitor scheduling grace used for scan cycle floor and delivery stall bound")
	f.DurationVar(&opts.Startup, "startup", defaults.Startup, "Startup and initial baseline deadline")
	f.DurationVar(&opts.QueueAge, "queue-age", defaults.QueueAge, "Maximum allowed age of queued events before alerting")
	f.DurationVar(&opts.ExpiryLead, "expiry-lead", defaults.ExpiryLead, "Warn before earliest queued reply_expires_at (clamped to half TTL for short policies)")
	f.IntVar(&opts.QueueLimit, "queue-limit", defaults.QueueLimit, "Fallback queue capacity when absent from relay state")
	f.StringVar(&alertStatePath, "alert-state", "", "Private probe-state.json file for edge-triggered incident deduplication and recovery tracking")
	f.StringVar(&outboxDir, "outbox", "", "Private FIFO directory for immutable edge notification events (requires --alert-state)")

	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if os.Getenv("WECOM_CHAT_TASK_TOKEN") != "" {
			return e.New(e.CategoryPermission, "OPERATOR_SESSION_REQUIRED", "Listener monitoring requires an operator session without a worker task token.")
		}
		if single && instance == "" {
			instance = "default"
		}
		if !monitor.ValidateInstanceName(instance) {
			return e.New(e.CategoryUsage, "BAD_INSTANCE", "Supply --instance with 1–64 alphanumeric, underscore, or hyphen characters (or --single).")
		}
		if err := opts.Validate(); err != nil {
			return err
		}
		if outboxDir != "" && alertStatePath == "" {
			return e.New(e.CategoryUsage, "BAD_PROBE_OPTIONS", "--outbox requires --alert-state for edge-triggered notification tracking.")
		}
		if unitName == "" {
			if single {
				unitName = "wecom-chat-relay.service"
			} else {
				unitName = "wecom-chat-relay@" + instance + ".service"
			}
		}
		if !monitor.ValidateUnitName(unitName) {
			return e.New(e.CategoryUsage, "BAD_UNIT", "Invalid systemd unit name.")
		}
		if statePath == "" {
			if single {
				statePath = "/var/lib/wecom-chat-relay/state.json"
			} else {
				statePath = "/var/lib/wecom-chat-relay-" + instance + "/state.json"
			}
		}

		// Optionally resolve operator socket coordinates for real WebSocket
		// `status.connected` verification when supplied via flags, env, or context.
		sock, botID, dep := "", "", ""
		if s.resolveScopeOptional != nil {
			var scopeErr error
			sock, botID, dep, scopeErr = s.resolveScopeOptional(cmd)
			if scopeErr != nil {
				return scopeErr
			}
		} else {
			sock, botID, dep = *s.socket, *s.bot, *s.deployment
		}
		checkBroker := sock != "" || botID != "" || dep != ""
		if checkBroker && (!filepath.IsAbs(sock) || filepath.Clean(sock) != sock || !config.ID(botID) || !config.ID(dep)) {
			return e.New(e.CategoryUsage, "SCOPE_REQUIRED", "Broker status checks require a complete absolute operator --socket, --bot-id, and --deployment (or a valid named context).")
		}

		var store *monitor.ProbeStateStore
		var prev monitor.ProbeState
		if alertStatePath != "" && !*s.dry {
			if err := s.guard("relay check"); err != nil {
				return err
			}
			var exists bool
			var err error
			store, prev, exists, err = monitor.OpenProbeState(alertStatePath)
			if err != nil {
				return err
			}
			defer store.Close()
			if exists && prev.Instance != instance {
				return e.New(e.CategoryConfig, "PROBE_STATE_MISMATCH", "Alert state file belongs to a different listener instance.")
			}
			if err := store.FinishPublication(&prev, outboxDir); err != nil {
				return err
			}
		}

		deps := s.monitor
		if deps.queryUnit == nil {
			deps = defaultRelayMonitorDeps()
		}

		unit, err := deps.queryUnit(cmd.Context(), unitName)
		if err != nil {
			return err
		}

		var brokerSt monitor.BrokerStatus
		var statePtr *relay.State
		stateReadErr := false
		if !opts.Paused && unit.LoadState == "loaded" && unit.ActiveState == "active" && unit.SubState == "running" {
			if checkBroker {
				brokerSt = deps.queryBroker(cmd.Context(), sock, botID, dep)
			}
			st, exists, readErr := relay.Read(statePath)
			if readErr != nil {
				stateReadErr = true
			} else if exists {
				statePtr = &st
			}
		}

		monoSec, monoErr := deps.monotonicNow()
		if monoErr != nil {
			monoSec = 0
		}
		now := deps.now()
		assessment := monitor.Assess(unit, statePtr, stateReadErr, brokerSt, opts, now, monoSec)

		transition := monitor.TransitionNone
		var queuedEvent *monitor.NotificationEvent
		var activeIncident *monitor.Incident

		if store != nil {
			next, ev, tr := monitor.EvaluateTransition(instance, unitName, assessment, prev, opts, now)
			if err := store.Commit(next, outboxDir, ev); err != nil {
				return err
			}
			transition = tr
			queuedEvent = ev
			activeIncident = next.Incident
		}

		report := map[string]any{
			"instance":              instance,
			"unit":                  unitName,
			"ok":                    assessment.OK,
			"reason":                assessment.Reason,
			"failure_class":         string(assessment.FailureClass),
			"restarts":              assessment.Restarts,
			"broker_status_checked": assessment.BrokerChecked,
			"dry_run":               *s.dry,
			"transition":            transition,
			"notified":              queuedEvent != nil && outboxDir != "",
		}
		if assessment.BrokerConnected != nil {
			report["broker_connected"] = *assessment.BrokerConnected
		}
		if assessment.FreshnessAgeSeconds != nil {
			report["freshness_age_seconds"] = *assessment.FreshnessAgeSeconds
		}
		if assessment.EarliestExpiryInSeconds != nil {
			report["earliest_expiry_in_seconds"] = *assessment.EarliestExpiryInSeconds
		}
		if activeIncident != nil {
			report["incident"] = activeIncident
		}
		if queuedEvent != nil {
			report["event"] = queuedEvent
		}
		if !assessment.OK {
			return e.New(e.CategoryConflict, "LISTENER_UNHEALTHY", "Listener check failed: "+assessment.Reason).WithDetails(report)
		}
		return s.emit(cmd, report)
	}
	return cmd
}

func (s *relayApp) relayNotifyCommand() *cobra.Command {
	var outboxDir, lockPath, execPath string
	var execTimeout time.Duration
	var maxEvents int

	cmd := &cobra.Command{
		Use:   "notify [-- ARGS...]",
		Short: "Drain queued listener alert and recovery events in FIFO order",
		Args:  cobra.ArbitraryArgs,
		Long: "Deliver immutable edge notification events queued by `relay check --outbox`\n" +
			"in strict sequence order. Each event file is removed only after delivery\n" +
			"succeeds; on failure, draining stops immediately so no alert or recovery\n" +
			"is dropped or reordered. With --exec, each event's sanitized JSON is piped\n" +
			"to stdin of the fixed executable (arguments after -- are forwarded).",
		Example: "  wecom-chat-cli relay notify --allow-writes --outbox /var/lib/wecom-chat-health-relay/outbox --lock /run/wecom-chat-notify-relay/notify.lock --exec /usr/bin/logger -- --priority daemon.err --tag wecom-chat-alert",
	}

	f := cmd.Flags()
	f.StringVar(&outboxDir, "outbox", "", "Private FIFO directory written by relay check --outbox")
	f.StringVar(&lockPath, "lock", "", "Lock file path outside --outbox (defaults to <parent>/.notify.lock)")
	f.StringVar(&execPath, "exec", "", "Fixed absolute executable invoked once per queued event with JSON on stdin")
	f.DurationVar(&execTimeout, "exec-timeout", 30*time.Second, "Per-event execution deadline for --exec (1ms–2m)")
	f.IntVar(&maxEvents, "max-events", 100, "Maximum queued events to drain in one run (1–1000)")

	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if os.Getenv("WECOM_CHAT_TASK_TOKEN") != "" {
			return e.New(e.CategoryPermission, "OPERATOR_SESSION_REQUIRED", "Listener monitoring requires an operator session without a worker task token.")
		}
		if outboxDir == "" {
			return e.New(e.CategoryUsage, "BAD_OUTBOX", "Supply --outbox pointing to the private alert event directory.")
		}
		if execPath == "" && len(args) > 0 {
			return e.New(e.CategoryUsage, "BAD_ARGS", "Extra arguments require --exec.")
		}

		var target monitor.DeliveryTarget
		if execPath != "" {
			var err error
			target.Event, err = monitor.ExecDeliverer(execPath, args, execTimeout)
			if err != nil {
				return err
			}
		} else if s.format != nil && *s.format == "ndjson" {
			target.Event = func(_ context.Context, _ monitor.NotificationEvent, raw []byte) error {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), string(bytes.TrimSpace(raw)))
				return err
			}
		} else {
			target.Batch = func(res monitor.DrainResult) error { return s.emit(cmd, res) }
		}
		if maxEvents <= 0 || maxEvents > monitor.MaxOutboxEvents {
			return e.New(e.CategoryUsage, "BAD_LIMIT", "max-events must be between 1 and 1000.")
		}
		if *s.dry {
			return s.emit(cmd, map[string]any{"dry_run": true, "outbox": outboxDir, "max_events": maxEvents, "handler_configured": execPath != ""})
		}
		if err := s.guard("relay notify"); err != nil {
			return err
		}
		res, err := monitor.DrainOutbox(cmd.Context(), outboxDir, lockPath, maxEvents, target)
		if err != nil {
			return e.Safe(err).WithDetails(res)
		}
		if execPath == "" {
			return nil
		}
		return s.emit(cmd, res)
	}
	return cmd
}
