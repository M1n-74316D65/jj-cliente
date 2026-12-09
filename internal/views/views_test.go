package views_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/fakejj"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/views/start"
	"github.com/M1n-74316D65/jj-cliente/internal/views/toast"
	"github.com/M1n-74316D65/jj-cliente/internal/views/trust"
	"github.com/M1n-74316D65/jj-cliente/internal/views/workspace"
)

func assertZeroUntracked(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
}

// assertZeroAppUntracked verifies zero untracked signal reads originating from
// application code. Upstream MyGo v1.0.0-beta.7's ui/command/command.go:116
// calls c.Theme().FontSize directly inside ui.Dialog's panel builder while
// ui/tracked.go:readByApp only exempts package github.com/egoist/mygo/ui.
func assertZeroAppUntracked(t *testing.T, tt *ui.Tester) {
	t.Helper()
	var unexpected []string
	for _, entry := range tt.Untracked() {
		if strings.Contains(entry, "github.com/egoist/mygo@") && strings.Contains(entry, "/ui/command/command.go:") {
			continue
		}
		unexpected = append(unexpected, entry)
	}
	if len(unexpected) != 0 {
		t.Fatalf("unexpected app untracked signal reads: %v", unexpected)
	}
}

func waitUI(t *testing.T, tt *ui.Tester, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	tt.Frame()
	if !cond() {
		t.Fatalf("timed out waiting for %s; current texts=%q", desc, tt.Texts())
	}
}

func testVersion() jj.Version {
	return jj.Version{Raw: "jj 0.48.0", Major: 0, Minor: 48, Patch: 0}
}

func encodeLogLine(graph string, row jj.CommitNode) string {
	b, err := json.Marshal(row)
	if err != nil {
		panic(err)
	}
	return graph + "\x1f" + string(b)
}

func nodeToDetails(n jj.CommitNode, desc string) jj.CommitDetails {
	return jj.CommitDetails{
		CommitID:        n.CommitID,
		ChangeID:        n.ChangeID,
		ChangeOffset:    n.ChangeOffset,
		Parents:         n.Parents,
		Subject:         n.Subject,
		Description:     desc,
		Author:          n.Author,
		Committer:       n.Author,
		ChangeShort:     n.ChangeShort,
		CommitShort:     n.CommitShort,
		LocalBookmarks:  n.LocalBookmarks,
		RemoteBookmarks: n.RemoteBookmarks,
		Tags:            n.Tags,
		WorkingCopies:   n.WorkingCopies,
		Empty:           n.Empty,
		Conflict:        n.Conflict,
		Immutable:       n.Immutable,
		WC:              n.WC,
		Divergent:       n.Divergent,
		Hidden:          n.Hidden,
		Root:            n.Root,
		ParentsConflict: n.ParentsConflict,
	}
}

