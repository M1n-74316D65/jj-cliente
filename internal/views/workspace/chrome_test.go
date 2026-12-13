package workspace_test

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/fakejj"
	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
	"github.com/M1n-74316D65/jj-cliente/internal/views/workspace"
)

func buildChromeTestModel(t *testing.T) *workspace.Model {
	t.Helper()
	t.Cleanup(func() { i18n.SetLocale(i18n.LangEnglish) })
	i18n.SetLocale(i18n.LangEnglish)

	wcNode := jj.CommitNode{
		CommitID:    "1111111111111111111111111111111111111111",
		ChangeID:    "spzyzynv00000000000000000000000000000000",
		Subject:     "feat: polish workspace chrome and status bar",
		Author:      jj.Signature{Name: "Alice", Email: "alice@example.com"},
		ChangeShort: jj.Shortest{Prefix: "spz", Rest: "yzynv"},
		CommitShort: jj.Shortest{Prefix: "1111", Rest: "1111"},
		WC:          true,
		Empty:       false,
	}
	conflictNode := jj.CommitNode{
		CommitID:    "2222222222222222222222222222222222222222",
		ChangeID:    "kmpqrstu00000000000000000000000000000000",
		Subject:     "fix: resolve merge conflict in parser",
		Author:      jj.Signature{Name: "Bob", Email: "bob@example.com"},
		ChangeShort: jj.Shortest{Prefix: "kmp", Rest: "qrstu"},
		CommitShort: jj.Shortest{Prefix: "2222", Rest: "2222"},
		Conflict:    true,
	}
	rootNode := jj.CommitNode{
		CommitID:    jj.RootCommitID,
		ChangeID:    jj.RootCommitID,
		ChangeShort: jj.Shortest{Prefix: "z", Rest: "zzzzzzz"},
		CommitShort: jj.Shortest{Prefix: "0000", Rest: "0000"},
		Root:        true,
		Immutable:   true,
	}

	r := &fakejj.Runner{
		OnStream: func(_ context.Context, fn jj.StreamFunc, _ ...string) (jj.Result, error) {
			_ = fn([]byte(encodeTestLogLine("@  ", wcNode)))
			_ = fn([]byte(encodeTestLogLine("×  ", conflictNode)))
			_ = fn([]byte(encodeTestLogLine("◆  ", rootNode)))
			return jj.Result{}, nil
		},
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			if len(args) >= 2 && args[0] == "op" && args[1] == "log" {
				for _, a := range args {
					if strings.Contains(a, "id") && strings.Contains(a, "description") {
						return jj.Result{Stdout: []byte(`{"id":"abcdef1234567890abcdef1234567890","description":"snapshot working copy","user":"alice","hostname":"devbox","timestamp":"2026-12-10T02:11:09+00:00","current_operation":true}` + "\n")}, nil
					}
				}
				return jj.Result{Stdout: []byte("abcdef1234567890abcdef1234567890\n")}, nil
			}
			for _, a := range args {
				if strings.Contains(a, "diff.files()") {
					return jj.Result{}, nil
				}
			}
			if len(args) >= 2 && args[0] == "bookmark" {
				return jj.Result{}, nil
			}
			target := wcNode
			for i, a := range args {
				if a == "-r" && i+1 < len(args) && args[i+1] == conflictNode.CommitID {
					target = conflictNode
				}
			}
			return jj.Result{Stdout: []byte(encodeTestDetailsLine(jj.CommitDetails{
				CommitID:    target.CommitID,
				ChangeID:    target.ChangeID,
				Subject:     target.Subject,
				Description: target.Subject + "\n",
				Author:      target.Author,
				Committer:   target.Author,
				ChangeShort: target.ChangeShort,
				CommitShort: target.CommitShort,
				WC:          target.WC,
				Conflict:    target.Conflict,
			}))}, nil
		},
	}

	svc := repo.NewService(repo.ServiceOptions{
		Layout: jj.WorkspaceLayout{
			WorkspaceRoot: "/tmp/demo-app",
			RepoDir:       "/tmp/demo-app/.jj/repo",
			Colocated:     true,
		},
		Version: jj.Version{Major: 0, Minor: 48, Patch: 0},
		Runner:  r,
	})
	t.Cleanup(svc.Close)

	prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
	m := workspace.NewModel(svc, prefs, func() {})
	m.OnOpenSettings = func() {}
	t.Cleanup(m.Close)
	return m
}

