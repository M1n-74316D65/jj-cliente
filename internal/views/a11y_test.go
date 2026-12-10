package views_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/fakejj"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/views/start"
)

func TestAccessibility_StartScreenTabTraversalAndRoles(t *testing.T) {
	m := start.NewModel("jj not found", false, []string{
		filepath.Join("/tmp", "alpha-repo"),
	}, nil)
	m.OnOpenPath = func(string) {}
	m.OnRemoveRecent = func(string) {}
	t.Cleanup(m.Close)

	tt := ui.NewTester(func() { start.View(m) }, 900, 640)
	t.Cleanup(tt.Close)

	if _, ok := tt.AccessByRole(ui.RoleMain, "Start screen"); !ok {
		t.Fatalf("missing RoleMain Start screen in access tree: %+v", tt.AccessAll())
	}
	if _, ok := tt.AccessByRole(ui.RoleAlert, ""); !ok {
		t.Fatalf("missing RoleAlert banner for missing jj on Start screen")
	}

	targets := []string{
		"Open Repository…",
		"Clone Repository…",
		"Initialize Repository…",
		"Path to local Jujutsu workspace...",
		"Open",
		"alpha-repo",
		"Remove",
	}
	reached := make(map[string]bool, len(targets))
	for step := 0; step < 25; step++ {
		tt.Key(0, ui.KeyTab)
		for _, target := range targets {
			if tt.Focused(target) {
				reached[target] = true
			}
		}
	}
	for _, target := range targets {
		if !reached[target] {
			t.Errorf("Start screen Tab traversal did not reach interactive control %q", target)
		}
	}

	assertZeroUntracked(t, tt)
}

func TestAccessibility_WorkspaceRolesRowLabelsAndTabTraversal(t *testing.T) {
	wcNode := jj.CommitNode{
		CommitID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ChangeID: "kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk",
		Subject:  "Implement accessible UI",
		Author:   jj.Signature{Name: "Ada Lovelace", Email: "ada@example.com", Timestamp: "2026-01-01T00:00:00Z"},
		ChangeShort: jj.Shortest{
			Prefix: "kkkk",
			Rest:   "kkkk",
		},
		CommitShort: jj.Shortest{
			Prefix: "aaaa",
			Rest:   "aaaa",
		},
		LocalBookmarks: []jj.BookmarkRef{{Name: "main"}},
		WC:             true,
		Conflict:       true,
	}
	parentNode := jj.CommitNode{
		CommitID:  jj.RootCommitID,
		ChangeID:  jj.RootCommitID,
		Immutable: true,
		Root:      true,
		ChangeShort: jj.Shortest{
			Prefix: "zzzz",
			Rest:   "zzzz",
		},
	}

	r := &fakejj.Runner{
		OnStream: func(_ context.Context, fn jj.StreamFunc, _ ...string) (jj.Result, error) {
			_ = fn([]byte(encodeLogLine("@  ", wcNode)))
			_ = fn([]byte(encodeLogLine("◆  ", parentNode)))
			return jj.Result{}, nil
		},
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			if len(args) >= 2 && args[0] == "op" && args[1] == "log" {
				return jj.Result{Stdout: []byte("op1\n")}, nil
			}
			tpl := argAfter(args, "-T")
			if (len(args) > 0 && args[0] == "diff") || hasArg(args, "diff") || strings.Contains(tpl, "diff.files()") {
				return jj.Result{}, nil
			}
			if hasArg(args, "bookmark") {
				return jj.Result{}, nil
			}
			return jj.Result{Stdout: []byte(encodeDetailsLine(nodeToDetails(wcNode, "Implement accessible UI")))}, nil
		},
	}

	layout := jj.WorkspaceLayout{
		WorkspaceRoot: "/tmp/a11y-repo",
		RepoDir:       "/tmp/a11y-repo/.jj/repo",
	}
	_, model := newTestWorkspaceService(t, layout, r)

	tt := ui.NewTester(func() { model.View() }, 1200, 800)
	t.Cleanup(tt.Close)

	waitUI(t, tt, "accessible log rows loaded", func() bool {
		return len(model.Rows.Peek()) >= 2 && model.Revision.Peek() != nil
	})

	if _, ok := tt.AccessByRole(ui.RoleToolbar, "Repository toolbar"); !ok {
		t.Fatalf("missing RoleToolbar Repository toolbar in access tree")
	}
	if _, ok := tt.AccessByRole(ui.RoleSplitter, "Divider"); !ok {
		t.Fatalf("missing RoleSplitter Divider in access tree")
	}
	if _, ok := tt.AccessByRole(ui.RoleRegion, "Repository log and bookmarks"); !ok {
		t.Fatalf("missing RoleRegion for log/bookmarks pane")
	}
	if _, ok := tt.AccessByRole(ui.RoleRegion, "Revision details and changes"); !ok {
		t.Fatalf("missing RoleRegion for details/diff pane")
	}

	foundRichLabel := false
	for _, info := range tt.AccessAll() {
		name := info.Name
		if strings.Contains(name, "Change kkkkkkkk") &&
			strings.Contains(name, "Ada Lovelace") &&
			strings.Contains(name, "bookmarks main") &&
			strings.Contains(name, "conflict") &&
			strings.Contains(name, "Implement accessible UI") {
			foundRichLabel = true
			break
		}
	}
	if !foundRichLabel {
		t.Fatalf("did not find rich AccessibleRowLabel in access tree: %+v", tt.AccessAll())
	}

	workspaceTargets := []string{
		"Fetch",
		"Push",
		"Undo",
		"Redo",
		"Refresh",
		"Op Log",
		"Palette",
		`Revset (default, ::@, mine(), description(substring:"..."))`,
		"Filter",
		"Revisions",
		"Divider",
	}
	reached := make(map[string]bool, len(workspaceTargets))
	for step := 0; step < 80 && len(reached) < len(workspaceTargets); step++ {
		tt.Key(0, ui.KeyTab)
		for _, target := range workspaceTargets {
			if tt.Focused(target) {
				reached[target] = true
			}
		}
	}
	for _, target := range workspaceTargets {
		if !reached[target] {
			t.Errorf("Workspace Tab traversal did not reach control %q (reached=%v)", target, reached)
		}
	}

	assertZeroUntracked(t, tt)
}
