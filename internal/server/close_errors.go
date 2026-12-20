// Package server classifies connection teardown errors so the client and hub
// can tell an ordinary disconnect from a fault worth logging.
package server

import (
	"errors"
	"io"
	"net"

	"github.com/gorilla/websocket"
)

// isExpectedCloseError reports whether an error is part of normal connection
// teardown rather than a fault worth logging.
func isExpectedCloseError(err error) bool {
	if err == nil {
		return true
	}

	if errors.Is(err, net.ErrClosed) ||
		errors.Is(err, websocket.ErrCloseSent) ||
		errors.Is(err, io.EOF) ||
		errors.Is(err, io.ErrClosedPipe) {
		return true
	}

	// A WebSocket close reason can contain arbitrary peer-supplied text.
	// Classify the underlying socket error independently of that text.
	return isSocketDisconnect(err)
}