func encodeDetailsLine(det jj.CommitDetails) string {
	b, err := json.Marshal(det)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func hasArg(args []string, target string) bool {
	for _, a := range args {
		if a == target {
			return true
		}
	}
	return false
}

func argAfter(args []string, flag string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}

func newTestWorkspaceService(
	t *testing.T,
	layout jj.WorkspaceLayout,
	runner *fakejj.Runner,
) (*repo.Service, *workspace.Model) {
	t.Helper()
	prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
	var model *workspace.Model
	svc := repo.NewService(repo.ServiceOptions{
		Layout:  layout,
		Version: testVersion(),
		Runner:  runner,
		OnStaleChanged: func(stale bool, msg string) {
			if model != nil {
				model.NotifyStale(stale, msg)
			}
		},
		OnSnapshotWarn: func(msg string) {
			if model != nil {
				model.NotifySnapshotWarning(msg)
			}
		},
		OnWatchWarning: func(msg string) {
			if model != nil {
				model.NotifyWatchWarning(msg)
			}
		},
		OnRepoChanged: func(repo.ChangeKind) {
			if model != nil {
				model.NotifyRepoChanged()
			}
		},
		OnWarnings: func(ws []jj.WarningKind, stderr string) {
			if model != nil {
				model.NotifyWarnings(ws, stderr)
			}
		},
	})
	model = workspace.NewModel(svc, prefs, nil)
	t.Cleanup(func() {
		model.Close()
	})
	return svc, model
}

func TestStartScreen_PickerInputRecentsCloneAndTrust(t *testing.T) {
	picker := &app.FakeFolderPicker{Path: filepath.Join("/tmp", "picked-repo")}
	m := start.NewModel("jj 0.48.0", true, []string{
		filepath.Join("/tmp", "alpha-repo"),
		filepath.Join("/tmp", "beta-repo"),
	}, picker)

	var opened []string
	var removed []string
	var trusted []string
	var canceled bool

	m.OnOpenPath = func(p string) { opened = append(opened, p) }
	m.OnRemoveRecent = func(p string) {
		removed = append(removed, p)
		m.Recents.Update(func(prev []string) []string {
			var next []string
			for _, cur := range prev {
				if cur != p {
					next = append(next, cur)
				}
			}
			return next
		})
	}
	m.Trust = trust.NewState(func(r jj.TrustReport) {
		trusted = append(trusted, r.CanonicalRoot)
	}, func() {
		canceled = true
	})

	tt := ui.NewTester(func() { start.View(m) }, 900, 650)
	t.Cleanup(tt.Close)

	if !tt.HasExactText("jj-cliente") || !tt.HasExactText("jj 0.48.0") {
		t.Fatalf("missing start screen header/status in %q", tt.Texts())
	}

	// Open via FolderPicker.
	if err := tt.Click("Open Repository…"); err != nil {
		t.Fatalf("click Open Repository: %v", err)
	}
	if len(opened) != 1 || opened[0] != picker.Path {
		t.Fatalf("opened via picker = %v, want [%q]", opened, picker.Path)
	}

	// Clone stub dialog open & close.
	if err := tt.Click("Clone Repository…"); err != nil {
		t.Fatalf("click Clone Repository: %v", err)
	}
	if !tt.HasExactText("Clone Repository") {
		t.Fatalf("clone modal did not open: %q", tt.Texts())
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatalf("close clone modal: %v", err)
	}

	// Path text input submit via Enter.
	if err := tt.Focus("Path to local Jujutsu workspace..."); err != nil {
		t.Fatalf("focus path input: %v", err)
	}
	typedPath := filepath.Join("/tmp", "typed-repo")
	tt.Type(typedPath)
	tt.Key(0, ui.KeyEnter)
	if len(opened) != 2 || opened[1] != typedPath {
		t.Fatalf("opened via input = %v, want 2nd=%q", opened, typedPath)
	}

	// Recent repo click + remove.
	if err := tt.Click("alpha-repo"); err != nil {
		t.Fatalf("click recent alpha-repo: %v", err)
	}
	if len(opened) != 3 || !strings.HasSuffix(opened[2], "alpha-repo") {
		t.Fatalf("opened via recent = %v", opened)
	}
	if err := tt.Click("Remove"); err != nil {
		t.Fatalf("click remove recent: %v", err)
	}
	if len(removed) != 1 {
		t.Fatalf("removed = %v, want 1", removed)
	}

	// Trust modal gate: Cancel must not call OnTrust, Trust & Open must proceed.
	rep := jj.TrustReport{
		CanonicalRoot: "/tmp/untrusted",
		Findings: []jj.UnsafeSetting{{
			Key:    "ui.diff-formatter",
			Source: ".jj/repo/config.toml",
			Value:  `["sh", "-c", "id"]`,
		}},
	}
	m.Trust.Report.Set(rep)
	m.Trust.Open.Set(true)
	tt.Frame()
	if !tt.HasExactText("Trust repository?") || !tt.HasExactText("ui.diff-formatter") {
		t.Fatalf("trust modal missing findings: %q", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatalf("click trust Cancel: %v", err)
	}
	if !canceled || len(trusted) != 0 {
		t.Fatalf("trust cancel failed: canceled=%v trusted=%v", canceled, trusted)
	}

	m.Trust.Open.Set(true)
	tt.Frame()
	if err := tt.Click("Trust & Open"); err != nil {
		t.Fatalf("click Trust & Open: %v", err)
	}
	if len(trusted) != 1 || trusted[0] != "/tmp/untrusted" {
		t.Fatalf("trusted = %v, want [/tmp/untrusted]", trusted)
	}

	assertZeroUntracked(t, tt)
}

func TestWorkspace_FreshRepoAndRootContextMenu(t *testing.T) {
	wcID := strings.Repeat("a", 40)
	rootID := jj.RootCommitID

	wcNode := jj.CommitNode{
		CommitID:    wcID,
		CommitShort: jj.Shortest{Prefix: "aa", Rest: "aaaaaa"},
		ChangeID:    "qqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqq",
		ChangeShort: jj.Shortest{Prefix: "q", Rest: "qqqqqqq"},
		WC:          true,
		Empty:       true,
		Parents:     []string{rootID},
	}
	rootNode := jj.CommitNode{
		CommitID:    rootID,
		CommitShort: jj.Shortest{Prefix: "00", Rest: "000000"},
		ChangeID:    "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz",
		ChangeShort: jj.Shortest{Prefix: "zz", Rest: "zzzzzz"},
		Immutable:   true,
		Empty:       true,
		Root:        true,
		Subject:     "(no description set)",
	}

	logOutput := strings.Join([]string{
		encodeLogLine("@ ", wcNode),
		encodeLogLine("◆ ", rootNode),
	}, "\n")

	runner := &fakejj.Runner{
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			if len(args) >= 2 && args[0] == "op" && args[1] == "log" {
				return jj.Result{Stdout: []byte("op1")}, nil
			}
			rev := argAfter(args, "-r")
			tpl := argAfter(args, "-T")
			if args[0] == "diff" || strings.Contains(tpl, "diff.files()") {
				return jj.Result{}, nil
			}
			if strings.Contains(tpl, `\"description\":`) {
				if rev == rootID {
					return jj.Result{Stdout: []byte(encodeDetailsLine(nodeToDetails(rootNode, "")))}, nil
				}
				return jj.Result{Stdout: []byte(encodeDetailsLine(nodeToDetails(wcNode, "")))}, nil
			}
			return jj.Result{}, nil
		},
		OnStream: func(_ context.Context, fn jj.StreamFunc, args ...string) (jj.Result, error) {
			for _, line := range strings.Split(logOutput, "\n") {
				if err := fn([]byte(line)); err != nil {
					return jj.Result{}, err
				}
			}
			return jj.Result{}, nil
		},
	}

	_, model := newTestWorkspaceService(t, jj.WorkspaceLayout{
		WorkspaceRoot: "/tmp/fresh-repo",
	}, runner)

	var copied []string
	model.OnCopyOverride = func(s string) { copied = append(copied, s) }

	tt := ui.NewTester(model.View, 1100, 720)
	t.Cleanup(tt.Close)

	waitUI(t, tt, "fresh repo log rows and root badge", func() bool {
		return tt.HasExactText("@") && tt.HasExactText("root") && tt.HasExactText("Change qqqqqqqq")
	})

	// Context menu on root() row: mutating/abandon actions must be disabled; copy works.
	if err := tt.RightClick("root"); err != nil {
		t.Fatalf("right-click root row: %v", err)
	}
	if err := tt.ChooseMenuItem("Abandon revision (M2)"); err == nil {
		t.Fatalf("expected Abandon revision (M2) on root() to be disabled, but ChooseMenuItem succeeded")
	}
	if err := tt.RightClick("root"); err != nil {
		t.Fatalf("re-open right-click menu on root row: %v", err)
	}
	if err := tt.ChooseMenuItem("Copy Commit ID"); err != nil {
		t.Fatalf("choose Copy Commit ID on root: %v", err)
	}
	if len(copied) != 1 || copied[0] != rootID {
		t.Fatalf("copied = %v, want [%s]", copied, rootID)
	}

	assertZeroUntracked(t, tt)
}

func TestWorkspace_ConflictedBookmarkAndDivergentChanges(t *testing.T) {
	h1 := "11111111"
	h2 := "22222222"
	divCommit0 := strings.Repeat("d", 40)
	divCommit1 := strings.Repeat("e", 40)
	originCommit := strings.Repeat("f", 40)
	inhCommit := strings.Repeat("9", 40)
	off0 := 0
	off1 := 1

	rows := []jj.CommitNode{
		{
			CommitID:        inhCommit,
			CommitShort:     jj.Shortest{Prefix: "99", Rest: "999999"},
			ChangeID:        "mmmmm111111111111111111111111111",
			ChangeShort:     jj.Shortest{Prefix: "mm", Rest: "mmm111"},
			WC:              true,
			Conflict:        true,
			ParentsConflict: true,
			Parents:         []string{originCommit},
			Subject:         "child on top of conflict",
		},
		{
			CommitID:        originCommit,
			CommitShort:     jj.Shortest{Prefix: "ff", Rest: "ffffff"},
			ChangeID:        "oooo0111111111111111111111111111",
			ChangeShort:     jj.Shortest{Prefix: "oo", Rest: "oo0111"},
			Conflict:        true,
			ParentsConflict: false,
			LocalBookmarks: []jj.BookmarkRef{
				{Name: "topic", Conflict: true, Target: []*string{nil, &h1, &h2}},
			},
			Subject: "origin conflict",
		},
		{
			CommitID:     divCommit0,
			CommitShort:  jj.Shortest{Prefix: "dd", Rest: "dddddd"},
			ChangeID:     "kxyz0000000000000000000000000000",
			ChangeShort:  jj.Shortest{Prefix: "kx", Rest: "yz0000"},
			Divergent:    true,
			ChangeOffset: &off0,
			Subject:      "identical subject",
		},
		{
			CommitID:     divCommit1,
			CommitShort:  jj.Shortest{Prefix: "ee", Rest: "eeeeee"},
			ChangeID:     "kxyz0000000000000000000000000000",
			ChangeShort:  jj.Shortest{Prefix: "kx", Rest: "yz0000"},
			Divergent:    true,
			ChangeOffset: &off1,
			Subject:      "identical subject",
		},
	}

	var logLines []string
	byID := map[string]jj.CommitNode{}
	for _, r := range rows {
		byID[r.CommitID] = r
		logLines = append(logLines, encodeLogLine("○ ", r))
	}
	logOutput := strings.Join(logLines, "\n")

	runner := &fakejj.Runner{
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			if len(args) >= 2 && args[0] == "op" && args[1] == "log" {
				return jj.Result{Stdout: []byte("op2")}, nil
			}
			rev := argAfter(args, "-r")
			tpl := argAfter(args, "-T")
			if strings.Contains(tpl, `\"description\":`) {
				if n, ok := byID[rev]; ok {
					return jj.Result{Stdout: []byte(encodeDetailsLine(nodeToDetails(n, n.Subject)))}, nil
				}
			}
			return jj.Result{}, nil
		},
		OnStream: func(_ context.Context, fn jj.StreamFunc, args ...string) (jj.Result, error) {
			for _, line := range strings.Split(logOutput, "\n") {
				if err := fn([]byte(line)); err != nil {
					return jj.Result{}, err
				}
			}
			return jj.Result{}, nil
		},
	}

	_, model := newTestWorkspaceService(t, jj.WorkspaceLayout{
		WorkspaceRoot: "/tmp/conflict-div-repo",
	}, runner)

	tt := ui.NewTester(model.View, 1100, 720)
	t.Cleanup(tt.Close)

	waitUI(t, tt, "conflicted bookmark, inherited conflict, and divergent rows", func() bool {
		return tt.HasExactText("topic??") &&
			tt.HasExactText("inherited conflict") &&
			tt.HasExactText("conflict") &&
			tt.HasExactText("Inherited conflict: conflict propagated from a parent revision.")
	})

	// Both divergent copies render with /0 and /1 offsets and select independently by CommitID.
	if !tt.HasExactText("yz0000/0") || !tt.HasExactText("yz0000/1") {
		t.Fatalf("expected divergent /0 and /1 labels in %q", tt.Texts())
	}

	if err := tt.Click("topic??"); err != nil {
		t.Fatalf("select origin conflict row: %v", err)
	}
	waitUI(t, tt, "origin conflict banner", func() bool {
		return tt.HasExactText("Origin conflict: conflict introduced in this revision.")
	})

	if err := tt.Click("yz0000/0"); err != nil {
		t.Fatalf("select divergent /0: %v", err)
	}
	waitUI(t, tt, "divergent /0 commit selected", func() bool {
		return model.SelectedCommitID.Peek() == divCommit0 && tt.HasExactText("Change kxyz0000/0")
	})

	if err := tt.Click("yz0000/1"); err != nil {
		t.Fatalf("select divergent /1: %v", err)
	}
	waitUI(t, tt, "divergent /1 commit selected", func() bool {
		return model.SelectedCommitID.Peek() == divCommit1 && tt.HasExactText("Change kxyz0000/1")
	})

	assertZeroUntracked(t, tt)
}

