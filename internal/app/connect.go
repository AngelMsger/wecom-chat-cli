package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/angelmsger/agent-cli-kit/credstore"
	"github.com/angelmsger/agent-cli-kit/output"
	"github.com/angelmsger/agent-cli-kit/terminal"
	"github.com/angelmsger/wecom-chat-cli/internal/broker"
	"github.com/angelmsger/wecom-chat-cli/internal/config"
	"github.com/angelmsger/wecom-chat-cli/internal/relay"
	"github.com/angelmsger/wecom-chat-cli/internal/securefs"
	"github.com/angelmsger/wecom-chat-cli/internal/state"
	"github.com/angelmsger/wecom-chat-cli/pkg/aibot"
	e "github.com/angelmsger/wecom-chat-cli/pkg/errors"
	"github.com/angelmsger/wecom-chat-cli/pkg/safejson"
	"github.com/spf13/cobra"
)

type profileCredentials interface {
	Load(string) (string, error)
	Save(string, string) (string, error)
	Delete(string) error
}

type chatSenderRunner interface {
	broker.Sender
	Run(ctx context.Context, onEvent func(aibot.Frame, string) error, onStatus func(string)) error
}

type chatRuntime struct {
	credentials func(string) profileCredentials
	client      func(botID, secret string) chatSenderRunner
	isTerminal  func(any) bool
	monitor     relayMonitorDeps
}

func defaultChatRuntime() chatRuntime {
	return chatRuntime{
		credentials: func(dir string) profileCredentials {
			sum := sha256.Sum256([]byte(dir))
			return credstore.NewStore(dir, "wecom-chat-cli."+hex.EncodeToString(sum[:8]))
		},
		client: func(botID, secret string) chatSenderRunner {
			return aibot.New(botID, secret)
		},
		monitor: defaultRelayMonitorDeps(),
	}
}

func (r chatRuntime) interactive(stream any) bool {
	if r.isTerminal != nil {
		return r.isTerminal(stream)
	}
	return terminal.Is(stream)
}

// operatorProfileDir enforces that offline setup, serve orchestration, and
// auth logout run only in a trusted operator session, never inside a scoped
// conversation worker or managed socket/context environment.
func operatorProfileDir(cmd *cobra.Command, configDir string) (string, error) {
	if err := requireOperatorSession(cmd); err != nil {
		return "", err
	}
	return config.ClientDir(configDir)
}

func requireOperatorSession(cmd *cobra.Command) error {
	if os.Getenv("WECOM_CHAT_TASK_TOKEN") != "" ||
		os.Getenv("WECOM_CHAT_SOCKET") != "" ||
		os.Getenv("WECOM_CHAT_CONTEXT") != "" ||
		cmd.Flag("socket").Changed ||
		cmd.Flag("use-context").Changed {
		return e.New(e.CategoryPermission, "OPERATOR_SESSION_REQUIRED", "Run this command in a trusted setup session without a worker token, socket or selected broker context.")
	}
	return nil
}

func loadOperatorSecret(cmd *cobra.Command, botID string, store profileCredentials, prompt bool) (string, bool, error) {
	if secret := os.Getenv("WECOM_CHAT_BOT_SECRET"); secret != "" {
		if len(secret) < 8 || len(secret) > 4096 {
			return "", false, e.New(e.CategoryAuth, "AUTH_NO_SECRET", "Bot Secret length must be between 8 and 4096 characters.")
		}
		return secret, true, nil
	}
	if store != nil {
		secret, err := store.Load(botID)
		if err == nil && len(secret) >= 8 && len(secret) <= 4096 {
			return secret, false, nil
		}
		if err != nil && !errors.Is(err, credstore.ErrSecretNotFound) {
			return "", false, e.New(e.CategoryConfig, "CREDENTIAL_STORE", "Unlock or restore the credential store, or supply WECOM_CHAT_BOT_SECRET.")
		}
	}
	if prompt && terminal.Is(cmd.InOrStdin()) {
		secret, err := (terminal.Prompter{In: cmd.InOrStdin(), Out: cmd.ErrOrStderr()}).Secret("Bot Secret (leave blank to supply via WECOM_CHAT_BOT_SECRET later)")
		if err == nil && secret != "" {
			if len(secret) < 8 || len(secret) > 4096 {
				return "", false, e.New(e.CategoryAuth, "AUTH_NO_SECRET", "Bot Secret length must be between 8 and 4096 characters.")
			}
			return secret, true, nil
		}
	}
	return "", false, e.New(e.CategoryAuth, "AUTH_NO_SECRET", "Set WECOM_CHAT_BOT_SECRET in the operator environment or save it with connect.")
}

