package util

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

const (
	// envBrowser overrides the browser OpenBrowser launches
	envBrowser = "BROWSER"
	// envDesktopSession and envXDGCurrentDesktop are what xdg-open uses to pick a handler
	envDesktopSession    = "DESKTOP_SESSION"
	envXDGCurrentDesktop = "XDG_CURRENT_DESKTOP"
	// envDisplay and envWaylandDisplay are what a graphical browser needs to reach a display
	envDisplay        = "DISPLAY"
	envWaylandDisplay = "WAYLAND_DISPLAY"
	// envXDGSessionType names the session kind, e.g. tty, x11 or wayland
	envXDGSessionType = "XDG_SESSION_TYPE"
)

// OpenBrowser opens the URL in a browser, respecting the BROWSER environment variable.
// Only http and https URLs with a host are opened, because the URL can come from
// a remote server (for example the verification URI of a login flow).
func OpenBrowser(rawURL string) error {
	if err := validateBrowserURL(rawURL); err != nil {
		return err
	}
	if browser := os.Getenv(envBrowser); browser != "" {
		return exec.Command(browser, rawURL).Start()
	}
	cmd, err := openCommand(rawURL)
	if err != nil {
		return err
	}
	return cmd.Run()
}

// validateBrowserURL rejects anything that is not an absolute http or https URL
// with a host, so no other URL handler (file, UNC paths, custom schemes) and no
// option-like argument reaches the platform opener.
func validateBrowserURL(rawURL string) error {
	if rawURL == "" {
		return errors.New("refusing to open an empty URL")
	}
	for _, r := range rawURL {
		if r < 0x20 || r == 0x7f {
			return errors.New("refusing to open a URL containing control characters")
		}
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("refusing to open a malformed URL: %w", err)
	}
	if scheme := strings.ToLower(u.Scheme); scheme != "http" && scheme != "https" {
		return fmt.Errorf("refusing to open URL with scheme %q: only http and https are allowed", u.Scheme)
	}
	if u.Host == "" || u.Hostname() == "" {
		return errors.New("refusing to open URL without a host")
	}
	return nil
}

// openCommand returns the platform URL opener: open on macOS, the
// url.dll protocol handler on Windows, xdg-open elsewhere.
func openCommand(rawURL string) (*exec.Cmd, error) {
	return openCommandFor(runtime.GOOS, rawURL, os.Getenv("SYSTEMROOT"))
}

// openCommandFor builds the opener for goos. sysRoot is the Windows system
// directory (SYSTEMROOT) and is only used on Windows.
func openCommandFor(goos, rawURL, sysRoot string) (*exec.Cmd, error) {
	switch goos {
	case "darwin":
		// "--" keeps a URL that starts with "-" from being read as an option.
		return exec.Command("open", "--", rawURL), nil
	case "windows":
		rundll32, err := windowsRundll32Path(sysRoot)
		if err != nil {
			return nil, err
		}
		return exec.Command(rundll32, "url.dll,FileProtocolHandler", rawURL), nil
	default:
		return exec.Command("xdg-open", rawURL), nil
	}
}

// windowsRundll32Path returns the absolute path of rundll32.exe below sysRoot.
// sysRoot must be a non-empty absolute Windows path, otherwise the result would
// be relative and could resolve to an executable in the current directory.
func windowsRundll32Path(sysRoot string) (string, error) {
	if sysRoot == "" || !isAbsWindowsPath(sysRoot) {
		return "", fmt.Errorf("refusing to open URL: SYSTEMROOT %q is not an absolute path", sysRoot)
	}
	if runtime.GOOS == "windows" && !filepath.IsAbs(sysRoot) {
		return "", fmt.Errorf("refusing to open URL: SYSTEMROOT %q is not an absolute path", sysRoot)
	}
	return strings.TrimRight(sysRoot, `\/`) + `\System32\rundll32.exe`, nil
}

// isAbsWindowsPath reports whether p is an absolute Windows path: a drive
// letter followed by ":\" or ":/", or a UNC path starting with two slashes.
// It does not depend on the host OS, so it can be tested everywhere.
func isAbsWindowsPath(p string) bool {
	if len(p) >= 2 && isWindowsSeparator(p[0]) && isWindowsSeparator(p[1]) {
		return true
	}
	return len(p) >= 3 && p[1] == ':' && isWindowsSeparator(p[2])
}

func isWindowsSeparator(c byte) bool {
	return c == '\\' || c == '/'
}

// browserSessionEnvVars returns the variables that decide whether OpenBrowser can open a URL.
// DISPLAY and WAYLAND_DISPLAY are exactly what xdg-open's own has_display() checks, and without
// them it degrades to terminal browsers. BROWSER is the explicit override both xdg-open and
// OpenBrowser honor first. DESKTOP_SESSION and XDG_CURRENT_DESKTOP only tell xdg-open which
// desktop-specific opener to prefer, so they are weaker evidence, kept because the previous
// detection relied on them alone and dropping them would demote sessions that work today.
func browserSessionEnvVars() []string {
	return []string{envDisplay, envWaylandDisplay, envBrowser, envDesktopSession, envXDGCurrentDesktop}
}

// graphicalXDGSessionTypes are the systemd-logind session types that come with a display. The
// other documented values are "tty" and "unspecified"; anything unrecognized is treated as no
// display, so an unknown value picks the device code flow, which works without a browser.
func graphicalXDGSessionTypes() []string {
	return []string{"x11", "wayland", "mir"}
}

// HasGraphicalSession reports whether this process can open a browser and serve a loopback
// redirect back to it. Windows and macOS always can. On Linux and FreeBSD the answer is env
// based, so it only holds for a process started from the graphical session itself: a service
// does not inherit those variables and always reports false, which is why callers running in
// the user's session pass their own answer to the daemon.
func HasGraphicalSession() bool {
	if runtime.GOOS != "linux" && runtime.GOOS != "freebsd" {
		return true
	}

	for _, env := range browserSessionEnvVars() {
		if os.Getenv(env) != "" {
			return true
		}
	}

	return slices.Contains(graphicalXDGSessionTypes(), os.Getenv(envXDGSessionType))
}

// SliceDiff returns the elements in slice `x` that are not in slice `y`
func SliceDiff(x, y []string) []string {
	mapY := make(map[string]struct{}, len(y))
	for _, val := range y {
		mapY[val] = struct{}{}
	}
	var diff []string
	for _, val := range x {
		if _, found := mapY[val]; !found {
			diff = append(diff, val)
		}
	}
	return diff
}

// FileExists returns true if specified file exists
func FileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

/// Bool helpers

// True returns a *bool whose underlying value is true.
func True() *bool {
	t := true
	return &t
}

// False returns a *bool whose underlying value is false.
func False() *bool {
	t := false
	return &t
}

// Return bool representation if the bool pointer is non-nil, otherwise returns false
func ReturnBoolWithDefaultFalse(b *bool) bool {
	if b != nil {
		return *b
	} else {
		return false
	}

}

// Return bool representation if the bool pointer is non-nil, otherwise returns true
func ReturnBoolWithDefaultTrue(b *bool) bool {
	if b != nil {
		return *b
	} else {
		return true
	}

}