func TestWorkspace_PreFlightDiffCardsLayoutToggleAndSnapshotWarning(t *testing.T) {
	parentID := strings.Repeat("1", 40)
	commitID := strings.Repeat("2", 40)

	hugeContent := strings.Repeat("x", repo.MaxInlineFileBytes+128)
	patchText := strings.Join([]string{
		"diff --git a/main.go b/main.go",
		"index 1111111..2222222 100644",
		"--- a/main.go",
		"+++ b/main.go",
		"@@ -1 +1 @@",
		"-package old",
		"+package main",
		"diff --git a/bin.dat b/bin.dat",
		"new file mode 100644",
		"index 0000000..3333333",
		"GIT binary patch",
		"literal 4",
		"LcmZQzU|<5P002M$",
		"",
		"diff --git a/link b/link",
		"new file mode 120000",
		"index 0000000..4444444",
		"--- /dev/null",
		"+++ b/link",
		"@@ -0,0 +1 @@",
		"+target/file",
		"diff --git a/script.sh b/script.sh",
		"old mode 100644",
		"new mode 100755",
		"diff --git a/huge.txt b/huge.txt",
		"--- a/huge.txt",
		"+++ b/huge.txt",
		"@@ -1 +1 @@",
		"-small",
		"+big",
	}, "\n")

	filesJSON := strings.Join([]string{
		`{"path":"main.go","status":"modified","source_path":"main.go","file_type":"file","executable":false,"conflict":false,"conflict_sides":0}`,
		`{"path":"bin.dat","status":"added","source_path":"bin.dat","file_type":"file","executable":false,"conflict":false,"conflict_sides":0}`,
		`{"path":"link","status":"added","source_path":"link","file_type":"symlink","executable":false,"conflict":false,"conflict_sides":0}`,
		`{"path":"script.sh","status":"modified","source_path":"script.sh","file_type":"file","executable":true,"conflict":false,"conflict_sides":0}`,
		`{"path":"huge.txt","status":"modified","source_path":"huge.txt","file_type":"file","executable":false,"conflict":false,"conflict_sides":0}`,
	}, "\n")

	node := jj.CommitNode{
		CommitID:    commitID,
		CommitShort: jj.Shortest{Prefix: "22", Rest: "222222"},
		ChangeID:    "pppppppppppppppppppppppppppppppp",
		ChangeShort: jj.Shortest{Prefix: "pp", Rest: "pppppp"},
		WC:          true,
		Parents:     []string{parentID},
		Subject:     "mixed file changes",
	}

	runner := &fakejj.Runner{
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			if len(args) >= 2 && args[0] == "op" && args[1] == "log" {
				return jj.Result{Stdout: []byte("op3")}, nil
			}
			if args[0] == "diff" {
				return jj.Result{Stdout: []byte(patchText)}, nil
			}
			if len(args) >= 5 && args[0] == "file" && args[1] == "show" {
				rev := argAfter(args, "-r")
				p := args[len(args)-1]
				switch p {
				case jj.FilesetRootFile("main.go"):
					if rev == parentID {
						return jj.Result{Stdout: []byte("package old\n")}, nil
					}
					return jj.Result{Stdout: []byte("package main\n")}, nil
				case jj.FilesetRootFile("huge.txt"):
					if rev == parentID {
						return jj.Result{Stdout: []byte("small\n")}, nil
					}
					return jj.Result{Stdout: []byte(hugeContent)}, nil
				}
			}
			tpl := argAfter(args, "-T")
			if strings.Contains(tpl, "diff.files()") {
				return jj.Result{Stdout: []byte(filesJSON)}, nil
			}
			if strings.Contains(tpl, `\"description\":`) {
				return jj.Result{Stdout: []byte(encodeDetailsLine(nodeToDetails(node, "mixed file changes")))}, nil
			}
			return jj.Result{}, nil
		},
		OnStream: func(_ context.Context, fn jj.StreamFunc, args ...string) (jj.Result, error) {
			_ = fn([]byte(encodeLogLine("@ ", node)))
			return jj.Result{}, nil
		},
	}

	_, model := newTestWorkspaceService(t, jj.WorkspaceLayout{
		WorkspaceRoot: "/tmp/preflight-repo",
	}, runner)

	tt := ui.NewTester(model.View, 1200, 760)
	t.Cleanup(tt.Close)

	waitUI(t, tt, "5 files loaded", func() bool {
		return tt.HasExactText("Files (5)") && tt.HasExactText("View: Unified")
	})

	// Toggle Unified -> Split via toolbar button.
	if err := tt.Click("View: Unified"); err != nil {
		t.Fatalf("click View: Unified: %v", err)
	}
	if !tt.HasExactText("View: Split") || model.DiffLayout.Peek() != editor.DiffSplit {
		t.Fatalf("expected Split layout after toggle; texts=%q", tt.Texts())
	}

	// Binary notice card.
	if err := tt.Click("[A] bin.dat (binary)"); err != nil {
		t.Fatalf("select binary file: %v", err)
	}
	if !tt.HasExactText("Binary / Non-UTF-8 File") {
		t.Fatalf("expected binary notice card in %q", tt.Texts())
	}

	// Symlink notice card.
	if err := tt.Click("[A] link (symlink)"); err != nil {
		t.Fatalf("select symlink file: %v", err)
	}
	if !tt.HasExactText("Symbolic Link (120000)") {
		t.Fatalf("expected symlink notice card in %q", tt.Texts())
	}

	// Mode-only notice card.
	if err := tt.Click("[M] script.sh (mode, +x)"); err != nil {
		t.Fatalf("select mode-only file: %v", err)
	}
	if !tt.HasExactText("File Mode Change") {
		t.Fatalf("expected mode change notice card in %q", tt.Texts())
	}

	// >1 MiB card + explicit Load patch anyway.
	if err := tt.Click("[M] huge.txt (>1 MiB)"); err != nil {
		t.Fatalf("select >1 MiB file: %v", err)
	}
	if !tt.HasExactText("Large File (> 1 MiB)") {
		t.Fatalf("expected large file notice card in %q", tt.Texts())
	}
	if err := tt.Click("Load patch anyway"); err != nil {
		t.Fatalf("click Load patch anyway: %v", err)
	}
	if model.ForceLoadPath.Peek() != "huge.txt" || tt.HasExactText("Large File (> 1 MiB)") {
		t.Fatalf("expected Load patch anyway to replace notice card with patch DiffView")
	}

	// Snapshot >1 MiB refusal warning banner.
	model.NotifySnapshotWarning("Refusing to snapshot oversized file archive.zip (>1 MiB)")
	tt.Frame()
	if !tt.HasText("oversized file archive.zip") {
		t.Fatalf("expected snapshot warning banner in %q", tt.Texts())
	}

	assertZeroUntracked(t, tt)
}

