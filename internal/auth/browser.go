package auth

import (
	"context"
	"os/exec"
	"runtime"
)

// Env is the subset of the environment browser detection looks at.
type Env func(key string) string

// BrowserAvailable reports whether opening a local browser is likely to
// work. False over SSH, on Linux/BSD without a display, or when
// S247_NO_BROWSER is set. Agent mode alone does not disable the browser:
// an agent on the user's desktop can still open one for the human.
func BrowserAvailable(goos string, env Env) (bool, string) {
	if env("S247_NO_BROWSER") != "" {
		return false, "S247_NO_BROWSER is set"
	}
	if env("SSH_CONNECTION") != "" || env("SSH_TTY") != "" {
		return false, "running over SSH"
	}
	switch goos {
	case "windows", "darwin":
		return true, ""
	default:
		if env("DISPLAY") == "" && env("WAYLAND_DISPLAY") == "" {
			return false, "no DISPLAY or WAYLAND_DISPLAY"
		}
		return true, ""
	}
}

// OpenBrowser opens url with the platform's default handler.
func OpenBrowser(url string) error {
	// Background: the launcher must outlive the login context.
	ctx := context.Background()
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.CommandContext(ctx, "rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.CommandContext(ctx, "open", url)
	default:
		cmd = exec.CommandContext(ctx, "xdg-open", url)
	}
	return cmd.Start()
}