func buildRelayConfigFromProfile(w config.ProfileWebhook) (relay.Config, bool, error) {
	if strings.TrimSpace(w.URL) == "" {
		return relay.Config{}, false, nil
	}
	cfg := relay.DefaultConfig()
	cfg.URL = strings.TrimSpace(w.URL)
	cfg.TokenEnv = strings.TrimSpace(w.TokenEnv)
	cfg.DeliveryMode = strings.TrimSpace(w.DeliveryMode)
	if cfg.DeliveryMode == "" {
		cfg.DeliveryMode = relay.HTTPAccepted
	}
	if w.BatchWindowSeconds > 0 {
		cfg.BatchWindowSeconds = w.BatchWindowSeconds
	}
	if w.BatchSize > 0 {
		cfg.BatchSize = w.BatchSize
	}
	if w.QueueLimit > 0 {
		cfg.QueueLimit = w.QueueLimit
	}
	if w.MinDeliverySeconds != nil {
		cfg.MinDeliverySeconds = *w.MinDeliverySeconds
	}
	if w.TimeoutSeconds > 0 {
		cfg.TimeoutSeconds = w.TimeoutSeconds
	}
	if w.RetryLimit != nil {
		cfg.RetryLimit = *w.RetryLimit
	}
	if w.ScanRetryLimit != nil {
		v := *w.ScanRetryLimit
		cfg.ScanRetryLimit = &v
	} else {
		unlimited := -1
		cfg.ScanRetryLimit = &unlimited
	}
	if w.DeliveryRetryLimit != nil {
		v := *w.DeliveryRetryLimit
		cfg.DeliveryRetryLimit = &v
	}
	if w.RetryBaseSeconds > 0 {
		cfg.RetryBaseSeconds = w.RetryBaseSeconds
	}
	cfg.ProxyURL = strings.TrimSpace(w.ProxyURL)
	if err := cfg.Validate(); err != nil {
		return relay.Config{}, true, err
	}
	return cfg, true, nil
}

func planOperatorContext(dir, name, socket, botID, deployment string, overwrite bool) (config.ClientFile, error) {
	f, err := config.ReadClients(dir)
	if err != nil {
		return f, err
	}
	cc := config.ClientContext{
		Name:       name,
		Server:     config.ServerOrigin,
		Socket:     socket,
		BotID:      botID,
		Deployment: deployment,
	}
	replaced := false
	for i, existing := range f.Contexts {
		if existing.Name == name {
			if existing != cc && !overwrite {
				return f, e.New(e.CategoryConflict, "CONTEXT_CONFLICT", "Saved client context "+name+" has different coordinates; pass --overwrite or use a distinct --context name.")
			}
			f.Contexts[i] = cc
			replaced = true
			break
		}
	}
	if !replaced {
		f.Contexts = append(f.Contexts, cc)
	}
	if f.Current == "" || overwrite {
		f.Current = name
	}
	return f, nil
}

func ensureBrokerDirs(pol config.Policy) error {
	if _, err := securefs.EnsurePrivateDir(pol.StateDir); err != nil {
		return err
	}
	opDir := filepath.Dir(pol.OperatorSocket)
	if _, err := securefs.EnsurePrivateDir(opDir); err != nil {
		return err
	}
	agentDir := filepath.Dir(pol.AgentSocket)
	if _, err := securefs.EnsurePrivateDir(filepath.Dir(agentDir)); err != nil {
		return err
	}
	if err := os.MkdirAll(agentDir, 0750); err != nil {
		return e.New(e.CategoryConfig, "UNSAFE_PATH", "Could not create agent socket directory.")
	}
	if err := securefs.Directory(agentDir, false, false); err != nil {
		return err
	}
	if err := os.Chmod(agentDir, 0750); err != nil {
		return e.New(e.CategoryConfig, "UNSAFE_PATH", "Could not set permissions on agent socket directory.")
	}
	return nil
}

