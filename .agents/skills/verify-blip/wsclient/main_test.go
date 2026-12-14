package main

import (
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// Exercise the command's exit status against a deliberately broken loopback peer.
func TestRelayRejectsBrokenPeers(t *testing.T) {
	t.Parallel()
	for fault, want := range map[string]string{
		"sender closed":   "sender read failed before timeout",
		"receiver closed": "receiver read:",
		"binary":          "expected text frame",
		"extra line":      "unexpected line",
		"extra frame":     "receiver received unexpected message",
		"echo":            "sender received unexpected message",
		"blocked allowed": "unexpected upgrade for Origin",
	} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			const origin = "http://localhost:1234"
			const normalized = `{"content":"\u003chi\u003e \u0026 bye"}`
			var clients atomic.Int32
			upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool {
				o := r.Header.Get("Origin")
				return o == origin || (fault == "blocked allowed" && o == "http://blocked.test")
			}}
			peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				sender := r.Header.Get("Origin") == origin && clients.Add(1) == 1
				c, err := upgrader.Upgrade(w, r, nil)
				if err != nil {
					return
				}
				defer func() { _ = c.Close() }()
				_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
				if sender {
					if _, _, err := c.ReadMessage(); err != nil || fault == "sender closed" {
						return
					}
					if fault == "echo" {
						_ = c.WriteMessage(websocket.TextMessage, []byte(normalized))
					}
				} else {
					switch fault {
					case "receiver closed":
						return
					case "binary":
						_ = c.WriteMessage(websocket.BinaryMessage, []byte(normalized))
					case "extra line":
						_ = c.WriteMessage(websocket.TextMessage, []byte(normalized+"\n"+normalized))
					case "extra frame":
						_ = c.WriteMessage(websocket.TextMessage, []byte(normalized))
						_ = c.WriteMessage(websocket.TextMessage, []byte(normalized))
					default:
						_ = c.WriteMessage(websocket.TextMessage, []byte(normalized))
					}
				}
				_, _, _ = c.ReadMessage()
			}))
			defer peer.Close()
			addr := peer.Listener.Addr().String()
			cmd := exec.CommandContext(t.Context(), "go", "run", ".", "-addr", addr, "-origin", origin) //nolint:gosec // addr comes from the test listener.
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), "FAIL "+want) {
				t.Fatalf("want failure for %s, got %v\n%s", fault, err, out)
			}
		})
	}
}

func TestLimitsAndShutdownRejectBrokenPeers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		probe func(*websocket.Conn, *websocket.Conn) error
		reply string
		want  string
	}{
		{"oversize ignored", sizeLimit, `{"content":"` + strings.Repeat("A", 86) + `"}`, "want close 1009"},
		{"third delivered", rateLimit, "{\"content\":\"1\"}\n{\"content\":\"2\"}\n{\"content\":\"3\"}", "unexpected line"},
		{"shutdown stalled", shutdown, `{"content":"ready"}`, "expected disconnect"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var clients atomic.Int32
			// Leave both sockets open, forwarding only the scripted reply.
			peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				receiver := clients.Add(1) == 2
				c, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
				if err != nil {
					return
				}
				defer func() { _ = c.Close() }()
				_ = c.SetReadDeadline(time.Now().Add(2 * readWait))
				if receiver {
					_ = c.WriteMessage(websocket.TextMessage, []byte(tc.reply))
				}
				for {
					if _, _, err := c.ReadMessage(); err != nil {
						return
					}
				}
			}))
			defer peer.Close()
			err := pair("ws://"+peer.Listener.Addr().String()+"/ws", peer.URL, "", tc.probe)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}
