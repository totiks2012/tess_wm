package main

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/vt"
	"github.com/gdamore/tcell/v2"
)

func setTestPalette(t *testing.T, style emulatorPalette) {
	t.Helper()
	old := tessUIStyle
	tessUIStyle = style
	t.Cleanup(func() { tessUIStyle = old })
}

func rgbOf(t *testing.T, c tcell.Color) (int32, int32, int32) {
	t.Helper()
	r, g, b := c.RGB()
	if r < 0 || g < 0 || b < 0 {
		t.Fatalf("color %v has no RGB", c)
	}
	return r, g, b
}

// Bold + a basic color must become the bright variant when enabled.
func TestBoldBright(t *testing.T) {
	setTestPalette(t, emulatorPalette{boldBright: true})
	st := toTcellStyle(uv.Style{Fg: ansi.Green, Attrs: uv.AttrBold})
	fg, _, _ := st.Decompose()
	if r, g, b := rgbOf(t, fg); r != 0 || g != 0xff || b != 0 {
		t.Fatalf("bold green = #%02x%02x%02x, want #00ff00", r, g, b)
	}
}

// With the rule disabled, bold keeps the dark basic color.
func TestBoldBrightDisabled(t *testing.T) {
	setTestPalette(t, emulatorPalette{boldBright: false})
	st := toTcellStyle(uv.Style{Fg: ansi.Green, Attrs: uv.AttrBold})
	fg, _, _ := st.Decompose()
	if r, g, b := rgbOf(t, fg); r != 0 || g != 0x80 || b != 0 {
		t.Fatalf("bold green = #%02x%02x%02x, want #008000", r, g, b)
	}
}

// A configured bright color replaces the built-in palette entry.
func TestPaletteOverrideRendersPrompt(t *testing.T) {
	style := emulatorPalette{boldBright: true}
	style.colors[10] = color.RGBA{R: 0x8a, G: 0xe2, B: 0x34, A: 0xff}
	style.colors[12] = color.RGBA{R: 0x72, G: 0x9f, B: 0xcf, A: 0xff}
	setTestPalette(t, style)

	emu := vt.NewEmulator(40, 2)
	if _, err := emu.Write([]byte("\x1b[01;32mroot@live\x1b[0m:\x1b[01;34m~/bin\x1b[0m# ")); err != nil {
		t.Fatal(err)
	}
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	sim.SetSize(40, 2)
	emu.Draw(&uvAdapter{screen: sim}, image.Rect(0, 0, 40, 2))
	sim.Show()

	_, userStyle := cellAt(t, sim, 0, 0)
	fg, _, _ := userStyle.Decompose()
	if r, g, b := rgbOf(t, fg); r != 0x8a || g != 0xe2 || b != 0x34 {
		t.Fatalf("root@live = #%02x%02x%02x, want #8ae234", r, g, b)
	}

	// Column 10 is '~' (the path uses the bright blue override).
	_, pathStyle := cellAt(t, sim, 10, 0)
	fg, _, _ = pathStyle.Decompose()
	if r, g, b := rgbOf(t, fg); r != 0x72 || g != 0x9f || b != 0xcf {
		t.Fatalf("path = #%02x%02x%02x, want #729fcf", r, g, b)
	}
}

func TestLoadEmulatorPalette(t *testing.T) {
	for _, name := range ansiColorNames {
		t.Setenv("TESS_COLOR_"+name, "")
	}
	t.Setenv("TESS_BOLD_BRIGHT", "")
	t.Setenv("TESS_COLOR_GREEN", "#010203")

	path := filepath.Join(t.TempDir(), "l_tess_wm.conf")
	content := strings.Join([]string{
		"# comment",
		`export TESS_COLOR_GREEN="#111213"`,
		`TESS_COLOR_BRIGHT_BLUE='#445566'`,
		`TESS_COLOR_BRIGHT_GREEN="#8ae234" # prompt user@host`,
		`TESS_BOLD_BRIGHT="0"`,
		`TESS_BIND_F2="save-session"`,
	}, "\n")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	style, err := loadEmulatorPalette(path)
	if err != nil {
		t.Fatal(err)
	}
	if style.boldBright {
		t.Fatal("TESS_BOLD_BRIGHT=0 was ignored")
	}
	if got := style.colors[2]; got == nil || got != (color.RGBA{R: 0x01, G: 0x02, B: 0x03, A: 0xff}) {
		t.Fatalf("green = %#v, want env override #010203", got)
	}
	if got := style.colors[12]; got == nil || got != (color.RGBA{R: 0x44, G: 0x55, B: 0x66, A: 0xff}) {
		t.Fatalf("bright blue = %#v, want #445566", got)
	}
	if got := style.colors[10]; got == nil || got != (color.RGBA{R: 0x8a, G: 0xe2, B: 0x34, A: 0xff}) {
		t.Fatalf("bright green = %#v, want #8ae234", got)
	}
}

func TestLoadEmulatorPaletteErrors(t *testing.T) {
	for _, name := range ansiColorNames {
		t.Setenv("TESS_COLOR_"+name, "")
	}
	t.Setenv("TESS_BOLD_BRIGHT", "")
	t.Setenv("TESS_COLOR_RED", "not-a-color")

	path := filepath.Join(t.TempDir(), "l_tess_wm.conf")
	if _, err := loadEmulatorPalette(path); err == nil {
		t.Fatal("invalid TESS_COLOR_RED must be an error")
	}
	t.Setenv("TESS_COLOR_RED", "")
	t.Setenv("TESS_BOLD_BRIGHT", "maybe")
	if _, err := loadEmulatorPalette(path); err == nil {
		t.Fatal("invalid TESS_BOLD_BRIGHT must be an error")
	}
}
