// Package integration contains integration tests for the Blip server.
//
// These tests verify that multiple components work together correctly by testing
// the complete system behavior with real HTTP servers, WebSocket connections,
// and end-to-end functionality. Integration tests ensure that the system works
// as expected when all components are assembled together.
//
// This file holds the plumbing the other files in the package share: starting a
// real service with a hub of its own, dialing clients and waiting for the hub to
// register them, and the small assertions used throughout.
package integration

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"runtime"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/maltemindedal/blip/internal/server"
)

const (
	errMsgReadDeadline = "Failed to set read deadline: %v"

	// registerWait is how long a test will wait for the hub to catch up with
	// connections it has already established.
	registerWait = 5 * time.Second

	// loopbackHost is the interface every service in this package binds to.
	//
	// A bare ":port" binds every interface, which makes the test binary a program
	// accepting connections from the network: a desktop firewall then asks the
	// developer to allow it. `go test` links a fresh binary at a new temporary
	// path on each run, so the allow-once answer never sticks and the prompt
	// returns every run. Nothing here needs to be reachable from off-box — the
	// clients are in this process — so the address is explicit and loopback-only.
	loopbackHost = "127.0.0.1"
)

// testService is a real [server.Service] running on a real port under a context
// the test cancels.
type testService struct {
	*server.Service

	addr string
	stop context.CancelFunc
	done chan error

	once   sync.Once
	runErr error
}

// launch runs svc through run — its Run, or its Serve on a listener — on a
// goroutine of its own, until the returned service is shut down.
func launch(svc *server.Service, addr string, run func(context.Context) error) *testService {
	ctx, cancel := context.WithCancel(context.Background())
	s := &testService{Service: svc, addr: addr, stop: cancel, done: make(chan error, 1)}

	go func() { s.done <- run(ctx) }()
	return s
}

func reserveLifecyclePort(addr string) (*net.UDPConn, error) {
	candidate, err := net.ResolveUDPAddr("udp4", addr)
	if err != nil {
		return nil, err
	}

	// Keep the defaults 18082–18086 in separate sequences. Only a UDP
	// conflict selects another port. Run owns the TCP bind and its errors.
	const stride = 10
	for {
		lock, err := net.ListenUDP("udp4", candidate)
		if !lifecyclePortInUse(err) || candidate.Port > 65535-stride {
			return lock, err
		}
		candidate.Port += stride
	}
}

func lifecyclePortInUse(err error) bool {
	// Winsock reports WSAEADDRINUSE, distinct from Go's syscall.EADDRINUSE.
	const wsaEAddrInUse = syscall.Errno(10048)
	return errors.Is(err, syscall.EADDRINUSE) ||
		(runtime.GOOS == "windows" && errors.Is(err, wsaEAddrInUse))
}

// startService prefers port on [loopbackHost] and drives the service exactly
// the way main drives it: New, then Run under a context the test cancels. It
// returns once the service is accepting requests, and stops it when the test
// ends if the test did not stop it itself.
func startService(t *testing.T, port string) *testService {
	t.Helper()

	// Reserve the same port on UDP before Run binds TCP. This coordinates
	// checkouts even with separate temp directories, and the OS releases
	// the socket if the test process dies. Register cleanup first so the
	// reservation outlives shutdown and the tests' final refusal checks.
	lock, err := reserveLifecyclePort(loopbackHost + port)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Close() })
	addr := lock.LocalAddr().String()

	cfg := server.NewConfig()
	cfg.Port = addr
	cfg.AllowedOrigins = []string{testOriginURL, "http://" + addr}
	// Rate limiting is exercised in security_test.go; here it would only throttle
	// the messages a lifecycle test needs in flight.
	cfg.RateLimit = server.RateLimitConfig{Burst: 1000, RefillInterval: time.Second}

	svc := server.New(cfg)

	svcTest := launch(svc, addr, svc.Run)
	t.Cleanup(func() {
		if err := svcTest.shutdown(t); err != nil {
			t.Errorf("Service run returned an error: %v", err)
		}
	})

	waitForServer(t, svcTest, shutdownBudget)
	return svcTest
}

// URL is the service's base URL, http://host:port, which is also the origin a
// browser on it would send.
func (s *testService) URL() string { return "http://" + s.addr }

func (s *testService) wsURL() string { return "ws://" + s.addr + "/ws" }

