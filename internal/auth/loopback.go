package auth

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"strconv"
	"time"
)

// DefaultCallbackPort is the fixed loopback port. Zoho requires the
// redirect URI to match the registered one exactly, so the port cannot be
// random. Register http://127.0.0.1:8765/callback in the Zoho API Console.
const DefaultCallbackPort = 8765

// CallbackPath is the path Zoho redirects to.
const CallbackPath = "/callback"

// ErrPortBusy means the loopback port could not be bound; login then falls
// back to the device flow.
var ErrPortBusy = errors.New("loopback callback port is busy")

// CallbackResult carries the parameters Zoho appends to the redirect.
type CallbackResult struct {
	Code           string
	State          string
	Location       string // Zoho `location`, e.g. "in"
	AccountsServer string // Zoho `accounts-server`, e.g. https://accounts.zoho.in
	Error          string
}

// Loopback is a one-shot local HTTP server that receives the OAuth redirect.
type Loopback struct {
	ln     net.Listener
	port   int
	result chan CallbackResult
	srv    *http.Server
}

// ListenLoopback binds 127.0.0.1:port. It returns ErrPortBusy (wrapped) if
// the port is taken.
func ListenLoopback(port int) (*Loopback, error) {
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return nil, fmt.Errorf("%w: 127.0.0.1:%d: %w", ErrPortBusy, port, err)
	}
	lb := &Loopback{ln: ln, port: ln.Addr().(*net.TCPAddr).Port, result: make(chan CallbackResult, 1)}
	mux := http.NewServeMux()
	mux.HandleFunc(CallbackPath, lb.handle)
	lb.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = lb.srv.Serve(ln) }()
	return lb, nil
}

// RedirectURI is the exact URI to register and send to Zoho.
func (l *Loopback) RedirectURI() string {
	return fmt.Sprintf("http://127.0.0.1:%d%s", l.port, CallbackPath)
}

// Port returns the bound port.
func (l *Loopback) Port() int { return l.port }

func (l *Loopback) handle(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	res := CallbackResult{
		Code:           q.Get("code"),
		State:          q.Get("state"),
		Location:       q.Get("location"),
		AccountsServer: q.Get("accounts-server"),
		Error:          q.Get("error"),
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if res.Error != "" || res.Code == "" {
		w.WriteHeader(http.StatusBadRequest)
		msg := res.Error
		if msg == "" {
			msg = "missing authorization code"
		}
		fmt.Fprintf(w, page, "Login failed", html.EscapeString(msg)+". Return to the terminal for details.")
	} else {
		fmt.Fprintf(w, page, "Logged in to Site24x7", "You can close this tab and return to the terminal.")
	}
	select {
	case l.result <- res:
	default: // only the first callback counts
	}
}

// Wait blocks until the callback arrives, ctx ends, or timeout passes.
func (l *Loopback) Wait(ctx context.Context, timeout time.Duration) (CallbackResult, error) {
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case r := <-l.result:
		return r, nil
	case <-ctx.Done():
		return CallbackResult{}, ctx.Err()
	case <-t.C:
		return CallbackResult{}, fmt.Errorf("timed out after %s waiting for the browser login", timeout)
	}
}

// Close stops the server.
func (l *Loopback) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = l.srv.Shutdown(ctx)
}

const page = `<!doctype html><html><head><meta charset="utf-8"><title>s247cli</title>
<style>body{font-family:system-ui,sans-serif;max-width:32rem;margin:4rem auto;padding:0 1rem;color:#222}</style>
</head><body><h1>%s</h1><p>%s</p></body></html>`
