package broker

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	e "github.com/angelmsger/wecom-chat-cli/pkg/errors"
	"golang.org/x/sys/unix"
)

func TestTaskCredentialOnlyAcceptedInSingleBearerHeader(t *testing.T) {
	b, _ := setup(t)
	ev := ingest(t, b, "1", "alice", "private task")
	token := issue(t, b, ev.ID)
	body := `{"op":"task.get","bot_id":"bot","deployment":"support"}`
	for _, tc := range []struct {
		name, body string
		headers    []string
		wantOK     bool
	}{
		{"valid", body, []string{"Bearer " + token}, true},
		{"missing", body, nil, false},
		{"json_token", fmt.Sprintf(`{"op":"task.get","bot_id":"bot","deployment":"support","token":%q}`, token), nil, false},
		{"json_token_with_header", fmt.Sprintf(`{"op":"task.get","bot_id":"bot","deployment":"support","Token":%q}`, token), []string{"Bearer " + token}, false},
		{"wrong_scheme", body, []string{"Basic " + token}, false},
		{"duplicate", body, []string{"Bearer " + token, "Bearer " + token}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "http://local/v1/request", strings.NewReader(tc.body))
			for _, header := range tc.headers {
				r.Header.Add("Authorization", header)
			}
			w := httptest.NewRecorder()
			b.Handler(false).ServeHTTP(w, r)
			if (w.Code == 200) != tc.wantOK || strings.Contains(w.Body.String(), token) || !tc.wantOK && strings.Contains(w.Body.String(), "private task") {
				t.Fatalf("invalid credential boundary: status %d", w.Code)
			}
		})
	}
}

func TestUntrustedSocketRejectsElevationAndAmbiguousInput(t *testing.T) {
	b, _ := setup(t)
	for _, body := range []string{
		`{"op":"status","bot_id":"bot","deployment":"support","admin":true}`,
		`{"op":"status","op":"memory.set","bot_id":"bot","deployment":"support"}`,
		`{"op":"status","bot_id":"other","deployment":"support"}`,
		`{"op":"status","bot_id":"bot","deployment":"other"}`,
		`{"op":"memory.set","bot_id":"bot","deployment":"support","user_id":"alice","status":"blocked","reason":"abuse"}`,
		strings.Repeat("x", 33<<10),
	} {
		r := httptest.NewRequest("POST", "http://local/v1/request", strings.NewReader(body))
		w := httptest.NewRecorder()
		b.Handler(false).ServeHTTP(w, r)
		if w.Code == 200 || strings.Contains(w.Body.String(), "synthetic-super-secret") {
			t.Fatalf("unsafe socket response: %d %s", w.Code, w.Body.String())
		}
	}
	if len(b.Store.View().Memory) != 0 {
		t.Fatal("failed requests mutated memory")
	}
}

func TestListenCleansOnlyDeadStaleSocketAndPreservesPermissions(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "wc-sock-")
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

	// 1. Dead stale Unix socket (closed without unlinking) is cleanly removed and rebound.
	stale := filepath.Join(dir, "stale.sock")
	fd, err := unix.Socket(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := unix.Bind(fd, &unix.SockaddrUnix{Name: stale}); err != nil {
		_ = unix.Close(fd)
		t.Fatal(err)
	}
	_ = unix.Close(fd)
	if info, err := os.Lstat(stale); err != nil || info.Mode()&os.ModeSocket == 0 {
		t.Fatalf("expected stale socket fixture: %v", err)
	}
	l, err := listen(stale, true)
	if err != nil {
		t.Fatalf("failed to replace stale socket: %v", err)
	}
	info, err := os.Lstat(stale)
	if err != nil || info.Mode().Perm() != 0600 {
		l.Close()
		t.Fatalf("operator socket permissions = %v (err=%v), want 0600", info, err)
	}

	// 2. Live Unix socket must be rejected without unlinking it.
	if l2, err := listen(stale, true); err == nil {
		l2.Close()
		l.Close()
		t.Fatal("replaced a live Unix socket")
	} else if e.Safe(err).Code != "SOCKET_EXISTS" {
		l.Close()
		t.Fatalf("live socket error = %v, want SOCKET_EXISTS", err)
	}
	if conn, err := net.DialTimeout("unix", stale, time.Second); err != nil {
		l.Close()
		t.Fatalf("live socket was disrupted: %v", err)
	} else {
		_ = conn.Close()
	}
	l.Close()

	// 3. Regular file at socket path must be rejected and left intact.
	regular := filepath.Join(dir, "regular.sock")
	if err := os.WriteFile(regular, []byte("keep-me"), 0600); err != nil {
		t.Fatal(err)
	}
	if l3, err := listen(regular, false); err == nil {
		l3.Close()
		t.Fatal("replaced regular file")
	} else if e.Safe(err).Code != "SOCKET_EXISTS" {
		t.Fatalf("regular file error = %v, want SOCKET_EXISTS", err)
	}
	if data, err := os.ReadFile(regular); err != nil || string(data) != "keep-me" {
		t.Fatalf("regular file modified: %q (%v)", string(data), err)
	}

	// 4. Agent socket mode remains 0660.
	agentSock := filepath.Join(dir, "agent.sock")
	la, err := listen(agentSock, false)
	if err != nil {
		t.Fatal(err)
	}
	defer la.Close()
	if info, err := os.Lstat(agentSock); err != nil || info.Mode().Perm() != 0660 {
		t.Fatalf("agent socket permissions = %v (err=%v), want 0660", info, err)
	}
}

func TestCallPreservesErrorDetailsRetryableAndHTTPStatus(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "wc-call-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "s")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ce := e.New(e.CategoryRateLimit, "BUSY", "overloaded").
			WithHTTPStatus(429).
			WithDetails(map[string]any{"retry_after_seconds": 7})
		ce.Retryable = true
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(ce.Payload())
	})}
	go func() { _ = srv.Serve(l) }()
	defer srv.Close()

	_, err = Call(context.Background(), sock, Request{Op: "status", BotID: "bot", Deployment: "support"})
	if err == nil {
		t.Fatal("expected broker error")
	}
	ce := e.Safe(err)
	if ce.Code != "BUSY" || !ce.Retryable || ce.HTTPStatus != 429 {
		t.Fatalf("lost error metadata: code=%q retryable=%v http=%d", ce.Code, ce.Retryable, ce.HTTPStatus)
	}
	details, ok := ce.Details.(map[string]any)
	if !ok || fmt.Sprint(details["retry_after_seconds"]) != "7" {
		t.Fatalf("lost error details: %#v", ce.Details)
	}
}
