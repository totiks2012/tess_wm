package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// procStat is the slice of /proc/<pid>/stat fields needed to find the
// foreground job of a shell's controlling terminal. Field numbering follows
// proc(5): 1 pid, 2 comm, 3 state, 4 ppid, 5 pgrp, 6 session, 7 tty_nr,
// 8 tpgid.
type procStat struct {
	PID   int
	State byte
	PPID  int
	PGRP  int
	TPGID int
}

// parseProcStat parses one /proc/<pid>/stat line. The comm field may contain
// spaces and parentheses, so fields are read after the LAST ')'.
func parseProcStat(s string) (procStat, error) {
	open := strings.IndexByte(s, '(')
	closing := strings.LastIndexByte(s, ')')
	if open <= 0 || closing < open+1 {
		return procStat{}, fmt.Errorf("malformed stat: %q", s)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(s[:open]))
	if err != nil {
		return procStat{}, fmt.Errorf("stat pid: %w", err)
	}
	fields := strings.Fields(s[closing+1:])
	if len(fields) < 6 || len(fields[0]) == 0 {
		return procStat{}, fmt.Errorf("short stat: %q", s)
	}
	ppid, err := strconv.Atoi(fields[1])
	if err != nil {
		return procStat{}, fmt.Errorf("stat ppid: %w", err)
	}
	pgrp, err := strconv.Atoi(fields[2])
	if err != nil {
		return procStat{}, fmt.Errorf("stat pgrp: %w", err)
	}
	tpgid, err := strconv.Atoi(fields[5])
	if err != nil {
		return procStat{}, fmt.Errorf("stat tpgid: %w", err)
	}
	return procStat{
		PID:   pid,
		State: fields[0][0],
		PPID:  ppid,
		PGRP:  pgrp,
		TPGID: tpgid,
	}, nil
}

func readProcStat(pid int) (procStat, error) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return procStat{}, err
	}
	return parseProcStat(string(data))
}

