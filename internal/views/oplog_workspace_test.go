package views_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/fakejj"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
)

func TestWorkspace_OpLogAtOpReadOnlyEnforcement(t *testing.T) {
	cHead := strings.Repeat("a", 40)
	cOld := strings.Repeat("b", 40)

	headNode := jj.CommitNode{
		CommitID:    cHead,
		CommitShort: jj.Shortest{Prefix: "aa", Rest: "aaaaaa"},
		ChangeID:    "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz",
		ChangeShort: jj.Shortest{Prefix: "zz", Rest: "zzzzzz"},
		WC:          true,
		Conflict:    true,
		Subject:     "head commit",
	}
	oldNode := jj.CommitNode{
		CommitID:    cOld,
		CommitShort: jj.Shortest{Prefix: "bb", Rest: "bbbbbb"},
		ChangeID:    "yyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyy",
		ChangeShort: jj.Shortest{Prefix: "yy", Rest: "yyyyyy"},
		WC:          true,
		Conflict:    true,
		Subject:     "old commit at op1",
	}

	const (
		opHead = "222222222222aaaa"
		opOld  = "111111111111bbbb"
	)

	var (
		mu          sync.Mutex
		writeCount  atomic.Int32
		atOpStreams int
	)

	runner := &fakejj.Runner{
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			if hasArg(args, "op") && hasArg(args, "log") {
				if argAfter(args, "-T") == "id" {
					return jj.Result{Stdout: []byte(opHead)}, nil
				}
				return jj.Result{Stdout: []byte(
					`{"id":"` + opHead + `","parents":["` + opOld + `"],"time":{"start":"2026-12-09T12:00:00Z","end":"2026-12-09T12:00:01Z"},"description":"head op","hostname":"dev","username":"alice","workspace_name":"default","is_snapshot":false}` + "\n" +
						`{"id":"` + opOld + `","parents":["0000"],"time":{"start":"2026-12-09T11:00:00Z","end":"2026-12-09T11:00:01Z"},"description":"old op","hostname":"dev","username":"alice","workspace_name":"default","is_snapshot":false}` + "\n",
				)}, nil
			}
			if hasArg(args, "op") && hasArg(args, "show") {
				return jj.Result{Stdout: []byte("Operation " + opOld + " summary\n")}, nil
			}
			if hasArg(args, "bookmark") && hasArg(args, "list") {
				tgt := cHead
				if hasArg(args, "--at-op="+opOld) {
					tgt = cOld
				}
				return jj.Result{Stdout: []byte(`{"name":"main","target":["` + tgt + `"],"present":true,"conflict":false,"tracked":false,"synced":false,"ahead_count":null}` + "\n")}, nil
			}
			if hasArg(args, "diff") && hasArg(args, "--git") {
				return jj.Result{Stdout: []byte("diff --git a/conflict.txt b/conflict.txt\n")}, nil
			}
			tpl := argAfter(args, "-T")
			if strings.Contains(tpl, `\"description\":`) {
				node := headNode
				desc := "head desc"
				if hasArg(args, "--at-op="+opOld) {
					node = oldNode
					desc = "old desc"
				}
				return jj.Result{Stdout: []byte(encodeDetailsLine(nodeToDetails(node, desc)))}, nil
			}
			if strings.Contains(tpl, `diff.files()`) {
				return jj.Result{Stdout: []byte(`{"path":"conflict.txt","status":"modified","source_path":"conflict.txt","conflict":true,"conflict_side_count":2,"file_type":"file","executable":false}` + "\n")}, nil
			}
			return jj.Result{}, nil
		},
		OnStream: func(_ context.Context, fn jj.StreamFunc, args ...string) (jj.Result, error) {
			if hasArg(args, "--at-op="+opOld) {
				mu.Lock()
				atOpStreams++
				mu.Unlock()
				_ = fn([]byte(encodeLogLine("@ ", oldNode)))
				return jj.Result{}, nil
			}
			_ = fn([]byte(encodeLogLine("@ ", headNode)))
			return jj.Result{}, nil
		},
		OnWrite: func(_ context.Context, args ...string) (jj.Result, error) {
			writeCount.Add(1)
			return jj.Result{}, nil
		},
		OnWriteStdin: func(_ context.Context, _ []byte, args ...string) (jj.Result, error) {
			writeCount.Add(1)
			return jj.Result{}, nil
		},
	}

	svc, m := newTestWorkspaceService(t, jj.WorkspaceLayout{WorkspaceRoot: t.TempDir()}, runner)
	tt := ui.NewTester(m.View, 1280, 900)
	t.Cleanup(tt.Close)

	waitUI(t, tt, "head revision loaded", func() bool {
		return tt.HasText("head commit") && m.SelectedCommitID.Peek() == cHead
	})

	// Open Operation Log drawer and enter --at-op on opOld.
	if err := tt.Click("Op Log"); err != nil {
		t.Fatalf("Click Op Log: %v", err)
	}
	waitUI(t, tt, "Op Log lists operations", func() bool {
		return tt.HasText("Operation Log (2)") && tt.HasText("old op")
	})

	if err := tt.Click("Inspect op 111111111111"); err != nil {
		t.Fatalf("Click Inspect op 111111111111: %v", err)
	}
	waitUI(t, tt, "entered --at-op read-only mode", func() bool {
		return svc.ReadOnlyAtOp() &&
			tt.HasText("Viewing repo at operation 111111111111 — read-only") &&
			tt.HasText("Return to present") &&
			tt.HasText("old commit at op1") &&
			tt.HasText("Read-only historical operation view")
	})

	// Assert toolbar write buttons and Resolve file are disabled in accessibility tree.
	for _, label := range []string{"Fetch", "Push", "Undo", "Redo", "Resolve file"} {
		info, ok := tt.AccessNamed(label)
		if !ok {
			t.Fatalf("expected button %q in access tree", label)
		}
		if !info.Disabled {
			t.Fatalf("expected button %q to be disabled in --at-op mode", label)
		}
	}

	// Assert mutating context menu items on the log row are disabled.
	if err := tt.RightClick("old commit at op1"); err != nil {
		t.Fatalf("RightClick old commit: %v", err)
	}
	for _, item := range []string{"New child", "Edit", "Abandon", "Rebase…", "Split…", "Resolve conflicts…"} {
		if err := tt.ChooseMenuItem(item); err == nil {
			t.Fatalf("expected context menu item %q to be disabled in --at-op mode", item)
		}
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// Switch to Bookmarks tab and verify bookmark CRUD buttons are disabled.
	if err := tt.Click("Bookmarks"); err != nil {
		t.Fatalf("Click Bookmarks tab: %v", err)
	}
	waitUI(t, tt, "Bookmarks tab rendered under --at-op", func() bool {
		return tt.HasText("Create Bookmark") && tt.HasText("main")
	})
	for _, label := range []string{"Create Bookmark", "Set main", "Move main", "Rename main", "Delete main", "Forget main"} {
		info, ok := tt.AccessNamed(label)
		if !ok {
			t.Fatalf("expected bookmark button %q", label)
		}
		if !info.Disabled {
			t.Fatalf("expected bookmark button %q to be disabled in --at-op mode", label)
		}
	}

	// Programmatic write through svc.Submit must fail locally with ErrReadOnlyAtOp and zero spawns.
	beforeWrites := writeCount.Load()
	res := <-svc.Submit(t.Context(), repo.WriteOp{
		Label:    "Programmatic write while --at-op",
		Args:     jj.CommitArgs("should fail"),
		Undoable: true,
	})
	var cliErr *jj.CLIError
	if !errors.As(res.Err, &cliErr) || cliErr.Kind != jj.ErrReadOnlyAtOp {
		t.Fatalf("expected ErrReadOnlyAtOp from svc.Submit, got %v", res.Err)
	}
	if writeCount.Load() != beforeWrites {
		t.Fatalf("write runner spawned despite --at-op read-only guard: before=%d after=%d", beforeWrites, writeCount.Load())
	}

	// Exit preview via "Return to present" banner button.
	if err := tt.Click("Return to present"); err != nil {
		t.Fatalf("Click Return to present: %v", err)
	}
	waitUI(t, tt, "exited --at-op back to head", func() bool {
		return !svc.ReadOnlyAtOp() &&
			!tt.HasText("Return to present") &&
			tt.HasText("Change zzzzzzzz") &&
			tt.HasText("Describe (⌘S)")
	})

	info, ok := tt.AccessNamed("Create Bookmark")
	if !ok || info.Disabled {
		t.Fatalf("expected Create Bookmark re-enabled after exiting --at-op, ok=%v disabled=%v", ok, info.Disabled)
	}

	if err := tt.Click("Log"); err != nil {
		t.Fatalf("Click Log tab: %v", err)
	}
	waitUI(t, tt, "Log tab shows head commit", func() bool {
		return tt.HasText("head commit")
	})

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked elements: %v", u)
	}
}

