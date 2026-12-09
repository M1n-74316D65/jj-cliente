package views_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/fakejj"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/views/workspace"
)

func TestWorkspace_RevisionMutationsAndGuards(t *testing.T) {
	var mu sync.Mutex
	curOp := "op-mut-1"

	cidWC := strings.Repeat("1", 40)
	cidA := strings.Repeat("2", 40)
	cidB := strings.Repeat("3", 40)
	cidImm := strings.Repeat("4", 40)
	cidRoot := "0000000000000000000000000000000000000000"

	rows := []jj.CommitNode{
		{
			CommitID:    cidWC,
			ChangeID:    "chg_wc",
			Parents:     []string{cidA},
			Subject:     "wc node",
			WC:          true,
			ChangeShort: jj.Shortest{Prefix: "wc", Rest: "0"},
			CommitShort: jj.Shortest{Prefix: "11", Rest: "0"},
		},
		{
			CommitID:    cidA,
			ChangeID:    "chg_a",
			Parents:     []string{cidB},
			Subject:     "feat a",
			ChangeShort: jj.Shortest{Prefix: "fa", Rest: "0"},
			CommitShort: jj.Shortest{Prefix: "22", Rest: "0"},
		},
		{
			CommitID:    cidB,
			ChangeID:    "chg_b",
			Parents:     []string{cidImm},
			Subject:     "feat b",
			ChangeShort: jj.Shortest{Prefix: "fb", Rest: "0"},
			CommitShort: jj.Shortest{Prefix: "33", Rest: "0"},
		},
		{
			CommitID:    cidImm,
			ChangeID:    "chg_imm",
			Parents:     []string{cidRoot},
			Subject:     "release tag",
			Immutable:   true,
			ChangeShort: jj.Shortest{Prefix: "im", Rest: "0"},
			CommitShort: jj.Shortest{Prefix: "44", Rest: "0"},
		},
		{
			CommitID:  cidRoot,
			ChangeID:  "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz",
			Immutable: true,
			Root:      true,
			Empty:     true,
		},
	}

	detailsFor := func(cid string) (jj.CommitDetails, bool) {
		for _, r := range rows {
			if r.CommitID == cid || (cid == "@" && r.WC) {
				return nodeToDetails(r, r.Subject+"\n"), true
			}
		}
		return jj.CommitDetails{}, false
	}

	runner := &fakejj.Runner{
		OnStream: func(_ context.Context, fn jj.StreamFunc, args ...string) (jj.Result, error) {
			if hasArg(args, "log") {
				prefixes := []string{"@  ", "o  ", "o  ", "◆  ", "~  "}
				for i, r := range rows {
					if fn != nil {
						fn([]byte(encodeLogLine(prefixes[i], r) + "\n"))
					}
				}
			}
			return jj.Result{}, nil
		},
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			switch {
			case hasArg(args, "op") && hasArg(args, "log"):
				mu.Lock()
				id := curOp
				mu.Unlock()
				return jj.Result{Stdout: []byte(id + "\n")}, nil
			case hasArg(args, "log"):
				if argAfter(args, "-T") == jj.DetailsTemplate(testVersion()) {
					if det, ok := detailsFor(argAfter(args, "-r")); ok {
						return jj.Result{Stdout: []byte(encodeDetailsLine(det) + "\n")}, nil
					}
				}
				return jj.Result{}, nil
			case hasArg(args, "diff"):
				return jj.Result{}, nil
			}
			return jj.Result{}, nil
		},
		OnWrite: func(_ context.Context, args ...string) (jj.Result, error) {
			mu.Lock()
			curOp = "op-mut-" + strings.Join(args[:min(2, len(args))], "_")
			mu.Unlock()
			return jj.Result{}, nil
		},
	}

	rootDir := t.TempDir()
	svc := repo.NewService(repo.ServiceOptions{
		Layout: jj.WorkspaceLayout{
			WorkspaceRoot: rootDir,
			RepoDir:       rootDir,
		},
		Version:          testVersion(),
		Runner:           runner,
		SnapshotDebounce: 10 * time.Millisecond,
	})
	defer svc.Close()

	model := workspace.NewModel(svc, nil, nil)
	tt := ui.NewTester(model.View, 1200, 850)

	waitUI(t, tt, "rows loaded", func() bool {
		return len(model.Rows.Peek()) == 5 && tt.HasExactText("feat a")
	})

	callMatches := func(pred func([]string) bool) bool {
		for _, c := range runner.RecordedCalls() {
			if pred(c) {
				return true
			}
		}
		return false
	}
	countMatching := func(pred func([]string) bool) int {
		n := 0
		for _, c := range runner.RecordedCalls() {
			if pred(c) {
				n++
			}
		}
		return n
	}
	waitCall := func(desc string, pred func([]string) bool) {
		waitUI(t, tt, desc, func() bool { return callMatches(pred) })
	}

	// Single-row context menu mutations on feat a (cidA).
	chooseOnRow := func(rowText, item string) {
		if err := tt.RightClick(rowText); err != nil {
			t.Fatalf("right-click %q: %v", rowText, err)
		}
		if err := tt.ChooseMenuItem(item); err != nil {
			t.Fatalf("choose %q on %q: %v", item, rowText, err)
		}
	}
	expectDisabled := func(rowText, item string) {
		if err := tt.RightClick(rowText); err != nil {
			t.Fatalf("right-click %q: %v", rowText, err)
		}
		if err := tt.ChooseMenuItem(item); err == nil {
			t.Fatalf("expected %q on %q to be disabled, but succeeded", item, rowText)
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
	}

	chooseOnRow("feat a", "New child")
	waitCall("new child", func(c []string) bool {
		return hasArg(c, "new") && argAfter(c, "-r") == cidA
	})

	chooseOnRow("feat a", "New after")
	waitCall("new after", func(c []string) bool {
		return hasArg(c, "new") && argAfter(c, "-A") == cidA
	})

	chooseOnRow("feat a", "New before")
	waitCall("new before", func(c []string) bool {
		return hasArg(c, "new") && argAfter(c, "-B") == cidA
	})

	chooseOnRow("feat a", "Edit")
	waitCall("edit mutable", func(c []string) bool {
		return hasArg(c, "edit") && argAfter(c, "-r") == cidA
	})

	chooseOnRow("feat a", "Duplicate")
	waitCall("duplicate", func(c []string) bool {
		return hasArg(c, "duplicate") && argAfter(c, "-r") == cidA
	})

	chooseOnRow("feat a", "Revert")
	waitCall("revert onto @", func(c []string) bool {
		return hasArg(c, "revert") && argAfter(c, "-r") == cidA && argAfter(c, "-o") == "@"
	})

	chooseOnRow("feat a", "Restore from parent…")
	waitUI(t, tt, "restore confirmation dialog opens", func() bool {
		return tt.HasExactText("Restore from Parent?")
	})
	if err := tt.Click("Restore"); err != nil {
		t.Fatalf("confirm Restore: %v", err)
	}
	waitCall("restore from parent", func(c []string) bool {
		return hasArg(c, "restore") && argAfter(c, "-f") == cidB && argAfter(c, "-t") == cidA
	})

	chooseOnRow("feat a", "Simplify parents")
	waitCall("simplify-parents", func(c []string) bool {
		return hasArg(c, "simplify-parents") && argAfter(c, "-r") == cidA
	})

	chooseOnRow("feat a", "Squash into parent")
	waitCall("squash into parent", func(c []string) bool {
		return hasArg(c, "squash") && argAfter(c, "-r") == cidA
	})

	// Single-row Abandon from context menu runs without confirm.
	chooseOnRow("feat a", "Abandon")
	waitCall("single abandon", func(c []string) bool {
		return hasArg(c, "abandon") && argAfter(c, "-r") == cidA
	})
	waitUI(t, tt, "single abandon toast settled", func() bool {
		return tt.HasExactText("Abandon completed")
	})

	// Multi-select (cidA + cidB): New merge, Parallelize, confirmed Abandon.
	model.SelectedSet.Replace(cidA, cidB)
	tt.Frame()

	hasTwoIDs := func(c []string, cmd string) bool {
		return hasArg(c, cmd) && hasArg(c, cidA) && hasArg(c, cidB)
	}

	chooseOnRow("feat a", "New merge")
	waitCall("new merge 2 parents", func(c []string) bool {
		return hasTwoIDs(c, "new")
	})

	chooseOnRow("feat a", "Parallelize")
	waitCall("parallelize 2 revs", func(c []string) bool {
		return hasTwoIDs(c, "parallelize")
	})

	prevAbandon := countMatching(func(c []string) bool { return hasArg(c, "abandon") })
	chooseOnRow("feat a", "Abandon")
	waitUI(t, tt, "multi abandon confirmation dialog opens", func() bool {
		return tt.HasExactText("Abandon 2 Revisions?")
	})
	if err := tt.Click("Abandon"); err != nil {
		t.Fatalf("confirm multi Abandon: %v", err)
	}
	waitUI(t, tt, "multi abandon ran", func() bool {
		return countMatching(func(c []string) bool { return hasArg(c, "abandon") }) > prevAbandon &&
			callMatches(func(c []string) bool { return hasTwoIDs(c, "abandon") }) &&
			tt.HasExactText("Abandon 2 revisions completed")
	})

	// Clear multi-select cleanly.
	model.SelectedSet.Clear()
	tt.Frame()

	// Root guards: everything except New child disabled.
	expectDisabled("root", "New after")
	expectDisabled("root", "New before")
	expectDisabled("root", "Edit")
	expectDisabled("root", "Abandon")
	expectDisabled("root", "Duplicate")
	expectDisabled("root", "Revert")
	expectDisabled("root", "Restore from parent…")
	expectDisabled("root", "Parallelize")
	expectDisabled("root", "Simplify parents")
	expectDisabled("root", "Squash into parent")

	chooseOnRow("root", "New child")
	waitCall("new child on root", func(c []string) bool {
		return hasArg(c, "new") && argAfter(c, "-r") == cidRoot
	})

	// Immutable guards: Abandon/Restore/Squash disabled; Edit opens jj new dialog.
	expectDisabled("release tag", "Abandon")
	expectDisabled("release tag", "Restore from parent…")
	expectDisabled("release tag", "Squash into parent")

	chooseOnRow("release tag", "Edit")
	waitUI(t, tt, "immutable edit confirmation opens", func() bool {
		return tt.HasExactText("Revision is immutable") && tt.HasExactText("Create Child (jj new)")
	})
	if err := tt.Click("Create Child (jj new)"); err != nil {
		t.Fatalf("confirm Create Child (jj new): %v", err)
	}
	waitCall("immutable edit fell back to jj new", func(c []string) bool {
		return hasArg(c, "new") && argAfter(c, "-r") == cidImm
	})

	// Single-key shortcuts on listEl.OnKey (n, e, a, d, s).
	if err := tt.Click("feat b"); err != nil {
		t.Fatalf("click feat b row: %v", err)
	}
	waitUI(t, tt, "feat b selected", func() bool {
		return model.SelectedCommitID.Peek() == cidB
	})
	if err := tt.Focus("Revisions"); err != nil {
		t.Fatalf("focus Revisions list: %v", err)
	}

	tt.Key(0, ui.KeyN)
	waitCall("key n -> new -r cidB", func(c []string) bool {
		return hasArg(c, "new") && argAfter(c, "-r") == cidB
	})

	tt.Key(0, ui.KeyE)
	waitCall("key e -> edit -r cidB", func(c []string) bool {
		return hasArg(c, "edit") && argAfter(c, "-r") == cidB
	})

	tt.Key(0, ui.KeyD)
	waitCall("key d -> duplicate -r cidB", func(c []string) bool {
		return hasArg(c, "duplicate") && argAfter(c, "-r") == cidB
	})

	tt.Key(0, ui.KeyS)
	waitCall("key s -> squash -r cidB", func(c []string) bool {
		return hasArg(c, "squash") && argAfter(c, "-r") == cidB
	})

	prevKeyAbandon := countMatching(func(c []string) bool { return hasArg(c, "abandon") && argAfter(c, "-r") == cidB })
	tt.Key(0, ui.KeyA)
	waitUI(t, tt, "key a -> abandon confirm dialog opens", func() bool {
		return tt.HasExactText("Abandon Revision?")
	})
	if err := tt.Click("Abandon"); err != nil {
		t.Fatalf("confirm key a Abandon: %v", err)
	}
	waitUI(t, tt, "key a confirmed -> abandon -r cidB", func() bool {
		return countMatching(func(c []string) bool { return hasArg(c, "abandon") && argAfter(c, "-r") == cidB }) > prevKeyAbandon
	})

	// Focusing revset text input suppresses single-key shortcuts.
	beforeCalls := len(runner.RecordedCalls())
	if err := tt.Focus("Revset (default, ::@, mine(), description(substring:\"...\"))"); err != nil {
		t.Fatalf("focus revset bar: %v", err)
	}
	tt.Key(0, ui.KeyN)
	tt.Key(0, ui.KeyE)
	tt.Key(0, ui.KeyA)
	tt.Key(0, ui.KeyD)
	tt.Key(0, ui.KeyS)
	tt.Frame()
	for _, c := range runner.RecordedCalls()[beforeCalls:] {
		for _, mut := range []string{"new", "edit", "abandon", "duplicate", "squash"} {
			if hasArg(c, mut) {
				t.Fatalf("single-key shortcut %q fired while revset input focused: %v", mut, c)
			}
		}
	}

	assertZeroUntracked(t, tt)
}