// procCmdline returns a process's argv (NUL-separated /proc/<pid>/cmdline).
func procCmdline(pid int) []string {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil || len(data) == 0 {
		return nil
	}
	parts := strings.Split(string(data), "\x00")
	for len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

// isShellProgram reports whether argv[0] is a shell, so a foreground job that
// is really another shell can be treated like a prompt (save as `shell`).
func isShellProgram(arg0 string) bool {
	name := strings.ToLower(filepath.Base(arg0))
	name = strings.TrimPrefix(name, "-") // login shell: -bash
	switch name {
	case "bash", "sh", "dash", "zsh", "fish", "ksh", "ksh93", "mksh",
		"tcsh", "csh", "ash", "busybox":
		return true
	}
	return false
}

// isTransientSelector reports whether argv[0] is an interactive selection UI
// (fzf and friends). Such a program's /proc argv carries pipes, temporary
// files and --bind callbacks, so replaying it from a saved session is
// meaningless. When one owns the foreground, the useful thing to remember is
// the wrapper that launched it (e.g. `me int`), not the selector itself.
func isTransientSelector(arg0 string) bool {
	name := strings.ToLower(filepath.Base(arg0))
	name = strings.TrimPrefix(name, "-")
	switch name {
	case "fzf", "fzf-tmux", "fzy", "sk", "sk-tmux", "percol":
		return true
	}
	return false
}

// unwrapScriptArgv turns the kernel's interpreter argv for an executable
// script (`bash /path/script arg...`) back into the command the user actually
// ran (`/path/script arg...`). It returns nil when argv is not an interpreter
// invocation of a script (plain `bash`, nested shell, `bash -c '...'`).
func unwrapScriptArgv(argv []string) []string {
	if len(argv) < 2 || !isShellProgram(argv[0]) {
		return nil
	}
	if strings.HasPrefix(argv[1], "-") {
		return nil
	}
	return argv[1:]
}

// selectorInGroup returns a foreground process that is an interactive
// selector (fzf). When one is present, the session should fall back to the
// wrapper command that launched it.
func selectorInGroup(members []procStat, argvFor func(int) []string) (procStat, bool) {
	for _, m := range members {
		argv := argvFor(m.PID)
		if len(argv) > 0 && isTransientSelector(argv[0]) {
			return m, true
		}
	}
	return procStat{}, false
}

// wrapperScriptAbove walks the /proc parent chain from the selector up towards
// the pty shell and returns the outermost script invocation — the command the
// user typed, e.g. `me int`. If the selector was started directly (no wrapper
// script), it returns false and the caller saves a plain shell slot instead.
func wrapperScriptAbove(selectorPID, shellPID int, argvFor func(int) []string) (int, []string, bool) {
	pid := selectorPID
	bestPID := 0
	var best []string
	for step := 0; step < 64; step++ {
		st, err := readProcStat(pid)
		if err != nil {
			break
		}
		parent := st.PPID
		if parent <= 1 || parent == pid || parent == shellPID {
			break
		}
		if argv := argvFor(parent); len(argv) > 0 {
			if script := unwrapScriptArgv(argv); script != nil && !isTransientSelector(script[0]) {
				bestPID, best = parent, script
			}
		}
		pid = parent
	}
	return bestPID, best, best != nil
}

// pickForeground chooses the program that represents a foreground process
// group. Wrappers such as `me afm` (bash -> afm) or `sh -c '...'` put several
// processes in one pgrp, so prefer a non-shell member: first a direct child of
// the group leader (the actual program), then the leader, then any non-shell.
// The second result is false when the choice is a shell (i.e. effectively a
// prompt).
func pickForeground(members []procStat, argvFor func(int) []string) (procStat, bool) {
	if len(members) == 0 {
		return procStat{}, false
	}
	leader := members[0]
	for _, m := range members {
		if m.PID == m.PGRP {
			leader = m
			break
		}
	}
	nonShell := func(m procStat) bool {
		argv := argvFor(m.PID)
		return len(argv) > 0 && !isShellProgram(argv[0])
	}
	// 1. A non-shell direct child of the group leader: the real program
	//    behind a wrapper such as `me afm` or `sh -c '...'`.
	for _, m := range members {
		if m.PPID == leader.PID && m.PID != leader.PID && nonShell(m) {
			return m, true
		}
	}
	// 2. The leader itself when it is not a shell (opencode, vim, afm...).
	if nonShell(leader) {
		return leader, true
	}
	// 3. Any other non-shell member.
	for _, m := range members {
		if nonShell(m) {
			return m, true
		}
	}
	// 4. Only shells in the group: treat as a prompt (nested shell included).
	return leader, false
}

// foregroundJob inspects a shell's controlling terminal and returns the
// foreground program's argv and cwd. atPrompt is true when the shell itself
// (or a nested shell) is in the foreground, or when the information is
// unavailable.
func foregroundJob(shellPID int) (argv []string, cwd string, atPrompt bool) {
	// A program window (restored `prog` slot) or a shell that replaced itself
	// with `exec` has the program as the pty's direct child, so it is the
	// session leader and tpgid == pgrp. Report it as a program, not a prompt.
	if own := procCmdline(shellPID); len(own) > 0 && !isShellProgram(own[0]) {
		cwd, _ = os.Readlink(fmt.Sprintf("/proc/%d/cwd", shellPID))
		return own, cwd, false
	}
	st, err := readProcStat(shellPID)
	if err != nil {
		return nil, "", true
	}
	if st.TPGID > 0 && st.TPGID != st.PGRP {
		if argv, cwd, ok := foregroundMembers(shellPID, st.TPGID); ok {
			return argv, cwd, false
		}
	}
	// No terminal-owning foreground job. That is either a genuine prompt or a
	// synchronous command substitution (`_x=$(command me int)`, as the me
	// shell function does): bash keeps command substitutions in the shell's
	// own process group, so tpgid == pgrp and only a descendant walk can find
	// the running selector. Remember the wrapper the user typed.
	if pid, cmd, ok := descendantSelectorWrapper(shellPID); ok {
		cwd, _ = os.Readlink(fmt.Sprintf("/proc/%d/cwd", pid))
		return cmd, cwd, false
	}
	return nil, "", true
}

// foregroundMembers resolves the program of a normal foreground process group
// (tpgid != pgrp). ok is false when the group contains nothing restorable (a
// prompt, a nested shell, or a bare selector with no wrapper).
func foregroundMembers(shellPID, pgid int) (argv []string, cwd string, ok bool) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, "", false
	}
	var members []procStat
	for _, ent := range entries {
		pid, err := strconv.Atoi(ent.Name())
		if err != nil {
			continue
		}
		mst, err := readProcStat(pid)
		if err != nil || mst.PGRP != pgid {
			continue
		}
		if mst.State == 'Z' || mst.State == 'X' {
			continue
		}
		members = append(members, mst)
	}
	if len(members) == 0 {
		return nil, "", false
	}
	// A wrapper script (me/…) that launched an interactive selector (fzf) is
	// what the user wants restored: the selector's own argv cannot be replayed.
	// Save the wrapper command (`me int`) instead of fzf.
	if sel, found := selectorInGroup(members, procCmdline); found {
		if pid, cmd, found := wrapperScriptAbove(sel.PID, shellPID, procCmdline); found {
			cwd, _ = os.Readlink(fmt.Sprintf("/proc/%d/cwd", pid))
			return cmd, cwd, true
		}
	}
	pick, isProg := pickForeground(members, procCmdline)
	argv = procCmdline(pick.PID)
	if len(argv) == 0 {
		return nil, "", false
	}
	if isProg && isTransientSelector(argv[0]) {
		// Only a selector in the foreground (no wrapper to remember): nothing
		// is replayable, so save a plain shell in the current directory.
		return nil, "", false
	}
	cwd, _ = os.Readlink(fmt.Sprintf("/proc/%d/cwd", pick.PID))
	return argv, cwd, isProg
}

