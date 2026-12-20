// Command wsclient checks a local Blip binary using real WebSocket connections.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
)

const readWait = 3 * time.Second

func main() {
	addr := flag.String("addr", "", "loopback host:port of the server")
	origin := flag.String("origin", "", "allowed Origin header")
	mode := flag.String("mode", "relay", "relay, limits or shutdown")
	artifacts := flag.String("artifacts", "", "run directory with the Blip registration log")
	flag.Parse()
	host, _, err := net.SplitHostPort(*addr)
	if err != nil || !net.ParseIP(host).IsLoopback() || *origin == "" {
		fmt.Fprintln(os.Stderr, "expected a loopback address and allowed origin")
		os.Exit(2)
	}
	if err := check(*addr, *origin, *mode, *artifacts); err != nil {
		fmt.Fprintln(os.Stderr, "FAIL", err)
		os.Exit(1)
	}
}

func dial(url, origin string) (*websocket.Conn, int, error) {
	header := http.Header{}
	if origin != "" {
		header.Set("Origin", origin)
	}
	d := websocket.Dialer{HandshakeTimeout: readWait}
	c, resp, err := d.Dial(url, header)
	if resp == nil {
		return c, 0, err
	}
	_ = resp.Body.Close()
	return c, resp.StatusCode, err
}

func check(addr, origin, mode, artifacts string) error {
	url := "ws://" + addr + "/ws"
	switch mode {
	case "relay":
		for _, o := range []string{"", "http://blocked.test"} {
			c, status, err := dial(url, o)
			if c != nil {
				_ = c.Close()
				return fmt.Errorf("unexpected upgrade for Origin %q", o)
			}
			if status != http.StatusForbidden || !errors.Is(err, websocket.ErrBadHandshake) {
				return fmt.Errorf("handshake with Origin %q: want HTTP 403, got %d (%w)", o, status, err)
			}
			fmt.Printf("Origin %q refused with HTTP 403\n", o)
		}
		return withClients(url, origin, artifacts, 3, relay)
	case "limits":
		if err := pair(url, origin, artifacts, sizeLimit); err != nil {
			return err
		}
		return pair(url, origin, artifacts, rateLimit)
	case "shutdown":
		return pair(url, origin, artifacts, shutdown)
	default:
		return fmt.Errorf("unknown mode %q", mode)
	}
}

func pair(url, origin, artifacts string, run func(*websocket.Conn, *websocket.Conn) error) error {
	return withClients(url, origin, artifacts, 2, func(clients []*websocket.Conn) error {
		return run(clients[0], clients[1])
	})
}

func withClients(url, origin, artifacts string, count int, run func([]*websocket.Conn) error) error {
	clients := make([]*websocket.Conn, count)
	for i := range clients {
		c, _, err := dial(url, origin)
		if err != nil {
			return fmt.Errorf("client %d dial: %w", i, err)
		}
		defer func() { _ = c.Close() }()
		clients[i] = c
		// Upgrade completes before registration. Match this connection, since
		// previous probes use the same server and have their own log entries.
		if artifacts != "" {
			if err := waitRegistered(artifacts, c.LocalAddr()); err != nil {
				return err
			}
		}
	}
	fmt.Printf("%d clients connected\n", count)
	return run(clients)
}

