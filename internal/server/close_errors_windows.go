package server

import (
	"errors"
	"syscall"
)

// Winsock reports its own reset and abort codes. Overlapped reads can
// also report a dropped connection as ERROR_NETNAME_DELETED.
func isSocketDisconnect(err error) bool {
	return errors.Is(err, syscall.WSAECONNRESET) ||
		errors.Is(err, syscall.WSAECONNABORTED) ||
		errors.Is(err, syscall.ERROR_NETNAME_DELETED) ||
		errors.Is(err, syscall.ERROR_BROKEN_PIPE)
}
