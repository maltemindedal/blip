package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// TestGoExampleReadsBatch runs the published Go client against a single
// WebSocket message containing two records, including an escaped newline.
func TestGoExampleReadsBatch(t *testing.T) {
	t.Parallel()
	guide, err := os.ReadFile("../../../../docs/guides/connecting-a-client.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(guide), "```go\n")
	code, _, end := strings.Cut(rest, "\n```")
	if !ok || !end {
		t.Fatal("missing Go client in connecting-a-client.md")
	}
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{CheckOrigin: func(req *http.Request) bool { return req.Header.Get("Origin") == "http://localhost:8080" }}
		c, e := upgrader.Upgrade(w, r, nil)
		if e != nil {
			return
		}
		defer func() { _ = c.Close() }()
		_ = c.SetReadDeadline(time.Now().Add(readWait))
		if _, _, e = c.ReadMessage(); e != nil {
			return
		}
		_ = c.SetWriteDeadline(time.Now().Add(readWait))
		_ = c.WriteMessage(websocket.TextMessage, []byte(`{"content":"one\ntwo"}
{"content":"three"}`))
	}))
	defer peer.Close()
	code = strings.ReplaceAll(code, "ws://localhost:8080/ws", "ws://"+peer.Listener.Addr().String()+"/ws")
	dir, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dir.Close() }()
	if err = dir.WriteFile("example.go", []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "run", filepath.Join(dir.Name(), "example.go")) //nolint:gosec // the checked-in example is part of the test suite
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "received: one\ntwo") || !strings.Contains(string(out), "received: three") || strings.Count(string(out), "received: ") != 2 {
		t.Fatalf("Go client lost or duplicated a record: %v\n%s", err, out)
	}
}
