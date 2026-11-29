package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/angelmsger/wecom-chat-cli/internal/broker"
	"github.com/angelmsger/wecom-chat-cli/internal/config"
	"github.com/angelmsger/wecom-chat-cli/internal/relay"
	"github.com/angelmsger/wecom-chat-cli/internal/state"
	"github.com/angelmsger/wecom-chat-cli/pkg/aibot"
	e "github.com/angelmsger/wecom-chat-cli/pkg/errors"
)

func TestRelaySplitRetryLimitsUnlimitedScanAndBusyRecovery(t *testing.T) {
	st, p, cfg := relayFixture()
	unlimited := -1
	delivZero := 0
	cfg.ScanRetryLimit = &unlimited
	cfg.DeliveryRetryLimit = &delivZero
	cfg.RetryBaseSeconds = 1
	p.Items = nil

	// Start from an existing state that has already endured 24 scan failures (> 21 cap),
	// then encounters BUSY and SCAN_TIMEOUT before recovering.
	st.ScanFailures = 24
	st.FirstFailure = time.Now().Add(-time.Hour).UnixMilli()
	st.LastScanError = relay.NewErrorRecord(e.New(e.CategoryNetwork, "BROKER_UNAVAILABLE", "down"), "scan", 24, -1, time.Now().Add(-time.Minute))
	if err := st.Validate(); err != nil {
		t.Fatalf("unlimited failure snapshot invalid: %v", err)
	}

	cur := st
	for step, stepErr := range []error{
		e.New(e.CategoryRateLimit, "BUSY", "busy"),
		e.New(e.CategoryNetwork, "SCAN_TIMEOUT", "timeout"),
		nil,
	} {
		stepCtx, stepCancel := context.WithCancel(context.Background())
		var nextState relay.State
		stepCalls := 0
		err := pumpRelay(stepCtx, cfg, broker.Request{BotID: "bot", Deployment: "support"}, cur, time.Millisecond, 0,
			func(context.Context, broker.Request) (broker.Page, error) {
				stepCalls++
				if stepErr != nil {
					return broker.Page{}, stepErr
				}
				return p, nil
			},
			func(context.Context, relay.Batch) error { t.Fatal("idle dispatched"); return nil },
			func(s relay.State) error {
				nextState = copyRelayState(t, s)
				// Cancel after the post-fetch state commit (not the pre-fetch RetryStarted mark).
				if !s.RetryStarted {
					stepCancel()
				}
				return nextState.Validate()
			},
			func(string, relay.State, string) {})
		stepCancel()
		if err != nil {
			t.Fatalf("step %d failed: %v", step, err)
		}
		if stepCalls != 1 {
			t.Fatalf("step %d calls = %d", step, stepCalls)
		}
		if stepErr != nil && nextState.ScanFailures != 25+step {
			t.Fatalf("step %d ScanFailures = %d, want %d", step, nextState.ScanFailures, 25+step)
		}
		nextState.NextScan = 0
		cur = nextState
	}
	if cur.ScanFailures != 0 || cur.ScanState() != "current" || cur.LastScan == 0 || len(cur.ScanHistory) != 2 {
		t.Fatalf("scan recovery state = %#v", cur)
	}
	if cur.ScanHistory[0].Code != "BUSY" || cur.ScanHistory[1].Code != "SCAN_TIMEOUT" {
		t.Fatalf("unexpected scan history: %#v", cur.ScanHistory)
	}
}

func TestRelayRetryStartedCrashRecoveryConsumesAttempt(t *testing.T) {
	st, _, cfg := relayFixture()
	cfg.RetryLimit = 1
	cfg.RetryBaseSeconds = 1
	st.ScanFailures = 1
	st.RetryStarted = true
	st.FirstFailure = time.Now().Add(-time.Minute).UnixMilli()
	st.LastScanError = relay.NewErrorRecord(e.New(e.CategoryNetwork, "BROKER_UNAVAILABLE", "down"), "scan", 1, 1, time.Now().Add(-time.Second))

	var saved relay.State
	err := pumpRelay(context.Background(), cfg, broker.Request{BotID: "bot", Deployment: "support"}, st, time.Millisecond, 1,
		func(context.Context, broker.Request) (broker.Page, error) {
			t.Fatal("crashed retry attempt should exhaust budget before calling fetch")
			return broker.Page{}, nil
		},
		nil,
		func(s relay.State) error { saved = copyRelayState(t, s); return saved.Validate() },
		func(string, relay.State, string) {})
	if e.Safe(err).Code != "RELAY_RETRIES_EXHAUSTED" || saved.RetryStarted || saved.ScanFailures != 2 {
		t.Fatalf("unexpected crash recovery result: err=%v state=%#v", err, saved)
	}
}

