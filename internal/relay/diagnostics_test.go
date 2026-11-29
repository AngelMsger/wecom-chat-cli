package relay

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	e "github.com/angelmsger/wecom-chat-cli/pkg/errors"
)

func TestConfigPhaseRetryLimitsProxyAndConsumerDigest(t *testing.T) {
	c := DefaultConfig()
	c.URL = "https://example.invalid/events"
	if c.ScanRetries() != 0 || c.DeliveryRetries() != 0 || c.UnlimitedScanRetries() {
		t.Fatalf("default limits unexpected: scan=%d delivery=%d", c.ScanRetries(), c.DeliveryRetries())
	}
	c.RetryLimit = 4
	if c.ScanRetries() != 4 || c.DeliveryRetries() != 4 {
		t.Fatalf("legacy fallback broken: scan=%d delivery=%d", c.ScanRetries(), c.DeliveryRetries())
	}

	unlimited := -1
	deliv := 2
	c.ScanRetryLimit = &unlimited
	c.DeliveryRetryLimit = &deliv
	c.TimeoutSeconds = MaxDeliveryTimeoutSeconds
	c.ProxyURL = "socks5h://127.0.0.1:1080"
	if err := c.Validate(); err != nil {
		t.Fatalf("valid extended config rejected: %v", err)
	}
	if !c.UnlimitedScanRetries() || c.ScanRetries() != -1 || c.DeliveryRetries() != 2 {
		t.Fatalf("override failed: scan=%d delivery=%d", c.ScanRetries(), c.DeliveryRetries())
	}

	badNeg := -2
	cBad := c
	cBad.ScanRetryLimit = &badNeg
	if cBad.Validate() == nil {
		t.Fatal("accepted scan_retry_limit < -1")
	}
	cBad = c
	cBad.DeliveryRetryLimit = &unlimited
	if cBad.Validate() == nil {
		t.Fatal("accepted delivery_retry_limit < 0")
	}
	cBad = c
	cBad.TimeoutSeconds = MaxDeliveryTimeoutSeconds + 1
	if cBad.Validate() == nil {
		t.Fatal("accepted timeout above MaxDeliveryTimeoutSeconds")
	}
	cBad = c
	cBad.ProxyURL = "ftp://proxy.invalid:21"
	if cBad.Validate() == nil {
		t.Fatal("accepted invalid proxy_url")
	}

	// Operational tuning must not change ConsumerDigest, while routing/mode changes must.
	base := c.ConsumerDigest("/run/op/s", "bot", "support")
	tuned := c
	tuned.TimeoutSeconds = 30
	tuned.BatchSize = 10
	tuned.BatchWindowSeconds = 5
	tuned.QueueLimit = 500
	tuned.RetryBaseSeconds = 10
	tuned.MinDeliverySeconds = 15
	tuned.ProxyURL = "http://127.0.0.1:8080"
	if tuned.ConsumerDigest("/run/op/s", "bot", "support") != base {
		t.Fatal("operational tuning changed ConsumerDigest")
	}
	changedURL := c
	changedURL.URL = "https://other.invalid/events"
	if changedURL.ConsumerDigest("/run/op/s", "bot", "support") == base {
		t.Fatal("URL change did not change ConsumerDigest")
	}
	changedMode := c
	changedMode.DeliveryMode = HTTPAccepted
	if changedMode.ConsumerDigest("/run/op/s", "bot", "support") == base {
		t.Fatal("delivery_mode change did not change ConsumerDigest")
	}
	if c.ConsumerDigest("/run/other/s", "bot", "support") == base {
		t.Fatal("socket change did not change ConsumerDigest")
	}
}