func connectCommand(runtime chatRuntime, configDir, rootBot, rootDeployment *string, dryRun *bool, emit func(*cobra.Command, any) error) *cobra.Command {
	var ctxName, replyMode, dataDir, webhookURL, webhookTokenEnv, deliveryMode, proxyURL string
	var allowUsers, allowGroups []string
	var overwrite, noSaveSecret bool

	cmd := &cobra.Command{
		Use:   "connect",
		Short: "Offline operator setup: validate and save profile, broker policy, optional relay config, and named context",
		Args:  cobra.NoArgs,
		Long: "Validate and persist Chat broker/relay configuration offline without opening a\n" +
			"WeCom WebSocket subscription (preventing accidental displacement of an already\n" +
			"connected bot on another host or existing `broker serve`). Writes profile.yaml,\n" +
			"broker.json, optional relay.json, and a named operator context in config.yaml.\n" +
			"If WECOM_CHAT_BOT_SECRET is present (or entered in a TTY without --no-save-secret),\n" +
			"stores the Secret in the user credential store. Starting `serve` (or `broker serve`)\n" +
			"is what explicitly opens WeCom's exclusive long connection.",
		Example: "  wecom-chat-cli connect --bot-id BOT_ID --deployment support --allow-user alice\n" +
			"  wecom-chat-cli connect --bot-id BOT_ID --deployment support --allow-user alice --webhook-url https://... --webhook-token-env GROK_ROUTINE_SENDER_KEY",
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := operatorProfileDir(cmd, *configDir)
			if err != nil {
				return err
			}
			botID := *rootBot
			dep := *rootDeployment
			if botID == "" {
				botID = os.Getenv("WECOM_CHAT_BOT_ID")
			}
			if dep == "" {
				dep = os.Getenv("WECOM_CHAT_DEPLOYMENT")
			}
			if dep == "" {
				dep = "support"
			}
			if !config.ID(botID) || !config.ID(dep) {
				return e.New(e.CategoryUsage, "SCOPE_REQUIRED", "Supply valid --bot-id and --deployment for offline setup.")
			}

			p := config.DefaultProfile(botID, dep)
			existing, exists, err := config.LoadProfile(dir)
			if err != nil {
				return err
			}
			if exists {
				if (existing.BotID != botID || existing.Deployment != dep) && !overwrite {
					return e.New(e.CategoryConflict, "PROFILE_CONFLICT", "An existing profile targets a different bot or deployment; pass --overwrite or use a separate --config-dir.")
				}
				if existing.BotID == botID && existing.Deployment == dep {
					p = existing
				}
			}
			if ctxName != "" {
				p.Context = strings.ToLower(strings.TrimSpace(ctxName))
			}
			if cmd.Flags().Changed("reply-mode") {
				p.ReplyMode = strings.TrimSpace(replyMode)
			}
			if cmd.Flags().Changed("data-dir") {
				p.DataDir = strings.TrimSpace(dataDir)
			}
			if cmd.Flags().Changed("allow-user") {
				p.AllowedUsers = allowUsers
			}
			if cmd.Flags().Changed("allow-group") {
				p.AllowedGroups = allowGroups
			}
			if cmd.Flags().Changed("webhook-url") {
				p.Webhook.URL = strings.TrimSpace(webhookURL)
			}
			if cmd.Flags().Changed("webhook-token-env") {
				p.Webhook.TokenEnv = strings.TrimSpace(webhookTokenEnv)
			}
			if cmd.Flags().Changed("delivery-mode") {
				p.Webhook.DeliveryMode = strings.TrimSpace(deliveryMode)
			}
			if cmd.Flags().Changed("proxy") {
				p.Webhook.ProxyURL = strings.TrimSpace(proxyURL)
			}

			if !exists && !overwrite {
				for _, path := range []string{config.PolicyPath(dir), config.RelayPath(dir)} {
					if _, statErr := os.Lstat(path); statErr == nil {
						return e.New(e.CategoryConflict, "PROFILE_CONFLICT", "Existing standalone configuration requires --overwrite or a separate --config-dir.")
					} else if !os.IsNotExist(statErr) {
						return e.New(e.CategoryConfig, "CONFIG_READ", "Could not inspect existing operator configuration.")
					}
				}
			}
			p = p.WithDefaults()
			pol, err := p.BuildPolicy(dir)
			if err != nil {
				return err
			}
			rcfg, relayEnabled, err := buildRelayConfigFromProfile(p.Webhook)
			if err != nil {
				return err
			}

			contexts, err := planOperatorContext(dir, p.Context, pol.OperatorSocket, p.BotID, p.Deployment, overwrite)
			if err != nil {
				return err
			}
			if *dryRun {
				return emit(cmd, map[string]any{
					"dry_run":         true,
					"offline":         true,
					"subscribed":      false,
					"profile":         config.ProfilePath(dir),
					"policy_path":     config.PolicyPath(dir),
					"policy_digest":   pol.Digest(),
					"context":         p.Context,
					"bot_id":          p.BotID,
					"deployment":      p.Deployment,
					"state_dir":       pol.StateDir,
					"agent_socket":    pol.AgentSocket,
					"operator_socket": pol.OperatorSocket,
					"relay_enabled":   relayEnabled,
				})
			}

			resolvedDir, err := securefs.EnsurePrivateDir(dir)
			if err != nil {
				return err
			}
			pol, err = p.BuildPolicy(resolvedDir)
			if err != nil {
				return err
			}
			if err := ensureBrokerDirs(pol); err != nil {
				return err
			}
			if err := config.SaveProfile(resolvedDir, p); err != nil {
				return err
			}
			polBytes, err := json.MarshalIndent(pol, "", "  ")
			if err != nil {
				return err
			}
			if err := securefs.WriteAtomic(config.PolicyPath(resolvedDir), append(polBytes, '\n')); err != nil {
				return err
			}
			relayFile := ""
			if relayEnabled {
				rcBytes, err := json.MarshalIndent(rcfg, "", "  ")
				if err != nil {
					return err
				}
				relayFile = config.RelayPath(resolvedDir)
				if err := securefs.WriteAtomic(relayFile, append(rcBytes, '\n')); err != nil {
					return err
				}
			}
			if err := config.SaveClients(resolvedDir, contexts); err != nil {
				return err
			}

			secretSaved := false
			if !noSaveSecret {
				store := runtime.credentials(resolvedDir)
				if secret := os.Getenv("WECOM_CHAT_BOT_SECRET"); secret != "" {
					if len(secret) < 8 || len(secret) > 4096 {
						return e.New(e.CategoryAuth, "AUTH_NO_SECRET", "Bot Secret length must be between 8 and 4096 characters.")
					}
					if _, saveErr := store.Save(p.BotID, secret); saveErr != nil {
						return e.New(e.CategoryConfig, "CREDENTIAL_SAVE_FAILED", "Could not save the Bot Secret to the credential store.")
					}
					secretSaved = true
				} else if runtime.interactive(cmd.InOrStdin()) {
					secret, promptErr := (terminal.Prompter{In: cmd.InOrStdin(), Out: cmd.ErrOrStderr()}).Secret("Bot Secret (optional, press Enter to use WECOM_CHAT_BOT_SECRET at runtime)")
					if promptErr == nil && secret != "" {
						if len(secret) < 8 || len(secret) > 4096 {
							return e.New(e.CategoryAuth, "AUTH_NO_SECRET", "Bot Secret length must be between 8 and 4096 characters.")
						}
						if _, saveErr := store.Save(p.BotID, secret); saveErr != nil {
							return e.New(e.CategoryConfig, "CREDENTIAL_SAVE_FAILED", "Could not save the Bot Secret to the credential store.")
						}
						secretSaved = true
					}
				}
			}

			res := map[string]any{
				"offline":         true,
				"subscribed":      false,
				"profile":         config.ProfilePath(resolvedDir),
				"policy_path":     config.PolicyPath(resolvedDir),
				"policy_digest":   pol.Digest(),
				"context":         p.Context,
				"bot_id":          p.BotID,
				"deployment":      p.Deployment,
				"state_dir":       pol.StateDir,
				"agent_socket":    pol.AgentSocket,
				"operator_socket": pol.OperatorSocket,
				"relay_enabled":   relayEnabled,
				"secret_saved":    secretSaved,
				"next_steps": []string{
					"Starting `wecom-chat-cli serve` opens WeCom's exclusive smart-bot WebSocket and can displace another active subscriber.",
					"wecom-chat-cli serve --dry-run",
					"wecom-chat-cli serve",
					"wecom-chat-cli status",
				},
			}
			if relayFile != "" {
				res["relay_config"] = relayFile
			}
			return emit(cmd, res)
		},
	}
	f := cmd.Flags()
	f.StringVar(&ctxName, "context", "", "Named client context to create/update (defaults to normalized deployment)")
	f.StringVar(&replyMode, "reply-mode", "review", "Reply policy: disabled, review (default), or template")
	f.StringArrayVar(&allowUsers, "allow-user", nil, "Allowlisted WeCom user ID (repeat for multiple)")
	f.StringArrayVar(&allowGroups, "allow-group", nil, "Allowlisted WeCom group chat ID (repeat for multiple)")
	f.StringVar(&dataDir, "data-dir", "", "Optional private data directory override for state and sockets")
	f.StringVar(&webhookURL, "webhook-url", "", "Optional fixed relay destination URL (HTTPS or loopback HTTP)")
	f.StringVar(&webhookTokenEnv, "webhook-token-env", "", "Environment variable name holding the webhook Bearer token")
	f.StringVar(&deliveryMode, "delivery-mode", "", "Optional relay contract: http_accepted (default when webhook-url set) or explicit_ack")
	f.StringVar(&proxyURL, "proxy", "", "Optional explicit relay webhook proxy URL (http/https/socks5/socks5h)")
	f.BoolVar(&overwrite, "overwrite", false, "Replace an existing standalone configuration or conflicting profile or context coordinates")
	f.BoolVar(&noSaveSecret, "no-save-secret", false, "Do not read or store WECOM_CHAT_BOT_SECRET in the credential store")
	return cmd
}

