package api

import (
	"context"
	"errors"
	"net"
	"os"
	"syscall"
)

// wsaETimedOut is Windows' WSAETIMEDOUT: "the connected party did not
// properly respond after a period of time". Go's Errno.Timeout does not
// report it, so dial timeouts on Windows need this check.
const wsaETimedOut = syscall.Errno(10060)

// IsTimeout reports whether err is a network timeout: a dial or read that
// gave up waiting for Site24x7. Such failures are worth retrying.
func IsTimeout(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	var errno syscall.Errno
	if errors.As(err, &errno) && (errno.Timeout() || errno == wsaETimedOut) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}
