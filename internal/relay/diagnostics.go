package relay

import (
	"encoding/json"
	"math/rand/v2"
	"regexp"
	"strconv"
	"time"

	e "github.com/angelmsger/wecom-chat-cli/pkg/errors"
	"github.com/angelmsger/wecom-chat-cli/pkg/transport"
)

const MaxUnlimitedScanFailures = 1_000_000

// ErrorMetadata holds bounded, sanitized transport/backoff metadata persisted
// alongside relay failure records. No raw headers, bodies, URLs or secrets are stored.
type ErrorMetadata struct {
	RetryAfterSeconds int64  `json:"retry_after_seconds,omitempty"`
	NetworkReason     string `json:"network_reason,omitempty"`
}

func (m ErrorMetadata) Valid() bool {
	if m.RetryAfterSeconds < 0 || m.RetryAfterSeconds > 1<<31-1 {
		return false
	}
	return transport.ValidNetworkReason(m.NetworkReason)
}

func readErrorMetadata(details any) ErrorMetadata {
	var m ErrorMetadata
	switch v := details.(type) {
	case ErrorMetadata:
		m = v
	case *ErrorMetadata:
		if v != nil {
			m = *v
		}
	case map[string]any:
		m.RetryAfterSeconds = int64(diagnosticNumber(v["retry_after_seconds"]))
		m.NetworkReason, _ = v["network_reason"].(string)
	}
	if m.RetryAfterSeconds < 0 || m.RetryAfterSeconds > 1<<31-1 {
		m.RetryAfterSeconds = 0
	}
	if !m.Valid() {
		return ErrorMetadata{RetryAfterSeconds: m.RetryAfterSeconds}
	}
	return m
}

func diagnosticNumber(value any) int {
	switch n := value.(type) {
	case json.Number:
		i, err := strconv.ParseInt(string(n), 10, 32)
		if err == nil && i >= 0 {
			return int(i)
		}
	case float64:
		if n >= 0 && n <= 1<<31-1 && n == float64(int(n)) {
			return int(n)
		}
	case int:
		if n >= 0 {
			return n
		}
	case int64:
		if n >= 0 && n <= 1<<31-1 {
			return int(n)
		}
	}
	return 0
}

// ErrorRecord is bounded diagnostic history, not a retry authorization or latch.
// Never copy an error's message, hint, cause chain or arbitrary details here.
type ErrorRecord struct {
	Code       string        `json:"code"`
	Cause      string        `json:"cause"`
	Phase      string        `json:"phase"`
	At         int64         `json:"at"`
	Attempt    int           `json:"attempt"`
	RetryLimit int           `json:"retry_limit"`
	Retryable  bool          `json:"retryable"`
	HTTPStatus int           `json:"http_status,omitempty"`
	Metadata   ErrorMetadata `json:"metadata,omitempty"`
}

var diagnosticCode = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)

func errorCause(code string) string {
	switch code {
	case "BROKER_UNAVAILABLE":
		return "The broker did not return a response."
	case "SCAN_TIMEOUT", "REQUEST_TIMEOUT":
		return "The scan request timed out before completing."
	case "RATE_LIMITED":
		return "The broker request rate limit was reached."
	case "BUSY":
		return "The broker is temporarily at its concurrency limit."
	case "CURSOR_SCOPE":
		return "The saved watch cursor no longer matches the broker ledger or policy."
	case "SCOPE_MISMATCH":
		return "The broker scope does not match the configured bot or deployment."
	case "OPERATOR_REQUIRED":
		return "The selected socket does not grant operator watch authority."
	case "STATE_IO":
		return "The broker ledger is unhealthy and requires operator inspection."
	case "RELAY_PROTOCOL":
		return "The broker returned an invalid or incompatible watch page."
	case "RELAY_UNREACHABLE":
		return "The receiver did not return a reliable acknowledgment."
	case "RELAY_REJECTED", "RELAY_REDIRECT":
		return "The receiver rejected the batch."
	case "RELAY_ACK":
		return "The receiver did not return the required batch acknowledgment."
	case "RELAY_OUTCOME_UNKNOWN":
		return "The host may already have started a run; reconcile before replay."
	default:
		return "The operation failed; inspect the error code and HTTP status."
	}
}

