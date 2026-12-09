package views_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/M1n-74316D65/jj-cliente/internal/fakejj"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/views/workspace"
	"github.com/egoist/mygo/ui"
)

func TestWorkspace_DivergenceTriageModalAndActions(t *testing.T) {
	var mu sync.Mutex
	curOp := "op-div-1"

	off0, off1 := 0, 1
	cid0 := strings.Repeat("1", 40)
	cid1 := strings.Repeat("2", 40)
	cidRoot := "0000000000000000000000000000000000000000"
	chgDiv := "divchg11111111111111111111111111"

	row0 := jj.CommitNode{
		CommitID:     cid0,
		ChangeID:     chgDiv,
		ChangeOffset: &off0,
		Parents:      []string{cidRoot},
		Subject:      "first attempt",
		Divergent:    true,
		ChangeShort:  jj.Shortest{Prefix: "div", Rest: "chg"},
		CommitShort:  jj.Shortest{Prefix: "11", Rest: "00"},
	}
	row1 := jj.CommitNode{
		CommitID:     cid1,
		ChangeID:     chgDiv,
		ChangeOffset: &off1,
		Parents:      []string{cidRoot},
		Subject:      "second attempt",
		WC:           true,
		Divergent:    true,
		ChangeShort:  jj.Shortest{Prefix: "div", Rest: "chg"},
		CommitShort:  jj.Shortest{Prefix: "22", Rest: "00"},
	}
	rowRoot := jj.CommitNode{
		CommitID:  cidRoot,
		ChangeID:  "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz",
		Immutable: true,
		Root:      true,
		Empty:     true,
	}

	det0 := nodeToDetails(row0, "first attempt\n")
	det1 := nodeToDetails(row1, "second attempt\n")
	detRoot := nodeToDetails(rowRoot, "")

	const sampleInterdiff = "diff --git a/main.go b/main.go\n" +
		"index 1111111..2222222 100644\n" +
		"--- a/main.go\n" +
		"+++ b/main.go\n" +
		"@@ -1,3 +1,3 @@\n" +
		" package main\n" +
		"-var mode = \"old\"\n" +
		"+var mode = \"new\"\n" +
		" func main() {}\n"

	runner := &fakejj.Runner{
		OnStream: func(_ context.Context, fn jj.StreamFunc, args ...string) (jj.Result, error) {
			if hasArg(args, "log") && fn != nil {
				fn([]byte(encodeLogLine("@  ", row1) + "\n"))
				fn([]byte(encodeLogLine("o  ", row0) + "\n"))
				fn([]byte(encodeLogLine("~  ", rowRoot) + "\n"))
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
			case hasArg(args, "interdiff"):
				return jj.Result{Stdout: []byte(sampleInterdiff)}, nil
			case hasArg(args, "log"):
				rev := argAfter(args, "-r")
				if strings.HasPrefix(rev, "change_id(") {
					out := encodeDetailsLine(det0) + "\n" + encodeDetailsLine(det1) + "\n"
					return jj.Result{Stdout: []byte(out)}, nil
				}
				if argAfter(args, "-T") == jj.DetailsTemplate(testVersion()) {
					switch rev {
					case cid0:
						return jj.Result{Stdout: []byte(encodeDetailsLine(det0) + "\n")}, nil
					case cid1, "@":
						return jj.Result{Stdout: []byte(encodeDetailsLine(det1) + "\n")}, nil
					case cidRoot:
						return jj.Result{Stdout: []byte(encodeDetailsLine(detRoot) + "\n")}, nil
					}
				}
				return jj.Result{}, nil
			}
			return jj.Result{}, nil
		},
		OnWrite: func(_ context.Context, args ...string) (jj.Result, error) {
			mu.Lock()
			curOp = "op-div-write"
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
	t.Cleanup(tt.Close)

	waitUI(t, tt, "divergent rows rendered", func() bool {
		return tt.HasExactText("first attempt") &&
			tt.HasExactText("second attempt") &&
			tt.HasExactText("chg/0") &&
			tt.HasExactText("chg/1")
	})

	// 1. Click "divergent" badge -> modal opens showing both copies and interdiff.
	if err := tt.Click("divergent"); err != nil {
		t.Fatalf("click divergent badge: %v", err)
	}
	waitUI(t, tt, "divergence modal loaded copies and interdiff", func() bool {
		return model.DivergenceState.Open.Peek() &&
			tt.HasExactText("Resolve Divergent Change") &&
			tt.HasExactText("main.go") &&
			len(model.DivergenceState.Copies.Peek()) == 2
	})

	// Click Select on the other copy to swap pair & verify interdiff call.
	if err := tt.Click("Select"); err != nil {
		t.Fatalf("click Select on copy 0: %v", err)
	}
	waitUI(t, tt, "interdiff reloaded after switching selected copy", func() bool {
		for _, c := range runner.RecordedCalls() {
			if hasArg(c, "interdiff") && argAfter(c, "--from") == cid1 && argAfter(c, "--to") == cid0 {
				return true
			}
		}
		return false
	})

	// 2. Click Converge -> executes jj converge -r change_id(<id>) --no-interactive.
	if err := tt.Click("Converge"); err != nil {
		t.Fatalf("click Converge: %v", err)
	}
	waitUI(t, tt, "converge recorded", func() bool {
		for _, c := range runner.RecordedCalls() {
			if hasArg(c, "converge") && argAfter(c, "-r") == "change_id("+chgDiv+")" && hasArg(c, "--no-interactive") {
				return true
			}
		}
		return false
	})
	waitUI(t, tt, "converge toast settled", func() bool {
		return tt.HasExactText("Converge completed")
	})

	// 3. Open via context menu "Resolve divergence…" on first attempt -> Abandon Copy.
	if err := tt.RightClick("first attempt"); err != nil {
		t.Fatalf("right-click first attempt: %v", err)
	}
	if err := tt.ChooseMenuItem("Resolve divergence…"); err != nil {
		t.Fatalf("choose Resolve divergence…: %v", err)
	}
	waitUI(t, tt, "modal reopened on cid0", func() bool {
		return model.DivergenceState.Open.Peek() &&
			!model.DivergenceState.Loading.Peek() &&
			model.DivergenceState.SelectedCommitID.Peek() == cid0
	})
	if err := tt.Click("Abandon Copy"); err != nil {
		t.Fatalf("click Abandon Copy: %v", err)
	}
	waitUI(t, tt, "abandon copy recorded", func() bool {
		for _, c := range runner.RecordedCalls() {
			if hasArg(c, "abandon") && argAfter(c, "-r") == cid0 {
				return true
			}
		}
		return false
	})

	// 4. Open via "divergent" pill in Details header -> Keep Both closes without writes.
	beforeCalls := len(runner.RecordedCalls())
	if err := tt.Click("divergent"); err != nil {
		t.Fatalf("click divergent pill: %v", err)
	}
	waitUI(t, tt, "modal opened from divergent pill", func() bool {
		return model.DivergenceState.Open.Peek() && tt.HasExactText("Keep Both")
	})
	if err := tt.Click("Keep Both"); err != nil {
		t.Fatalf("click Keep Both: %v", err)
	}
	waitUI(t, tt, "Keep Both closed modal", func() bool {
		return !model.DivergenceState.Open.Peek()
	})
	for _, c := range runner.RecordedCalls()[beforeCalls:] {
		if hasArg(c, "converge") || hasArg(c, "abandon") {
			t.Fatalf("Keep Both triggered unexpected write: %v", c)
		}
	}

	assertZeroUntracked(t, tt)
}