func dumpChromePNG(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("JJ_CLIENTE_DUMP_CHROME_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	img := tt.Image()
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode %s: %v", name, err)
	}
}

func TestWorkspaceChrome_ToolbarBannersAndStatusBar(t *testing.T) {
	m := buildChromeTestModel(t)

	tt := ui.NewTesterWith(func() {
		theme.Root(m.View)
	}, 1280, 800, ui.TesterOptions{Dark: false})
	t.Cleanup(tt.Close)

	waitWS(t, tt, "log rows and status bar", func() bool {
		_, hasCopyChange := tt.AccessByRole(ui.RoleButton, "Copy Change ID")
		return tt.HasText("spzyzynv") && tt.HasText("1 conflict") && tt.HasText("op abcdef123456") && hasCopyChange
	})

	// Verify status bar displays working-copy ID, revision count, revset, conflict pill, and op ID.
	if !tt.HasText("@ spzyzynv") {
		t.Fatalf("expected status bar to display working copy '@ spzyzynv', texts=%v", tt.Texts())
	}
	if !tt.HasText("3 revisions") {
		t.Fatalf("expected status bar to display '3 revisions', texts=%v", tt.Texts())
	}

	// Verify toolbar & status bar accessibility landmarks exist.
	if _, ok := tt.AccessByRole(ui.RoleToolbar, "Repository toolbar"); !ok {
		t.Fatalf("expected toolbar accessibility landmark")
	}
	if _, ok := tt.AccessByRole(ui.RoleStatus, "Repository status bar"); !ok {
		t.Fatalf("expected status bar accessibility landmark")
	}

	dumpChromePNG(t, tt, "workspace-light-1280")

	// Clicking the conflict pill in the status bar jumps to the conflicted commit.
	tt.Click("1 conflict")
	waitWS(t, tt, "selected conflict commit", func() bool {
		return m.SelectedCommitID.Peek() == "2222222222222222222222222222222222222222"
	})

	// Clicking the working-copy chip jumps back to @.
	tt.Click("@ spzyzynv")
	waitWS(t, tt, "selected working copy commit", func() bool {
		return m.SelectedCommitID.Peek() == "1111111111111111111111111111111111111111"
	})

	// Clicking the head op chip opens the Op Log drawer.
	tt.Click("op abcdef123456")
	tt.Frame()
	if !m.OpLogOpen.Peek() {
		t.Fatalf("expected clicking status bar op chip to open Op Log drawer")
	}
	m.ToggleOpLog()
	tt.Frame()

	// Verify --at-op banner + status bar badge + watch warning banner.
	m.AtOpID.Set("deadbeef99990000")
	m.WatchWarning.Set("File watcher degraded: inotify limit reached")
	tt.Frame()

	if !tt.HasText("Viewing repo at operation deadbeef9999 — read-only") {
		t.Fatalf("expected compact --at-op banner, texts=%v", tt.Texts())
	}
	if !tt.HasText("at-op deadbeef9999") {
		t.Fatalf("expected status bar --at-op chip, texts=%v", tt.Texts())
	}
	if !tt.HasText("Watch paused") {
		t.Fatalf("expected status bar watch degraded chip, texts=%v", tt.Texts())
	}

	dumpChromePNG(t, tt, "workspace-light-banners-1280")

	// Switch to dark mode and capture.
	tt.SetDark(true)
	tt.Frame()
	dumpChromePNG(t, tt, "workspace-dark-banners-1280")

	// Dismiss watcher warning and exit --at-op.
	m.WatchWarning.Set("")
	m.AtOpID.Set("")
	tt.Frame()

	// Verify zero reactive diagnostics.
	assertWSZeroUntracked(t, tt)
	if got := tt.OwnedWrites(); len(got) != 0 {
		t.Fatalf("unexpected owned writes: %v", got)
	}
	if got := tt.StaticEffects(); len(got) != 0 {
		t.Fatalf("unexpected static effects: %v", got)
	}
	tt.Advance(500)
	if tt.FrameRequested() {
		t.Fatalf("expected workspace chrome to settle without continuous frame requests")
	}
}

