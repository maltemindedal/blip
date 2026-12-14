package integration

import (
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/maltemindedal/blip/internal/server"
)

// TestHealthEndpointIntegration tests the health endpoint with the actual server configuration.
// It verifies that the complete server setup including routing, handlers, and HTTP responses
// work correctly together in a real server environment.
func TestHealthEndpointIntegration(t *testing.T) {
	t.Parallel()

	testServer, _ := newTestServer(t)

	resp := makeRequest(t, http.MethodGet, testServer.URL()+"/")

	assertStatusCode(t, resp, http.StatusOK)
	assertContentType(t, resp, "text/plain")
	assertBody(t, resp, server.HealthResponse)
}

// TestUnmatchedPathsServeHealth verifies the documented catch-all behavior: `/`
// is registered as the ServeMux fallback, so every unmatched path returns the
// health response rather than a 404.
func TestUnmatchedPathsServeHealth(t *testing.T) {
	t.Parallel()

	testServer, _ := newTestServer(t)

	resp := makeRequest(t, http.MethodGet, testServer.URL()+"/nonexistent")

	assertStatusCode(t, resp, http.StatusOK)
	assertBody(t, resp, server.HealthResponse)
}

// TestFullServerIntegration tests the complete startup path: the real service,
// on a real port, serving over its own listener. It verifies that configuration,
// routing, handlers, and the HTTP server work together when assembled by
// [server.New] and driven by Run, the way main does it.
//
// The HTTP settings that service applies are pinned in
// internal/server/service_internal_test.go, where they are reachable.
func TestFullServerIntegration(t *testing.T) {
	t.Parallel()

	const port = ":18086"
	svc := startService(t, port)
	other := startService(t, port)
	if other.addr == svc.addr {
		t.Fatalf("both services used %s", svc.addr)
	}

	checkRunningService(t, svc)
	checkRunningService(t, other)
}

func checkRunningService(t *testing.T, svc *testService) {
	t.Helper()

	resp := makeRequest(t, http.MethodGet, svc.URL()+"/")
	assertStatusCode(t, resp, http.StatusOK)
	assertContentType(t, resp, "text/plain")
	assertBody(t, resp, server.HealthResponse)

	if err := svc.shutdown(t); err != nil {
		t.Errorf("Service run returned an error: %v", err)
	}

	// Other lifecycle tests check for refusal after shutdown. A second
	// checkout must still be excluded until the test finishes.
	if lock, err := net.ListenPacket("udp4", svc.addr); err == nil {
		_ = lock.Close()
		t.Error("lifecycle port was available to another test before cleanup")
	} else if !lifecyclePortInUse(err) {
		t.Errorf("expected UDP address already in use, got %v", err)
	}
}

func TestLifecyclePortInvalidAddress(t *testing.T) {
	t.Parallel()

	lock, err := reserveLifecyclePort(loopbackHost + ":65536")
	if err == nil {
		_ = lock.Close()
		t.Fatal("reserved an invalid UDP port")
	}
	if _, ok := errors.AsType[*net.AddrError](err); !ok || strings.Contains(err.Error(), "timed out") {
		t.Errorf("want the original address error without waiting, got %v", err)
	}
}
