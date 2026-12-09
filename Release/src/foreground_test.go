package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rivo/tview"
)

func TestParseProcStat(t *testing.T) {
	// comm may contain spaces and parentheses; fields follow the LAST ')'.
	line := "1234 (weird (comm) name) S 1 1234 1234 34816 5678 4194304 100 0 0"
	got, err := parseProcStat(line)
	if err != nil {
		t.Fatal(err)
	}
	want := procStat{PID: 1234, State: 'S', PPID: 1, PGRP: 1234, TPGID: 5678}
	if got != want {
		t.Fatalf("parseProcStat = %+v, want %+v", got, want)
	}

	for _, bad := range []string{"", "garbage", "12 ", "12 (x) S 1 2"} {
		if _, err := parseProcStat(bad); err == nil {
			t.Errorf("parseProcStat(%q) must fail", bad)
		}
	}
}

func TestPickForeground(t *testing.T) {
	argv := map[int][]string{
		100: {"bash", "/root/.local/bin/me/me", "afm"},
		101: {"/root/.local/bin/afm/afm_linux_x86_64"},
		200: {"opencode"},
		300: {"sh", "-c", "sleep 30"},
		301: {"sleep", "30"},
		400: {"bash"},
	}
	argvFor := func(pid int) []string { return argv[pid] }

	cases := []struct {
		name     string
		members  []procStat
		wantPID  int
		wantProg bool
	}{
		{
			name: "me wrapper with afm child",
			members: []procStat{
				{PID: 100, PPID: 99, PGRP: 100, TPGID: 100},
				{PID: 101, PPID: 100, PGRP: 100, TPGID: 100},
			},
			wantPID: 101, wantProg: true,
		},
		{
			name:    "single non-shell leader",
			members: []procStat{{PID: 200, PPID: 1, PGRP: 200, TPGID: 200}},
			wantPID: 200, wantProg: true,
		},
		{
			name: "sh -c wrapper with sleep child",
			members: []procStat{
				{PID: 300, PPID: 1, PGRP: 300, TPGID: 300},
				{PID: 301, PPID: 300, PGRP: 300, TPGID: 300},
			},
			wantPID: 301, wantProg: true,
		},
		{
			name:    "nested shell only",
			members: []procStat{{PID: 400, PPID: 1, PGRP: 400, TPGID: 400}},
			wantPID: 400, wantProg: false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, isProg := pickForeground(c.members, argvFor)
			if got.PID != c.wantPID || isProg != c.wantProg {
				t.Fatalf("pickForeground = (pid %d, prog %v), want (pid %d, prog %v)",
					got.PID, isProg, c.wantPID, c.wantProg)
			}
		})
	}
}

