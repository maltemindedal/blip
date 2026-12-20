//go:build !windows && !plan9

package server

import (
	"errors"
	"syscall"
)

func isSocketDisconnect(err error) bool {
	return errors.Is(err, syscall.EPIPE) || errors.Is(err, syscall.ECONNRESET)
}