func NewErrorRecord(err error, phase string, attempt, limit int, now time.Time) *ErrorRecord {
	x := e.Safe(err)
	code := x.Code
	if !diagnosticCode.MatchString(code) {
		code = "INTERNAL"
	}
	status := x.HTTPStatus
	if status < 100 || status > 599 {
		status = 0
	}
	retryable := Retryable(err)
	if phase == "scan" {
		retryable = ScanRetryable(err)
	}
	return &ErrorRecord{
		Code:       code,
		Cause:      errorCause(code),
		Phase:      phase,
		At:         now.UnixMilli(),
		Attempt:    attempt,
		RetryLimit: limit,
		Retryable:  retryable,
		HTTPStatus: status,
		Metadata:   readErrorMetadata(x.Details),
	}
}

// ScanRetryable classifies transient local broker read failures that may back
// off and retry without relaxing webhook delivery retry rules or softening
// cursor/scope/ledger errors.
func ScanRetryable(err error) bool {
	x, ok := err.(*e.CLIError)
	if !ok {
		return false
	}
	switch x.Code {
	case "BROKER_UNAVAILABLE", "BUSY", "SCAN_TIMEOUT", "REQUEST_TIMEOUT", "RATE_LIMITED":
		return true
	}
	return false
}

func (r *ErrorRecord) valid(phase string) bool {
	if r == nil {
		return true
	}
	maxAttempt := 21
	if phase == "scan" && r.RetryLimit < 0 {
		maxAttempt = MaxUnlimitedScanFailures
	}
	minLimit := 0
	if phase == "scan" {
		minLimit = -1
	}
	return r.Phase == phase && diagnosticCode.MatchString(r.Code) && r.Cause == errorCause(r.Code) && r.At > 0 && r.Attempt >= 1 && r.Attempt <= maxAttempt && r.RetryLimit >= minLimit && r.RetryLimit <= 20 && (r.HTTPStatus == 0 || r.HTTPStatus >= 100 && r.HTTPStatus <= 599) && r.Metadata.Valid()
}

// ScanRetryDelay uses equal jitter capped at five minutes, floored by the scan
// interval and any valid retry_after_seconds metadata. Delivery retry scheduling
// remains separate and deterministic.
func ScanRetryDelay(c Config, failures int, interval time.Duration, err error) time.Duration {
	base := RetryDelay(c, failures)
	delay := base/2 + time.Duration(rand.Int64N(int64(base-base/2)+1))
	metadata := readErrorMetadata(e.Safe(err).Details)
	return max(interval, delay, time.Duration(metadata.RetryAfterSeconds)*time.Second)
}

// ResetScan clears active scan recovery state while keeping historical
// diagnostics and any inflight delivery attempts intact.
func (s *State) ResetScan() {
	s.ScanFailures, s.NextScan, s.FirstFailure = 0, 0, 0
	s.ScanBlocked, s.RetryStarted = "", false
}

func (s *State) RecordScanFailure(err error, cfg Config, interval time.Duration, now time.Time) bool {
	attempt := s.ScanFailures + 1
	if cfg.UnlimitedScanRetries() && attempt > MaxUnlimitedScanFailures {
		attempt = MaxUnlimitedScanFailures
	}
	record := NewErrorRecord(err, "scan", attempt, cfg.ScanRetries(), now)
	s.LastScanError = record
	s.ScanHistory = append(s.ScanHistory, *record)
	if len(s.ScanHistory) > 8 {
		s.ScanHistory = s.ScanHistory[len(s.ScanHistory)-8:]
	}
	if s.FirstFailure == 0 {
		s.FirstFailure = now.UnixMilli()
	}
	if record.Retryable {
		s.ScanFailures = attempt
		s.NextScan = now.Add(ScanRetryDelay(cfg, s.ScanFailures, interval, err)).UnixMilli()
	} else {
		s.ScanBlocked = e.Safe(err).Category
		s.NextScan = 0
	}
	return record.Retryable
}

func (s State) ScanState() string {
	switch {
	case s.ScanBlocked != "" || (s.LastScanError != nil && s.LastScanError.RetryLimit >= 0 && s.ScanFailures > s.LastScanError.RetryLimit):
		return "blocked"
	case s.ScanFailures > 0:
		return "retry_wait"
	case s.Binding == "":
		return "starting"
	default:
		return "current"
	}
}
