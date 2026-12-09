package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gdamore/tcell/v2"
)

type fkeyAction string

const (
	fkNewShell       fkeyAction = "new-shell"
	fkNextWindow     fkeyAction = "next-window"
	fkCloseWindow    fkeyAction = "close-window"
	fkCopyMode       fkeyAction = "copy-mode"
	fkWidget         fkeyAction = "widget"
	fkSaveSession    fkeyAction = "save-session"
	fkClearSession   fkeyAction = "clear-session"
	fkRestoreSession fkeyAction = "restore-session"
	fkOverview       fkeyAction = "overview"
	fkFKeyMode       fkeyAction = "fkey-mode"
)

var fkeyOrder = []tcell.Key{
	tcell.KeyF1, tcell.KeyF2, tcell.KeyF3, tcell.KeyF4,
	tcell.KeyF5, tcell.KeyF6, tcell.KeyF7, tcell.KeyF8,
	tcell.KeyF9, tcell.KeyF10, tcell.KeyF11, tcell.KeyF12,
}

var fkeyDefaults = map[tcell.Key]fkeyAction{
	tcell.KeyF2:  fkNewShell,
	tcell.KeyF3:  fkNextWindow,
	tcell.KeyF4:  fkCloseWindow,
	tcell.KeyF5:  fkCopyMode,
	tcell.KeyF6:  fkSaveSession,
	tcell.KeyF7:  fkRestoreSession,
	tcell.KeyF8:  fkClearSession,
	tcell.KeyF9:  fkOverview,
	tcell.KeyF12: fkFKeyMode,
}

var fkeyAliases = map[string]fkeyAction{
	"new-shell":       fkNewShell,
	"shell":           fkNewShell,
	"new":             fkNewShell,
	"next-window":     fkNextWindow,
	"next":            fkNextWindow,
	"close-window":    fkCloseWindow,
	"close":           fkCloseWindow,
	"copy-mode":       fkCopyMode,
	"copy":            fkCopyMode,
	"widget":          fkWidget,
	"widget-window":   fkWidget,
	"save-session":    fkSaveSession,
	"save":            fkSaveSession,
	"remember":        fkSaveSession,
	"clear-session":   fkClearSession,
	"reset-session":   fkClearSession,
	"forget-session":  fkClearSession,
	"forget":          fkClearSession,
	"clear":           fkClearSession,
	"reset":           fkClearSession,
	"restore-session": fkRestoreSession,
	"restore":         fkRestoreSession,
	"overview":        fkOverview,
	"windows":         fkOverview,
	"fkey-mode":       fkFKeyMode,
	"fkeys":           fkFKeyMode,
	"mode":            fkFKeyMode,
}

var fkeyLabels = map[fkeyAction]string{
	fkNewShell:       "новое окно shell",
	fkNextWindow:     "следующее окно",
	fkCloseWindow:    "закрыть окно",
	fkCopyMode:       "copy mode",
	fkWidget:         "окно-виджет",
	fkSaveSession:    "запомнить сессию",
	fkClearSession:   "забыть сессию",
	fkRestoreSession: "восстановить сессию",
	fkOverview:       "обзор окон",
	fkFKeyMode:       "режим F-клавиш",
}

var fkeyCanonical = []string{
	string(fkNewShell), string(fkNextWindow), string(fkCloseWindow),
	string(fkCopyMode), string(fkWidget), string(fkSaveSession),
	string(fkClearSession), string(fkRestoreSession), string(fkOverview),
	string(fkFKeyMode),
}

// loadFKeyBindings reads TESS_BIND_F1..TESS_BIND_F12. Precedence:
// environment variable > l_tess_wm.conf (TESS_CONF or next to the binary) >
// built-in default. An explicitly empty value unbinds the key.
func loadFKeyBindings() (map[tcell.Key]fkeyAction, error) {
	fileValues, err := loadConfigFKeyBindings(tessConfigPath())
	if err != nil {
		return nil, err
	}
	bindings := make(map[tcell.Key]fkeyAction, len(fkeyOrder))
	for index, key := range fkeyOrder {
		name := fmt.Sprintf("TESS_BIND_F%d", index+1)
		if raw, present := os.LookupEnv(name); present {
			action, err := parseFKeyAction(raw)
			if err != nil {
				return nil, fmt.Errorf("%s=%q: %w", name, raw, err)
			}
			if action != "" {
				bindings[key] = action
			}
			continue
		}
		if raw, present := fileValues[key]; present {
			action, err := parseFKeyAction(raw)
			if err != nil {
				return nil, fmt.Errorf("%s=%q: %w", name, raw, err)
			}
			if action != "" {
				bindings[key] = action
			}
			continue
		}
		if action, ok := fkeyDefaults[key]; ok {
			bindings[key] = action
		}
	}
	return bindings, nil
}

