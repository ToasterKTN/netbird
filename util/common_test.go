package util

import (
	"reflect"
	"testing"
)

func TestValidateBrowserURL(t *testing.T) {
	valid := []string{
		"http://example.com",
		"https://example.com/login?code=abc&state=xyz",
		"HTTPS://Example.COM:8443/path",
		"http://127.0.0.1:53000/",
		"http://[::1]:53000/callback",
		"https://login.example.com/device?user_code=ABCD-EFGH",
	}
	for _, raw := range valid {
		if err := validateBrowserURL(raw); err != nil {
			t.Errorf("validateBrowserURL(%q) = %v, want nil", raw, err)
		}
	}

	invalid := map[string]string{
		"empty":              "",
		"file":               "file:///etc/passwd",
		"file host":          "file://server/share",
		"javascript":         "javascript:alert(1)",
		"smb":                "smb://server/share",
		"ms-msdt":            "ms-msdt:/id",
		"no scheme":          "example.com/path",
		"UNC backslash":      `\\server\share`,
		"UNC slash":          "//server/share",
		"empty host":         "https:///path",
		"empty host no path": "http://",
		"port only host":     "http://:8080/path",
		"carriage return":    "https://example.com/\r\nX-Header: injected",
		"newline":            "https://example.com/\npath",
		"NUL":                "https://example.com/\x00",
		"tab":                "https://example.com/\tpath",
		"DEL":                "https://example.com/\x7f",
		"leading dash":       "-https://example.com",
		"leading dash open":  "--args",
		"malformed":          "https://example.com/%zz",
	}
	for name, raw := range invalid {
		t.Run(name, func(t *testing.T) {
			if err := validateBrowserURL(raw); err == nil {
				t.Errorf("validateBrowserURL(%q) = nil, want error", raw)
			}
			if err := OpenBrowser(raw); err == nil {
				t.Errorf("OpenBrowser(%q) = nil, want error", raw)
			}
		})
	}
}

func TestOpenBrowserRejectsInvalidURLWithBrowserEnv(t *testing.T) {
	// A BROWSER override must not bypass validation either.
	t.Setenv(envBrowser, "/bin/true")
	if err := OpenBrowser("file:///etc/passwd"); err == nil {
		t.Fatal("OpenBrowser accepted a file URL with BROWSER set")
	}
}

func TestOpenCommandFor(t *testing.T) {
	const raw = "https://example.com/login"

	darwin, err := openCommandFor("darwin", raw, "")
	if err != nil {
		t.Fatalf("darwin: %v", err)
	}
	if want := []string{"open", "--", raw}; !reflect.DeepEqual(darwin.Args, want) {
		t.Errorf("darwin args = %q, want %q", darwin.Args, want)
	}

	linux, err := openCommandFor("linux", raw, "")
	if err != nil {
		t.Fatalf("linux: %v", err)
	}
	if want := []string{"xdg-open", raw}; !reflect.DeepEqual(linux.Args, want) {
		t.Errorf("linux args = %q, want %q", linux.Args, want)
	}

	windows, err := openCommandFor("windows", raw, `C:\Windows`)
	if err != nil {
		t.Fatalf("windows: %v", err)
	}
	want := []string{`C:\Windows\System32\rundll32.exe`, "url.dll,FileProtocolHandler", raw}
	if !reflect.DeepEqual(windows.Args, want) {
		t.Errorf("windows args = %q, want %q", windows.Args, want)
	}

	for _, sysRoot := range []string{"", "Windows", `C:Windows`, `\`, "."} {
		if _, err := openCommandFor("windows", raw, sysRoot); err == nil {
			t.Errorf("windows SYSTEMROOT %q accepted, want error", sysRoot)
		}
	}
}

func TestWindowsRundll32Path(t *testing.T) {
	ok := map[string]string{
		`C:\Windows`:  `C:\Windows\System32\rundll32.exe`,
		`C:\Windows\`: `C:\Windows\System32\rundll32.exe`,
		"C:/Windows":  `C:/Windows\System32\rundll32.exe`,
		`\\srv\win`:   `\\srv\win\System32\rundll32.exe`,
	}
	for sysRoot, want := range ok {
		got, err := windowsRundll32Path(sysRoot)
		if err != nil {
			t.Errorf("windowsRundll32Path(%q) error: %v", sysRoot, err)
			continue
		}
		if got != want {
			t.Errorf("windowsRundll32Path(%q) = %q, want %q", sysRoot, got, want)
		}
	}

	for _, sysRoot := range []string{"", "Windows", `\Windows`, `C:Windows`, "/Windows", "C:"} {
		if got, err := windowsRundll32Path(sysRoot); err == nil {
			t.Errorf("windowsRundll32Path(%q) = %q, want error", sysRoot, got)
		}
	}
}