func waitRegistered(artifacts string, addr net.Addr) error {
	root, err := os.OpenRoot(artifacts)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()

	marker := []byte(fmt.Sprintf(`msg="client registered" addr=%s `, addr))
	until := time.Now().Add(readWait)
	for time.Now().Before(until) {
		data, err := root.ReadFile("server.log")
		if err != nil {
			return err
		}
		if bytes.Contains(data, marker) {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return fmt.Errorf("registration missing: %s", marker)
}

func send(c *websocket.Conn, payload string) error {
	if err := c.SetWriteDeadline(time.Now().Add(readWait)); err != nil {
		return err
	}
	fmt.Printf("sending %d bytes: %s\n", len(payload), payload)
	return c.WriteMessage(websocket.TextMessage, []byte(payload))
}

func receive(c *websocket.Conn, want ...string) error {
	if err := c.SetReadDeadline(time.Now().Add(readWait)); err != nil {
		return err
	}
	for len(want) > 0 {
		kind, data, err := c.ReadMessage()
		if err != nil {
			return fmt.Errorf("receiver read: %w", err)
		}
		fmt.Printf("receiver got: %q\n", data)
		if kind != websocket.TextMessage {
			return fmt.Errorf("expected text frame, got type %d", kind)
		}
		for line := range strings.SplitSeq(string(data), "\n") {
			if len(want) == 0 || line != want[0] {
				return fmt.Errorf("unexpected line %q, remaining expectations %q", line, want)
			}
			want = want[1:]
		}
	}
	return nil
}

// A Gorilla read timeout is terminal. Only use this as a socket's final read.
func quiet(c *websocket.Conn, role string) error {
	if err := c.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		return err
	}
	_, msg, err := c.ReadMessage()
	if err == nil {
		return fmt.Errorf("%s received unexpected message %q", role, msg)
	}
	var ne net.Error
	if !errors.As(err, &ne) || !ne.Timeout() {
		return fmt.Errorf("%s read failed before timeout: %w", role, err)
	}
	fmt.Println(role, "read timed out as expected")
	return nil
}

func relay(clients []*websocket.Conn) error {
	if err := send(clients[0], `{"content":"<hi> & bye","extra":1}`); err != nil {
		return err
	}
	for _, receiver := range clients[1:] {
		if err := receive(receiver, `{"content":"\u003chi\u003e \u0026 bye"}`); err != nil {
			return err
		}
	}
	if err := quiet(clients[0], "sender"); err != nil {
		return err
	}
	for _, receiver := range clients[1:] {
		if err := quiet(receiver, "receiver"); err != nil {
			return err
		}
	}
	return nil
}

func sizeLimit(sender, receiver *websocket.Conn) error {
	at := `{"content":"` + strings.Repeat("A", 86) + `"}`
	over := `{"content":"` + strings.Repeat("A", 87) + `"}`
	if err := send(sender, at); err != nil {
		return err
	}
	if err := receive(receiver, at); err != nil {
		return err
	}
	if err := send(sender, over); err != nil {
		return err
	}
	if err := sender.SetReadDeadline(time.Now().Add(readWait)); err != nil {
		return err
	}
	if _, msg, err := sender.ReadMessage(); err == nil {
		return fmt.Errorf("expected close 1009, received %q", msg)
	} else if !websocket.IsCloseError(err, websocket.CloseMessageTooBig) {
		return fmt.Errorf("want close 1009 after 101 bytes, got %w", err)
	}
	fmt.Println("sender closed with 1009")
	return quiet(receiver, "receiver")
}

func rateLimit(sender, receiver *websocket.Conn) error {
	const first, second, over, after = `{"content":"1"}`, `{"content":"2"}`, `{"content":"3"}`, `{"content":"refilled"}`
	for _, msg := range []string{first, second, over} {
		if err := send(sender, msg); err != nil {
			return err
		}
	}
	if err := receive(receiver, first, second); err != nil {
		return err
	}
	// Wait one full refill interval. The next frame on the same connection
	// must be the marker, so a queued third message also fails the probe.
	time.Sleep(2 * time.Second)
	if err := send(sender, after); err != nil {
		return err
	}
	if err := receive(receiver, after); err != nil {
		return err
	}
	return quiet(sender, "sender")
}

func shutdown(sender, receiver *websocket.Conn) error {
	if err := send(sender, `{"content":"ready"}`); err != nil {
		return err
	}
	if err := receive(receiver, `{"content":"ready"}`); err != nil {
		return err
	}
	addr := sender.RemoteAddr().String()
	fmt.Println("ready for SIGTERM")
	for i, c := range []*websocket.Conn{sender, receiver} {
		if err := c.SetReadDeadline(time.Now().Add(readWait)); err != nil {
			return err
		}
		_, msg, err := c.ReadMessage()
		if err == nil {
			return fmt.Errorf("client %d expected disconnect, received %q", i, msg)
		}
		var closed *websocket.CloseError
		if !errors.As(err, &closed) && !errors.Is(err, syscall.ECONNRESET) {
			return fmt.Errorf("client %d expected disconnect, got %w", i, err)
		}
		fmt.Printf("client %d disconnected: %v\n", i, err)
	}
	conn, err := net.DialTimeout("tcp", addr, readWait)
	if err == nil {
		_ = conn.Close()
		return fmt.Errorf("listener still accepts connections at %s", addr)
	}
	if !errors.Is(err, syscall.ECONNREFUSED) {
		return fmt.Errorf("expected TCP refusal at %s, got %w", addr, err)
	}
	fmt.Println("listener refused new connection")
	return nil
}
