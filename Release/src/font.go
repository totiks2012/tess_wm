package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// fontSizeSpec is a font requested for the host terminal.
type fontSizeSpec struct {
	size   int
	family string
}

var (
	hostFontMu  sync.Mutex
	hostFontSet bool
	hostFont    fontSizeSpec

	hostAlacrittyOnce sync.Once
	hostAlacritty     bool
)

// hostIsAlacritty reports whether tess's process ancestry contains alacritty.
// This prevents stale ALACRITTY_* variables (inherited from an unrelated
// terminal) from changing a window that does not host tess.
func hostIsAlacritty() bool {
	hostAlacrittyOnce.Do(func() {
		pid := os.Getpid()
		for i := 0; i < 16 && pid > 1; i++ {
			comm, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid))
			if err != nil {
				return
			}
			if strings.TrimSpace(string(comm)) == "alacritty" {
				hostAlacritty = true
				return
			}
			status, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
			if err != nil {
				return
			}
			ppid := 0
			for _, line := range strings.Split(string(status), "\n") {
				if strings.HasPrefix(line, "PPid:") {
					ppid, _ = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "PPid:")))
					break
				}
			}
			if ppid <= 1 {
				return
			}
			pid = ppid
		}
	})
	return hostAlacritty
}

// defaultHostFont is tess's own font, exported by l_tess_wm.sh.
func defaultHostFont() fontSizeSpec {
	spec := fontSizeSpec{size: 14}
	if raw := strings.TrimSpace(os.Getenv("TESS_FONT_SIZE")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			spec.size = n
		}
	}
	spec.family = strings.TrimSpace(os.Getenv("TESS_FONT_FAMILY"))
	return spec
}

// parseFontOSC parses a private OSC 777 payload:
//
//	777;app=arcturus_n;size=18;family=DejaVu Sans Mono
//
// The leading "777;" is optional. Unknown fields are ignored. size is accepted
// only in a sane range; family is passed through as-is.
func parseFontOSC(data []byte) (app string, size int, family string, ok bool) {
	text := strings.TrimPrefix(string(data), "777;")
	for _, field := range strings.Split(text, ";") {
		key, value, found := strings.Cut(field, "=")
		if !found {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "app":
			app = strings.TrimSpace(value)
		case "size":
			n, err := strconv.Atoi(strings.TrimSpace(value))
			if err == nil && n >= 4 && n <= 200 {
				size = n
				ok = true
			}
		case "family":
			family = strings.TrimSpace(value)
		}
	}
	return app, size, family, ok
}

// sameProgram reports whether argv[0] refers to the program that requested the
// font. arcturus_n may be started as an absolute path or a bare name.
func sameProgram(argv0, app string) bool {
	if app == "" || argv0 == "" {
		return false
	}
	return filepath.Base(argv0) == app
}

// applyHostFont changes the font of the hosting alacritty window. It is a no-op
// outside alacritty (no IPC env). The function is called from the font ticker;
// repeated identical requests are skipped.
func applyHostFont(spec fontSizeSpec) {
	if spec.size <= 0 {
		return
	}
	if os.Getenv("ALACRITTY_SOCKET") == "" || os.Getenv("ALACRITTY_WINDOW_ID") == "" || !hostIsAlacritty() {
		return
	}
	hostFontMu.Lock()
	if hostFontSet && hostFont == spec {
		hostFontMu.Unlock()
		return
	}
	hostFont = spec
	hostFontSet = true
	hostFontMu.Unlock()

	args := []string{"msg", "config", fmt.Sprintf("font.size=%d", spec.size)}
	if spec.family != "" {
		args = append(args, "font.normal.family="+strconv.Quote(spec.family))
	}
	// Errors are deliberately not printed into the TUI; a wrong font is not
	// fatal, and the next different request will try again.
	_ = exec.Command("alacritty", args...).Run()
}

// syncActiveFont applies the font of the active window. Only the active window
// is drawn by tess, so switching the host font on focus looks like a per-window
// font; the host terminal itself always has one grid and one font.
func (wm *WM) syncActiveFont() {
	spec := defaultHostFont()
	wm.mu.Lock()
	var sw *shellWindow
	if len(wm.wins) > 0 {
		sw = wm.wins[wm.active].shell
	}
	wm.mu.Unlock()

	if sw != nil && !wm.overviewOpen() {
		app, size, family := sw.requestedFont()
		if size > 0 {
			argv, _, atPrompt := sw.Foreground()
			if !atPrompt && len(argv) > 0 && sameProgram(argv[0], app) {
				spec = fontSizeSpec{size: size, family: family}
			}
		}
	}
	applyHostFont(spec)
}
