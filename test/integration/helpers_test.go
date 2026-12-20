package integration

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

const pollInterval = 5 * time.Millisecond

func waitFor(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(pollInterval)
	}

	t.Fatalf("timed out after %v waiting for %s", timeout, what)
}

// Never pool a speculative dial from an expired readiness probe. An unused
// connection can keep HTTP shutdown waiting for the entire header timeout.
func probeClient(timeout time.Duration) *http.Client {
	return &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: timeout}
}

func waitForServer(t *testing.T, svc *testService, timeout time.Duration) {
	t.Helper()

	url := svc.URL() + "/"
	client := probeClient(timeout)
	waitFor(t, timeout, "server at "+url+" to accept requests", func() bool {
		resp, err := client.Get(url)
		if err == nil {
			_ = resp.Body.Close()
		}
		// Run sends once to the buffered channel. Leave its result for
		// shutdown so cleanup can still report a failed TCP bind.
		if len(svc.done) != 0 {
			t.Fatalf("Service at %s exited during startup: %v", url, svc.shutdown(t))
		}
		return err == nil
	})
}

type response struct {
	StatusCode  int
	ContentType string
	Body        string
}

func assertStatusCode(t *testing.T, resp response, expected int) {
	t.Helper()
	if resp.StatusCode != expected {
		t.Errorf("Expected status code %d, got %d", expected, resp.StatusCode)
	}
}

func assertContentType(t *testing.T, resp response, expected string) {
	t.Helper()
	if resp.ContentType != expected {
		t.Errorf("Expected content type %s, got %s", expected, resp.ContentType)
	}
}

func assertBody(t *testing.T, resp response, expected string) {
	t.Helper()
	if resp.Body != expected {
		t.Errorf("Expected body %q, got %q", expected, resp.Body)
	}
}

func makeRequest(t *testing.T, method, url string) response {
	t.Helper()

	client := probeClient(5 * time.Second)

	req, err := http.NewRequest(method, url, http.NoBody)
	if err != nil {
		t.Fatalf("Failed to create request: %v", err)
	}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("Failed to make request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("Failed to read response body: %v", err)
	}

	return response{
		StatusCode:  resp.StatusCode,
		ContentType: resp.Header.Get("Content-Type"),
		Body:        string(body),
	}
}

func connectWebSocket(url string) (*websocket.Conn, error) {
	dialer := websocket.Dialer{
		HandshakeTimeout: 5 * time.Second,
	}

	headers := http.Header{}
	headers.Set("Origin", "http://localhost:8080")

	conn, resp, err := dialer.Dial(url, headers)
	if resp != nil {
		_ = resp.Body.Close()
	}
	return conn, err
}

func dialUnregistered(t *testing.T, wsURL, origin string) *websocket.Conn {
	t.Helper()

	header := http.Header{}
	if origin != "" {
		header.Set("Origin", origin)
	}

	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, header)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		t.Fatalf("Failed to dial %s from origin %q: %v", wsURL, origin, err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	return conn
}

func sendMessage(conn *websocket.Conn, content string) error {
	message := map[string]string{"content": content}
	return conn.WriteJSON(message)
}

// TestHTTPProbesCloseConnections checks both helpers used before service shutdown.
func TestHTTPProbesCloseConnections(t *testing.T) {
	t.Parallel()
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !r.Close {
			t.Errorf("probe kept a connection open on %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer peer.Close()
	waitForServer(t, &testService{addr: peer.Listener.Addr().String()}, shutdownBudget)
	assertStatusCode(t, makeRequest(t, http.MethodGet, peer.URL+"/check"), http.StatusOK)
}
