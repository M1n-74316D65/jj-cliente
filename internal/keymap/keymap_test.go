package keymap_test

import (
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/keymap"
)

func TestKeymap_DefaultsSerializationAndOverrides(t *testing.T) {
	m := keymap.DefaultMap()

	if sc := m.Global(keymap.ActionGlobalPalette); sc.Mods != ui.Cmd || sc.Key != ui.KeyK {
		t.Fatalf("default palette = %+v, want Cmd+K", sc)
	}
	if !m.MatchSingle(keymap.ActionLogDown, ui.KeyEvent{Key: ui.KeyJ}) {
		t.Fatal("expected j to match log.down by default")
	}
	if !m.MatchSingle(keymap.ActionLogRebase, ui.KeyEvent{Key: ui.KeyR, Mods: ui.Shift}) {
		t.Fatal("expected Shift+R to match log.rebase by default")
	}
	if m.MatchSingle(keymap.ActionLogRebase, ui.KeyEvent{Key: ui.KeyR}) {
		t.Fatal("unshifted r must not match Shift+R log.rebase")
	}

	if err := m.SetGlobal(keymap.ActionGlobalRefresh, ui.KeyShortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyR}); err != nil {
		t.Fatalf("SetGlobal: %v", err)
	}
	if err := m.SetSingle(keymap.ActionLogDown, keymap.SingleKey{Key: ui.KeyH}); err != nil {
		t.Fatalf("SetSingle: %v", err)
	}
	if err := m.SetGlobal(keymap.ActionGlobalOpenRepo, ui.KeyShortcut{}); err != nil {
		t.Fatalf("clearing binding failed: %v", err)
	}

	overrides := m.Overrides()
	if overrides[keymap.ActionGlobalOpenRepo] != "" {
		t.Fatalf("expected cleared global action in overrides, got %q", overrides[keymap.ActionGlobalOpenRepo])
	}
	if _, ok := overrides[keymap.ActionGlobalOpenRepo]; !ok {
		t.Fatal("expected cleared global action key present in overrides")
	}
	if overrides[keymap.ActionLogDown] != "h" {
		t.Fatalf("log.down override = %q, want h", overrides[keymap.ActionLogDown])
	}

	restored := keymap.FromOverrides(overrides)
	if !restored.Global(keymap.ActionGlobalOpenRepo).IsZero() {
		t.Fatalf("expected cleared action after round-trip, got %+v", restored.Global(keymap.ActionGlobalOpenRepo))
	}
	if !restored.MatchSingle(keymap.ActionLogDown, ui.KeyEvent{Key: ui.KeyH}) {
		t.Fatal("expected round-tripped h for log.down")
	}
	if sc := restored.Global(keymap.ActionGlobalRefresh); sc.Mods != ui.Cmd|ui.Shift || sc.Key != ui.KeyR {
		t.Fatalf("restored global.refresh = %+v", sc)
	}

	restored.ResetDefaults()
	if len(restored.Overrides()) != 0 {
		t.Fatalf("expected empty overrides after ResetDefaults, got %v", restored.Overrides())
	}
}

func TestKeymap_ConflictAndReservedKeyValidation(t *testing.T) {
	m := keymap.DefaultMap()

	// Conflicting global shortcut (Cmd+R already assigned to global.refresh).
	err := m.SetGlobal(keymap.ActionGlobalFetch, ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyR})
	var cErr *keymap.ConflictError
	if !errors.As(err, &cErr) || cErr.ConflictActionID != keymap.ActionGlobalRefresh {
		t.Fatalf("expected ConflictError against global.refresh, got %v", err)
	}

	// Conflicting single-key shortcut (k already assigned to log.up).
	err = m.SetSingle(keymap.ActionLogDown, keymap.SingleKey{Key: ui.KeyK})
	if !errors.As(err, &cErr) || cErr.ConflictActionID != keymap.ActionLogUp {
		t.Fatalf("expected ConflictError against log.up, got %v", err)
	}

	// Reserved navigation key and modified event rejection for single-key capture.
	if _, err := keymap.SingleKeyFromEvent(ui.KeyEvent{Key: ui.KeyDown}); err == nil {
		t.Fatal("expected reserved KeyDown to be rejected")
	}
	if _, err := keymap.SingleKeyFromEvent(ui.KeyEvent{Key: ui.KeyEnter}); err == nil {
		t.Fatal("expected reserved KeyEnter to be rejected")
	}
	if _, err := keymap.SingleKeyFromEvent(ui.KeyEvent{Key: ui.KeyJ, Mods: ui.Cmd}); err == nil {
		t.Fatal("expected Cmd+J to be rejected for single-key binding")
	}
	if _, err := keymap.ParseSingleKey("Up"); err == nil {
		t.Fatal("expected ParseSingleKey(Up) to fail")
	}
}