func serveCommand(runtime chatRuntime, configDir *string, dryRun *bool, emit func(*cobra.Command, any) error) *cobra.Command {
	var interval time.Duration
	var noRelay, retryFailed, retryScan bool

	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Orchestrate the configured Chat broker and optional durable metadata relay",
		Args:  cobra.NoArgs,
		Long: "Start the Chat smart-bot broker from profile.yaml (created by `connect`),\n" +
			"preserving strict directory permissions, separate agent/operator sockets,\n" +
			"and the same state broker.lock used by `broker serve`. When webhook delivery\n" +
			"is configured, orchestrates the durable metadata relay in tandem (keeping\n" +
			"http_accepted uncertain outcomes on halt until `relay resolve`).\n" +
			"Use top-level `wecom-chat-cli status` to inspect live broker connectivity.",
		Example: "  wecom-chat-cli serve --dry-run\n  wecom-chat-cli serve\n  wecom-chat-cli status",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if interval < time.Second || interval > time.Minute || (retryFailed && retryScan) {
				return e.New(e.CategoryUsage, "SERVE_OPTIONS", "Use --interval 1s..1m; --retry-failed and --retry-scan are mutually exclusive.")
			}
			dir, err := operatorProfileDir(cmd, *configDir)
			if err != nil {
				return err
			}
			p, exists, err := config.LoadProfile(dir)
			if err != nil {
				return err
			}
			if !exists {
				return e.New(e.CategoryConfig, "PROFILE_MISSING", "No profile.yaml found; run `wecom-chat-cli connect --bot-id BOT_ID` first.")
			}
			resolvedDir := dir
			if eval, evalErr := filepath.EvalSymlinks(dir); evalErr == nil {
				resolvedDir = eval
			}
			pol, err := p.BuildPolicy(resolvedDir)
			if err != nil {
				return err
			}
			rcfg, relayEnabled, err := buildRelayConfigFromProfile(p.Webhook)
			if err != nil {
				return err
			}
			if noRelay {
				relayEnabled = false
			}
			relayStatePath := filepath.Join(filepath.Dir(pol.StateDir), "relay", "state.json")

			if *dryRun {
				out := map[string]any{
					"dry_run":         true,
					"endpoint":        aibot.Endpoint,
					"policy_digest":   pol.Digest(),
					"bot_id":          pol.BotID,
					"deployment":      pol.Deployment,
					"state_dir":       pol.StateDir,
					"agent_socket":    pol.AgentSocket,
					"operator_socket": pol.OperatorSocket,
					"relay_enabled":   relayEnabled,
				}
				if relayEnabled {
					out["relay_state"] = relayStatePath
					out["delivery_mode"] = rcfg.Mode()
				}
				return emit(cmd, out)
			}

			secret, _, err := loadOperatorSecret(cmd, pol.BotID, runtime.credentials(resolvedDir), false)
			if err != nil {
				return err
			}
			var hook *relay.Webhook
			if relayEnabled {
				hook, err = relay.NewWebhook(rcfg)
				if err != nil {
					return err
				}
			}
			if err := ensureBrokerDirs(pol); err != nil {
				return err
			}
			// Acquires the exact same broker.lock as `broker serve`.
			st, err := state.Open(pol.StateDir, pol.Deployment+"/"+pol.BotID)
			if err != nil {
				return err
			}
			defer st.Close()
			if err = st.Expire(time.Now(), pol.RetentionSeconds); err != nil {
				return err
			}

			var rstore *relay.Store
			var rst relay.State
			if relayEnabled {
				if _, err := securefs.EnsurePrivateDir(filepath.Dir(relayStatePath)); err != nil {
					return err
				}
				rstore, err = relay.Open(relayStatePath)
				if err != nil {
					return err
				}
				defer rstore.Close()
				var rexists bool
				rst, rexists, err = relay.Read(relayStatePath)
				if err != nil {
					return err
				}
				consumer := rcfg.ConsumerDigest(pol.OperatorSocket, pol.BotID, pol.Deployment)
				legacyConsumer := rcfg.LegacyConsumerDigest(pol.OperatorSocket, pol.BotID, pol.Deployment)
				if rexists && rst.Consumer != consumer && rst.Consumer != legacyConsumer {
					return e.New(e.CategoryConflict, "RELAY_BINDING_CHANGED", "Resume with the original socket, bot, deployment, destination and delivery mode; preserve queued work.")
				}
				if !rexists {
					rst = relay.State{Version: 1, Consumer: consumer, StartedAt: time.Now().UnixMilli()}
					if rcfg.Mode() == relay.HTTPAccepted {
						rst.DeliveryMode = relay.HTTPAccepted
					}
					if err := rstore.Save(rst); err != nil {
						return err
					}
				} else if rst.Consumer == legacyConsumer && rst.Consumer != consumer {
					if rst.Inflight != nil || len(rst.Receipts) > 0 {
						rst.LegacyConsumer = rst.Consumer
					}
					rst.Consumer = consumer
					if err := rstore.Save(rst); err != nil {
						return err
					}
				}
				if retryFailed {
					if rst.Inflight == nil || rst.Inflight.Status == "unknown" || rst.Inflight.Status == "sending" || rst.Inflight.Failure == "" {
						return e.New(e.CategoryConflict, "RELAY_NOT_FAILED", "--retry-failed applies only to a verified terminal delivery failure; unknown outcomes require relay resolve.")
					}
					rst.Inflight.ResetRetry()
					if err := rstore.Save(rst); err != nil {
						return err
					}
				}
				if retryScan {
					rst.ResetScan()
					if err := rstore.Save(rst); err != nil {
						return err
					}
				}
			}

			client := runtime.client(pol.BotID, secret)
			b := broker.New(pol, st, client, secret)
			var noticeMu sync.Mutex
			emitNotice := func(record any) {
				noticeMu.Lock()
				defer noticeMu.Unlock()
				output.EmitNotice(cmd.ErrOrStderr(), record)
			}
			return b.Serve(cmd.Context(), func(runCtx context.Context) error {
				emitNotice(map[string]any{"_notice": map[string]any{
					"serve":           "ready",
					"bot_id":          pol.BotID,
					"deployment":      pol.Deployment,
					"agent_socket":    pol.AgentSocket,
					"operator_socket": pol.OperatorSocket,
					"relay_enabled":   relayEnabled,
				}})
				subCtx, cancelSub := context.WithCancel(runCtx)
				defer cancelSub()

				errCh := make(chan error, 2)
				go func() {
					err := client.Run(subCtx, b.Ingest, func(status string) {
						emitNotice(map[string]any{"_notice": map[string]string{"connection": status}})
					})
					if errors.Is(err, aibot.ErrAuthentication) {
						errCh <- e.New(e.CategoryAuth, "AUTH_REJECTED", "The smart-bot subscription was rejected; ask the operator to verify credentials.")
						return
					}
					if errors.Is(err, aibot.ErrDisplaced) {
						errCh <- e.New(e.CategoryConflict, "CONNECTION_DISPLACED", "Another subscriber displaced this connection. Do not auto-restart; verify bot ownership with the operator.")
						return
					}
					if err != nil && subCtx.Err() == nil {
						errCh <- e.New(e.CategoryConfig, "INTAKE_STOPPED", "Durable intake stopped. Preserve the ledger and inspect capacity and storage before restarting; coverage may be incomplete.")
						return
					}
					errCh <- nil
				}()

				if relayEnabled {
					go func() {
						scan := broker.Request{Op: "event.watch", BotID: pol.BotID, Deployment: pol.Deployment, Limit: 100}
						fetch := func(callCtx context.Context, q broker.Request) (broker.Page, error) {
							raw, callErr := broker.Call(callCtx, pol.OperatorSocket, q)
							if callErr != nil {
								return broker.Page{}, callErr
							}
							var page broker.Page
							if safejson.Decode(raw, &page, true) != nil {
								return broker.Page{}, e.New(e.CategoryConflict, "RELAY_PROTOCOL", "Unexpected watch response from broker.")
							}
							return page, nil
						}
						notice := func(reason string, state relay.State, code string) {
							v := map[string]any{"state": reason, "queued_events": state.Depth(), "acknowledged_events": state.Acknowledged, "accepted_events": state.AcceptedEvents}
							if code != "" {
								v["error_code"] = code
							}
							emitNotice(map[string]any{"_notice": map[string]any{"relay": v}})
						}
						errCh <- pumpRelay(subCtx, rcfg, scan, rst, interval, 0, fetch, hook.Send, rstore.Save, notice)
					}()
				}

				firstErr := <-errCh
				cancelSub()
				if relayEnabled {
					secondErr := <-errCh
					if firstErr == nil {
						firstErr = secondErr
					}
				}
				return firstErr
			})
		},
	}
	f := cmd.Flags()
	f.DurationVar(&interval, "interval", 5*time.Second, "Relay watch poll interval when webhook delivery is enabled (1s..1m)")
	f.BoolVar(&noRelay, "no-relay", false, "Run only the broker even when webhook delivery is configured in profile.yaml")
	f.BoolVar(&retryFailed, "retry-failed", false, "Reset a verified terminal relay delivery failure (never clears unknown outcomes)")
	f.BoolVar(&retryScan, "retry-scan", false, "Reset a blocked relay scan state without changing delivery attempts")
	return cmd
}

