package main

import (
	"fmt"
	"image/color"
	"os"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/gdamore/tcell/v2"
)

// ansiColorNames maps ANSI palette indices to config variable suffixes.
var ansiColorNames = [16]string{
	"BLACK", "RED", "GREEN", "YELLOW",
	"BLUE", "MAGENTA", "CYAN", "WHITE",
	"BRIGHT_BLACK", "BRIGHT_RED", "BRIGHT_GREEN", "BRIGHT_YELLOW",
	"BRIGHT_BLUE", "BRIGHT_MAGENTA", "BRIGHT_CYAN", "BRIGHT_WHITE",
}

// emulatorPalette carries optional overrides for the 16 ANSI colors and the
// bold-as-bright rule used when rendering shell windows.
type emulatorPalette struct {
	colors     [16]color.Color
	boldBright bool
}

// tessUIStyle is the palette loaded in main() and used by every shell window.
var tessUIStyle emulatorPalette

// loadEmulatorPalette reads TESS_COLOR_* and TESS_BOLD_BRIGHT. Precedence:
// environment variable > l_tess_wm.conf > built-in default (bold is bright).
func loadEmulatorPalette(path string) (emulatorPalette, error) {
	style := emulatorPalette{boldBright: true}
	fileValues, err := loadShellConfig(path)
	if err != nil {
		return style, err
	}
	get := func(name string) (string, bool) {
		if raw, present := os.LookupEnv(name); present {
			if value := strings.TrimSpace(raw); value != "" {
				return value, true
			}
		}
		raw, present := fileValues[name]
		return strings.TrimSpace(raw), present
	}
	for index, name := range ansiColorNames {
		raw, present := get("TESS_COLOR_" + name)
		if !present || raw == "" {
			continue
		}
		value, err := parsePaletteColor(raw)
		if err != nil {
			return style, fmt.Errorf("TESS_COLOR_%s=%q: %w", name, raw, err)
		}
		style.colors[index] = value
	}
	if raw, present := get("TESS_BOLD_BRIGHT"); present && raw != "" {
		value, err := parseToggle(raw)
		if err != nil {
			return style, fmt.Errorf("TESS_BOLD_BRIGHT=%q: %w", raw, err)
		}
		style.boldBright = value
	}
	return style, nil
}

// parsePaletteColor accepts "#rrggbb" or a W3C color name.
func parsePaletteColor(raw string) (color.Color, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return nil, fmt.Errorf("пустой цвет")
	}
	c := tcell.GetColor(value)
	if !c.Valid() {
		return nil, fmt.Errorf("ожидается #rrggbb или имя цвета")
	}
	r, g, b := c.RGB()
	return color.RGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: 0xff}, nil
}

// parseToggle accepts the usual on/off spellings used in shell configs.
func parseToggle(raw string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true, nil
	case "0", "false", "no", "off":
		return false, nil
	}
	return false, fmt.Errorf("ожидается 1/0, true/false, yes/no или on/off")
}

// resolveAnsiColor applies the bold-as-bright rule and the configured palette
// override. True-color values pass through unchanged.
func resolveAnsiColor(c color.Color, bold bool) color.Color {
	basic, ok := c.(ansi.BasicColor)
	if !ok {
		return c
	}
	index := int(basic)
	if bold && tessUIStyle.boldBright && index < 8 {
		index += 8
	}
	if override := tessUIStyle.colors[index]; override != nil {
		return override
	}
	return ansi.BasicColor(index) //nolint:gosec
}
