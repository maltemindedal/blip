package server

import (
	"errors"
	"syscall"
)

// Plan 9 identifies system errors with ErrorString values instead of errno.
func isSocketDisconnect(err error) bool {
	return errors.Is(err, syscall.ErrorString("broken pipe")) ||
		errors.Is(err, syscall.ErrorString("connection reset by peer"))
}