func TestIsShellProgram(t *testing.T) {
	for _, s := range []string{"bash", "/bin/bash", "-bash", "/usr/bin/zsh", "sh", "dash"} {
		if !isShellProgram(s) {
			t.Errorf("isShellProgram(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"afm", "/usr/bin/opencode", "sleep", "vim", "micro"} {
		if isShellProgram(s) {
			t.Errorf("isShellProgram(%q) = true, want false", s)
		}
	}
}

func TestIsTransientSelector(t *testing.T) {
	for _, s := range []string{"fzf", "/usr/bin/fzf", "FZF", "fzf-tmux", "sk", "fzy", "percol"} {
		if !isTransientSelector(s) {
			t.Errorf("isTransientSelector(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"bash", "afm", "opencode", "vim", "sleep"} {
		if isTransientSelector(s) {
			t.Errorf("isTransientSelector(%q) = true, want false", s)
		}
	}
}

func TestUnwrapScriptArgv(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{"me wrapper", []string{"bash", "/root/.local/bin/me/me", "int"}, []string{"/root/.local/bin/me/me", "int"}},
		{"login shell wrapper", []string{"-bash", "/tmp/x.sh"}, []string{"/tmp/x.sh"}},
		{"plain interactive shell", []string{"bash"}, nil},
		{"shell -c is not a script", []string{"sh", "-c", "sleep 30"}, nil},
		{"real program untouched", []string{"afm"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := unwrapScriptArgv(c.in)
			if len(got) != len(c.want) {
				t.Fatalf("unwrapScriptArgv(%v) = %v, want %v", c.in, got, c.want)
			}
			for i := range got {
				if got[i] != c.want[i] {
					t.Fatalf("unwrapScriptArgv(%v) = %v, want %v", c.in, got, c.want)
				}
			}
		})
	}
}

// selectorFixture creates an isolated sandbox with a real binary named `fzf`
// (a copy of tail that blocks) and an executable wrapper script named `me`
// that launches it. Nothing is written outside the sandbox and the fake fzf is
// reachable only through the wrapper's PATH.
func selectorFixture(t *testing.T) (base, mePath string) {
	t.Helper()
	tail, err := exec.LookPath("tail")
	if err != nil {
		t.Skip("tail not found")
	}
	base, err = os.MkdirTemp("/tmp/opencode", "tess-selector-")
	if err != nil {
		base = t.TempDir()
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })

	binDir := filepath.Join(base, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(tail)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "fzf"), data, 0o755); err != nil {
		t.Fatal(err)
	}

	mePath = filepath.Join(base, "me")
	script := "#!/usr/bin/env bash\nPATH=\"" + binDir + ":$PATH\"\nfzf -f /dev/null\n"
	if err := os.WriteFile(mePath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return base, mePath
}

// TestForegroundRemembersSelectorWrapper proves that a `me int`-style wrapper
// (a script that opens fzf) is remembered as the wrapper command, not as the
// selector's unreplayable argv (temp files, pipes, --bind callbacks).
func TestForegroundRemembersSelectorWrapper(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not found")
	}
	base, mePath := selectorFixture(t)

	app := tview.NewApplication()
	sw, err := newShellWindow(app, base, nil, func() bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	defer sw.close()

	if _, err := sw.ptmx.Write([]byte(mePath + " int\r")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		argv, cwd, atPrompt := sw.Foreground()
		if !atPrompt && len(argv) >= 2 && argv[0] == mePath && argv[1] == "int" {
			if cwd != base {
				t.Fatalf("wrapper cwd = %q, want %q", cwd, base)
			}
			_, _ = sw.ptmx.Write([]byte{0x03}) // stop the fixture job
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("wrapper not remembered: argv=%v cwd=%q atPrompt=%v; buffer:\n%s",
				argv, cwd, atPrompt, shellBufferText(sw))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestForegroundDirectSelectorIsNotReplayed proves that a bare `fzf` (no
// wrapper) is not saved as a program: its argv cannot be replayed, so the
// window is remembered as a plain shell in its directory.
func TestForegroundDirectSelectorIsNotReplayed(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not found")
	}
	base, _ := selectorFixture(t)

	app := tview.NewApplication()
	sw, err := newShellWindow(app, base, nil, func() bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	defer sw.close()

	cmd := "PATH=\"" + filepath.Join(base, "bin") + ":$PATH\" fzf -f /dev/null\r"
	if _, err := sw.ptmx.Write([]byte(cmd)); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		argv, _, atPrompt := sw.Foreground()
		if atPrompt {
			if len(argv) != 0 {
				t.Fatalf("at selector argv = %v, want none", argv)
			}
			_, _ = sw.ptmx.Write([]byte{0x03})
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("bare selector must be reported as a prompt: argv=%v", argv)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestForegroundAtPrompt proves that a fresh interactive shell has nothing in
// the foreground, and that its cwd is still available for a `shell` slot.
func TestForegroundAtPrompt(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not found")
	}
	app := tview.NewApplication()
	sw, err := newShellWindow(app, "", nil, func() bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	defer sw.close()

	if _, err := sw.ptmx.Write([]byte("echo WMTV_FG_READY\r")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(shellBufferText(sw), "WMTV_FG_READY") {
		if time.Now().After(deadline) {
			t.Fatalf("bash never became ready; buffer:\n%s", shellBufferText(sw))
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Wait for bash to reap the echo job and come back to the prompt.
	for {
		argv, _, atPrompt := sw.Foreground()
		if atPrompt {
			if len(argv) != 0 {
				t.Fatalf("at prompt argv = %v, want none", argv)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("shell never returned to the prompt: argv=%v", argv)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if cwd := sw.Cwd(); cwd == "" {
		t.Fatal("shell cwd must be readable via /proc")
	}
}

// TestForegroundDetectsProgram proves the whole /proc path against a real
// foreground job: bash runs `sleep` in /tmp and Foreground reports its argv and
// cwd, which is exactly what F7 stores.
func TestForegroundDetectsProgram(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not found")
	}
	if _, err := exec.LookPath("sleep"); err != nil {
		t.Skip("sleep not found")
	}
	app := tview.NewApplication()
	sw, err := newShellWindow(app, "", nil, func() bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	defer sw.close()

	if _, err := sw.ptmx.Write([]byte("cd /tmp && sleep 60\r")); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(5 * time.Second)
	var argv []string
	var cwd string
	for {
		var atPrompt bool
		argv, cwd, atPrompt = sw.Foreground()
		if !atPrompt && len(argv) > 0 && strings.HasSuffix(argv[0], "sleep") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("foreground sleep never detected: argv=%v cwd=%q atPrompt=%v; buffer:\n%s",
				argv, cwd, atPrompt, shellBufferText(sw))
		}
		time.Sleep(20 * time.Millisecond)
	}
	if cwd != "/tmp" {
		t.Fatalf("foreground cwd = %q, want /tmp", cwd)
	}

	// Stop the job so close() does not orphan it, then tear down.
	if _, err := sw.ptmx.Write([]byte{0x03}); err != nil {
		t.Fatal(err)
	}
}
