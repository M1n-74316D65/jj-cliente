package guide

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
)

func TestFilterRows_MatchesGitCommandsAndKeywords(t *testing.T) {
	i18n.SetLocale("en")

	if got := len(FilterRows("")); got != len(CheatSheetRows()) {
		t.Fatalf("empty query returned %d rows, want %d", got, len(CheatSheetRows()))
	}

	stashRows := FilterRows("stash")
	if len(stashRows) == 0 {
		t.Fatalf("expected 'stash' query to match at least one row")
	}
	foundStash := false
	for _, r := range stashRows {
		if r.GitKey == "guide_cs_stash_git" {
			foundStash = true
		}
	}
	if !foundStash {
		t.Fatalf("expected 'stash' query to match guide_cs_stash_git, got %+v", stashRows)
	}

	if got := len(FilterRows("cherry-pick")); got == 0 {
		t.Fatalf("expected 'cherry-pick' query to match")
	}
	if got := len(FilterRows("reflog")); got == 0 {
		t.Fatalf("expected 'reflog' query to match")
	}
	if got := len(FilterRows("nonexistent-command-xyz")); got != 0 {
		t.Fatalf("expected unknown query to return 0 rows, got %d", got)
	}
}

func TestGuideDialog_InteractiveTabsSearchAndHintsToggle(t *testing.T) {
	ui.TakeTurn(t)
	i18n.SetLocale("en")

	hints := ui.NewSignal(true)
	toggled := make([]bool, 0, 2)
	st := NewState(hints, func(enabled bool) {
		toggled = append(toggled, enabled)
	})

	tt := ui.NewTesterWith(func() {
		theme.Root(func() {
			View(st)
		})
	}, 960, 680, ui.TesterOptions{})

	st.Show(0)
	tt.Frame()

	if !tt.HasText("Coming from Git? Quick jj Guide") {
		t.Fatalf("expected guide title, got texts: %v", tt.Texts())
	}
	if !tt.HasText("1. No staging area (no git add, no git stash)") {
		t.Fatalf("expected first mental model card")
	}

	maybeCapture(t, tt, "guide-concepts-light.png")

	// Switch to Git -> jj Cheat Sheet tab.
	tt.Click("Git → jj Cheat Sheet")
	if !tt.HasText("git stash") || !tt.HasText("git reflog") {
		t.Fatalf("expected cheat sheet rows after clicking Cheat Sheet tab")
	}
	maybeCapture(t, tt, "guide-cheatsheet-light.png")

	// Filter cheat sheet live for "stash".
	st.Query.Set("stash")
	tt.Frame()
	if !tt.HasText("git stash") {
		t.Fatalf("expected git stash row to remain visible")
	}
	if tt.HasText("git blame <file>") {
		t.Fatalf("expected unrelated git blame row to be filtered out")
	}

	// Switch to Everyday Workflows tab.
	st.Query.Set("")
	tt.Click("Everyday Workflows")
	if !tt.HasText("Switch tasks mid-work (no git stash!)") {
		t.Fatalf("expected workflows content")
	}

	// Dark mode render check.
	tt.SetDark(true)
	tt.Frame()
	maybeCapture(t, tt, "guide-workflows-dark.png")

	// Toggle beginner hints switch off.
	tt.Click("Show inline Git → jj hints in the app")
	if hints.Peek() {
		t.Fatalf("expected BeginnerHints signal to toggle to false")
	}
	if len(toggled) == 0 || toggled[len(toggled)-1] {
		t.Fatalf("expected OnToggleHints(false) callback, got %v", toggled)
	}

	// Close via Close button.
	tt.Click("Close")
	if st.Open.Peek() {
		t.Fatalf("expected guide dialog to close")
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("unexpected static effects: %v", se)
	}
	if tt.FrameRequested() {
		t.Fatalf("expected guide dialog to settle with FrameRequested() == false")
	}
}

func maybeCapture(t *testing.T, tt *ui.Tester, filename string) {
	t.Helper()
	dir := os.Getenv("JJ_CAPTURE_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir capture dir: %v", err)
	}
	f, err := os.Create(filepath.Join(dir, filename))
	if err != nil {
		t.Fatalf("create capture file: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatalf("encode png: %v", err)
	}
}
