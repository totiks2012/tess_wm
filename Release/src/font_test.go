package main

import (
	"testing"

	"github.com/charmbracelet/x/vt"
)

func TestParseFontOSC(t *testing.T) {
	app, size, family, ok := parseFontOSC([]byte("777;app=arcturus_n;size=18;family=DejaVu Sans Mono"))
	if !ok || app != "arcturus_n" || size != 18 || family != "DejaVu Sans Mono" {
		t.Fatalf("parse = %q %d %q %v", app, size, family, ok)
	}

	app, size, family, ok = parseFontOSC([]byte("app=z;size=4;family=Monospace"))
	if !ok || app != "z" || size != 4 || family != "Monospace" {
		t.Fatalf("prefixless parse = %q %d %q %v", app, size, family, ok)
	}

	if _, _, _, ok := parseFontOSC([]byte("777;app=x;size=999")); ok {
		t.Fatal("out-of-range size must be rejected")
	}
	if _, _, _, ok := parseFontOSC([]byte("777;app=x;size=no")); ok {
		t.Fatal("non-numeric size must be rejected")
	}
}

func TestFontCallbackStoresRequest(t *testing.T) {
	sw := &shellWindow{emu: vt.NewSafeEmulator(40, 5)}
	sw.installFontCallback()
	if _, err := sw.emu.Write([]byte("\x1b]777;app=arcturus_n;size=16;family=Inconsolata\x07")); err != nil {
		t.Fatal(err)
	}
	app, size, family := sw.requestedFont()
	if app != "arcturus_n" || size != 16 || family != "Inconsolata" {
		t.Fatalf("requestedFont = %q %d %q", app, size, family)
	}
}

func TestSameProgram(t *testing.T) {
	if !sameProgram("/root/.local/bin/arcturus_n/arcturus_n", "arcturus_n") {
		t.Fatal("absolute path must match")
	}
	if !sameProgram("./arcturus_n", "arcturus_n") {
		t.Fatal("relative path must match")
	}
	if sameProgram("/bin/bash", "arcturus_n") {
		t.Fatal("different program must not match")
	}
	if sameProgram("", "arcturus_n") || sameProgram("/bin/bash", "") {
		t.Fatal("empty values must not match")
	}
}

func TestDefaultHostFont(t *testing.T) {
	t.Setenv("TESS_FONT_SIZE", "16")
	t.Setenv("TESS_FONT_FAMILY", "Inconsolata")
	spec := defaultHostFont()
	if spec.size != 16 || spec.family != "Inconsolata" {
		t.Fatalf("defaultHostFont = %#v", spec)
	}

	t.Setenv("TESS_FONT_SIZE", "bad")
	spec = defaultHostFont()
	if spec.size != 14 {
		t.Fatalf("fallback size = %d, want 14", spec.size)
	}
}
