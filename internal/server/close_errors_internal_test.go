package server

import (
	"net"
	"testing"
	"time"
)

// TestAbruptDisconnect exercises the error returned by the host TCP stack.
// Closing with zero linger requests an immediate reset. Some stacks report EOF.
func TestAbruptDisconnect(t *testing.T) {
	t.Parallel()
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	deadline := time.Now().Add(5 * time.Second)
	if err = listener.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	dialer := net.Dialer{Deadline: deadline}
	reader, err := dialer.DialContext(t.Context(), "tcp4", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	peer, err := listener.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}
	if err = peer.SetLinger(0); err != nil {
		_ = peer.Close()
		t.Fatal(err)
	}
	if err = peer.Close(); err != nil {
		t.Fatal(err)
	}
	if err = reader.SetReadDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	if _, err = reader.Read(make([]byte, 1)); err == nil || !isExpectedCloseError(err) {
		t.Fatalf("abrupt peer close: got %v, want a disconnect", err)
	}
}
