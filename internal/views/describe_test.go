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

func TestWorkspace_InlineDescribeAndCommitDraftPersistence(t *testing.T) {
	t.Parallel()

	var mu sync.Mutex
	curOp := "op-desc-1"
	cidWC := strings.Repeat("a", 40)
	cidA := strings.Repeat("b", 40)
	cidImm := strings.Repeat("c", 40)
	cidRoot := "0000000000000000000000000000000000000000"

	descWC := "wc base\n"
	descA := "orig a\n"
	descImm := "release tag\n"
	descRoot := ""

	buildRows := func() []jj.CommitNode {
		mu.Lock()
		defer mu.Unlock()
		return []jj.CommitNode{
			{
				CommitID:    cidWC,
				ChangeID:    "chg_wc_id",
				Parents:     []string{cidA},
				Subject:     strings.TrimSpace(descWC),
				WC:          true,
				ChangeShort: jj.Shortest{Prefix: "wc", Rest: "1"},
				CommitShort: jj.Shortest{Prefix: "aa", Rest: "1"},
			},
			{
				CommitID:    cidA,
				ChangeID:    "chg_alpha",
				Parents:     []string{cidImm},
				Subject:     strings.TrimSpace(descA),
				ChangeShort: jj.Shortest{Prefix: "al", Rest: "pha"},
				CommitShort: jj.Shortest{Prefix: "bb", Rest: "1"},
			},
			{
				CommitID:    cidImm,
				ChangeID:    "chg_imm_id",
				Parents:     []string{cidRoot},
				Subject:     "release tag",
				Immutable:   true,
				ChangeShort: jj.Shortest{Prefix: "im", Rest: "m1"},
				CommitShort: jj.Shortest{Prefix: "cc", Rest: "1"},
			},
			{
				CommitID:  cidRoot,
				ChangeID:  "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz",
				Immutable: true,
				Root:      true,
				Empty:     true,
			},
		}
	}

	detailsFor := func(cid string) (jj.CommitDetails, bool) {
		mu.Lock()
		defer mu.Unlock()
		switch cid {
		case cidWC, "@":
			return nodeToDetails(jj.CommitNode{
				CommitID:    cidWC,
				ChangeID:    "chg_wc_id",
				Parents:     []string{cidA},
				WC:          true,
				ChangeShort: jj.Shortest{Prefix: "wc", Rest: "1"},
				CommitShort: jj.Shortest{Prefix: "aa", Rest: "1"},
			}, descWC), true
		case cidA:
			return nodeToDetails(jj.CommitNode{
				CommitID:    cidA,
				ChangeID:    "chg_alpha",
				Parents:     []string{cidImm},
				ChangeShort: jj.Shortest{Prefix: "al", Rest: "pha"},
				CommitShort: jj.Shortest{Prefix: "bb", Rest: "1"},
			}, descA), true
		case cidImm:
			return nodeToDetails(jj.CommitNode{
				CommitID:    cidImm,
				ChangeID:    "chg_imm_id",
				Parents:     []string{cidRoot},
				Immutable:   true,
				ChangeShort: jj.Shortest{Prefix: "im", Rest: "m1"},
				CommitShort: jj.Shortest{Prefix: "cc", Rest: "1"},
			}, descImm), true
		case cidRoot:
			return nodeToDetails(jj.CommitNode{
				CommitID:  cidRoot,
				ChangeID:  "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz",
				Immutable: true,
				Root:      true,
				Empty:     true,
			}, descRoot), true
		default:
			return jj.CommitDetails{}, false
		}
	}

	runner := &fakejj.Runner{
		OnStream: func(_ context.Context, fn jj.StreamFunc, args ...string) (jj.Result, error) {
			if hasArg(args, "log") {
				rows := buildRows()
				lines := []string{
					encodeLogLine("@  ", rows[0]),
					encodeLogLine("o  ", rows[1]),
					encodeLogLine("◆  ", rows[2]),
					encodeLogLine("~  ", rows[3]),
				}
				for _, line := range lines {
					if fn != nil {
						fn([]byte(line + "\n"))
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
				tmpl := argAfter(args, "-T")
				if tmpl == jj.DetailsTemplate(testVersion()) {
					rev := argAfter(args, "-r")
					if det, ok := detailsFor(rev); ok {
						return jj.Result{Stdout: []byte(encodeDetailsLine(det) + "\n")}, nil
					}
				}
				return jj.Result{}, nil
			case hasArg(args, "diff"):
				return jj.Result{}, nil
			}
			return jj.Result{}, nil
		},
		OnWriteStdin: func(_ context.Context, stdin []byte, args ...string) (jj.Result, error) {
			if hasArg(args, "describe") {
				mu.Lock()
				target := argAfter(args, "-r")
				if target == cidA {
					descA = string(stdin)
				} else if target == cidWC {
					descWC = string(stdin)
				}
				curOp = "op-desc-2"
				mu.Unlock()
			}
			return jj.Result{}, nil
		},
		OnWrite: func(_ context.Context, args ...string) (jj.Result, error) {
			if hasArg(args, "commit") {
				mu.Lock()
				curOp = "op-commit-3"
				mu.Unlock()
			}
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
	tt := ui.NewTester(model.View, 1200, 800)

	// Wait for initial WC binding.
	waitUI(t, tt, "initial WC describe editor bound", func() bool {
		return model.DescribeState.ActiveChangeID() == "chg_wc_id" &&
			model.DescribeState.DraftText.Peek() == "wc base" &&
			model.DescribeState.CanCommit.Peek()
	})

	// Switch to non-WC mutable revision alpha: Commit @ must be disabled.
	if err := tt.Click("orig a"); err != nil {
		t.Fatalf("click alpha row: %v", err)
	}
	waitUI(t, tt, "alpha bound read-only commit", func() bool {
		return model.DescribeState.ActiveChangeID() == "chg_alpha" &&
			model.DescribeState.DraftText.Peek() == "orig a" &&
			model.DescribeState.CanEdit.Peek() &&
			!model.DescribeState.CanCommit.Peek()
	})
	// Clicking disabled Commit @ must not trigger commit.
	_ = tt.Click("Commit @ (⌘↵)")
	tt.Frame()
	for _, call := range runner.RecordedCalls() {
		if hasArg(call, "commit") {
			t.Fatalf("commit fired while non-WC revision was selected: %v", call)
		}
	}

	// Edit alpha draft and verify Dirty badge.
	if err := tt.Focus("Revision description"); err != nil {
		t.Fatalf("focus describe textarea: %v", err)
	}
	tt.Type(" — local draft")
	waitUI(t, tt, "alpha draft dirty", func() bool {
		return model.DescribeState.Dirty.Peek() &&
			model.DescribeState.DraftText.Peek() == "orig a — local draft" &&
			tt.HasExactText("Unsaved draft")
	})

	// Switch to @, verify WC description loads cleanly, then rewrite alpha's
	// commit_id (simulating rebase while keeping base description) and switch back.
	if err := tt.Click("wc base"); err != nil {
		t.Fatalf("click wc row: %v", err)
	}
	waitUI(t, tt, "switched back to wc", func() bool {
		return model.DescribeState.ActiveChangeID() == "chg_wc_id" &&
			model.DescribeState.DraftText.Peek() == "wc base" &&
			!model.DescribeState.Dirty.Peek()
	})

	cidANew := strings.Repeat("d", 40)
	mu.Lock()
	cidA = cidANew
	curOp = "op-rebase-alpha"
	mu.Unlock()
	model.NotifyRepoChanged()
	waitUI(t, tt, "rebased alpha row visible", func() bool {
		for _, it := range model.Rows.Peek() {
			if it.Row.CommitID == cidANew {
				return true
			}
		}
		return false
	})

	if err := tt.Click("orig a"); err != nil {
		t.Fatalf("click rebased alpha row: %v", err)
	}
	waitUI(t, tt, "change_id-pinned draft restored after commit_id change", func() bool {
		return model.DescribeState.ActiveCommitID() == cidANew &&
			model.DescribeState.DraftText.Peek() == "orig a — local draft" &&
			model.DescribeState.Dirty.Peek()
	})

	// Simulate external description change underneath dirty draft.
	mu.Lock()
	descA = "external v2\n"
	curOp = "op-ext-1"
	mu.Unlock()
	model.NotifyRepoChanged()
	waitUI(t, tt, "external conflict banner appears", func() bool {
		return tt.HasExactText("Description changed externally while editing") &&
			tt.HasExactText("Use Theirs") &&
			tt.HasExactText("Keep Mine")
	})

	// Keep Mine dismisses banner and retains draft.
	if err := tt.Click("Keep Mine"); err != nil {
		t.Fatalf("click Keep Mine: %v", err)
	}
	waitUI(t, tt, "Keep Mine dismisses conflict while preserving draft", func() bool {
		return !model.DescribeState.ExternalConflict.Peek() &&
			model.DescribeState.DraftText.Peek() == "orig a — local draft" &&
			model.DescribeState.Dirty.Peek()
	})

	// Second external change, then Use Theirs discards draft.
	mu.Lock()
	descA = "external v3\n"
	curOp = "op-ext-2"
	mu.Unlock()
	model.NotifyRepoChanged()
	waitUI(t, tt, "external conflict banner returns on v3", func() bool {
		return tt.HasExactText("Use Theirs")
	})
	if err := tt.Click("Use Theirs"); err != nil {
		t.Fatalf("click Use Theirs: %v", err)
	}
	waitUI(t, tt, "Use Theirs accepts external v3", func() bool {
		return !model.DescribeState.ExternalConflict.Peek() &&
			!model.DescribeState.Dirty.Peek() &&
			model.DescribeState.DraftText.Peek() == "external v3"
	})

	// Set verbatim multiline CRLF + literal JJ: line on UI test goroutine and save with Cmd+S.
	wantVerbatim := "Summary line\r\nJJ: keep this literal\r\nThird line"
	model.DescribeState.DraftText.Set(wantVerbatim)
	tt.Frame()

	if err := tt.Focus("Revision description"); err != nil {
		t.Fatalf("focus textarea before Cmd+S: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyS)

	waitUI(t, tt, "describe stdin recorded verbatim", func() bool {
		calls := runner.RecordedCalls()
		stdins := runner.RecordedCallStdins()
		for i, c := range calls {
			if hasArg(c, "describe") && argAfter(c, "-r") == cidANew && i < len(stdins) {
				return hasArg(c, "--stdin") && string(stdins[i]) == wantVerbatim
			}
		}
		return false
	})

	// Immutable and root revisions are strictly read-only.
	if err := tt.Click("release tag"); err != nil {
		t.Fatalf("click immutable row: %v", err)
	}
	waitUI(t, tt, "immutable read-only description view", func() bool {
		return !model.DescribeState.CanEdit.Peek() &&
			!model.DescribeState.CanCommit.Peek() &&
			tt.HasExactText("Immutable commit description cannot be edited")
	})

	if err := tt.Click("root"); err != nil {
		t.Fatalf("click root row: %v", err)
	}
	waitUI(t, tt, "root read-only description view", func() bool {
		return !model.DescribeState.CanEdit.Peek() &&
			!model.DescribeState.CanCommit.Peek() &&
			tt.HasExactText("Root commit description cannot be edited")
	})

	// Switch back to @ and Commit via Cmd+Enter.
	if err := tt.Click("wc base"); err != nil {
		t.Fatalf("click wc row for commit: %v", err)
	}
	waitUI(t, tt, "wc editable and committable", func() bool {
		return model.DescribeState.CanCommit.Peek()
	})
	model.DescribeState.DraftText.Set("ready to commit")
	tt.Frame()

	if err := tt.Focus("Revision description"); err != nil {
		t.Fatalf("focus textarea on @ before Cmd+Enter: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyEnter)

	waitUI(t, tt, "commit -m recorded from Cmd+Enter", func() bool {
		for _, c := range runner.RecordedCalls() {
			if hasArg(c, "commit") && argAfter(c, "-m") == "ready to commit" {
				return true
			}
		}
		return false
	})

	assertZeroUntracked(t, tt)
}