// childPIDs lists the direct children of pid. /proc/<pid>/task/<pid>/children
// is exact and cheap; older kernels fall back to a full /proc scan.
func childPIDs(pid int) []int {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/task/%d/children", pid, pid))
	if err != nil {
		data, err = os.ReadFile(fmt.Sprintf("/proc/%d/children", pid))
	}
	if err != nil {
		return childrenByScan(pid)
	}
	fields := strings.Fields(string(data))
	out := make([]int, 0, len(fields))
	for _, f := range fields {
		if n, err := strconv.Atoi(f); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// childrenByScan is the /proc/<pid>/children fallback: scan every process's
// PPID. Used only on kernels without the children file.
func childrenByScan(pid int) []int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var out []int
	for _, ent := range entries {
		n, err := strconv.Atoi(ent.Name())
		if err != nil {
			continue
		}
		if st, err := readProcStat(n); err == nil && st.PPID == pid {
			out = append(out, n)
		}
	}
	return out
}

// descendantSelectorWrapper walks the shell's process descendants looking for
// a running interactive selector (fzf) and returns the outermost wrapper
// script above it, i.e. the command the user typed (`me int`). It covers the
// command-substitution case where tpgid never leaves the shell's process
// group. The walk is breadth-first and bounded.
func descendantSelectorWrapper(shellPID int) (int, []string, bool) {
	queue := childPIDs(shellPID)
	seen := make(map[int]bool)
	for steps := 0; steps < 4096 && len(queue) > 0; steps++ {
		pid := queue[0]
		queue = queue[1:]
		if seen[pid] {
			continue
		}
		seen[pid] = true
		if argv := procCmdline(pid); len(argv) > 0 && isTransientSelector(argv[0]) {
			if wpid, cmd, ok := wrapperScriptAbove(pid, shellPID, procCmdline); ok {
				return wpid, cmd, true
			}
			return 0, nil, false
		}
		queue = append(queue, childPIDs(pid)...)
	}
	return 0, nil, false
}

// Foreground reports the program currently in the foreground of this window's
// pty: its argv and working directory. atPrompt is true when the shell itself
// is waiting (nothing to restore but a shell in the saved directory).
func (w *shellWindow) Foreground() (argv []string, cwd string, atPrompt bool) {
	if w == nil || w.cmd == nil || w.cmd.Process == nil {
		return nil, "", true
	}
	return foregroundJob(w.cmd.Process.Pid)
}
