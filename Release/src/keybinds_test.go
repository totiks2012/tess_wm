package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/vt"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func unsetFKeyEnv(t *testing.T) {
	t.Helper()
	t.Setenv("TESS_CONF", filepath.Join(t.TempDir(), "absent.conf"))
	for index := 1; index <= 12; index++ {
		name := fmt.Sprintf("TESS_BIND_F%d", index)
		old, existed := os.LookupEnv(name)
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if existed {
				_ = os.Setenv(name, old)
			} else {
				_ = os.Unsetenv(name)
			}
		})
	}
}

func TestFKeyBindingsDefaults(t *testing.T) {
	unsetFKeyEnv(t)
	bindings, err := loadFKeyBindings()
	if err != nil {
		t.Fatal(err)
	}
	want := map[tcell.Key]fkeyAction{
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
	if len(bindings) != len(want) {
		t.Fatalf("bindings = %#v", bindings)
	}
	for key, action := range want {
		if bindings[key] != action {
			t.Fatalf("F%d = %q, want %q", int(key-tcell.KeyF1)+1, bindings[key], action)
		}
	}
}

func TestFKeyBindingsOverride(t *testing.T) {
	unsetFKeyEnv(t)
	t.Setenv("TESS_BIND_F2", "overview")
	t.Setenv("TESS_BIND_F3", "")
	t.Setenv("TESS_BIND_F4", "NONE")
	t.Setenv("TESS_BIND_F5", "copy_mode")
	t.Setenv("TESS_BIND_F10", "fkeys")

	bindings, err := loadFKeyBindings()
	if err != nil {
		t.Fatal(err)
	}
	if bindings[tcell.KeyF2] != fkOverview {
		t.Fatalf("F2 = %q", bindings[tcell.KeyF2])
	}
	if _, ok := bindings[tcell.KeyF3]; ok {
		t.Fatal("пустое значение должно отвязывать F3")
	}
	if _, ok := bindings[tcell.KeyF4]; ok {
		t.Fatal("NONE должно отвязывать F4")
	}
	if bindings[tcell.KeyF5] != fkCopyMode {
		t.Fatalf("F5 = %q", bindings[tcell.KeyF5])
	}
	if bindings[tcell.KeyF10] != fkFKeyMode {
		t.Fatalf("F10 = %q", bindings[tcell.KeyF10])
	}
	// Не перечисленные клавиши сохраняют дефолт.
	if bindings[tcell.KeyF6] != fkSaveSession {
		t.Fatalf("F6 = %q", bindings[tcell.KeyF6])
	}

	help := fkeyHelp(bindings)
	for _, want := range []string{"F2 — обзор окон", "F5 — copy mode", "F6 — запомнить сессию", "F10 — режим F-клавиш"} {
		if !strings.Contains(help, want) {
			t.Fatalf("help %q не содержит %q", help, want)
		}
	}
	if strings.Contains(help, "F3 —") || strings.Contains(help, "F4 —") {
		t.Fatalf("help содержит отвязанные клавиши: %q", help)
	}
}

func TestFKeyBindingsUnknownAction(t *testing.T) {
	unsetFKeyEnv(t)
	t.Setenv("TESS_BIND_F1", "bogus")
	if _, err := loadFKeyBindings(); err == nil {
		t.Fatal("неизвестное действие должно давать ошибку")
	} else if !strings.Contains(err.Error(), "неизвестное действие") {
		t.Fatalf("err = %v", err)
	}
}

func TestFKeyBindingsFromConfigFile(t *testing.T) {
	unsetFKeyEnv(t)
	path := filepath.Join(t.TempDir(), "l_tess_wm.conf")
	content := "# comment\nTESS_BIND_F2=\"overview\" # inline\nTESS_BIND_F3=''\nTESS_BIND_F4=NONE\nTESS_TERMINAL_CMD=\"xterm\"\n"
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TESS_CONF", path)
	bindings, err := loadFKeyBindings()
	if err != nil {
		t.Fatal(err)
	}
	if bindings[tcell.KeyF2] != fkOverview {
		t.Fatalf("F2 = %q", bindings[tcell.KeyF2])
	}
	if _, ok := bindings[tcell.KeyF3]; ok {
		t.Fatal("пустое значение в файле должно отвязывать F3")
	}
	if _, ok := bindings[tcell.KeyF4]; ok {
		t.Fatal("NONE в файле должно отвязывать F4")
	}
	if bindings[tcell.KeyF6] != fkSaveSession {
		t.Fatalf("F6 default = %q", bindings[tcell.KeyF6])
	}
}

func TestFKeyBindingsFileUnknownAction(t *testing.T) {
	unsetFKeyEnv(t)
	path := filepath.Join(t.TempDir(), "l_tess_wm.conf")
	if err := os.WriteFile(path, []byte("TESS_BIND_F5=wat\n"), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TESS_CONF", path)
	if _, err := loadFKeyBindings(); err == nil {
		t.Fatal("неизвестное действие в файле должно давать ошибку")
	}
}

func TestFKeyGateAutoAndToggle(t *testing.T) {
	// Simulate an alt-screen program: the emulator switches to the alternate
	// screen, so plain F-keys are forwarded into the shell window.
	sw := &shellWindow{emu: vt.NewSafeEmulator(80, 24)}
	if _, err := sw.emu.Write([]byte("\x1b[?1049h")); err != nil {
		t.Fatal(err)
	}
	defer sw.emu.Close()
	wm := newWM(tview.NewApplication(), tview.NewBox())
	wm.wins = []*Window{{shell: sw}}
	wm.active = 0

	// auto: every plain F-key goes to the program, F12 stays with the WM.
	for _, key := range []tcell.Key{tcell.KeyF2, tcell.KeyF6, tcell.KeyF8, tcell.KeyF9} {
		if !wm.shouldPassFKey(tcell.NewEventKey(key, 0, tcell.ModNone)) {
			t.Fatalf("%v must go to the program in auto mode", key)
		}
	}
	if wm.shouldPassFKey(tcell.NewEventKey(tcell.KeyF12, 0, tcell.ModNone)) {
		t.Fatal("F12 must always belong to the WM")
	}
	// Alt+Fn is the WM escape hatch even in auto mode.
	if wm.shouldPassFKey(tcell.NewEventKey(tcell.KeyF6, 0, tcell.ModAlt)) {
		t.Fatal("Alt+F6 must reach the WM")
	}
	// The indicator is an empty square while the program owns the keys.
	if r, _ := wm.fkeyIndicator(); r != '□' {
		t.Fatalf("indicator = %q, want empty square in auto mode", r)
	}

	// F12 toggle: now every F-key is a WM command and the square is filled.
	wm.ToggleFKeyMode()
	if wm.shouldPassFKey(tcell.NewEventKey(tcell.KeyF9, 0, tcell.ModNone)) {
		t.Fatal("F9 must reach the WM in forced-WM mode")
	}
	if r, _ := wm.fkeyIndicator(); r != '■' {
		t.Fatalf("indicator = %q, want filled square in WM mode", r)
	}
	wm.ToggleFKeyMode()
	if r, _ := wm.fkeyIndicator(); r != '□' {
		t.Fatalf("indicator = %q, want empty square after toggling back", r)
	}
}

func TestOverviewOwnsCloseKey(t *testing.T) {
	wm := newWM(tview.NewApplication(), tview.NewBox())
	wm.addWindow("one", tview.NewBox(), nil)
	wm.addWindow("two", tview.NewBox(), nil)
	wm.OpenOverview()
	if !wm.overviewOpen() {
		t.Fatal("overview must be open")
	}
	// F4 closes the overview, not the window under it.
	if !runFKeyAction(fkCloseWindow, wm, func(string) {}) {
		t.Fatal("close-window must be handled while the overview is open")
	}
	if wm.overviewOpen() {
		t.Fatal("F4 must close the overview")
	}
	if len(wm.wins) != 2 {
		t.Fatalf("F4 closed %d window(s) under the overview, want both alive", 2-len(wm.wins))
	}
	// F9 toggles the overview closed as well.
	wm.OpenOverview()
	if !runFKeyAction(fkOverview, wm, func(string) {}) || wm.overviewOpen() {
		t.Fatal("F9 must close an open overview")
	}
}

func TestSaveSessionKeepsWindows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.conf")
	t.Setenv("WM_SESSION_FILE", path)
	wm := newWM(tview.NewApplication(), tview.NewBox())
	wm.addWindow("widget", tview.NewBox(), nil)
	wm.addWindow("widget2", tview.NewBox(), nil)
	var status string
	if !runFKeyAction(fkSaveSession, wm, func(s string) { status = s }) {
		t.Fatal("save-session action must be handled")
	}
	if !wm.hasWindows() || len(wm.wins) != 2 {
		t.Fatal("save-session must not close the open windows")
	}
	wins, err := loadSession(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(wins) != 2 {
		t.Fatalf("saved %d slot(s), want 2", len(wins))
	}
	// A second save overwrites the file instead of appending to it.
	if !runFKeyAction(fkSaveSession, wm, func(s string) { status = s }) {
		t.Fatal("second save must be handled")
	}
	wins, err = loadSession(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(wins) != 2 {
		t.Fatalf("overwrite produced %d slot(s), want 2", len(wins))
	}
	if !strings.Contains(status, "saved: 2 window(s)") {
		t.Fatalf("status = %q", status)
	}
}

func TestRunFKeyActionDispatch(t *testing.T) {
	wm := newWM(tview.NewApplication(), tview.NewBox())
	wm.addWindow("dummy", tview.NewBox(), nil)
	if runFKeyAction(fkOverview, wm, func(string) {}) != true {
		t.Fatal("overview action must be handled")
	}
	if !wm.overviewOpen() {
		t.Fatal("overview must open")
	}
	if runFKeyAction(fkOverview, wm, func(string) {}) != true || wm.overviewOpen() {
		t.Fatal("second overview action must close it")
	}
	if !runFKeyAction(fkFKeyMode, wm, func(string) {}) || !wm.fKeyForceWMRead() {
		t.Fatal("fkey-mode action must toggle the mode")
	}
	if runFKeyAction(fkeyAction("bogus"), wm, func(string) {}) {
		t.Fatal("unknown action must not be handled")
	}
}

func TestRunFKeyActionClearSessionKeepsWindows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.conf")
	t.Setenv("WM_SESSION_FILE", path)
	if err := saveSession(path, []SessionWindow{{Kind: kindShell, Path: "/tmp", Name: "shell"}}); err != nil {
		t.Fatal(err)
	}
	wm := newWM(tview.NewApplication(), tview.NewBox())
	wm.addWindow("dummy", tview.NewBox(), nil)
	var status string
	if !runFKeyAction(fkClearSession, wm, func(s string) { status = s }) {
		t.Fatal("clear-session action must be handled")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("session file must be removed: %v", err)
	}
	if !wm.hasWindows() {
		t.Fatal("clear-session must not close the open windows")
	}
	if !strings.Contains(status, "session cleared") {
		t.Fatalf("status = %q", status)
	}
}

func TestParseFKeyAction(t *testing.T) {
	cases := map[string]fkeyAction{
		"":                "",
		"none":            "",
		"PASS":            "",
		"new_shell":       fkNewShell,
		" next ":          fkNextWindow,
		"close-window":    fkCloseWindow,
		"copy":            fkCopyMode,
		"widget-window":   fkWidget,
		"save":            fkSaveSession,
		"remember":        fkSaveSession,
		"forget":          fkClearSession,
		"clear-session":   fkClearSession,
		"restore-session": fkRestoreSession,
		"windows":         fkOverview,
		"MODE":            fkFKeyMode,
	}
	for raw, want := range cases {
		got, err := parseFKeyAction(raw)
		if err != nil {
			t.Fatalf("%q: %v", raw, err)
		}
		if got != want {
			t.Fatalf("%q: got %q, want %q", raw, got, want)
		}
	}
}