// tessConfigPath locates l_tess_wm.conf without executing it. The config next
// to the binary is canonical; TESS_CONF and the legacy autostart path are
// fallbacks.
func tessConfigPath() string {
	if path := strings.TrimSpace(os.Getenv("TESS_CONF")); path != "" {
		return path
	}
	if executable, err := os.Executable(); err == nil {
		candidate := filepath.Join(filepath.Dir(executable), "l_tess_wm.conf")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	for _, candidate := range []string{
		filepath.Join(home, ".local", "bin", "tess", "l_tess_wm.conf"),
		filepath.Join(home, ".config", "wm-tview", "autostart.conf"),
	} {
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return ""
}

// loadConfigFKeyBindings parses only TESS_BIND_F1..F12 from the shell-style
// config. It deliberately does not execute the file. Missing files are not an
// error; malformed binding lines are reported by parseFKeyAction later.
func loadConfigFKeyBindings(path string) (map[tcell.Key]string, error) {
	values := make(map[tcell.Key]string)
	rawValues, err := loadShellConfig(path)
	if err != nil {
		return nil, err
	}
	for name, raw := range rawValues {
		if !strings.HasPrefix(name, "TESS_BIND_F") {
			continue
		}
		index, err := strconv.Atoi(strings.TrimPrefix(name, "TESS_BIND_F"))
		if err != nil || index < 1 || index > len(fkeyOrder) {
			continue
		}
		values[fkeyOrder[index-1]] = raw
	}
	return values, nil
}

func parseFKeyAction(raw string) (fkeyAction, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	value = strings.ReplaceAll(value, "_", "-")
	switch value {
	case "", "none", "off", "pass", "passthrough":
		return "", nil
	}
	if action, ok := fkeyAliases[value]; ok {
		return action, nil
	}
	return "", fmt.Errorf("неизвестное действие (допустимо: %s)", strings.Join(fkeyCanonical, ", "))
}

func fkeyHelp(bindings map[tcell.Key]fkeyAction) string {
	var parts []string
	for index, key := range fkeyOrder {
		action, ok := bindings[key]
		if !ok || action == "" {
			continue
		}
		label := fkeyLabels[action]
		if label == "" {
			label = string(action)
		}
		parts = append(parts, fmt.Sprintf("F%d — %s", index+1, label))
	}
	if len(parts) == 0 {
		return "F-клавиши не назначены"
	}
	return strings.Join(parts, " · ")
}

func runFKeyAction(action fkeyAction, wm *WM, setStatus func(string)) bool {
	// The overview is modal: F4/F9 close it instead of acting on the window
	// hidden below it (main's input capture consumes bound F-keys before the
	// overview's own handler could see them).
	if wm.overviewOpen() {
		switch action {
		case fkOverview, fkCloseWindow:
			wm.CloseOverview()
			return true
		}
	}
	switch action {
	case fkNewShell:
		wm.openShell()
	case fkNextWindow:
		wm.nextWindow()
	case fkCloseWindow:
		wm.closeActive()
	case fkCopyMode:
		wm.ToggleCopyMode()
	case fkWidget:
		wm.openWidget()
	case fkSaveSession:
		wins := wm.snapshot()
		if err := saveSession(sessionFilePath(), wins); err != nil {
			setStatus("save error: " + err.Error())
		} else {
			setStatus(fmt.Sprintf("saved: %d window(s) (%s) → %s", len(wins), summarizeSession(wins), sessionFilePath()))
		}
	case fkClearSession:
		if err := clearSession(sessionFilePath()); err != nil {
			setStatus("clear error: " + err.Error())
		} else {
			setStatus("session cleared: " + sessionFilePath())
		}
	case fkRestoreSession:
		wins, err := loadSession(sessionFilePath())
		if err != nil {
			setStatus("restore error: " + err.Error())
			return true
		}
		fb := wm.restore(wins)
		setStatus(fmt.Sprintf("restored: %d window(s) from %s%s", len(wins), sessionFilePath(), fallbackNote(fb)))
	case fkOverview:
		if wm.overviewOpen() {
			wm.CloseOverview()
		} else {
			wm.OpenOverview()
		}
	case fkFKeyMode:
		wm.ToggleFKeyMode()
	default:
		return false
	}
	return true
}
