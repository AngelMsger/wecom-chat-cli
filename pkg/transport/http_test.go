package transport

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"syscall"
	"testing"
)

func TestNoRedirectOrEnvironmentProxy(t *testing.T) {
	hits := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++; w.WriteHeader(200) }))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"?token=SECRET", http.StatusTemporaryRedirect)
	}))
	defer source.Close()
	t.Setenv("HTTP_PROXY", target.URL)
	t.Setenv("HTTPS_PROXY", target.URL)
	t.Setenv("ALL_PROXY", target.URL)
	r, _ := http.NewRequest(http.MethodPost, source.URL, nil)
	resp, err := New().Do(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if hits != 0 || resp.StatusCode != http.StatusTemporaryRedirect {
		t.Fatal("redirect or ambient proxy followed")
	}
}

func TestExplicitProxyValidationAndRouting(t *testing.T) {
	for _, bad := range []string{"ftp://proxy.local:8080", "http://proxy.local/path?a=1", "http://proxy.local#frag", "http://bad host:8080", "http://"} {
		if _, err := ValidateProxyURL(bad); err == nil {
			t.Fatalf("accepted bad proxy %q", bad)
		}
	}
	for _, good := range []string{"", "http://127.0.0.1:8080", "https://proxy.example:8443", "socks5://127.0.0.1:1080", "socks5h://127.0.0.1:1080"} {
		if _, err := ValidateProxyURL(good); err != nil {
			t.Fatalf("rejected valid proxy %q: %v", good, err)
		}
	}
	proxied := false
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxied = true
		w.WriteHeader(http.StatusOK)
	}))
	defer proxy.Close()
	cfg := DefaultConfig()
	cfg.ProxyURL = proxy.URL
	c, err := NewWithConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodPost, "http://example.invalid/test", bytes.NewReader([]byte(`{}`)))
	resp, err := c.Do(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !proxied || resp.StatusCode != http.StatusOK {
		t.Fatalf("explicit proxy not used: proxied=%v status=%d", proxied, resp.StatusCode)
	}
}

func TestWebhookPostNeverRetries(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()

	c, err := NewWithConfig(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodPost, srv.URL, bytes.NewReader([]byte(`{"ok":true}`)))
	req.GetBody = nil
	resp, err := c.Do(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway || attempts.Load() != 1 {
		t.Fatalf("POST retried unexpectedly: status=%d attempts=%d", resp.StatusCode, attempts.Load())
	}
}

func TestClassifyAndPreConnectNetworkErrors(t *testing.T) {
	dialErr := &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
	proxyErr := &net.OpError{Op: "proxyconnect", Net: "tcp", Err: syscall.ECONNREFUSED}
	dnsErr := &net.DNSError{Err: "no such host", Name: "example.invalid"}
	tlsErr := tls.RecordHeaderError{Msg: "first record does not look like a TLS handshake"}
	if ClassifyNetworkError(dialErr) != "dial" || !PreConnectFailure(dialErr) {
		t.Fatal("dial error misclassified")
	}
	if ClassifyNetworkError(proxyErr) != "proxy" || !PreConnectFailure(proxyErr) {
		t.Fatal("proxy error misclassified")
	}
	if ClassifyNetworkError(dnsErr) != "dns" || !PreConnectFailure(dnsErr) {
		t.Fatal("dns error misclassified")
	}
	if ClassifyNetworkError(tlsErr) != "tls" || !PreConnectFailure(tlsErr) {
		t.Fatal("tls error misclassified")
	}
	if ClassifyNetworkError(io.ErrUnexpectedEOF) != "eof" || PreConnectFailure(io.ErrUnexpectedEOF) {
		t.Fatal("eof misclassified")
	}
	if ClassifyNetworkError(syscall.ECONNRESET) != "reset" || PreConnectFailure(syscall.ECONNRESET) {
		t.Fatal("reset misclassified")
	}
	if ClassifyNetworkError(context.DeadlineExceeded) != "timeout" || PreConnectFailure(context.DeadlineExceeded) {
		t.Fatal("timeout misclassified")
	}
	if ClassifyNetworkError(errors.New("tls: handshake failure")) != "tls" {
		t.Fatal("tls fallback misclassified")
	}
}
