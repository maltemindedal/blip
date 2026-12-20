package server

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// TestCloseReasonDoesNotChooseLogLevel pins the warning level for unexpected close codes.
// It replaces the process logger and must run serially.
func TestCloseReasonDoesNotChooseLogLevel(t *testing.T) {
	var logs bytes.Buffer
	previous := log()
	SetLogger(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { SetLogger(previous) })
	c := &wsClient{addr: "127.0.0.1:1234"}
	for _, tc := range []struct {
		code int
		text string
		warn bool
	}{
		{websocket.CloseNormalClosure, "broken pipe", false},
		{websocket.CloseGoingAway, "connection reset by peer", false},
		{websocket.CloseProtocolError, "broken pipe", true},
		{websocket.ClosePolicyViolation, "connection reset by peer", true},
	} {
		logs.Reset()
		if !c.handleReadError(&websocket.CloseError{Code: tc.code, Text: tc.text}) {
			t.Fatalf("close %d did not stop the reader", tc.code)
		}
		if got := strings.Contains(logs.String(), `level=WARN msg="websocket read error"`); got != tc.warn {
			t.Errorf("close %d %q: want warning=%t, got %q", tc.code, tc.text, tc.warn, logs.String())
		}
	}
}

// TestRateLimitWarnsOncePerEpisode pins that a client flooding past its burst
// costs one log line per throttling episode rather than one per discarded
// frame, that the line keeps its message and fields (operators alert on it),
// and that an allowed message starts a new episode.
//
// It swaps the process-wide logger, so it must not call t.Parallel.
func TestRateLimitWarnsOncePerEpisode(t *testing.T) {
	var logs bytes.Buffer
	SetLogger(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { SetLogger(slog.New(slog.DiscardHandler)) })

	// checkRateLimit touches neither the connection nor the hub, so the client
	// can be built without them — through newClient, so its limiter and the
	// limits it logs come from one resolved config, as they do in production.
	const burst = 2
	s := resolveConfig(&Config{RateLimit: RateLimitConfig{Burst: burst, RefillInterval: time.Hour}})
	c := newClient(nil, nil, "203.0.113.7:4242", &s)
	warnings := func() int { return strings.Count(logs.String(), "rate limit exceeded; discarding message") }

	for i := range burst {
		if !c.checkRateLimit() {
			t.Fatalf("message %d was denied within the burst", i)
		}
	}
	for range 50 {
		if c.checkRateLimit() {
			t.Fatal("a message was allowed past the burst")
		}
	}
	if got := warnings(); got != 1 {
		t.Fatalf("first episode logged %d lines, want 1", got)
	}
	for _, want := range []string{"level=WARN", "addr=203.0.113.7:4242", "burst=2", "interval=1h0m0s"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("warning is missing %q: %s", want, logs.String())
		}
	}

	c.rateLimiter.tokens = 1 // one refilled token ends the episode
	if !c.checkRateLimit() {
		t.Fatal("a message was denied after the bucket refilled")
	}
	for range 50 {
		c.checkRateLimit()
	}
	if got := warnings(); got != 2 {
		t.Fatalf("after a second episode logged %d lines, want 2", got)
	}
}

// TestWriteFrameCoalescesTheQueue pins the frame body clients split on: the
// message the write pump woke for, then every message already queued, each
// after a single newline, with nothing trailing and nothing left queued.
//
// It does not cover the pump around writeFrame: that a burst over a real socket
// arrives as one frame is not pinned anywhere. The integration tests split each
// frame on newlines, so they accept coalesced and separate frames alike.
func TestWriteFrameCoalescesTheQueue(t *testing.T) {
	t.Parallel()

	queued := make(chan []byte, 4)
	queued <- []byte(`{"content":"b"}`)
	queued <- []byte(`{"content":"c"}`)

	var frame bytes.Buffer
	if err := writeFrame(&frame, []byte(`{"content":"a"}`), queued); err != nil {
		t.Fatalf("writeFrame returned %v", err)
	}

	if want := "{\"content\":\"a\"}\n{\"content\":\"b\"}\n{\"content\":\"c\"}"; frame.String() != want {
		t.Errorf("frame body = %q, want %q", frame.String(), want)
	}
	if n := len(queued); n != 0 {
		t.Errorf("writeFrame left %d messages queued, want 0", n)
	}
}

