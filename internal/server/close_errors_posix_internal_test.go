//go:build !windows && !plan9

package server

import (
	"net"
	"os"
	"syscall"
	"testing"
)

func TestSocketDisconnect(t *testing.T) {
	t.Parallel()
	for _, code := range []syscall.Errno{syscall.EPIPE, syscall.ECONNRESET} {
		err := &net.OpError{Op: "write", Net: "tcp", Err: os.NewSyscallError("write", code)}
		if !isExpectedCloseError(err) {
			t.Errorf("missed wrapped disconnect: %v", err)
		}
	}
	if isExpectedCloseError(syscall.ETIMEDOUT) {
		t.Error("timeout classified as disconnect")
	}
}
