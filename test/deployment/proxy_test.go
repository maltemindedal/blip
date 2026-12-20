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
	root, err := os.ReadFile(filepath.Join(*certs, "ca.crt"))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(root) {
		t.Fatal("bad fixture CA")
	}
	cfg := &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	const origin = "https://app.example.test"
	dial := func(origin string, want int) *websocket.Conn {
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
	dial(origin, 400)
	cert, err := tls.LoadX509KeyPair(filepath.Join(*certs, "client.crt"), filepath.Join(*certs, "client.key"))
	if err != nil {
		t.Fatal(err)
	}
	cfg = cfg.Clone()
	cfg.Certificates = []tls.Certificate{cert}
	dial("https://blocked.example.test", 403)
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
	receiver := dial(origin, 101)
	sender := dial(origin, 101)
	dial(origin, 101)
	dial(origin, 429)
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
