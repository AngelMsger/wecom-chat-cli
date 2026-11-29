package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/angelmsger/wecom-chat-cli/internal/relay"
)

func activeUnit() UnitStatus {
	return UnitStatus{
		LoadState:                  "loaded",
		ActiveState:                "active",
		SubState:                   "running",
		ActiveEnterMonotonicMicros: 10_000_000,
	}
}

func healthyRelayState(now time.Time) relay.State {
	return relay.State{
		Version:    1,
		Consumer:   strings.Repeat("a", 64),
		Binding:    strings.Repeat("b", 64),
		StartedAt:  now.Add(-10 * time.Minute).UnixMilli(),
		LastScan:   now.Add(-5 * time.Second).UnixMilli(),
		QueueLimit: 1000,
	}
}

func TestAssessDetectsDisconnectedBrokerDespiteHealthyEmptyScans(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	opts := DefaultOptions()
	st := healthyRelayState(now)

	// Without broker check, healthy scans look healthy.
	a := Assess(activeUnit(), &st, false, BrokerStatus{Checked: false}, opts, now, 1000)
	if !a.OK || a.Reason != "healthy" || a.BrokerChecked {
		t.Fatalf("expected healthy without broker check, got %+v", a)
	}

	// With real operator status.connected=false, prevent false-healthy report!
	a = Assess(activeUnit(), &st, false, BrokerStatus{Checked: true, Reachable: true, Connected: false}, opts, now, 1000)
	if a.OK || a.Reason != "broker_disconnected" || a.FailureClass != ClassHard || a.BrokerConnected == nil || *a.BrokerConnected {
		t.Fatalf("expected broker_disconnected hard failure, got %+v", a)
	}

	// Unreachable broker socket reports broker_unavailable immediately.
	a = Assess(activeUnit(), &st, false, BrokerStatus{Checked: true, Reachable: false}, opts, now, 1000)
	if a.OK || a.Reason != "broker_unavailable" || a.FailureClass != ClassHard {
		t.Fatalf("expected broker_unavailable, got %+v", a)
	}

	// Edge transition: alert once on disconnect, no duplicate alert while disconnected,
	// recover once when connected=true returns.
	s1, ev1, tr1 := EvaluateTransition("default", "wecom-chat-relay.service",
		Assess(activeUnit(), &st, false, BrokerStatus{Checked: true, Reachable: true, Connected: false}, opts, now, 1000),
		ProbeState{}, opts, now)
	if tr1 != TransitionAlert || ev1 == nil || ev1.Reason != "broker_disconnected" {
		t.Fatalf("expected alert on disconnect, got tr=%s ev=%+v", tr1, ev1)
	}
	s2, ev2, tr2 := EvaluateTransition("default", "wecom-chat-relay.service",
		Assess(activeUnit(), &st, false, BrokerStatus{Checked: true, Reachable: true, Connected: false}, opts, now.Add(time.Minute), 1060),
		s1, opts, now.Add(time.Minute))
	if tr2 != TransitionNone || ev2 != nil {
		t.Fatalf("expected deduplicated silent continuing disconnect, got tr=%s ev=%+v", tr2, ev2)
	}
	stRecovered := healthyRelayState(now.Add(2 * time.Minute))
	s3, ev3, tr3 := EvaluateTransition("default", "wecom-chat-relay.service",
		Assess(activeUnit(), &stRecovered, false, BrokerStatus{Checked: true, Reachable: true, Connected: true}, opts, now.Add(2*time.Minute), 1120),
		s2, opts, now.Add(2*time.Minute))
	if tr3 != TransitionRecovered || ev3 == nil || ev3.PreviousReason != "broker_disconnected" || s3.Incident != nil {
		t.Fatalf("expected single recovery once connected=true, got tr=%s ev=%+v inc=%+v", tr3, ev3, s3.Incident)
	}
}

