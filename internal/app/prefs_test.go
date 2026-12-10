package app_test

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

func TestAppPrefs_RecentsTrustHistoryAndLayout(t *testing.T) {
	store := app.NewMemoryPrefsStore()
	prefs := app.NewAppPrefs(store)

	if prefs.SplitWidth() != 440 {
		t.Fatalf("default SplitWidth = %v, want 440", prefs.SplitWidth())
	}
	if prefs.DiffLayout() != "unified" {
		t.Fatalf("default DiffLayout = %q, want unified", prefs.DiffLayout())
	}

	_ = prefs.SetSplitWidth(520)
	_ = prefs.SetDiffLayout("split")
	_ = prefs.SetShowGitRemote(true)
	_ = prefs.SetShowRawGraph(true)

	// Re-open with same backing store to confirm persistence.
	prefs2 := app.NewAppPrefs(store)
	if prefs2.SplitWidth() != 520 || prefs2.DiffLayout() != "split" || !prefs2.ShowGitRemote() || !prefs2.ShowRawGraph() {
		t.Fatalf("persisted layout/flags mismatch: width=%v layout=%q git=%v raw=%v",
			prefs2.SplitWidth(), prefs2.DiffLayout(), prefs2.ShowGitRemote(), prefs2.ShowRawGraph())
	}

	// Recents MRU ordering, dedupe, removal, and cap 20.
	base := t.TempDir()
	for i := 0; i < 25; i++ {
		_ = prefs.AddRecentRepo(filepath.Join(base, fmt.Sprintf("repo-%02d", i)))
	}
	recents := prefs.RecentRepos()
	if len(recents) != 20 {
		t.Fatalf("len(RecentRepos) = %d, want 20", len(recents))
	}
	if recents[0] != filepath.Join(base, "repo-24") {
		t.Fatalf("recents[0] = %q, want repo-24", recents[0])
	}
	// Promoting repo-10 moves it to index 0 without growing length.
	_ = prefs.AddRecentRepo(filepath.Join(base, "repo-10"))
	recents = prefs.RecentRepos()
	if len(recents) != 20 || recents[0] != filepath.Join(base, "repo-10") {
		t.Fatalf("unexpected recents after MRU promote: %v", recents[:3])
	}
	_ = prefs.RemoveRecentRepo(filepath.Join(base, "repo-10"))
	if got := prefs.RecentRepos(); len(got) != 19 {
		t.Fatalf("len(RecentRepos) after remove = %d, want 19", len(got))
	}

	// Revset history MRU cap 30.
	for i := 0; i < 35; i++ {
		_ = prefs.AddRevsetHistory(fmt.Sprintf("rev-%d", i))
	}
	hist := prefs.RevsetHistory()
	if len(hist) != 30 || hist[0] != "rev-34" {
		t.Fatalf("unexpected revset history: len=%d first=%q", len(hist), hist[0])
	}

	// Trust fingerprint persistence and invalidation when findings change.
	repoPath := filepath.Join(base, "trusted-repo")
	repClean := jj.TrustReport{CanonicalRoot: repoPath}
	if !prefs.IsTrusted(repClean) {
		t.Fatal("clean repo report must be trusted")
	}

	repA := jj.TrustReport{
		CanonicalRoot: repoPath,
		Findings:      []jj.UnsafeSetting{{Source: ".jj/repo/config.toml", Key: "ui.editor", Value: "vim"}},
	}
	if prefs.IsTrusted(repA) {
		t.Fatal("untrusted repo with findings must not be trusted yet")
	}
	if err := prefs.TrustRepo(repA); err != nil {
		t.Fatalf("TrustRepo: %v", err)
	}
	if !prefs.IsTrusted(repA) {
		t.Fatal("expected IsTrusted=true after TrustRepo")
	}

	repModified := jj.TrustReport{
		CanonicalRoot: repoPath,
		Findings:      []jj.UnsafeSetting{{Source: ".jj/repo/config.toml", Key: "ui.editor", Value: "evil.sh"}},
	}
	if prefs.IsTrusted(repModified) {
		t.Fatal("modified unsafe setting must re-prompt")
	}
}

