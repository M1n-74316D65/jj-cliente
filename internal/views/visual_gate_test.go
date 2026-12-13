package views_test

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
	"github.com/M1n-74316D65/jj-cliente/internal/views/settings"
	"github.com/M1n-74316D65/jj-cliente/internal/views/start"
)

func saveCaptureIfRequested(t *testing.T, tt *ui.Tester, filename string) {
	t.Helper()
	outDir := os.Getenv("JJ_CLIENTE_VISUAL_OUT")
	if outDir == "" {
		return
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir visual out: %v", err)
	}
	f, err := os.Create(filepath.Join(outDir, filename))
	if err != nil {
		t.Fatalf("create %s: %v", filename, err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatalf("encode %s: %v", filename, err)
	}
}

func TestVisualGate_StartScreenLightAndDark(t *testing.T) {
	ui.TakeTurn(t)
	i18n.SetLocale("en")

	for _, tc := range []struct {
		name string
		dark bool
		file string
	}{
		{name: "light", dark: false, file: "start-light-960x640.png"},
		{name: "dark", dark: true, file: "start-dark-960x640.png"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := start.NewModel(
				"jj 0.48.0",
				true,
				[]string{
					"/Users/demo/Developer/jj-cliente",
					"/Users/demo/Developer/mygo-app",
					"/Users/demo/Developer/compiler-workbench",
				},
				nil,
			)
			m.OnRemoveRecent = func(string) {}
			m.OnOpenSettings = func() {}

			tt := ui.NewTesterWith(func() {
				theme.Root(func() {
					start.View(m)
				})
			}, 960, 640, ui.TesterOptions{Dark: tc.dark})
			tt.Frame()

			if got := tt.Untracked(); len(got) > 0 {
				t.Fatalf("unexpected untracked signal reads: %v", got)
			}
			if got := tt.OwnedWrites(); len(got) > 0 {
				t.Fatalf("unexpected owned writes: %v", got)
			}
			if got := tt.StaticEffects(); len(got) > 0 {
				t.Fatalf("unexpected static effects: %v", got)
			}
			if !tt.HasText("jj-cliente") || !tt.HasText("jj 0.48.0") || !tt.HasText("compiler-workbench") {
				t.Fatalf("expected start screen header, status pill, and recent repo entries")
			}
			openBox, ok := tt.Find("Open Repository…")
			if !ok || openBox.W <= 0 || openBox.X+openBox.W > 960 {
				t.Fatalf("expected Open Repository button inside 960px viewport, got %+v", openBox)
			}
			saveCaptureIfRequested(t, tt, tc.file)
		})
	}
}

func TestVisualGate_SettingsTwoPaneAndContentFitSegmented(t *testing.T) {
	ui.TakeTurn(t)
	i18n.SetLocale("en")

	for _, tc := range []struct {
		name string
		dark bool
		file string
	}{
		{name: "light", dark: false, file: "settings-light-960x680.png"},
		{name: "dark", dark: true, file: "settings-dark-960x680.png"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
			st := settings.NewState(settings.Options{
				Prefs: prefs,
				ValidateJJ: func(string) (string, bool, error) {
					return "jj 0.48.0 (/opt/homebrew/bin/jj)", true, nil
				},
			})
			st.JJStatus.Set("jj 0.48.0 (/opt/homebrew/bin/jj)")
			st.JJValid.Set(true)

			tt := ui.NewTesterWith(func() {
				theme.Root(func() {
					settings.View(st)
				})
			}, 960, 680, ui.TesterOptions{Dark: tc.dark})
			tt.Frame()

			if got := tt.Untracked(); len(got) > 0 {
				t.Fatalf("unexpected untracked signal reads: %v", got)
			}
			if got := tt.StaticEffects(); len(got) > 0 {
				t.Fatalf("unexpected static effects: %v", got)
			}

			// Verify Theme segmented control is strictly content-sized (not stretched full-width).
			themeBox, ok := tt.Find("System")
			if !ok {
				t.Fatalf("expected System segment visible")
			}
			darkBox, ok := tt.Find("Dark")
			if !ok {
				t.Fatalf("expected Dark segment visible")
			}
			segSpan := (darkBox.X + darkBox.W) - themeBox.X
			if segSpan > 320 {
				t.Fatalf("expected Theme segmented control to stay content-sized (<=320px), got span %.1fpx", segSpan)
			}

			// Verify sidebar navigation switches active section cleanly.
			tt.Click("Diff")
			if got := st.ActiveSection.Peek(); got != "diff" {
				t.Fatalf("expected ActiveSection == diff after clicking sidebar nav, got %q", got)
			}
			// Reset to general for consistent top-of-page capture.
			tt.Click("General")
			tt.Frame()

			saveCaptureIfRequested(t, tt, tc.file)
		})
	}
}

func TestDocsScreenshots_StartAndSettings(t *testing.T) {
	if os.Getenv("JJ_CLIENTE_DOCS_SCREENSHOTS") != "1" {
		t.Skip("set JJ_CLIENTE_DOCS_SCREENSHOTS=1 to regenerate docs/screenshots/{start,settings}.png")
	}
	ui.TakeTurn(t)
	i18n.SetLocale("en")

	outDir := filepath.Join("..", "..", "docs", "screenshots")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir screenshots: %v", err)
	}
	writePNG := func(tt *ui.Tester, name string) {
		t.Helper()
		f, err := os.Create(filepath.Join(outDir, name))
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatalf("encode %s: %v", name, err)
		}
	}

	// Start screen (920x640, Light).
	m := start.NewModel(
		"jj 0.48.0",
		true,
		[]string{
			"/Users/demo/Developer/jj-cliente",
			"/Users/demo/Developer/mygo-app",
			"/Users/demo/Developer/compiler-workbench",
		},
		nil,
	)
	m.OnRemoveRecent = func(string) {}
	m.OnOpenSettings = func() {}
	ttStart := ui.NewTesterWith(func() {
		theme.Root(func() {
			start.View(m)
		})
	}, 920, 640, ui.TesterOptions{Dark: false})
	ttStart.Frame()
	writePNG(ttStart, "start.png")

	// Settings window (860x720, Light).
	prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
	st := settings.NewState(settings.Options{
		Prefs: prefs,
		ValidateJJ: func(string) (string, bool, error) {
			return "jj 0.48.0 (/opt/homebrew/bin/jj)", true, nil
		},
	})
	st.JJStatus.Set("jj 0.48.0 (/opt/homebrew/bin/jj)")
	st.JJValid.Set(true)
	ttSettings := ui.NewTesterWith(func() {
		theme.Root(func() {
			settings.View(st)
		})
	}, 860, 720, ui.TesterOptions{Dark: false})
	ttSettings.Frame()
	writePNG(ttSettings, "settings.png")
}