func TestAssessDynamicReplyExpiryFor120sAnd10sPolicies(t *testing.T) {
	base := time.Unix(1_700_000_000, 0)
	opts := DefaultOptions() // ExpiryLead=30s, QueueAge=60s

	makeQueued := func(received, expires int64) relay.State {
		st := healthyRelayState(time.Unix(received, 0))
		st.PendingSince = received * 1000
		st.Pending = []relay.Record{{
			Data: relay.Reference{
				Received: received,
				Expires:  expires,
			},
		}}
		return st
	}

	// Policy with default 120s ReplyTTLSeconds:
	// - at t+10s (110s remaining): healthy
	// - at t+95s (25s remaining <= 30s lead): queue_expiring (before expiry!)
	// - at t+121s (expired): queue_expired
	st120 := makeQueued(base.Unix(), base.Unix()+120)
	st120.LastScan = base.Add(10 * time.Second).UnixMilli()
	if a := Assess(activeUnit(), &st120, false, BrokerStatus{}, opts, base.Add(10*time.Second), 1000); !a.OK {
		t.Fatalf("expected healthy 10s into 120s TTL, got %+v", a)
	}
	st120.LastScan = base.Add(95 * time.Second).UnixMilli()
	if a := Assess(activeUnit(), &st120, false, BrokerStatus{}, opts, base.Add(95*time.Second), 1095); a.OK || a.Reason != "queue_expiring" {
		t.Fatalf("expected queue_expiring 25s before 120s deadline, got %+v", a)
	}
	st120.LastScan = base.Add(121 * time.Second).UnixMilli()
	if a := Assess(activeUnit(), &st120, false, BrokerStatus{}, opts, base.Add(121*time.Second), 1121); a.OK || a.Reason != "queue_expired" {
		t.Fatalf("expected queue_expired past 120s deadline, got %+v", a)
	}

	// Policy with minimum 10s ReplyTTLSeconds:
	// Default ExpiryLead (30s) >= 10s TTL, so clamped to ttl/2 (5s):
	// - at t+2s (8s remaining > 5s): healthy (no false alarm on brand-new message!)
	// - at t+6s (4s remaining <= 5s): queue_expiring (catches expiry well before 60s queue_age!)
	// - at t+10s (0s remaining): queue_expired
	st10 := makeQueued(base.Unix(), base.Unix()+10)
	st10.LastScan = base.Add(2 * time.Second).UnixMilli()
	if a := Assess(activeUnit(), &st10, false, BrokerStatus{}, opts, base.Add(2*time.Second), 1002); !a.OK {
		t.Fatalf("expected healthy 2s into 10s TTL (no false alarm), got %+v", a)
	}
	st10.LastScan = base.Add(6 * time.Second).UnixMilli()
	if a := Assess(activeUnit(), &st10, false, BrokerStatus{}, opts, base.Add(6*time.Second), 1006); a.OK || a.Reason != "queue_expiring" {
		t.Fatalf("expected queue_expiring at 6s into 10s TTL, got %+v", a)
	}
	st10.LastScan = base.Add(10 * time.Second).UnixMilli()
	if a := Assess(activeUnit(), &st10, false, BrokerStatus{}, opts, base.Add(10*time.Second), 1010); a.OK || a.Reason != "queue_expired" {
		t.Fatalf("expected queue_expired at 10s into 10s TTL, got %+v", a)
	}
}

func TestStoreCommitResumeAndFIFODrainRetention(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(dir, "probe-state.json")
	outbox := filepath.Join(dir, "outbox")
	lockPath := filepath.Join(dir, "notify.lock")

	store, _, _, err := OpenProbeState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0)
	opts := DefaultOptions()
	st := healthyRelayState(now)
	st.LastScan = now.Add(-15 * time.Minute).UnixMilli()

	// Step 1: freshness alert.
	a1 := Assess(activeUnit(), &st, false, BrokerStatus{}, opts, now, 1000)
	p1, ev1, tr1 := EvaluateTransition("support", "wecom-chat-relay.service", a1, ProbeState{}, opts, now)
	if tr1 != TransitionAlert || ev1 == nil {
		t.Fatalf("expected alert, got %s %+v", tr1, ev1)
	}
	if err := store.Commit(p1, outbox, ev1); err != nil {
		t.Fatal(err)
	}

	// Step 2: escalate to hard failure (relay_down).
	down := activeUnit()
	down.ActiveState = "failed"
	down.SubState = "failed"
	a2 := Assess(down, nil, false, BrokerStatus{}, opts, now.Add(time.Minute), 1060)
	p2, ev2, tr2 := EvaluateTransition("support", "wecom-chat-relay.service", a2, p1, opts, now.Add(time.Minute))
	if tr2 != TransitionEscalated || ev2 == nil {
		t.Fatalf("expected escalation, got %s %+v", tr2, ev2)
	}
	if err := store.Commit(p2, outbox, ev2); err != nil {
		t.Fatal(err)
	}
	store.Close()

	// Failing batch delivery must retain BOTH events in outbox!
	_, err = DrainOutbox(context.Background(), outbox, lockPath, 10, DeliveryTarget{
		Batch: func(DrainResult) error { return errors.New("stdout broken pipe") },
	})
	if err == nil {
		t.Fatal("expected batch failure error")
	}

	// Successful FIFO delivery removes both in exact sequence order.
	var delivered []uint64
	res, err := DrainOutbox(context.Background(), outbox, lockPath, 10, DeliveryTarget{
		Event: func(_ context.Context, ev NotificationEvent, raw []byte) error {
			var decoded NotificationEvent
			if err := json.Unmarshal(raw, &decoded); err != nil || !decoded.Validate() {
				t.Fatalf("invalid queued json: %v", err)
			}
			delivered = append(delivered, ev.Sequence)
			return nil
		},
	})
	if err != nil || res.Delivered != 2 || res.Remaining != 0 || len(delivered) != 2 || delivered[0] != 1 || delivered[1] != 2 {
		t.Fatalf("unexpected FIFO drain result: err=%v res=%+v seqs=%v", err, res, delivered)
	}

	// Exec env filter strips all WECOM_CHAT_* secrets and tokens.
	env := filteredNotifyEnv([]string{
		"WECOM_CHAT_BOT_SECRET=secret",
		"WECOM_CHAT_TASK_TOKEN=tok",
		"WECOM_CHAT_CUSTOM_KEY=private",
		"WECOM_CHAT_SOCKET=/run/x.sock",
		"ALERT_WEBHOOK_TOKEN=keep-me",
	})
	joined := strings.Join(env, "\n")
	if strings.Contains(joined, "WECOM_CHAT_") || !strings.Contains(joined, "ALERT_WEBHOOK_TOKEN=keep-me") {
		t.Fatalf("unexpected filtered env: %v", env)
	}
}
