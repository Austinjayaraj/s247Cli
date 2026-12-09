package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"syscall"
	"testing"
	"time"
)

func TestIsTimeout(t *testing.T) {
	// The Windows dial failure seen live: connectex WSAETIMEDOUT.
	winDial := fmt.Errorf("calling Site24x7: %w", &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connectex", wsaETimedOut)})
	for _, c := range []struct {
		name string
		err  error
		want bool
	}{
		{"windows dial timeout", winDial, true},
		{"deadline", fmt.Errorf("x: %w", context.DeadlineExceeded), true},
		{"os deadline", os.ErrDeadlineExceeded, true},
		{"cancelled", context.Canceled, false},
		{"refused", &net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}, false},
		{"api error", &Error{HTTPStatus: 500, Message: "boom"}, false},
		{"nil", nil, false},
	} {
		if got := IsTimeout(c.err); got != c.want {
			t.Errorf("%s: IsTimeout=%v want %v", c.name, got, c.want)
		}
	}
}

func TestGetTimeoutIsDetected(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	c := &Client{
		BaseURL: srv.URL,
		HTTP:    &http.Client{Timeout: 50 * time.Millisecond},
		Token:   func(context.Context, bool) (string, error) { return "tok", nil },
	}
	_, err := c.Get(context.Background(), "/monitors", nil)
	if err == nil || !IsTimeout(err) {
		t.Fatalf("err=%v, want a timeout", err)
	}
	var ae *Error
	if errors.As(err, &ae) {
		t.Errorf("timeout reported as API error %v", ae)
	}
}