func TestRelayPreConnectVsPostSendInHTTPAccepted(t *testing.T) {
	// Pre-connect RELAY_UNREACHABLE retries within delivery_retry_limit without
	// halting as RELAY_OUTCOME_UNKNOWN, preserving the immutable sealed batch.
	st, p, cfg := relayFixture()
	st.DeliveryMode, cfg.DeliveryMode = relay.HTTPAccepted, relay.HTTPAccepted
	deliv := 2
	cfg.DeliveryRetryLimit = &deliv
	cfg.RetryBaseSeconds = 1

	var saved relay.State
	var firstBytes []byte
	attempts := 0
	send := func(_ context.Context, b relay.Batch) error {
		attempts++
		raw, _ := json.Marshal(b)
		if attempts == 1 {
			firstBytes = raw
			return e.New(e.CategoryNetwork, "RELAY_UNREACHABLE", "dial refused").WithDetails(relay.ErrorMetadata{NetworkReason: "dial"})
		}
		if !bytes.Equal(firstBytes, raw) {
			t.Fatal("pre-connect retry changed batch payload")
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := pumpRelay(ctx, cfg, broker.Request{BotID: "bot", Deployment: "support"}, st, time.Second, 1,
		func(context.Context, broker.Request) (broker.Page, error) {
			if attempts > 0 {
				p.Items = nil
			}
			return p, nil
		},
		send,
		func(s relay.State) error {
			saved = copyRelayState(t, s)
			if saved.Inflight != nil && saved.Inflight.Status == "rejected" {
				if saved.LastDeliveryError == nil || saved.LastDeliveryError.Code != "RELAY_UNREACHABLE" || saved.LastDeliveryError.Metadata.NetworkReason != "dial" {
					t.Fatalf("missing sanitized delivery diagnostic: %#v", saved.LastDeliveryError)
				}
			}
			return saved.Validate()
		},
		func(string, relay.State, string) {})
	if err != nil || attempts != 2 || saved.AcceptedBatches != 1 || saved.Inflight != nil {
		t.Fatalf("pre-connect retry failed: err=%v attempts=%d state=%#v", err, attempts, saved)
	}

	// Exhausting delivery_retry_limit on pre-connect RELAY_UNREACHABLE halts with
	// RELAY_RETRIES_EXHAUSTED carrying phase=delivery and last_error.
	st2, p2, cfg2 := relayFixture()
	st2.DeliveryMode, cfg2.DeliveryMode = relay.HTTPAccepted, relay.HTTPAccepted
	zero := 0
	cfg2.DeliveryRetryLimit = &zero
	var saved2 relay.State
	err = pumpRelay(context.Background(), cfg2, broker.Request{BotID: "bot", Deployment: "support"}, st2, time.Second, 1,
		func(context.Context, broker.Request) (broker.Page, error) { return p2, nil },
		func(context.Context, relay.Batch) error {
			return e.New(e.CategoryNetwork, "RELAY_UNREACHABLE", "dial refused").WithDetails(relay.ErrorMetadata{NetworkReason: "dial"})
		},
		func(s relay.State) error { saved2 = copyRelayState(t, s); return saved2.Validate() },
		func(string, relay.State, string) {})
	ce := e.Safe(err)
	if ce.Code != "RELAY_RETRIES_EXHAUSTED" || saved2.Inflight == nil || saved2.Inflight.Status != "rejected" || saved2.Inflight.Attempts != 1 {
		t.Fatalf("exhausted pre-connect error = %v state=%#v", err, saved2)
	}
	details, _ := ce.Details.(map[string]any)
	if details["phase"] != "delivery" {
		t.Fatalf("expected delivery phase in exhausted details: %#v", details)
	}
}

func TestRelayRetryScanPreservesDeliveryAttemptsAndBlocksUnknown(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "wc-rscan-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "op.sock")
	cfgPath := filepath.Join(dir, "relay.json")
	statePath := filepath.Join(dir, "state.json")

	cfg := relay.DefaultConfig()
	cfg.URL = "https://example.invalid/events"
	cfg.RetryLimit = 2
	rawCfg, _ := json.Marshal(cfg)
	if err := os.WriteFile(cfgPath, rawCfg, 0600); err != nil {
		t.Fatal(err)
	}

	// Mutually exclusive --retry-scan and --retry-failed must fail with RELAY_LIMITS.
	var out, diag bytes.Buffer
	if code := Execute(context.Background(), []string{"--socket", sock, "--bot-id", "bot", "--deployment", "support", "--allow-writes", "relay", "run", "--config", cfgPath, "--state", statePath, "--retry-scan", "--retry-failed"}, strings.NewReader(""), &out, &diag); code == 0 || !strings.Contains(diag.String(), "RELAY_LIMITS") {
		t.Fatalf("expected RELAY_LIMITS, got code=%d diag=%s", code, diag.String())
	}

	// --retry-scan requires existing state.
	diag.Reset()
	if code := Execute(context.Background(), []string{"--socket", sock, "--bot-id", "bot", "--deployment", "support", "--allow-writes", "relay", "run", "--config", cfgPath, "--state", statePath, "--retry-scan"}, strings.NewReader(""), &out, &diag); code == 0 || !strings.Contains(diag.String(), "RELAY_STATE_MISSING") {
		t.Fatalf("expected RELAY_STATE_MISSING, got code=%d diag=%s", code, diag.String())
	}

	// Persist a state with both a blocked scan AND an inflight delivery with 1 attempt.
	st, p, _ := relayFixture()
	st.Consumer = cfg.ConsumerDigest(sock, "bot", "support")
	if err := st.Collect(p, cfg, time.Now()); err != nil {
		t.Fatal(err)
	}
	if !st.Seal(cfg, time.Now().Add(2*time.Second)) {
		t.Fatal("expected seal")
	}
	st.Inflight.Attempted = true
	st.Inflight.Attempts = 1
	st.RecordScanFailure(e.New(e.CategoryConflict, "CURSOR_SCOPE", "mismatch"), cfg, time.Second, time.Now())
	if st.ScanState() != "blocked" {
		t.Fatalf("expected blocked scan state, got %q", st.ScanState())
	}
	store, err := relay.Open(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(st); err != nil {
		t.Fatal(err)
	}
	store.Close()

	// Without --retry-scan, pumpRelay stays blocked without contacting fetch.
	err = pumpRelay(context.Background(), cfg, broker.Request{BotID: "bot", Deployment: "support"}, st, time.Second, 1,
		func(context.Context, broker.Request) (broker.Page, error) {
			t.Fatal("blocked scan contacted broker")
			return broker.Page{}, nil
		},
		nil, nil, func(string, relay.State, string) {})
	if e.Safe(err).Code != "CURSOR_SCOPE" {
		t.Fatalf("expected CURSOR_SCOPE block, got %v", err)
	}

	// Running with --retry-scan resets scan state while preserving inflight delivery attempts!
	// Context is canceled immediately after reset-save when fetch fails/cancels.
	diag.Reset()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_ = Execute(ctx, []string{"--socket", sock, "--bot-id", "bot", "--deployment", "support", "--allow-writes", "relay", "run", "--config", cfgPath, "--state", statePath, "--retry-scan", "--duration", "100ms"}, strings.NewReader(""), &out, &diag)
	reloaded, exists, err := relay.Read(statePath)
	if err != nil || !exists {
		t.Fatalf("read after retry-scan: %v", err)
	}
	if reloaded.ScanBlocked != "" || reloaded.Inflight == nil || reloaded.Inflight.Attempts != 1 || !reloaded.Inflight.Attempted {
		t.Fatalf("--retry-scan did not preserve delivery state: %#v", reloaded)
	}

	// relay status exposes scan_state, scan_history, last_scan_error, oldest_queued_at.
	out.Reset()
	diag.Reset()
	if code := Execute(context.Background(), []string{"relay", "status", "--state", statePath}, strings.NewReader(""), &out, &diag); code != 0 {
		t.Fatalf("relay status failed: %d %s", code, diag.String())
	}
	if !strings.Contains(out.String(), `"scan_state"`) || !strings.Contains(out.String(), `"oldest_queued_at"`) || !strings.Contains(out.String(), `"last_scan_error"`) {
		t.Fatalf("relay status missing diagnostic fields: %s", out.String())
	}
}

type fakeSender struct{}

func (fakeSender) Connected() bool    { return true }
func (fakeSender) Generation() string { return "g" }
func (fakeSender) Reply(context.Context, string, string, string, string) error {
	return nil
}

// TestRelayV040LegacyQueueUpgradeAndTuning verifies the full two-step upgrade
// contract from a v0.4.0 state snapshot:
//  1. Resume with the original v0.4.0 config upgrades Consumer in place while
//     preserving LegacyConsumer, historical receipts, and attempted inflight batch IDs;
//     never-attempted expired pending work is dropped, while attempted inflight
//     work stays immutable even past reply_expires_at.
//  2. Tuning timeout_seconds, batch_size, retry limits, and pacing afterward
//     resumes seamlessly without RELAY_BINDING_CHANGED, delivers the preserved
//     legacy batch ID and new work, and keeps supervisor claim dedupe valid.
//  3. Changing routing/mode identity (webhook_url or delivery_mode) still fails
//     with RELAY_BINDING_CHANGED.
func TestRelayV040LegacyQueueUpgradeAndTuning(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "wc-v040-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"broker", "agent", "operator", "relay", "consumer"} {
		if err := os.Mkdir(filepath.Join(dir, sub), 0700); err != nil {
			t.Fatal(err)
		}
	}

	// Start a real local broker on Unix sockets.
	policy := config.Example()
	policy.BotID = "bot"
	policy.Deployment = "support"
	policy.AllowedUsers = []string{"alice"}
	policy.StateDir = filepath.Join(dir, "broker")
	policy.AgentSocket = filepath.Join(dir, "agent", "s")
	policy.OperatorSocket = filepath.Join(dir, "operator", "s")
	ledger, err := state.Open(policy.StateDir, "support/bot")
	if err != nil {
		t.Fatal(err)
	}
	defer ledger.Close()
	b := broker.New(policy, ledger, fakeSender{}, "synthetic-secret")

	// Ingest 4 events into the live broker ledger so sequences 1..4 exist.
	for i, msg := range []string{"m1", "m2", "m3", "m4"} {
		var f aibot.Frame
		f.Cmd = "aibot_msg_callback"
		f.Headers.RequestID = "cb-" + msg
		f.Body, _ = json.Marshal(map[string]any{
			"msgid": msg, "aibotid": "bot", "chattype": "single",
			"from": map[string]string{"userid": "alice"}, "msgtype": "text",
			"text": map[string]string{"content": "hello " + msg},
		})
		if err := b.Ingest(f, "g"); err != nil {
			t.Fatalf("ingest %d: %v", i, err)
		}
	}

	bCtx, bCancel := context.WithCancel(context.Background())
	bDone := make(chan error, 1)
	go func() { bDone <- b.Serve(bCtx, func(ctx context.Context) error { <-ctx.Done(); return nil }) }()
	defer func() {
		bCancel()
		<-bDone
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		c, err := net.Dial("unix", policy.OperatorSocket)
		if err == nil {
			c.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("broker socket not ready")
		}
		time.Sleep(5 * time.Millisecond)
	}

	// Pull a real watch page via the operator socket so cursors, ledger ID, and
	// policy digest match the live broker.
	rawPage, err := broker.Call(context.Background(), policy.OperatorSocket, broker.Request{
		Op: "event.watch", BotID: "bot", Deployment: "support", Replay: true, Limit: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	var page broker.Page
	if err := json.Unmarshal(rawPage, &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 4 {
		t.Fatalf("expected 4 live references, got %d", len(page.Items))
	}
	var recs [4]relay.Record
	for i := range 4 {
		raw, _ := json.Marshal(page.Items[i])
		if err := json.Unmarshal(raw, &recs[i]); err != nil {
			t.Fatal(err)
		}
	}

	// Start a local HTTP-200 webhook receiver that records delivered batch IDs.
	var deliveredMu atomic.Int32
	delivered := make(chan relay.Batch, 8)
	rejectFirst := atomic.Bool{}
	rejectFirst.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var batch relay.Batch
		if err := json.NewDecoder(r.Body).Decode(&batch); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		if rejectFirst.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		deliveredMu.Add(1)
		delivered <- batch
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	// Exact v0.4.0 config JSON and exact v0.4.0 consumer digest formula (independent struct).
	type v040Config struct {
		Version            int    `json:"version"`
		URL                string `json:"webhook_url"`
		TokenEnv           string `json:"token_env,omitempty"`
		BatchWindowSeconds int    `json:"batch_window_seconds"`
		BatchSize          int    `json:"batch_size"`
		QueueLimit         int    `json:"queue_limit"`
		TimeoutSeconds     int    `json:"timeout_seconds"`
		RetryLimit         int    `json:"retry_limit"`
		RetryBaseSeconds   int    `json:"retry_base_seconds"`
		DeliveryMode       string `json:"delivery_mode,omitempty"`
		MinDeliverySeconds int    `json:"min_delivery_interval_seconds,omitempty"`
	}
	oldCfg := v040Config{
		Version: 1, URL: srv.URL, TokenEnv: "TEST_V040_KEY",
		BatchWindowSeconds: 1, BatchSize: 50, QueueLimit: 1000,
		TimeoutSeconds: 10, RetryLimit: 2, RetryBaseSeconds: 1,
		DeliveryMode: relay.HTTPAccepted, MinDeliverySeconds: 0,
	}
	t.Setenv("TEST_V040_KEY", "synthetic-v040-key")
	v040Consumer := relay.Digest(struct {
		Socket, Bot, Deployment string
		Config                  v040Config
	}{policy.OperatorSocket, "bot", "support", oldCfg})

	makeLegacyBatch := func(rec relay.Record) relay.Batch {
		batch := relay.Batch{
			Version:  1,
			Identity: page.Watch.Identity,
			Coverage: relay.Coverage,
			Threads:  []relay.Thread{{Session: rec.Data.Session, Epoch: rec.Data.Epoch, Events: []relay.Record{rec}}},
		}
		batch.ID = relay.Digest(struct {
			Consumer string
			Batch    relay.Batch
		}{v040Consumer, batch})
		return batch
	}

	now := time.Now()
	// Event 1: historical accepted receipt with legacy batch ID.
	receiptBatch := makeLegacyBatch(recs[0])
	// Event 2: attempted inflight batch (already past reply_expires_at -> must stay immutable!).
	expiredAttempted := recs[1]
	expiredAttempted.Data.Received = now.Unix() - 300
	expiredAttempted.Data.Expires = now.Unix() - 10
	inflightBatch := makeLegacyBatch(expiredAttempted)
	// Event 3: never-attempted pending event already expired -> must be expired on resume.
	expiredPending := recs[2]
	expiredPending.Data.Received = now.Unix() - 300
	expiredPending.Data.Expires = now.Unix() - 5
	// Event 4: live pending event.
	livePending := recs[3]

	// Write authentic v0.4.0 sender state.json (no LegacyConsumer, no diagnostics fields).
	v040State := map[string]any{
		"relay_version":      1,
		"consumer":           v040Consumer,
		"identity":           page.Watch.Identity,
		"binding":            page.Watch.Binding,
		"cursor":             page.Next,
		"expired_events":     0,
		"collected_sequence": page.Watch.After,
		"coverage":           relay.Coverage,
		"pending":            []relay.Record{expiredPending, livePending},
		"pending_since":      now.Add(-2 * time.Second).UnixMilli(),
		"inflight": map[string]any{
			"batch":           inflightBatch,
			"attempts":        1,
			"attempted":       true,
			"next_attempt_at": 0,
			"status":          "rejected",
			"last_attempt_at": now.Add(-5 * time.Second).UnixMilli(),
			"http_status":     503,
		},
		"collected_events":     4,
		"filtered_events":      0,
		"acknowledged_events":  0,
		"acknowledged_batches": 0,
		"last_scan_at":         now.Add(-2 * time.Second).UnixMilli(),
		"last_ack_at":          0,
		"scan_failures":        0,
		"next_scan_at":         0,
		"delivery_mode":        relay.HTTPAccepted,
		"accepted_events":      1,
		"accepted_batches":     1,
		"last_accepted_at":     now.Add(-10 * time.Second).UnixMilli(),
		"receipts": []relay.Receipt{{
			Batch: receiptBatch, ID: receiptBatch.ID, Status: "accepted",
			Events: 1, Attempts: 1, AcceptedAt: now.Add(-10 * time.Second).UnixMilli(), Evidence: "http_200",
		}},
		"next_delivery_at": 0,
	}
	cfgPath := filepath.Join(dir, "relay", "config.json")
	statePath := filepath.Join(dir, "relay", "state.json")
	consumerPath := filepath.Join(dir, "consumer", "claims.json")

	rawOldCfg, _ := json.Marshal(oldCfg)
	if err := os.WriteFile(cfgPath, rawOldCfg, 0600); err != nil {
		t.Fatal(err)
	}
	rawOldState, _ := json.Marshal(v040State)
	if err := os.WriteFile(statePath, rawOldState, 0600); err != nil {
		t.Fatal(err)
	}

	// Pre-populate supervisor consumer claims with the historical v0.4.0 receipt batch.
	receiptRaw, _ := json.Marshal(receiptBatch)
	var out, diag bytes.Buffer
	if code := Execute(context.Background(), []string{"--allow-writes", "relay", "claim", "--consumer-state", consumerPath, "--batch-file", "-"}, bytes.NewReader(receiptRaw), &out, &diag); code != 0 {
		t.Fatalf("initial claim failed: %d %s", code, diag.String())
	}
	var claimRes relay.ClaimResult
	if err := json.Unmarshal(out.Bytes(), &claimRes); err != nil || !claimRes.Claimed {
		t.Fatalf("unexpected initial claim: %s", out.String())
	}
	out.Reset()
	diag.Reset()
	if code := Execute(context.Background(), []string{"--allow-writes", "relay", "consume", "--consumer-state", consumerPath, "--batch-id", receiptBatch.ID, "--claim-id", claimRes.Token, "--result", "processed"}, strings.NewReader(""), &out, &diag); code != 0 {
		t.Fatalf("initial consume failed: %d %s", code, diag.String())
	}

	// Step 1: Resume with original v0.4.0 config (receiver returns 503 once so we
	// observe the migrated state with inflight STILL preserved!).
	out.Reset()
	diag.Reset()
	code := Execute(context.Background(), []string{
		"--socket", policy.OperatorSocket, "--bot-id", "bot", "--deployment", "support", "--allow-writes",
		"relay", "run", "--config", cfgPath, "--state", statePath, "--duration", "400ms",
	}, strings.NewReader(""), &out, &diag)
	if code != 0 {
		t.Fatalf("step 1 upgrade run failed: code=%d diag=%s", code, diag.String())
	}
	migrated, exists, err := relay.Read(statePath)
	if err != nil || !exists {
		t.Fatalf("step 1 state unreadable: %v", err)
	}
	if migrated.Consumer == v040Consumer || migrated.LegacyConsumer != v040Consumer {
		t.Fatalf("consumer not migrated in place: consumer=%s legacy=%s", migrated.Consumer, migrated.LegacyConsumer)
	}
	if migrated.Expired != 1 || len(migrated.Pending) != 1 || migrated.Pending[0].Data.ID != livePending.Data.ID {
		t.Fatalf("never-attempted expiry rule broken: expired=%d pending=%d", migrated.Expired, len(migrated.Pending))
	}
	if migrated.Inflight == nil || migrated.Inflight.Batch.ID != inflightBatch.ID || !migrated.Inflight.Attempted {
		t.Fatalf("attempted legacy inflight batch was altered or dropped: %#v", migrated.Inflight)
	}

	// Step 2: Tune operational parameters (timeout, batch size, retry limits, pacing)
	// and let receiver return HTTP 200. Both the legacy inflight batch and the live
	// pending batch must deliver without RELAY_BINDING_CHANGED.
	rejectFirst.Store(false)
	unlimited := -1
	deliv := 5
	tunedCfg := relay.Config{
		Version:            1,
		URL:                srv.URL,
		TokenEnv:           "TEST_V040_KEY",
		BatchWindowSeconds: 1,
		BatchSize:          10,
		QueueLimit:         500,
		TimeoutSeconds:     45,
		RetryLimit:         1,
		ScanRetryLimit:     &unlimited,
		DeliveryRetryLimit: &deliv,
		RetryBaseSeconds:   1,
		DeliveryMode:       relay.HTTPAccepted,
		MinDeliverySeconds: 0,
	}
	rawTuned, _ := json.Marshal(tunedCfg)
	if err := os.WriteFile(cfgPath, rawTuned, 0600); err != nil {
		t.Fatal(err)
	}
	// Reset NextAttempt wait so Step 2 runs immediately in test.
	migrated.Inflight.NextAttempt = 0
	stStore, err := relay.Open(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := stStore.Save(migrated); err != nil {
		t.Fatal(err)
	}
	stStore.Close()

	out.Reset()
	diag.Reset()
	code = Execute(context.Background(), []string{
		"--socket", policy.OperatorSocket, "--bot-id", "bot", "--deployment", "support", "--allow-writes",
		"relay", "run", "--config", cfgPath, "--state", statePath, "--duration", "3s", "--max-batches", "2",
	}, strings.NewReader(""), &out, &diag)
	if code != 0 {
		t.Fatalf("step 2 tuned resume failed: code=%d diag=%s", code, diag.String())
	}
	if deliveredMu.Load() != 2 {
		t.Fatalf("delivered batches = %d, want 2", deliveredMu.Load())
	}
	b1 := <-delivered
	b2 := <-delivered
	if b1.ID != inflightBatch.ID {
		t.Fatalf("legacy attempted batch ID changed on tuned resume: got %s want %s", b1.ID, inflightBatch.ID)
	}
	if b2.Threads[0].Events[0].Data.ID != livePending.Data.ID {
		t.Fatalf("unexpected second batch event: %#v", b2)
	}

	finalState, _, err := relay.Read(statePath)
	if err != nil || finalState.AcceptedBatches != 3 || finalState.AcceptedEvents != 3 || finalState.Expired != 1 || finalState.Depth() != 0 {
		t.Fatalf("unexpected final state: err=%v state=%#v", err, finalState)
	}

	// Historical receipt batch still deduplicates cleanly against supervisor claims.
	out.Reset()
	diag.Reset()
	if code := Execute(context.Background(), []string{"--allow-writes", "relay", "claim", "--consumer-state", consumerPath, "--batch-file", "-"}, bytes.NewReader(receiptRaw), &out, &diag); code != 0 {
		t.Fatalf("duplicate claim check failed: %d %s", code, diag.String())
	}
	var dupRes relay.ClaimResult
	if err := json.Unmarshal(out.Bytes(), &dupRes); err != nil || dupRes.Claimed || dupRes.Status != "processed" {
		t.Fatalf("historical claim dedupe broken: %s", out.String())
	}

	// Step 3: Changing non-tuning identity (webhook_url or delivery_mode) still
	// fails with RELAY_BINDING_CHANGED.
	badCfg := tunedCfg
	badCfg.URL = "https://other.invalid/webhook"
	rawBad, _ := json.Marshal(badCfg)
	if err := os.WriteFile(cfgPath, rawBad, 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	diag.Reset()
	if code := Execute(context.Background(), []string{
		"--socket", policy.OperatorSocket, "--bot-id", "bot", "--deployment", "support", "--allow-writes",
		"relay", "run", "--config", cfgPath, "--state", statePath, "--duration", "1s",
	}, strings.NewReader(""), &out, &diag); code == 0 || !strings.Contains(diag.String(), "RELAY_BINDING_CHANGED") {
		t.Fatalf("expected RELAY_BINDING_CHANGED on URL edit, got code=%d diag=%s", code, diag.String())
	}
}
