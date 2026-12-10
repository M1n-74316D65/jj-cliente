package settings_test

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/keymap"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
	"github.com/M1n-74316D65/jj-cliente/internal/views/settings"
)

func waitUntil(t *testing.T, tt *ui.Tester, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		tt.Frame()
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s; texts=%v", desc, tt.Texts())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func assertZeroUntracked(t *testing.T, tt *ui.Tester) {
	t.Helper()
	tt.Frame()
	if got := tt.Untracked(); len(got) != 0 {
		t.Fatalf("unexpected untracked signal reads: %v", got)
	}
}

func TestSettings_ZeroUntrackedAndInitialMountNoSpuriousSave(t *testing.T) {
	t.Cleanup(func() {
		i18n.SetLocale(i18n.LangEnglish)
		theme.ApplySource("system")
	})

	prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
	var changed atomic.Int32

	st := settings.NewState(settings.Options{
		Prefs: prefs,
		ValidateJJ: func(path string) (string, bool, error) {
			return "jj 0.48.0", true, nil
		},
		OnChanged: func() {
			changed.Add(1)
		},
	})

	tt := ui.NewTester(func() { settings.View(st) }, 920, 1400)
	t.Cleanup(tt.Close)

	waitUntil(t, tt, "initial settings text", func() bool {
		return tt.HasText("Settings") && tt.HasText("Detected jj: jj 0.48.0")
	})
	assertZeroUntracked(t, tt)

	if n := changed.Load(); n != 0 {
		t.Fatalf("expected 0 OnChanged calls on initial mount, got %d", n)
	}
}

func TestSettings_JJPathBrowseValidationAndPersistence(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale(i18n.LangEnglish) })

	prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
	picker := &app.FakeFilePicker{Path: "/custom/bin/jj"}
	var changed atomic.Int32

	st := settings.NewState(settings.Options{
		Prefs:      prefs,
		FilePicker: picker,
		ValidateJJ: func(path string) (string, bool, error) {
			switch path {
			case "":
				return "jj 0.48.0", true, nil
			case "/custom/bin/jj", "/opt/jj":
				return "jj 0.49.0-custom", true, nil
			default:
				return "", false, errors.New("not executable")
			}
		},
		OnChanged: func() { changed.Add(1) },
	})

	tt := ui.NewTester(func() { settings.View(st) }, 920, 1400)
	t.Cleanup(tt.Close)
	waitUntil(t, tt, "settings mounted", func() bool { return tt.HasText("Browse…") })

	// Browse triggers FakeFilePicker in goroutine -> updates JJPath & validates & saves.
	if err := tt.Click("Browse…"); err != nil {
		t.Fatalf("Click Browse: %v", err)
	}
	waitUntil(t, tt, "picked jj path validated", func() bool {
		return prefs.JJPath() == "/custom/bin/jj" && st.JJValid.Peek()
	})
	if !tt.HasText("Detected jj: jj 0.49.0-custom") {
		t.Fatalf("expected detected status in UI, got texts=%v", tt.Texts())
	}

	// Invalid path shows error and preserves prior valid path in Prefs.
	st.JJPath.Set("/nonexistent/jj")
	if ok := st.ValidateBinaryPath(); ok {
		t.Fatalf("expected ValidateBinaryPath to fail for /nonexistent/jj")
	}
	waitUntil(t, tt, "invalid jj binary error", func() bool {
		return !st.JJValid.Peek() && tt.HasText("Invalid jj binary: not executable")
	})
	if prefs.JJPath() != "/custom/bin/jj" {
		t.Fatalf("expected prior valid path preserved, got %q", prefs.JJPath())
	}

	// Clear resets override back to auto-detected PATH.
	if err := tt.Click("Auto"); err != nil {
		t.Fatalf("Click Auto: %v", err)
	}
	waitUntil(t, tt, "auto jj restored", func() bool {
		return prefs.JJPath() == "" && st.JJValid.Peek()
	})
	assertZeroUntracked(t, tt)
}

func TestSettings_ThemeLanguageDiffPresetsAndAutoSnapshot(t *testing.T) {
	t.Cleanup(func() {
		i18n.SetLocale(i18n.LangEnglish)
		theme.ApplySource("system")
	})

	prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
	var changed atomic.Int32
	st := settings.NewState(settings.Options{
		Prefs:      prefs,
		ValidateJJ: func(string) (string, bool, error) { return "jj 0.48.0", true, nil },
		OnChanged:  func() { changed.Add(1) },
	})

	tt := ui.NewTester(func() { settings.View(st) }, 920, 1800)
	t.Cleanup(tt.Close)
	waitUntil(t, tt, "English settings rendered", func() bool { return tt.HasText("Keyboard Shortcuts") })

	// Theme switch via segmented control.
	if err := tt.Click("Dark"); err != nil {
		t.Fatalf("Click Dark: %v", err)
	}
	waitUntil(t, tt, "dark theme applied", func() bool {
		return prefs.Theme() == "dark" && theme.ActiveMode() == "dark"
	})

	// Diff layout switch & context validation.
	if err := tt.Click("Split"); err != nil {
		t.Fatalf("Click Split: %v", err)
	}
	waitUntil(t, tt, "split diff persisted", func() bool { return prefs.DiffLayout() == "split" })

	st.DiffContextStr.Set("25")
	if ok := st.CommitDiffContext(); ok {
		t.Fatalf("expected out-of-range DiffContextStr=25 to fail")
	}
	waitUntil(t, tt, "context range error visible", func() bool {
		return tt.HasText("Enter an integer between 0 and 20.")
	})
	if prefs.DiffContextLines() != 3 {
		t.Fatalf("expected valid default 3 preserved, got %d", prefs.DiffContextLines())
	}

	st.DiffContextStr.Set("0")
	if ok := st.CommitDiffContext(); !ok || prefs.DiffContextLines() != 0 {
		t.Fatalf("expected 0 context lines accepted and saved, ok=%v got=%d", ok, prefs.DiffContextLines())
	}

	// Auto-snapshot toggle.
	st.AutoSnapshot.Set(false)
	waitUntil(t, tt, "autoSnapshot persisted false", func() bool { return !prefs.AutoSnapshot() })

	// Presets add / remove / reset.
	if !st.AddPreset("author(me)") {
		t.Fatalf("expected AddPreset to succeed")
	}
	waitUntil(t, tt, "new preset rendered", func() bool { return tt.HasText("author(me)") })
	if len(prefs.RevsetPresets()) != len(app.DefaultRevsetPresets())+1 {
		t.Fatalf("unexpected presets length: %v", prefs.RevsetPresets())
	}
	st.ResetPresets()
	waitUntil(t, tt, "presets reset", func() bool {
		return !tt.HasText("author(me)") && len(prefs.RevsetPresets()) == len(app.DefaultRevsetPresets())
	})

	// Live switch to Spanish updates section headings and labels.
	if err := tt.Click("Español"); err != nil {
		t.Fatalf("Click Español: %v", err)
	}
	waitUntil(t, tt, "Spanish settings rendered live", func() bool {
		return prefs.Language() == i18n.LangSpanish &&
			tt.HasText("Ajustes") &&
			tt.HasText("Atajos de teclado")
	})
	assertZeroUntracked(t, tt)
	if changed.Load() < 4 {
		t.Fatalf("expected multiple OnChanged notifications, got %d", changed.Load())
	}
}