func TestWorkspaceBeginnerUX_GuideButtonHintsAndGitAliases(t *testing.T) {
	ui.TakeTurn(t)
	i18n.SetLocale("en")

	m := buildChromeTestModel(t)
	tt := ui.NewTesterWith(func() {
		theme.Root(m.View)
	}, 1280, 800, ui.TesterOptions{})
	t.Cleanup(tt.Close)

	waitWS(t, tt, "working copy loaded with beginner hint", func() bool {
		return tt.HasText("Tip: Saved files auto-update @ (no git add). Describe updates this commit (like git commit --amend); Commit @ finishes it and starts a new change.")
	})
	dumpChromePNG(t, tt, "workspace-beginner-light-1280")

	// Verify Command Palette discovers jj actions when searching Git commands.
	m.Palette.Open.Set(true)
	tt.Frame()
	m.Palette.Query.Set("git stash")
	tt.Frame()
	if !tt.HasText("New Change (jj new)") {
		t.Fatalf("expected 'git stash' palette search to surface New Change (jj new), got: %v", tt.Texts())
	}
	m.Palette.Query.Set("git reflog")
	tt.Frame()
	if !tt.HasText("Show Operation Log Drawer") {
		t.Fatalf("expected 'git reflog' palette search to surface Show Operation Log Drawer, got: %v", tt.Texts())
	}
	m.Palette.Query.Set("")
	m.Palette.Open.Set(false)
	tt.Frame()

	// Clicking the toolbar Help button opens the Git -> jj Quick Guide dialog.
	tt.Click("Git → jj Guide")
	if !m.Guide.Open.Peek() {
		t.Fatalf("expected Guide dialog to open from toolbar button")
	}
	if !tt.HasText("Coming from Git? Quick jj Guide") {
		t.Fatalf("expected Guide dialog title to render")
	}

	// Toggling hints off hides the inline working-copy hint immediately.
	m.Guide.Close()
	m.BeginnerHints.Set(false)
	tt.Frame()
	if tt.HasText("Tip: Saved files auto-update @ (no git add). Describe updates this commit (like git commit --amend); Commit @ finishes it and starts a new change.") {
		t.Fatalf("expected working-copy beginner hint to hide when BeginnerHints is disabled")
	}

	for _, u := range tt.Untracked() {
		if !strings.Contains(u, "/ui/command/command.go:") {
			t.Fatalf("unexpected untracked read in app code: %s", u)
		}
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}

func TestWorkspaceChrome_NarrowViewportDoesNotClipStatusBar(t *testing.T) {
	m := buildChromeTestModel(t)

	tt := ui.NewTesterWith(func() {
		theme.Root(m.View)
	}, 760, 520, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)

	waitWS(t, tt, "rows loaded at minimum viewport", func() bool {
		_, hasCopyChange := tt.AccessByRole(ui.RoleButton, "Copy Change ID")
		return tt.HasText("spzyzynv") && tt.HasText("op abcdef123456") && hasCopyChange
	})

	dumpChromePNG(t, tt, "workspace-dark-760")

	toolbarBox, ok := tt.Find("Palette")
	if !ok {
		t.Fatalf("expected Palette button at 760x520")
	}
	if toolbarBox.Y < 0 || toolbarBox.Y+toolbarBox.H > 56 {
		t.Fatalf("expected Palette inside top toolbar band (y<56), got %+v", toolbarBox)
	}

	colocatedBox, ok := tt.Find("colocated git")
	if !ok {
		t.Fatalf("expected colocated badge at 760x520")
	}
	fetchBox, ok := tt.Find("Fetch")
	if !ok {
		t.Fatalf("expected Fetch button at 760x520")
	}
	if colocatedBox.X+colocatedBox.W > fetchBox.X {
		t.Fatalf("expected left toolbar cluster not to overlap Fetch at 760px: colocated=%+v fetch=%+v", colocatedBox, fetchBox)
	}

	statusBox, ok := tt.Find("op abcdef123456")
	if !ok {
		t.Fatalf("expected status bar op chip at 760x520")
	}
	if statusBox.Y < 480 || statusBox.Y+statusBox.H > 522 {
		t.Fatalf("expected status bar at bottom edge of 520px viewport, got %+v", statusBox)
	}
	if statusBox.X+statusBox.W > 760 {
		t.Fatalf("expected status bar op chip within 760px viewport, got %+v", statusBox)
	}
	if settingsBox, ok := tt.Find("Settings"); !ok {
		t.Fatalf("expected Settings button visible at 760x520")
	} else if settingsBox.X+settingsBox.W > 760 {
		t.Fatalf("expected Settings button not to overflow 760px toolbar, got %+v", settingsBox)
	}

	foundKeycap := false
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "K") && (strings.Contains(txt, "⌘") || strings.Contains(txt, "Ctrl")) {
			foundKeycap = true
			break
		}
	}
	if !foundKeycap {
		t.Fatalf("expected Palette shortcut keycap in toolbar, texts=%v", tt.Texts())
	}
}