func TestWorkspace_PartialStreamPreservesSelectedCommit(t *testing.T) {
	c1 := strings.Repeat("1", 40)
	c2 := strings.Repeat("2", 40)

	n1 := jj.CommitNode{
		CommitID:    c1,
		CommitShort: jj.Shortest{Prefix: "11", Rest: "111111"},
		ChangeID:    "qqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqq",
		ChangeShort: jj.Shortest{Prefix: "qq", Rest: "qqqqqq"},
		WC:          true,
		Subject:     "head wc commit",
	}
	n2 := jj.CommitNode{
		CommitID:    c2,
		CommitShort: jj.Shortest{Prefix: "22", Rest: "222222"},
		ChangeID:    "pppppppppppppppppppppppppppppppp",
		ChangeShort: jj.Shortest{Prefix: "pp", Rest: "pppppp"},
		Subject:     "target parent commit",
	}

	releaseFinal := make(chan struct{})
	firstPartialSent := make(chan struct{})
	var streamNum atomic.Int32

	runner := &fakejj.Runner{
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			if hasArg(args, "op") && hasArg(args, "log") {
				return jj.Result{Stdout: []byte("op1")}, nil
			}
			if hasArg(args, "bookmark") {
				return jj.Result{}, nil
			}
			tpl := argAfter(args, "-T")
			if strings.Contains(tpl, `\"description\":`) {
				node := n1
				if argAfter(args, "-r") == c2 {
					node = n2
				}
				return jj.Result{Stdout: []byte(encodeDetailsLine(nodeToDetails(node, node.Subject)))}, nil
			}
			return jj.Result{}, nil
		},
		OnStream: func(_ context.Context, fn jj.StreamFunc, _ ...string) (jj.Result, error) {
			num := streamNum.Add(1)
			if num >= 2 {
				time.Sleep(35 * time.Millisecond)
			}
			_ = fn([]byte(encodeLogLine("@ ", n1)))
			if num >= 2 {
				select {
				case <-firstPartialSent:
				default:
					close(firstPartialSent)
				}
				<-releaseFinal
			}
			_ = fn([]byte(encodeLogLine("o ", n2)))
			return jj.Result{}, nil
		},
	}

	svc, m := newTestWorkspaceService(t, jj.WorkspaceLayout{WorkspaceRoot: t.TempDir()}, runner)
	t.Cleanup(func() {
		select {
		case <-releaseFinal:
		default:
			close(releaseFinal)
		}
	})
	_ = svc
	tt := ui.NewTester(m.View, 1180, 760)
	t.Cleanup(tt.Close)

	waitUI(t, tt, "initial log loaded", func() bool {
		return !m.LoadingLog.Peek() && len(m.RawRows.Peek()) == 2
	})

	m.SelectedCommitID.Set(c2)
	tt.Frame()

	// Trigger a second log stream whose non-final partial batch only contains n1 (not c2).
	m.Refresh()
	<-firstPartialSent
	waitUI(t, tt, "partial batch applied without clobbering c2", func() bool {
		return len(m.RawRows.Peek()) == 1
	})
	if got := m.SelectedCommitID.Peek(); got != c2 {
		close(releaseFinal)
		t.Fatalf("partial streaming batch clobbered SelectedCommitID = %q, want %q", got, c2)
	}

	close(releaseFinal)
	waitUI(t, tt, "final stream batch keeps c2 selected", func() bool {
		return !m.LoadingLog.Peek() && len(m.RawRows.Peek()) == 2
	})
	if got := m.SelectedCommitID.Peek(); got != c2 {
		t.Fatalf("final batch SelectedCommitID = %q, want %q", got, c2)
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked elements: %v", u)
	}
}