func TestAppPrefs_SettingsDefaultsAndPersistence(t *testing.T) {
	store := app.NewMemoryPrefsStore()
	prefs := app.NewAppPrefs(store)

	if prefs.JJPath() != "" {
		t.Fatalf("default JJPath = %q, want empty", prefs.JJPath())
	}
	if prefs.Theme() != "system" {
		t.Fatalf("default Theme = %q, want system", prefs.Theme())
	}
	if prefs.Language() != "en" {
		t.Fatalf("default Language = %q, want en", prefs.Language())
	}
	if prefs.DiffContextLines() != 3 {
		t.Fatalf("default DiffContextLines = %d, want 3", prefs.DiffContextLines())
	}
	if !prefs.AutoSnapshot() {
		t.Fatal("default AutoSnapshot = false, want true")
	}
	if presets := prefs.RevsetPresets(); len(presets) != len(app.DefaultRevsetPresets()) {
		t.Fatalf("default RevsetPresets len = %d, want %d", len(presets), len(app.DefaultRevsetPresets()))
	}
	if km := prefs.Keymap(); len(km) != 0 {
		t.Fatalf("default Keymap = %v, want empty", km)
	}
	if prefs.LastUpdateCheck() != 0 {
		t.Fatalf("default LastUpdateCheck = %d, want 0", prefs.LastUpdateCheck())
	}

	_ = prefs.SetJJPath("  /usr/local/bin/jj  ")
	_ = prefs.SetTheme("dark")
	_ = prefs.SetLanguage("es-ES")
	_ = prefs.SetDiffContextLines(0) // explicit zero must stick
	_ = prefs.SetAutoSnapshot(false)
	_ = prefs.SetRevsetPresets([]string{"default", " mine() ", "default", ""})
	_ = prefs.SetKeymap(map[string]string{"global.refresh": "CmdOrCtrl+R", "log.down": "n"})
	_ = prefs.SetLastUpdateCheck(1735000000)

	reloaded := app.NewAppPrefs(store)
	if reloaded.JJPath() != "/usr/local/bin/jj" {
		t.Fatalf("JJPath = %q", reloaded.JJPath())
	}
	if reloaded.Theme() != "dark" || reloaded.Language() != "es" {
		t.Fatalf("Theme=%q Language=%q", reloaded.Theme(), reloaded.Language())
	}
	if reloaded.DiffContextLines() != 0 {
		t.Fatalf("DiffContextLines = %d, want 0", reloaded.DiffContextLines())
	}
	if reloaded.AutoSnapshot() {
		t.Fatal("AutoSnapshot = true after SetAutoSnapshot(false)")
	}
	if got := reloaded.RevsetPresets(); len(got) != 2 || got[0] != "default" || got[1] != "mine()" {
		t.Fatalf("RevsetPresets = %v", got)
	}
	if km := reloaded.Keymap(); km["global.refresh"] != "CmdOrCtrl+R" || km["log.down"] != "n" {
		t.Fatalf("Keymap = %v", km)
	}
	if reloaded.LastUpdateCheck() != 1735000000 {
		t.Fatalf("LastUpdateCheck = %d", reloaded.LastUpdateCheck())
	}

	// Clamping out-of-range DiffContextLines and clearing RevsetPresets.
	_ = reloaded.SetDiffContextLines(99)
	if reloaded.DiffContextLines() != 20 {
		t.Fatalf("clamped DiffContextLines = %d, want 20", reloaded.DiffContextLines())
	}
	_ = reloaded.SetRevsetPresets(nil)
	if len(reloaded.RevsetPresets()) != len(app.DefaultRevsetPresets()) {
		t.Fatalf("expected default presets after clearing: %v", reloaded.RevsetPresets())
	}
}