// shutdown cancels the service's context and returns what Run or Serve
// returned. Calling it more than once — which the test cleanup does — replays
// the first result.
func (s *testService) shutdown(t *testing.T) error {
	t.Helper()

	s.once.Do(func() {
		s.stop()
		select {
		case s.runErr = <-s.done:
		case <-time.After(shutdownBudget):
			t.Error("The test service did not return within the shutdown budget")
		}
	})

	return s.runErr
}

// newTestServer starts a service with a hub of its own, taking the default
// configuration plus its own origin. Use [newConfiguredTestServer] when the test
// varies a setting, and [startService] when Run itself is under test.
func newTestServer(t *testing.T) (*testService, *server.Hub) {
	t.Helper()

	return newConfiguredTestServer(t, nil)
}

// newConfiguredTestServer starts a real service on an ephemeral loopback port,
// configured by customize, so both the client counts and the settings a test
// observes belong to that test alone. It is stopped when the test ends.
func newConfiguredTestServer(t *testing.T, customize func(cfg *server.Config)) (*testService, *server.Hub) {
	t.Helper()

	ln, err := net.Listen("tcp", loopbackHost+":0")
	if err != nil {
		t.Fatalf("Failed to listen: %v", err)
	}
	// Serve closes ln once it runs, but a customize that fails the test, or a
	// New that panics, stops this function before Serve is reached. Closing a
	// listener twice is harmless.
	t.Cleanup(func() { _ = ln.Close() })
	addr := ln.Addr().String()

	cfg := server.NewConfig()
	cfg.AllowedOrigins = append([]string{"http://" + addr}, cfg.AllowedOrigins...)
	if customize != nil {
		customize(cfg)
	}

	svc := server.New(cfg)
	svcTest := launch(svc, addr, func(ctx context.Context) error { return svc.Serve(ctx, ln) })
	t.Cleanup(func() {
		if err := svcTest.shutdown(t); err != nil {
			t.Errorf("Failed to shut down the test service: %v", err)
		}
	})

	// No wait is needed before returning: New started the hub, and the listener
	// is already open, so dials queue until Serve accepts them.
	return svcTest, svc.Hub()
}

// dial connects one client and returns once the hub has registered it.
func dial(t *testing.T, hub *server.Hub, wsURL, origin string) *websocket.Conn {
	t.Helper()

	return dialClients(t, hub, wsURL, origin, 1)[0]
}

// dialPair connects the sender/receiver pair that message-delivery tests need,
// returning once the hub has registered both.
func dialPair(t *testing.T, hub *server.Hub, wsURL, origin string) (sender, receiver *websocket.Conn) {
	t.Helper()

	conns := dialClients(t, hub, wsURL, origin, 2)
	return conns[0], conns[1]
}

// dialClients connects n clients and blocks until the hub has registered all of
// them, so a caller never races the registration its assertions depend on.
func dialClients(t *testing.T, hub *server.Hub, wsURL, origin string, n int) []*websocket.Conn {
	t.Helper()

	before := hub.ClientCount()

	conns := make([]*websocket.Conn, n)
	for i := range conns {
		conns[i] = dialUnregistered(t, wsURL, origin)
	}

	waitFor(t, registerWait, "the hub to register every client", func() bool {
		return hub.ClientCount() >= before+n
	})

	return conns
}

// waitForUnregister blocks until the hub's client count drops to want.
func waitForUnregister(t *testing.T, hub *server.Hub, want int) {
	t.Helper()

	waitFor(t, registerWait, "the hub to unregister a client", func() bool {
		return hub.ClientCount() == want
	})
}

func mustMarshalMessage(t *testing.T, content string) []byte {
	t.Helper()

	payload, err := json.Marshal(server.Message{Content: content})
	if err != nil {
		t.Fatalf("Failed to marshal message: %v", err)
	}
	return payload
}

func expectNoMessage(t *testing.T, conn *websocket.Conn, timeout time.Duration) {
	t.Helper()
	if conn == nil {
		t.Fatalf("nil connection provided to expectNoMessage")
	}
	if err := conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		t.Fatalf(errMsgReadDeadline, err)
	}
	_, _, err := conn.ReadMessage()
	if err == nil {
		t.Fatalf("Expected no message, but received one")
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return
	}
	if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
		return
	}
	t.Fatalf("Unexpected error while waiting for absence of message: %v", err)
}

func newOriginHeader(origin string) http.Header {
	header := http.Header{}
	if origin != "" {
		header.Set("Origin", origin)
	}
	return header
}