func TestSettings_KeymapSingleKeyCaptureConflictsAndRestore(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale(i18n.LangEnglish) })

	prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
	km := keymap.DefaultMap()
	var changed atomic.Int32
	st := settings.NewState(settings.Options{
		Prefs:      prefs,
		Keymap:     km,
		ValidateJJ: func(string) (string, bool, error) { return "jj 0.48.0", true, nil },
		OnChanged:  func() { changed.Add(1) },
	})

	tt := ui.NewTester(func() { settings.View(st) }, 920, 2600)
	t.Cleanup(tt.Close)
	waitUntil(t, tt, "keymap section rendered", func() bool {
		return tt.HasText("Abandon Revision") && tt.HasText("Restore Defaults")
	})

	// Click Abandon Revision button to enter single-key capture mode.
	if err := tt.Click("Abandon Revision"); err != nil {
		t.Fatalf("Click Abandon Revision: %v", err)
	}
	waitUntil(t, tt, "capture mode active", func() bool {
		return st.SingleCapturingID.Peek() == keymap.ActionLogAbandon && tt.HasText("Press a key…")
	})

	// Reserved key rejection.
	tt.KeyPress(0, ui.KeyDown)
	waitUntil(t, tt, "reserved key error displayed", func() bool {
		return tt.HasText("Navigation keys")
	})
	if got := km.Single(keymap.ActionLogAbandon); got != (keymap.SingleKey{Key: ui.KeyA}) {
		t.Fatalf("expected original binding 'a' kept after reserved key, got %+v", got)
	}

	// Conflicting key rejection ('j' belongs to Move Selection Down).
	tt.KeyPress(0, ui.KeyJ)
	waitUntil(t, tt, "conflict error displayed", func() bool {
		return tt.HasText("J conflicts with Move Selection Down")
	})

	// Valid non-conflicting key ('q') binds and persists.
	tt.KeyPress(0, ui.KeyQ)
	waitUntil(t, tt, "q bound and persisted", func() bool {
		return st.SingleCapturingID.Peek() == "" &&
			km.Single(keymap.ActionLogAbandon) == (keymap.SingleKey{Key: ui.KeyQ}) &&
			prefs.Keymap()[keymap.ActionLogAbandon] == "q"
	})

	// Global modified binding persistence and conflict check.
	st.GlobalShortcuts[keymap.ActionGlobalFetch].Set(ui.KeyShortcut{Mods: ui.Cmd | ui.Alt, Key: ui.KeyF})
	waitUntil(t, tt, "global fetch binding persisted", func() bool {
		return prefs.Keymap()[keymap.ActionGlobalFetch] != ""
	})

	prevUndo := km.Global(keymap.ActionGlobalUndo)
	st.GlobalShortcuts[keymap.ActionGlobalUndo].Set(ui.KeyShortcut{Mods: ui.Cmd | ui.Alt, Key: ui.KeyF})
	waitUntil(t, tt, "global conflict error displayed and reverted", func() bool {
		return km.Global(keymap.ActionGlobalUndo) == prevUndo &&
			tt.HasText("conflicts with Git Fetch")
	})

	// Clear single-key action via button.
	if err := tt.Click("Clear Abandon Revision"); err != nil {
		t.Fatalf("Click Clear Abandon Revision: %v", err)
	}
	waitUntil(t, tt, "Abandon Revision unbound", func() bool {
		return km.Single(keymap.ActionLogAbandon).IsZero() && tt.HasText("Unbound")
	})

	// Restore Defaults resets all global and single-key bindings.
	if err := tt.Click("Restore Defaults"); err != nil {
		t.Fatalf("Click Restore Defaults: %v", err)
	}
	waitUntil(t, tt, "defaults restored", func() bool {
		return km.Single(keymap.ActionLogAbandon) == (keymap.SingleKey{Key: ui.KeyA}) &&
			km.Global(keymap.ActionGlobalFetch).IsZero() &&
			len(prefs.Keymap()) == 0
	})
	assertZeroUntracked(t, tt)
}