func TestDocsScreenshots_Workspace(t *testing.T) {
	if os.Getenv("JJ_CLIENTE_DOCS_SCREENSHOTS") != "1" {
		t.Skip("set JJ_CLIENTE_DOCS_SCREENSHOTS=1 to regenerate docs/screenshots/workspace.png")
	}
	ui.TakeTurn(t)
	t.Cleanup(func() { i18n.SetLocale(i18n.LangEnglish) })
	i18n.SetLocale(i18n.LangEnglish)

	wcNode := jj.CommitNode{
		CommitID:    "1111111111111111111111111111111111111111",
		ChangeID:    "spzyzynv00000000000000000000000000000000",
		Subject:     "feat(graph): optimize bezier lane routing for 50k commits",
		Author:      jj.Signature{Name: "Alice", Email: "alice@example.com", Timestamp: "2026-12-13T12:15:00Z"},
		ChangeShort:    jj.Shortest{Prefix: "spz", Rest: "yzynv"},
		CommitShort:    jj.Shortest{Prefix: "1111", Rest: "1111"},
		LocalBookmarks: []jj.BookmarkRef{{Name: "feat/graph"}},
		WC:             true,
	}
	mainNode := jj.CommitNode{
		CommitID:        "2222222222222222222222222222222222222222",
		ChangeID:        "kmpqrstu00000000000000000000000000000000",
		Subject:         "fix(diff): preserve file chip focus on selection",
		Author:          jj.Signature{Name: "Bob", Email: "bob@example.com", Timestamp: "2026-12-13T09:40:00Z"},
		ChangeShort:     jj.Shortest{Prefix: "kmp", Rest: "qrstu"},
		CommitShort:     jj.Shortest{Prefix: "2222", Rest: "2222"},
		LocalBookmarks:  []jj.BookmarkRef{{Name: "main"}},
		RemoteBookmarks: []jj.BookmarkRef{{Name: "main", Remote: "origin", Tracked: true}},
	}
	baseNode := jj.CommitNode{
		CommitID:    "3333333333333333333333333333333333333333",
		ChangeID:    "vwtuxyza00000000000000000000000000000000",
		Subject:     "feat(start): add Import Git Repo colocate flow",
		Author:      jj.Signature{Name: "Alice", Email: "alice@example.com", Timestamp: "2026-12-12T18:20:00Z"},
		ChangeShort: jj.Shortest{Prefix: "vw", Rest: "tuxyza"},
		CommitShort: jj.Shortest{Prefix: "3333", Rest: "3333"},
	}
	rootNode := jj.CommitNode{
		CommitID:    jj.RootCommitID,
		ChangeID:    jj.RootCommitID,
		ChangeShort: jj.Shortest{Prefix: "z", Rest: "zzzzzzz"},
		CommitShort: jj.Shortest{Prefix: "0000", Rest: "0000"},
		Root:        true,
		Immutable:   true,
	}

	sampleDiff := strings.Join([]string{
		"diff --git a/internal/graph/engine.go b/internal/graph/engine.go",
		"index 1111111..2222222 100644",
		"--- a/internal/graph/engine.go",
		"+++ b/internal/graph/engine.go",
		"@@ -14,11 +14,14 @@ type Layout struct {",
		" \tLanes []Lane",
		" \tEdges []Edge",
		" }",
		" ",
		"-func RouteEdges(rows []Row) []Edge {",
		"-\tvar out []Edge",
		"-\tfor _, r := range rows {",
		"-\t\tout = append(out, connectNaive(r)...)",
		"-\t}",
		"-\treturn out",
		"+func RouteEdges(rows []Row, scratch []Edge) []Edge {",
		"+\tout := scratch[:0]",
		"+\tfor i := range rows {",
		"+\t\tif rows[i].Collapsed {",
		"+\t\t\tcontinue",
		"+\t\t}",
		"+\t\tout = appendCurvedLanes(out, &rows[i])",
		"+\t}",
		"+\treturn out",
		" }",
	}, "\n") + "\n"

	r := &fakejj.Runner{
		OnStream: func(_ context.Context, fn jj.StreamFunc, _ ...string) (jj.Result, error) {
			_ = fn([]byte(encodeTestLogLine("@  ", wcNode)))
			_ = fn([]byte(encodeTestLogLine("○  ", mainNode)))
			_ = fn([]byte(encodeTestLogLine("○  ", baseNode)))
			_ = fn([]byte(encodeTestLogLine("◆  ", rootNode)))
			return jj.Result{}, nil
		},
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			if len(args) >= 2 && args[0] == "op" && args[1] == "log" {
				return jj.Result{Stdout: []byte("abcdef1234567890abcdef1234567890\n")}, nil
			}
			if len(args) >= 1 && args[0] == "diff" {
				return jj.Result{Stdout: []byte(sampleDiff)}, nil
			}
			for _, a := range args {
				if strings.Contains(a, "diff.files()") {
					return jj.Result{Stdout: []byte(
						`{"path":"internal/graph/engine.go","status":"modified","source":"internal/graph/engine.go"}` + "\n" +
							`{"path":"internal/graph/engine_test.go","status":"added","source":""}` + "\n",
					)}, nil
				}
				if strings.Contains(a, "conflicted_files") {
					return jj.Result{}, nil
				}
			}
			if len(args) >= 2 && args[0] == "bookmark" {
				return jj.Result{}, nil
			}
			return jj.Result{Stdout: []byte(encodeTestDetailsLine(jj.CommitDetails{
				CommitID:    wcNode.CommitID,
				ChangeID:    wcNode.ChangeID,
				Subject:     wcNode.Subject,
				Description: wcNode.Subject + "\n\nReuses edge slice capacity across incremental log batches.\n",
				Author:      wcNode.Author,
				Committer:   wcNode.Author,
				ChangeShort:    wcNode.ChangeShort,
				CommitShort:    wcNode.CommitShort,
				LocalBookmarks: wcNode.LocalBookmarks,
				Parents:        []string{baseNode.CommitID},
				WC:             true,
			}))}, nil
		},
	}

	svc := repo.NewService(repo.ServiceOptions{
		Layout: jj.WorkspaceLayout{
			WorkspaceRoot: "/Users/demo/Developer/jj-cliente",
			RepoDir:       "/Users/demo/Developer/jj-cliente/.jj/repo",
			Colocated:     true,
		},
		Version: jj.Version{Major: 0, Minor: 48, Patch: 0},
		Runner:  r,
	})
	t.Cleanup(svc.Close)

	prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
	m := workspace.NewModel(svc, prefs, func() {})
	m.OnOpenSettings = func() {}
	m.OnOpenRepoDialog = func() {}
	t.Cleanup(m.Close)

	tt := ui.NewTesterWith(func() {
		theme.Root(func() {
			m.View()
		})
	}, 1280, 800, ui.TesterOptions{Dark: false})

	waitWS(t, tt, "docs workspace screenshot ready", func() bool {
		return tt.HasText("spzyzynv") && tt.HasText("internal/graph/engine.go") && tt.HasText("op abcdef123456")
	})

	outPath := filepath.Join("..", "..", "..", "docs", "screenshots", "workspace.png")
	f, err := os.Create(outPath)
	if err != nil {
		t.Fatalf("create workspace.png: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatalf("encode workspace.png: %v", err)
	}
}