func TestWorkspace_SecondaryWorkspaceStaleBannerAndWatchWarning(t *testing.T) {
	node := jj.CommitNode{
		CommitID:      strings.Repeat("5", 40),
		CommitShort:   jj.Shortest{Prefix: "55", Rest: "555555"},
		ChangeID:      "ssssssssssssssssssssssssssssssss",
		ChangeShort:   jj.Shortest{Prefix: "ss", Rest: "ssssss"},
		WC:            true,
		WorkingCopies: []string{"feature-ws"},
		Subject:       "secondary work",
	}

	runner := &fakejj.Runner{
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			if len(args) >= 2 && args[0] == "op" && args[1] == "log" {
				return jj.Result{Stdout: []byte("op5")}, nil
			}
			tpl := argAfter(args, "-T")
			if strings.Contains(tpl, `\"description\":`) {
				return jj.Result{Stdout: []byte(encodeDetailsLine(nodeToDetails(node, "secondary work")))}, nil
			}
			return jj.Result{}, nil
		},
		OnStream: func(_ context.Context, fn jj.StreamFunc, args ...string) (jj.Result, error) {
			_ = fn([]byte(encodeLogLine("@ ", node)))
			return jj.Result{}, nil
		},
	}

	_, model := newTestWorkspaceService(t, jj.WorkspaceLayout{
		WorkspaceRoot: "/tmp/secondary-ws",
		IsSecondary:   true,
		Colocated:     true,
	}, runner)

	tt := ui.NewTester(model.View, 1000, 680)
	t.Cleanup(tt.Close)

	waitUI(t, tt, "secondary workspace badges", func() bool {
		return tt.HasExactText("secondary workspace") &&
			tt.HasExactText("colocated git") &&
			tt.HasExactText("feature-ws@")
	})

	model.NotifyStale(true, "stale at op9")
	model.NotifyWatchWarning("inotify limit reached; falling back to focus refresh")
	tt.Frame()

	if !tt.HasExactText("Working copy is stale — automatic snapshots paused.") ||
		!tt.HasExactText("stale at op9") ||
		!tt.HasText("inotify limit reached") {
		t.Fatalf("missing stale/watch warning banners in %q", tt.Texts())
	}

	assertZeroUntracked(t, tt)
}

