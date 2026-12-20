//go:build windows

package server

import (
	"net"
	"os"
	"syscall"
	"testing"
)

func TestWindowsSocketDisconnect(t *testing.T) {
	t.Parallel()
	for _, code := range []syscall.Errno{
		syscall.WSAECONNRESET, syscall.WSAECONNABORTED,
		syscall.ERROR_NETNAME_DELETED, syscall.ERROR_BROKEN_PIPE,
	} {
		err := &net.OpError{Op: "read", Net: "tcp", Err: os.NewSyscallError("wsarecv", code)}
		if !isExpectedCloseError(err) {
			t.Errorf("missed wrapped disconnect %d: %v", code, err)
		}
	}
	if isExpectedCloseError(syscall.ERROR_ACCESS_DENIED) {
		t.Error("access denied classified as disconnect")
	}
}
