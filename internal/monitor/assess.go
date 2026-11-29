package monitor

import (
	"context"
	"encoding/json"
	"time"

	"github.com/angelmsger/wecom-chat-cli/internal/broker"
	"github.com/angelmsger/wecom-chat-cli/internal/relay"
	e "github.com/angelmsger/wecom-chat-cli/pkg/errors"
)

// FailureClass separates freshness-degradation alerts from immediate hard failures.
type FailureClass string

const (
	ClassNone      FailureClass = "none"
	ClassFreshness FailureClass = "freshness"
	ClassHard      FailureClass = "hard"
)

// BrokerStatus captures the live operator `status` check without altering
// WatchMetadata or breaking older relay decoders.
type BrokerStatus struct {
	Checked   bool
	Reachable bool
	Connected bool
}

// QueryBrokerStatus checks the existing operator `status` RPC over the
// operator socket to verify real WeCom WebSocket connectivity.
func QueryBrokerStatus(ctx context.Context, socket, botID, deployment string) BrokerStatus {
	st := BrokerStatus{Checked: true}
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	raw, err := broker.Call(callCtx, socket, broker.Request{
		Op:         "status",
		BotID:      botID,
		Deployment: deployment,
	})
	if err != nil {
		return st
	}
	var env struct {
		Data struct {
			Connected *bool `json:"connected"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &env) != nil || env.Data.Connected == nil {
		return st
	}
	st.Reachable = true
	st.Connected = *env.Data.Connected
	return st
}

// Options configures listener health assessment and notification thresholds.
type Options struct {
	Paused               bool
	FreshnessThreshold   time.Duration
	Outage               time.Duration // 0 inherits FreshnessThreshold
	HardFailureThreshold time.Duration // 0 alerts on first observation
	Interval             time.Duration
	ScanTimeout          time.Duration
	Grace                time.Duration
	Startup              time.Duration
	QueueAge             time.Duration
	ExpiryLead           time.Duration // Warn when earliest queued reply_expires_at is within this window
	QueueLimit           int
}

// DefaultOptions returns Chat defaults tuned for live WebSocket callbacks and
// short reply deadlines (default 120s TTL, policy minimum 10s TTL).
func DefaultOptions() Options {
	return Options{
		FreshnessThreshold:   10 * time.Minute,
		Outage:               0,
		HardFailureThreshold: 0,
		Interval:             5 * time.Second,
		ScanTimeout:          35 * time.Second,
		Grace:                30 * time.Second,
		Startup:              120 * time.Second,
		QueueAge:             60 * time.Second,
		ExpiryLead:           30 * time.Second,
		QueueLimit:           1000,
	}
}

func (o Options) Validate() error {
	if o.FreshnessThreshold <= 0 || o.Interval <= 0 || o.ScanTimeout <= 0 || o.Grace <= 0 || o.Startup <= 0 || o.QueueAge <= 0 || o.QueueLimit <= 0 {
		return e.New(e.CategoryUsage, "BAD_PROBE_OPTIONS", "Probe thresholds and limits must be positive.")
	}
	if o.Outage < 0 || o.HardFailureThreshold < 0 || o.ExpiryLead < 0 {
		return e.New(e.CategoryUsage, "BAD_PROBE_OPTIONS", "Probe threshold overrides must not be negative.")
	}
	return nil
}

func (o Options) EffectiveOutage() time.Duration {
	if o.Outage > 0 {
		return o.Outage
	}
	return o.FreshnessThreshold
}

// Assessment is the live, unfiltered result of a single listener probe.
type Assessment struct {
	OK                      bool         `json:"ok"`
	Reason                  string       `json:"reason"`
	FailureClass            FailureClass `json:"failure_class"`
	Restarts                int          `json:"restarts"`
	BrokerChecked           bool         `json:"broker_status_checked"`
	BrokerConnected         *bool        `json:"broker_connected,omitempty"`
	FreshnessAgeSeconds     *int64       `json:"freshness_age_seconds,omitempty"`
	EarliestExpiryInSeconds *int64       `json:"earliest_expiry_in_seconds,omitempty"`
	LastScanAt              int64        `json:"-"`
	HasActiveFailure        bool         `json:"-"`
}

// Assess evaluates one expected Chat listener from its systemd unit status,
// local relay state, and optional live operator `status.connected` probe.
func Assess(unit UnitStatus, st *relay.State, stateReadErr bool, brokerSt BrokerStatus, opts Options, now time.Time, monotonicSec float64) Assessment {
	nowMs := now.UnixMilli()
	res := Assessment{
		Restarts:      unit.NRestarts,
		BrokerChecked: brokerSt.Checked,
	}
	if brokerSt.Checked && brokerSt.Reachable {
		connected := brokerSt.Connected
		res.BrokerConnected = &connected
	}
	if st != nil {
		res.LastScanAt = st.LastScan
		res.HasActiveFailure = st.FirstFailure > 0 || st.ScanFailures > 0
		if st.LastScan > 0 {
			age := max(int64(0), (nowMs-st.LastScan)/1000)
			res.FreshnessAgeSeconds = &age
		}
		if expMs, _ := st.EarliestExpiry(); expMs > 0 {
			rem := (expMs - nowMs) / 1000
			res.EarliestExpiryInSeconds = &rem
		}
	}
	ok := func(reason string) Assessment {
		res.OK = true
		res.Reason = reason
		res.FailureClass = ClassNone
		return res
	}
	fail := func(reason string, class FailureClass) Assessment {
		res.OK = false
		res.Reason = reason
		res.FailureClass = class
		return res
	}

	if unit.LoadState != "loaded" {
		return fail("service_missing", ClassHard)
	}
	if opts.Paused {
		if unit.ActiveState == "inactive" {
			return ok("paused")
		}
		return fail("pause_mismatch", ClassHard)
	}
	if unit.ActiveState != "active" || unit.SubState != "running" {
		return fail("relay_down", ClassHard)
	}

	// Real WeCom WebSocket connectivity check via operator `status.connected`:
	// prevents false-healthy reports when WeCom disconnects while local
	// event.watch still returns empty pages.
	if brokerSt.Checked {
		if !brokerSt.Reachable {
			return fail("broker_unavailable", ClassHard)
		}
		if !brokerSt.Connected {
			return fail("broker_disconnected", ClassHard)
		}
	}

	uptimeSec := -1.0
	if unit.ActiveEnterMonotonicMicros > 0 && monotonicSec > 0 {
		uptimeSec = monotonicSec - float64(unit.ActiveEnterMonotonicMicros)/1_000_000.0
	}
	if st == nil {
		if !stateReadErr && uptimeSec >= 0 && uptimeSec < opts.Startup.Seconds() {
			return ok("starting")
		}
		return fail("state_unavailable", ClassHard)
	}
	if st.ScanState() == "blocked" || (st.Inflight != nil && st.Inflight.Failure != "") {
		return fail("blocked", ClassHard)
	}
	if st.Inflight != nil && st.Inflight.Status == "unknown" {
		return fail("delivery_unknown", ClassHard)
	}
	if st.Inflight != nil && st.LastDeliveryError != nil && st.Inflight.Status == "rejected" && st.Inflight.Attempts > st.LastDeliveryError.RetryLimit {
		return fail("delivery_exhausted", ClassHard)
	}
	if d := st.Inflight; d != nil && d.Status == "sending" && d.LastAttempt > 0 {
		timeout := d.TimeoutSeconds
		if timeout == 0 {
			timeout = relay.MaxDeliveryTimeoutSeconds
		}
		if nowMs-d.LastAttempt > (time.Duration(timeout)*time.Second + opts.Grace).Milliseconds() {
			return fail("delivery_stalled", ClassHard)
		}
	}

	depth := st.Depth()
	qLimit := st.QueueLimit
	if qLimit <= 0 {
		qLimit = opts.QueueLimit
	}
	if depth > 0 && depth >= qLimit {
		return fail("queue_full", ClassHard)
	}
	if depth > 0 {
		if expMs, ttlMs := st.EarliestExpiry(); expMs > 0 {
			if nowMs >= expMs {
				return fail("queue_expired", ClassHard)
			}
			if opts.ExpiryLead > 0 {
				leadMs := opts.ExpiryLead.Milliseconds()
				// Clamp default lead to half the message's actual TTL so short
				// policies (down to 10s reply_ttl_seconds) alert before expiry
				// without false-alarming on freshly queued messages.
				if ttlMs > 0 && leadMs >= ttlMs {
					leadMs = ttlMs / 2
				}
				if leadMs > 0 && expMs-nowMs <= leadMs {
					return fail("queue_expiring", ClassHard)
				}
			}
		}
		oldest := st.OldestQueuedAt()
		if oldest <= 0 {
			return fail("queue_age_unknown", ClassHard)
		}
		if nowMs-oldest > opts.QueueAge.Milliseconds() {
			return fail("queue_old", ClassHard)
		}
	}

	if st.FirstFailure > 0 && st.ScanFailures > 0 && st.LastScanError != nil && st.LastScanError.Code == "BROKER_UNREACHABLE" {
		return fail("broker_unavailable", ClassHard)
	}

	if st.Binding == "" {
		ageSec := uptimeSec
		if st.StartedAt > 0 {
			ageSec = float64(nowMs-st.StartedAt) / 1000.0
		}
		if ageSec >= 0 && ageSec < opts.Startup.Seconds() {
			return ok("starting")
		}
		return fail("baseline_overdue", ClassHard)
	}

	cycleBound := opts.Interval + opts.ScanTimeout + opts.Grace
	if st.FirstFailure > 0 && nowMs-st.FirstFailure > max(opts.EffectiveOutage(), cycleBound).Milliseconds() {
		return fail("scan_outage", ClassFreshness)
	}

	freshnessBound := max(opts.FreshnessThreshold, cycleBound)
	if st.LastScan <= 0 || nowMs-st.LastScan > freshnessBound.Milliseconds() {
		return fail("scan_stale", ClassFreshness)
	}

	if st.FirstFailure > 0 {
		return ok("retry_wait")
	}
	return ok("healthy")
}