func TestWorkspace_RevsetDefaultNoneMalformedPreservesPriorRows(t *testing.T) {
	c1 := strings.Repeat("c", 40)
	node := jj.CommitNode{
		CommitID:    c1,
		CommitShort: jj.Shortest{Prefix: "cc", Rest: "cccccc"},
		ChangeID:    "rrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrr",
		ChangeShort: jj.Shortest{Prefix: "rr", Rest: "rrrrrr"},
		WC:          true,
		Subject:     "valid commit row",
	}

	runner := &fakejj.Runner{
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			if len(args) >= 2 && args[0] == "op" && args[1] == "log" {
				return jj.Result{Stdout: []byte("op6")}, nil
			}
			tpl := argAfter(args, "-T")
			if strings.Contains(tpl, `\"description\":`) {
				return jj.Result{Stdout: []byte(encodeDetailsLine(nodeToDetails(node, "valid commit row")))}, nil
			}
			return jj.Result{}, nil
		},
		OnStream: func(_ context.Context, fn jj.StreamFunc, args ...string) (jj.Result, error) {
			rev := argAfter(args, "-r")
			switch rev {
			case "", "::@":
				_ = fn([]byte(encodeLogLine("@ ", node)))
				return jj.Result{}, nil
			case "none()":
				return jj.Result{}, nil
			default:
				return jj.Result{Stderr: []byte("Syntax error in revset")},
					errors.New("Syntax error in revset")
			}
		},
	}

	_, model := newTestWorkspaceService(t, jj.WorkspaceLayout{
		WorkspaceRoot: "/tmp/revset-repo",
	}, runner)

	tt := ui.NewTester(model.View, 1100, 720)
	t.Cleanup(tt.Close)

	waitUI(t, tt, "default revset initial rows", func() bool {
		return tt.HasExactText("valid commit row")
	})

	// Verify initial "default" call omitted "-r".
	foundLogWithoutR := false
	for _, call := range runner.RecordedCalls() {
		if len(call) > 0 && call[0] == "log" && !hasArg(call, "--no-graph") && !hasArg(call, "-r") {
			foundLogWithoutR = true
			break
		}
	}
	if !foundLogWithoutR {
		t.Fatalf("expected default revset to omit -r; calls=%v", runner.RecordedCalls())
	}

	// Malformed revset preserves prior valid rows + shows inline error banner.
	model.RevsetDraft.Set("bad((")
	model.ApplyRevset("bad((")
	waitUI(t, tt, "malformed revset error banner", func() bool {
		return tt.HasText("Syntax error in revset")
	})
	if !tt.HasExactText("valid commit row") || len(model.Rows.Peek()) != 1 {
		t.Fatalf("expected prior valid rows to remain visible during revset error")
	}

	// none() shows empty state.
	model.RevsetDraft.Set("none()")
	model.ApplyRevset("none()")
	waitUI(t, tt, "empty state for none()", func() bool {
		return tt.HasExactText("No matching revisions")
	})

	// Recover with valid preset "::@".
	if err := tt.Click("::@"); err != nil {
		t.Fatalf("click ::@ preset: %v", err)
	}
	waitUI(t, tt, "valid rows after ::@ preset", func() bool {
		return tt.HasExactText("valid commit row")
	})

	assertZeroUntracked(t, tt)
}