func TestScanRetryableSanitizationAndUnlimitedValidation(t *testing.T) {
	// BUSY and SCAN_TIMEOUT retry on scan without relaxing webhook delivery retries.
	for _, code := range []string{"BROKER_UNAVAILABLE", "BUSY", "SCAN_TIMEOUT", "RATE_LIMITED"} {
		err := e.New(e.CategoryRateLimit, code, "secret-token-should-never-appear")
		if !ScanRetryable(err) {
			t.Fatalf("expected %s scan-retryable", code)
		}
	}
	if Retryable(e.New(e.CategoryRateLimit, "BUSY", "busy")) {
		t.Fatal("BUSY must not relax webhook delivery retries")
	}
	if Retryable(e.New(e.CategoryNetwork, "SCAN_TIMEOUT", "timeout")) {
		t.Fatal("SCAN_TIMEOUT must not relax webhook delivery retries")
	}
	for _, code := range []string{"CURSOR_SCOPE", "SCOPE_MISMATCH", "OPERATOR_REQUIRED", "STATE_IO", "RELAY_PROTOCOL", "RELAY_OUTCOME_UNKNOWN"} {
		if ScanRetryable(e.New(e.CategoryConflict, code, "fatal")) {
			t.Fatalf("fatal code %s retried on scan", code)
		}
	}

	// Sanitized ErrorRecord never retains raw messages, hints, or arbitrary details.
	rawErr := e.New(e.CategoryNetwork, "BROKER_UNAVAILABLE", "https://secret.example/?token=TOPSECRET").
		WithHint("TOPSECRET").
		WithDetails(ErrorMetadata{RetryAfterSeconds: 12, NetworkReason: "dial"})
	rec := NewErrorRecord(rawErr, "scan", 1, -1, time.Now())
	if strings.Contains(rec.Cause, "TOPSECRET") || rec.Metadata.RetryAfterSeconds != 12 || rec.Metadata.NetworkReason != "dial" {
		t.Fatalf("unsanitized or missing metadata: %#v", rec)
	}

	// Retry-After acts as a lower bound on ScanRetryDelay.
	cfg := DefaultConfig()
	cfg.RetryBaseSeconds = 1
	if delay := ScanRetryDelay(cfg, 1, time.Second, rawErr); delay < 12*time.Second {
		t.Fatalf("ScanRetryDelay ignored Retry-After: %v", delay)
	}

	// Unlimited scan_retry_limit (-1) allows ScanFailures > 21 in State.Validate(),
	// while bounded limits still cap at 21.
	st, _, _ := fixture()
	st.LastScanError = NewErrorRecord(rawErr, "scan", 25, -1, time.Now())
	st.ScanFailures = 25
	if err := st.Validate(); err != nil {
		t.Fatalf("unlimited scan failures rejected by Validate: %v", err)
	}
	st.ScanFailures = MaxUnlimitedScanFailures
	st.LastScanError = NewErrorRecord(rawErr, "scan", MaxUnlimitedScanFailures, -1, time.Now())
	if err := st.Validate(); err != nil {
		t.Fatalf("MaxUnlimitedScanFailures rejected by Validate: %v", err)
	}
	st.LastScanError = NewErrorRecord(rawErr, "scan", 21, 20, time.Now())
	st.ScanFailures = 22
	if st.Validate() == nil {
		t.Fatal("accepted ScanFailures > 21 under bounded retry limit")
	}
}

func TestOldestQueuedAtAndLockHardLinkProtection(t *testing.T) {
	s, p, c := fixture()
	t0 := time.Now().Add(-30 * time.Second).Truncate(time.Millisecond)
	if err := s.Collect(p, c, t0); err != nil {
		t.Fatal(err)
	}
	if s.OldestQueuedAt() != t0.UnixMilli() {
		t.Fatalf("pending oldest = %d, want %d", s.OldestQueuedAt(), t0.UnixMilli())
	}
	if !s.Seal(c, t0.Add(2*time.Second)) {
		t.Fatal("expected seal")
	}
	if s.Inflight.QueuedAt != t0.UnixMilli() || s.OldestQueuedAt() != t0.UnixMilli() {
		t.Fatalf("sealed oldest lost: inflight=%d oldest=%d", s.Inflight.QueuedAt, s.OldestQueuedAt())
	}
	// Legacy inflight batch without QueuedAt falls back to earliest event Received*1000.
	s.Inflight.QueuedAt = 0
	if oldest := s.OldestQueuedAt(); oldest <= 0 {
		t.Fatalf("legacy inflight fallback failed: %d", oldest)
	}

	// Preserve Chat's st.Nlink != 1 hard-link check on relay.lock.
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(dir, "state.json")
	lockPath := statePath + ".lock"
	if err := os.WriteFile(lockPath, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(lockPath, filepath.Join(dir, "lock-hardlink")); err != nil {
		t.Fatal(err)
	}
	if store, err := Open(statePath); err == nil {
		store.Close()
		t.Fatal("accepted hard-linked relay.lock")
	}
}