// TestWriteFrameDoesNotWaitOnAnEmptyQueue pins that a frame with nothing queued
// behind it is the first message alone, written without waiting for more: the
// write pump must get back to its select, where a ping or the hub's shutdown
// can reach it.
//
// It does not cover a queue that fills while the frame is being written;
// TestWriteFrameLeavesLaterMessagesForTheNextFrame does.
func TestWriteFrameDoesNotWaitOnAnEmptyQueue(t *testing.T) {
	t.Parallel()

	queued := make(chan []byte, 4) // open and empty, so a receive would block

	var frame bytes.Buffer
	done := make(chan error, 1)
	go func() { done <- writeFrame(&frame, []byte(`{"content":"a"}`), queued) }()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("writeFrame returned %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("writeFrame blocked on an empty queue")
	}

	if want := `{"content":"a"}`; frame.String() != want {
		t.Errorf("frame body = %q, want %q", frame.String(), want)
	}
}

// failingWriter accepts ok writes, then fails every write after them.
type failingWriter struct {
	ok    int
	err   error
	calls int
}

func (f *failingWriter) Write(p []byte) (int, error) {
	f.calls++
	if f.calls > f.ok {
		return 0, f.err
	}

	return len(p), nil
}

// TestWriteFrameStopsAtTheFirstWriteError pins that whichever write fails — the
// first message, a separator, or a queued message — its error is returned and
// nothing more is written, which is what makes the write pump stop.
//
// It covers writeFrame alone. That writeMessages then releases the writer and
// stops the pump is not pinned by any unit test, because it needs a real
// connection.
func TestWriteFrameStopsAtTheFirstWriteError(t *testing.T) {
	t.Parallel()

	errBroken := errors.New("connection broken")

	// Two queued messages make five writes: a, separator, b, separator, c.
	for ok := range 5 {
		queued := make(chan []byte, 2)
		queued <- []byte(`{"content":"b"}`)
		queued <- []byte(`{"content":"c"}`)

		w := &failingWriter{ok: ok, err: errBroken}
		if err := writeFrame(w, []byte(`{"content":"a"}`), queued); !errors.Is(err, errBroken) {
			t.Errorf("failing write %d: writeFrame returned %v, want %v", ok+1, err, errBroken)
		}
		if w.calls != ok+1 {
			t.Errorf("failing write %d: writeFrame made %d writes, want %d", ok+1, w.calls, ok+1)
		}
	}
}

// producingWriter accepts every write and, during the second, queues one more
// message: a producer delivering after writeFrame has read the queue's depth,
// which it does once the first message is written.
type producingWriter struct {
	bytes.Buffer

	queue  chan<- []byte
	late   []byte
	writes int
}

func (w *producingWriter) Write(p []byte) (int, error) {
	w.writes++
	if w.writes == 2 {
		w.queue <- w.late
	}

	return w.Buffer.Write(p)
}

// TestWriteFrameLeavesLaterMessagesForTheNextFrame pins that writeFrame reads
// the queue's depth once: a message delivered while the frame is being written
// stays queued for the next frame instead of joining this one. Re-reading the
// depth on every pass would let a producer that keeps pace hold the write pump
// inside one frame, away from its select, where pings and the hub's shutdown
// reach it.
//
// The producer is the writer itself, queueing during the first separator, so the
// test needs no second goroutine. It does not run a real concurrent producer.
func TestWriteFrameLeavesLaterMessagesForTheNextFrame(t *testing.T) {
	t.Parallel()

	queued := make(chan []byte, 4)
	queued <- []byte(`{"content":"b"}`)
	w := &producingWriter{queue: queued, late: []byte(`{"content":"late"}`)}

	if err := writeFrame(w, []byte(`{"content":"a"}`), queued); err != nil {
		t.Fatalf("writeFrame returned %v", err)
	}

	if want := "{\"content\":\"a\"}\n{\"content\":\"b\"}"; w.String() != want {
		t.Errorf("frame body = %q, want %q", w.String(), want)
	}
	if n := len(queued); n != 1 {
		t.Errorf("writeFrame left %d messages queued, want the 1 that arrived mid-frame", n)
	}
}

// TestDefaultBatchSize exercises a writer that refills after the first dequeue.
func TestDefaultBatchSize(t *testing.T) {
	t.Parallel()
	raw := `{"content":"` + strings.Repeat("<", defaultMaxMessageSize-14) + `"}`
	record, err := normalizeMessage([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	queue := make(chan []byte, sendBufferSz)
	for range cap(queue) {
		queue <- record
	}
	var batch bytes.Buffer
	if err := writeFrame(&batch, record, queue); err != nil {
		t.Fatal(err)
	}
	if len(record) != 3002 || batch.Len() != 771770 {
		t.Fatalf("record=%d batch=%d, check documented receive limits in docs/reference/api.md", len(record), batch.Len())
	}
}