func TestWorkspace_ShortcutsPaletteCmdLogActivateAndFocusSafety(t *testing.T) {
	c1 := strings.Repeat("1", 40)
	c2 := strings.Repeat("2", 40)
	n1 := jj.CommitNode{
		CommitID:    c1,
		CommitShort: jj.Shortest{Prefix: "11", Rest: "111111"},
		ChangeID:    "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ChangeShort: jj.Shortest{Prefix: "aa", Rest: "aaaaaa"},
		WC:          true,
		Parents:     []string{c2},
		Subject:     "top revision",
	}
	n2 := jj.CommitNode{
		CommitID:    c2,
		CommitShort: jj.Shortest{Prefix: "22", Rest: "222222"},
		ChangeID:    "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		ChangeShort: jj.Shortest{Prefix: "bb", Rest: "bbbbbb"},
		Subject:     "second revision",
	}

	runner := &fakejj.Runner{
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			if len(args) >= 2 && args[0] == "op" && args[1] == "log" {
				return jj.Result{Stdout: []byte("op7")}, nil
			}
			rev := argAfter(args, "-r")
			tpl := argAfter(args, "-T")
			if strings.Contains(tpl, `\"description\":`) {
				if rev == c2 {
					return jj.Result{Stdout: []byte(encodeDetailsLine(nodeToDetails(n2, "second revision")))}, nil
				}
				return jj.Result{Stdout: []byte(encodeDetailsLine(nodeToDetails(n1, "top revision")))}, nil
			}
			return jj.Result{}, nil
		},
		OnStream: func(_ context.Context, fn jj.StreamFunc, args ...string) (jj.Result, error) {
			_ = fn([]byte(encodeLogLine("@ ", n1)))
			_ = fn([]byte(encodeLogLine("○ ", n2)))
			return jj.Result{}, nil
		},
	}

	_, model := newTestWorkspaceService(t, jj.WorkspaceLayout{
		WorkspaceRoot: "/tmp/shortcuts-repo",
	}, runner)

	tt := ui.NewTester(model.View, 1100, 720)
	t.Cleanup(tt.Close)

	waitUI(t, tt, "two revisions loaded", func() bool {
		return tt.HasExactText("top revision") && tt.HasExactText("second revision") && model.SelectedCommitID.Peek() == c1
	})

	// Command Log drawer toggle via Cmd+L.
	tt.Key(ui.Cmd, ui.KeyL)
	tt.Frame()
	if !model.CmdLogOpen.Peek() || !tt.HasExactText("Clear Log") {
		t.Fatalf("expected Command Log drawer open on Cmd+L; texts=%q", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyL)
	tt.Frame()
	if model.CmdLogOpen.Peek() {
		t.Fatalf("expected Command Log drawer closed on second Cmd+L")
	}

	// Prove zero untracked reads across all workspace/log/details/diff/cmdlog views
	// before opening upstream MyGo's command.Palette.
	assertZeroUntracked(t, tt)

	// Command Palette Cmd+K -> type "Split" -> Enter toggles Diff Split view.
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	if !model.Palette.Open.Peek() {
		t.Fatalf("expected Command Palette open on Cmd+K")
	}
	tt.Type("Split")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if model.DiffLayout.Peek() != editor.DiffSplit {
		t.Fatalf("expected Split diff layout after palette command")
	}

	// Focus Revisions list: j / k move selection, Enter triggers List.OnActivate.
	if err := tt.Focus("Revisions"); err != nil {
		t.Fatalf("focus Revisions list: %v", err)
	}
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	if model.SelectedCommitID.Peek() != c2 {
		t.Fatalf("after j selection = %q, want %q", model.SelectedCommitID.Peek(), c2)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if model.ActivatedCommit().Peek() != c2 {
		t.Fatalf("after Enter activated = %q, want %q", model.ActivatedCommit().Peek(), c2)
	}
	tt.Key(0, ui.KeyK)
	tt.Frame()
	if model.SelectedCommitID.Peek() != c1 {
		t.Fatalf("after k selection = %q, want %q", model.SelectedCommitID.Peek(), c1)
	}

	// '/' focuses revset input, and typing "j/abc" must edit text without moving list selection!
	tt.Key(0, ui.KeySlash)
	tt.Frame()
	model.RevsetDraft.Set("")
	tt.Type("j/abc")
	tt.Frame()
	if got := model.RevsetDraft.Peek(); got != "j/abc" {
		t.Fatalf("revset draft after typing j/abc = %q, want %q", got, "j/abc")
	}
	if model.SelectedCommitID.Peek() != c1 {
		t.Fatalf("typing j/k while revset focused leaked to list selection: got %q, want %q", model.SelectedCommitID.Peek(), c1)
	}

	assertZeroAppUntracked(t, tt)
}

func TestWorkspace_ToastStackUndoRedoAndWarnings(t *testing.T) {
	// 1. Standalone toast stack cap (max 3) and auto-dismiss timer dispatched on UI goroutine.
	dispCh := make(chan func(), 16)
	st := toast.NewState(35*time.Millisecond, func(fn func()) {
		dispCh <- fn
	})
	for i := 1; i <= 4; i++ {
		st.Push("msg-"+string(rune('0'+i)), toast.SeverityInfo, "", nil)
	}
	items := st.Items.Peek()
	if len(items) != 3 || items[0].Message != "msg-2" || items[2].Message != "msg-4" {
		st.Close()
		t.Fatalf("expected newest 3 toasts [msg-2..msg-4], got %+v", items)
	}
	deadline := time.After(time.Second)
	for len(st.Items.Peek()) > 0 {
		select {
		case fn := <-dispCh:
			fn()
		case <-deadline:
			st.Close()
			t.Fatalf("expected auto-dismiss to clear toasts, got %+v", st.Items.Peek())
		}
	}
	st.Close()

	// 2. Workspace integration: write op -> Undo toast button -> Cmd+Z / Cmd+Shift+Z + focus guard + warning toast.
	c1 := strings.Repeat("1", 40)
	n1 := jj.CommitNode{
		CommitID:    c1,
		CommitShort: jj.Shortest{Prefix: "11", Rest: "111111"},
		ChangeID:    "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ChangeShort: jj.Shortest{Prefix: "aa", Rest: "aaaaaa"},
		WC:          true,
		Subject:     "work in progress",
	}

	runner := &fakejj.Runner{
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			if len(args) >= 2 && args[0] == "op" && args[1] == "log" {
				return jj.Result{Stdout: []byte("op10")}, nil
			}
			tpl := argAfter(args, "-T")
			if strings.Contains(tpl, `\"description\":`) {
				return jj.Result{Stdout: []byte(encodeDetailsLine(nodeToDetails(n1, "work in progress")))}, nil
			}
			return jj.Result{}, nil
		},
		OnWrite: func(_ context.Context, args ...string) (jj.Result, error) {
			if len(args) >= 2 && args[0] == "bookmark" && args[1] == "move" {
				return jj.Result{Stderr: []byte("Warning: Moving bookmarks backwards or sideways: main\n")}, nil
			}
			return jj.Result{}, nil
		},
		OnWriteStdin: func(_ context.Context, stdin []byte, args ...string) (jj.Result, error) {
			return jj.Result{}, nil
		},
		OnStream: func(_ context.Context, fn jj.StreamFunc, args ...string) (jj.Result, error) {
			_ = fn([]byte(encodeLogLine("@ ", n1)))
			return jj.Result{}, nil
		},
	}

	_, model := newTestWorkspaceService(t, jj.WorkspaceLayout{
		WorkspaceRoot: "/tmp/toast-undo-repo",
	}, runner)

	tt := ui.NewTester(model.View, 1100, 720)
	t.Cleanup(tt.Close)

	waitUI(t, tt, "initial row rendered", func() bool {
		return tt.HasExactText("work in progress")
	})

	countRecorded := func(cmd string) int {
		n := 0
		for _, c := range runner.RecordedCalls() {
			if len(c) > 0 && c[0] == cmd {
				n++
			}
		}
		return n
	}

	// Undoable write shows completion toast with clickable Undo button.
	model.RunWriteOp(repo.WriteOp{
		Label:    "Describe change",
		Args:     jj.DescribeStdinArgs(c1),
		Stdin:    []byte("new description"),
		HasStdin: true,
		Undoable: true,
	}, nil)
	waitUI(t, tt, "describe completion toast", func() bool {
		return tt.HasExactText("Describe change completed")
	})
	if err := tt.Click("Toast Undo"); err != nil {
		t.Fatalf("click toast Undo: %v", err)
	}
	waitUI(t, tt, "undo toast after clicking Toast Undo", func() bool {
		return countRecorded("undo") == 1 && tt.HasExactText("Undid last operation") && !tt.HasExactText("Describe change completed")
	})

	// Cmd+Shift+Z executes Redo; Cmd+Z executes Undo (only outside text fields).
	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	waitUI(t, tt, "redo call via Cmd+Shift+Z", func() bool {
		return countRecorded("redo") == 1
	})
	tt.Key(ui.Cmd, ui.KeyZ)
	waitUI(t, tt, "undo call via Cmd+Z", func() bool {
		return countRecorded("undo") == 2
	})

	// Focusing revset input protects typing/text-undo from hijacking Cmd+Z.
	if err := tt.Focus("Revset (default, ::@, mine(), description(substring:\"...\"))"); err != nil {
		t.Fatalf("focus revset bar: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if countRecorded("undo") != 2 {
		t.Fatalf("Cmd+Z inside focused revset input triggered jj undo! count=%d", countRecorded("undo"))
	}

	// Warning from write queue surfaces warning toast.
	model.RunWriteOp(repo.WriteOp{
		Label:    "Move bookmark",
		Args:     jj.BookmarkMoveArgs("", c1, "main"),
		Undoable: true,
	}, nil)
	waitUI(t, tt, "bookmark warning toast", func() bool {
		return tt.HasExactText("Bookmark moved backwards or sideways")
	})

	assertZeroUntracked(t, tt)
}