func authLogoutCommand(runtime chatRuntime, configDir, rootBot *string, dryRun *bool, emit func(*cobra.Command, any) error) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "logout",
		Short: "Remove a saved Bot Secret from the user credential store",
		Args:  cobra.NoArgs,
		Long:  "Idempotently removes a Bot Secret saved by `connect` from the OS credential store while preserving profile.yaml, broker.json, config.yaml, and ledgers.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := operatorProfileDir(cmd, *configDir)
			if err != nil {
				return err
			}
			botID := *rootBot
			if botID == "" {
				if p, exists, loadErr := config.LoadProfile(dir); loadErr == nil && exists {
					botID = p.BotID
				}
			}
			if botID == "" {
				botID = os.Getenv("WECOM_CHAT_BOT_ID")
			}
			if !config.ID(botID) {
				return e.New(e.CategoryUsage, "SCOPE_REQUIRED", "Pass --bot-id BOT_ID or run inside a config directory with profile.yaml.")
			}
			if *dryRun {
				return emit(cmd, map[string]any{"dry_run": true, "operation": "auth.logout", "bot_id": botID, "profile_preserved": true})
			}
			resolvedDir := dir
			if eval, evalErr := filepath.EvalSymlinks(dir); evalErr == nil {
				resolvedDir = eval
			}
			if err := runtime.credentials(resolvedDir).Delete(botID); err != nil {
				return e.New(e.CategoryConfig, "CREDENTIAL_DELETE_FAILED", "Could not remove the saved Bot Secret from the credential store.")
			}
			return emit(cmd, map[string]any{"logged_out": true, "bot_id": botID, "profile_preserved": true})
		},
	}
	return cmd
}
