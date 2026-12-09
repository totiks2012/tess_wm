package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

const baseText = "Основное приложение.\n\n" +
	"F-клавиши — команды WM (текущие бинды ниже); Alt+Fn — всегда команда WM.\n" +
	"copy mode: стрелки/hjkl — курсор, Space — выделять, Enter — копировать, Esc/q — выход\n" +
	"ЛКМ-драг по тексту — выделить (история тоже), отпустить — в буфер; ЛКМ-клик — снять выделение\n" +
	"Если программа включила mouse tracking, клики уходят в неё; Shift+драг — выделение текста tess\n" +
	"PgUp/PgDn (Shift — тоже), Alt+k/j, колесо мыши (GUI) — прокрутка истории shell-окна\n" +
	"Ctrl+Insert — копировать выделенное (после copy mode) · Shift+Insert — вставить из буфера · средняя кнопка мыши — вставить PRIMARY\n" +
	"Режим F-клавиш (F12): auto — в полноэкранной программе Fn уходят внутрь, на промпте — команды WM; WM — всегда команды WM.\n" +
	"Индикатор справа вверху: ■■ зелёный — Fn у WM, □□ — Fn у программы окна. Alt+Fn — всегда WM.\n" +
	"Сессия помнит программу на переднем плане (argv + каталог) и восстанавливает её best-effort; состояние внутри программы не сохраняется"

// wmFKeyPassThrough reports whether an F-key must be handed to the focused
// shell instead of being consumed as a WM command. This happens only while a
// full-screen TUI (top/htop/mc/vim/less) is running inside the window — its
// alt-screen state is on. At a plain prompt or during ordinary output the
// F-keys belong to the WM. Alt+Fn is always the WM escape hatch.
func wmFKeyPassThrough(e *tcell.EventKey, shellInFullscreen bool) bool {
	return shellInFullscreen && e.Modifiers()&tcell.ModAlt == 0 &&
		e.Key() >= tcell.KeyF1 && e.Key() <= tcell.KeyF12
}

// summarizeSession renders a compact "2 shell, 1 afm" label for status lines.
func summarizeSession(wins []SessionWindow) string {
	if len(wins) == 0 {
		return "empty"
	}
	counts := make(map[string]int)
	order := make([]string, 0, len(wins))
	for _, w := range wins {
		label := w.Kind
		if w.Kind == kindProg {
			label = describeSessionWindow(w)
		}
		if counts[label] == 0 {
			order = append(order, label)
		}
		counts[label]++
	}
	parts := make([]string, 0, len(order))
	for _, label := range order {
		if counts[label] > 1 {
			parts = append(parts, fmt.Sprintf("%d×%s", counts[label], label))
		} else {
			parts = append(parts, label)
		}
	}
	return strings.Join(parts, ", ")
}

// fallbackNote reports program slots that were restored as plain shells.
func fallbackNote(n int) string {
	if n <= 0 {
		return ""
	}
	return fmt.Sprintf(" (%d program(s) → shell)", n)
}

func main() {
	bindings, err := loadFKeyBindings()
	if err != nil {
		fmt.Fprintln(os.Stderr, "tess_wm:", err)
		os.Exit(1)
	}
	style, err := loadEmulatorPalette(tessConfigPath())
	if err != nil {
		fmt.Fprintln(os.Stderr, "tess_wm:", err)
		os.Exit(1)
	}
	tessUIStyle = style

	app := tview.NewApplication()
	// Terminal-native paste (Ctrl+Shift+V / right-click) arrives as bracketed
	// paste. With paste enabled tview collects it into one block and hands it to
	// the focused primitive's PasteHandler instead of a char-by-char key stream.
	app.EnablePaste(true)

	// Mouse only on a GUI terminal: in a pure Linux TTY the mouse would produce
	// garbage escape sequences and has no place (scrollback is reached via
	// Shift+PgUp / Alt+k). The detection is deterministic (env + /proc fd0);
	// tcell's EnableMouse is additionally a no-op when the TERM has no mouse
	// capability, so this is belt-and-suspenders.
	if isGUITerminal() && termSupportsMouse() {
		app.EnableMouse(true)
	}

	base := tview.NewTextView().SetText(baseText)
	base.SetBorder(true).SetTitle(" tess_wm (scrollback-шлифовка 2026-10) ")

	helpText := baseText + "\n\nF-бинды: " + fkeyHelp(bindings)
	base.SetText(helpText)

	setStatus := func(s string) {
		base.SetText(helpText + "\n\n" + s)
	}

	wm := newWM(app, base)
	app.SetRoot(wm, true)

	// Auto-restore the saved session on start (so `me tess_wm` raises the last workspace).
	if wins, err := loadSession(sessionFilePath()); err == nil && len(wins) > 0 {
		fb := wm.restore(wins)
		setStatus(fmt.Sprintf("restored: %d window(s) from %s%s", len(wins), sessionFilePath(), fallbackNote(fb)))
	}

	// Apply the active window's requested font (OSC 777) to the host alacritty.
	// Since tess draws only the active window, this behaves like a per-window
	// font; the host terminal itself always has one grid and one font.
	go func() {
		ticker := time.NewTicker(200 * time.Millisecond)
		defer ticker.Stop()
		for range ticker.C {
			wm.syncActiveFont()
		}
	}()

	app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() >= tcell.KeyF1 && event.Key() <= tcell.KeyF12 {
			action, bound := bindings[event.Key()]
			if !bound {
				return event
			}
			// F12 (тумблер) всегда принадлежит WM. В остальных случаях в
			// auto-режиме полноэкранная программа внутри окна получает Fn,
			// а WM-команда доступна по Alt+Fn или после переключения F12.
			if event.Key() != tcell.KeyF12 && wm.shouldPassFKey(event) {
				return event
			}
			if runFKeyAction(action, wm, setStatus) {
				return nil
			}
			return event
		}
		switch event.Key() {
		case tcell.KeyCtrlC:
			if !wm.hasWindows() {
				app.Stop()
				return nil
			}
			// A window is open: forward Ctrl-C to it. Return a copy so it is not
			// pointer-equal to the original event (tview stops the app on the
			// original Ctrl-C event).
			e := *event
			return &e
		}
		return event
	})

	if err := app.Run(); err != nil {
		// Run() already tore the screen down on failure; calling Stop() again
		// would panic on an uninitialized tcell screen (close of nil channel).
		wm.closeAll()
		os.Exit(1)
	}
	wm.closeAll()
	os.Exit(0)
}
