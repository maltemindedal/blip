//go:build deployment

// Package deployment exercises the separate mTLS reference stack.
package deployment

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

var (
	addr  = flag.String("proxy-addr", "", "loopback proxy host and port")
	certs = flag.String("fixtures", "", "temporary test certificates")
)

func TestRestrictedRelay(t *testing.T) {
	root, err := os.ReadFile(filepath.Join(*certs, "server-ca.crt"))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(root) {
		t.Fatal("bad fixture CA")
	}
	base := &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	withCert := func(name string) *tls.Config {
		t.Helper()
		cert, loadErr := tls.LoadX509KeyPair(filepath.Join(*certs, name+".crt"), filepath.Join(*certs, name+".key"))
		if loadErr != nil {
			t.Fatal(loadErr)
		}
		cfg := base.Clone()
		// Always present the fixture, even when its issuer is absent from the
		// proxy's CA list. Otherwise Go can silently send no certificate.
		cfg.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			return &cert, nil
		}
		return cfg
	}
	const origin = "https://app.example.test"
	dial := func(cfg *tls.Config, origin string, want int) *websocket.Conn {
		t.Helper()
		d := websocket.Dialer{TLSClientConfig: cfg, HandshakeTimeout: 5 * time.Second}
		c, r, e := d.Dial("wss://"+*addr+"/ws", http.Header{"Origin": {origin}})
		if r == nil {
			t.Fatalf("no handshake response: %v", e)
		}
		defer func() { _ = r.Body.Close() }()
		if c != nil {
			t.Cleanup(func() { _ = c.Close() })
		}
		if r.StatusCode != want || (want == 101 && e != nil) || (want != 101 && !errors.Is(e, websocket.ErrBadHandshake)) {
			t.Fatalf("expected %d, got %d: %v", want, r.StatusCode, e)
		}
		return c
	}
	dial(base, origin, 400)
	dial(withCert("untrusted"), origin, 400)
	cfg := withCert("client")
	dial(cfg, "https://blocked.example.test", 403)
	client := http.Client{Transport: &http.Transport{TLSClientConfig: cfg}, Timeout: 5 * time.Second}
	defer client.CloseIdleConnections()
	for path, want := range map[string]int{"/": 200, "/test": 404, "/ws/": 404, "/unknown": 404} {
		r, e := client.Get("https://" + *addr + path)
		if e != nil {
			t.Fatal(e)
		}
		_ = r.Body.Close()
		if r.StatusCode != want {
			t.Fatalf("%s: got %d, want %d", path, r.StatusCode, want)
		}
	}
	receiver := dial(cfg, origin, 101)
	dial(cfg, origin, 101)
	dial(cfg, origin, 101)
	dial(cfg, origin, 429)
	// A second certificate from the same IP still has its own allowance.
	sender := dial(withCert("peer"), origin, 101)
	// Verify real relay traffic after exercising admission.
	if err = receiver.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if err = sender.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if err = sender.WriteMessage(websocket.TextMessage, []byte(`{"content":"ok","extra":true}`)); err != nil {
		t.Fatal(err)
	}
	kind, raw, err := receiver.ReadMessage()
	if err != nil || kind != websocket.TextMessage || string(raw) != `{"content":"ok"}` {
		t.Fatalf("relay: %q, %v", raw, err)
	}
}
