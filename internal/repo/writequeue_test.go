package repo_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/M1n-74316D65/jj-cliente/internal/fakejj"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
)

func TestWriteQueue_SerializedFIFOOrder_AndNoConcurrency(t *testing.T) {
	const total = 50
	var active atomic.Int32
	var opSeq atomic.Int32
	var mu sync.Mutex
	var gotOrder []string

	fk := &fakejj.Runner{
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			n := opSeq.Load()
			return jj.Result{Stdout: []byte(fmt.Sprintf("op-%d\n", n))}, nil
		},
		OnWrite: func(_ context.Context, args ...string) (jj.Result, error) {
			if cur := active.Add(1); cur != 1 {
				active.Add(-1)
				return jj.Result{}, fmt.Errorf("concurrent write detected: active=%d", cur)
			}
			time.Sleep(500 * time.Microsecond)
			opSeq.Add(1)
			mu.Lock()
			gotOrder = append(gotOrder, args[len(args)-1])
			mu.Unlock()
			active.Add(-1)
			return jj.Result{}, nil
		},
	}

	svc := repo.NewService(repo.ServiceOptions{
		Version: jj.Version{Major: 0, Minor: 48},
		Runner:  fk,
	})
	defer svc.Close()

	// Submit sequentially from callers in 0..49 order while worker is busy,
	// proving strict FIFO execution and single-writer exclusion.
	channels := make([]<-chan repo.WriteResult, total)
	wantOrder := make([]string, total)
	for i := 0; i < total; i++ {
		msg := fmt.Sprintf("item-%02d", i)
		wantOrder[i] = msg
		channels[i] = svc.Submit(t.Context(), repo.WriteOp{
			Label:    "Describe " + msg,
			Args:     []string{"describe", "-m", msg},
			Undoable: true,
		})
	}

	for i, ch := range channels {
		res := <-ch
		if res.Err != nil {
			t.Fatalf("submit %d failed: %v", i, res.Err)
		}
		if !res.Undoable || res.Label != "Describe "+wantOrder[i] {
			t.Fatalf("submit %d metadata mismatch: %+v", i, res)
		}
		if res.OpAfter == "" {
			t.Fatalf("submit %d missing OpAfter", i)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(gotOrder, wantOrder) {
		t.Fatalf("FIFO order mismatch:\n got: %v\nwant: %v", gotOrder, wantOrder)
	}
}

func TestWriteQueue_AtOpLock_StaleGuard_Warnings_AndStdin(t *testing.T) {
	var writeSpawns atomic.Int32
	var warnEvents []string
	var warnMu sync.Mutex

	fk := &fakejj.Runner{
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			return jj.Result{Stdout: []byte("op-head\n")}, nil
		},
		OnWrite: func(_ context.Context, args ...string) (jj.Result, error) {
			writeSpawns.Add(1)
			if len(args) >= 2 && args[0] == "workspace" && args[1] == "update-stale" {
				return jj.Result{}, nil
			}
			if len(args) >= 1 && args[0] == "trigger-stale" {
				return jj.Result{}, jj.ClassifyError(args, 1, "Error: The working copy is stale\n")
			}
			return jj.Result{Stderr: []byte("Warning: Moving bookmarks backwards or sideways: main\n")}, nil
		},
		OnWriteStdin: func(_ context.Context, stdin []byte, args ...string) (jj.Result, error) {
			writeSpawns.Add(1)
			return jj.Result{Stdout: stdin, Stderr: []byte("No revisions to describe.\n")}, nil
		},
	}

	svc := repo.NewService(repo.ServiceOptions{
		Version: jj.Version{Major: 0, Minor: 48},
		Runner:  fk,
		OnWarnings: func(ws []jj.WarningKind, stderr string) {
			warnMu.Lock()
			defer warnMu.Unlock()
			for _, w := range ws {
				warnEvents = append(warnEvents, w.String())
			}
		},
	})
	defer svc.Close()

	// 1. Enter --at-op read-only mode: queued writes fail with ErrReadOnlyAtOp without spawning.
	svc.SetAtOp("op-old-123")
	if !svc.ReadOnlyAtOp() || svc.AtOp() != "op-old-123" {
		t.Fatal("expected ReadOnlyAtOp=true after SetAtOp")
	}
	roRes := <-svc.Submit(t.Context(), repo.WriteOp{
		Label: "Blocked describe",
		Args:  jj.DescribeStdinArgs("@"),
	})
	var cliErr *jj.CLIError
	if !errors.As(roRes.Err, &cliErr) || cliErr.Kind != jj.ErrReadOnlyAtOp {
		t.Fatalf("expected ErrReadOnlyAtOp, got %v", roRes.Err)
	}
	if writeSpawns.Load() != 0 {
		t.Fatalf("writeSpawns=%d, want 0 in at-op mode", writeSpawns.Load())
	}

	// Returning to present clears read-only lock, though explicit --at-op in args still blocks.
	svc.SetAtOp("")
	argRo := <-svc.Submit(t.Context(), repo.WriteOp{
		Args: []string{"--at-op=op1", "describe", "-m", "sneaky"},
	})
	if !errors.As(argRo.Err, &cliErr) || cliErr.Kind != jj.ErrReadOnlyAtOp {
		t.Fatalf("expected ErrReadOnlyAtOp for explicit --at-op arg, got %v", argRo.Err)
	}
	if writeSpawns.Load() != 0 {
		t.Fatalf("writeSpawns=%d, want 0 for --at-op arg", writeSpawns.Load())
	}

	// 2. WriteStdin succeeds and surfaces exit-0 warnings.
	stdinRes := <-svc.Submit(t.Context(), repo.WriteOp{
		Label:    "Describe",
		Args:     jj.DescribeStdinArgs("c1"),
		Stdin:    []byte("JJ: literal\r\nbody"),
		HasStdin: true,
		Undoable: true,
	})
	if stdinRes.Err != nil {
		t.Fatalf("WriteStdin submit failed: %v", stdinRes.Err)
	}
	if !reflect.DeepEqual(stdinRes.Warnings, []jj.WarningKind{jj.WarnNothingToDescribe}) {
		t.Fatalf("stdinRes.Warnings = %v, want [WarnNothingToDescribe]", stdinRes.Warnings)
	}
	if string(stdinRes.Res.Stdout) != "JJ: literal\r\nbody" {
		t.Fatalf("stdin echoed = %q", string(stdinRes.Res.Stdout))
	}

	// 3. Stale working copy rejects normal writes without spawning, allows AllowStale, then resumes.
	staleTrig := <-svc.Submit(t.Context(), repo.WriteOp{Args: []string{"trigger-stale"}})
	if !errors.As(staleTrig.Err, &cliErr) || cliErr.Kind != jj.ErrStaleWorkingCopy || !svc.IsStale() {
		t.Fatalf("expected stale state, got err=%v stale=%v", staleTrig.Err, svc.IsStale())
	}
	spawnsBeforeBlocked := writeSpawns.Load()
	blockedStale := <-svc.Submit(t.Context(), repo.WriteOp{Args: []string{"abandon", "-r", "@"}})
	if !errors.As(blockedStale.Err, &cliErr) || cliErr.Kind != jj.ErrStaleWorkingCopy {
		t.Fatalf("expected ErrStaleWorkingCopy on stale queue, got %v", blockedStale.Err)
	}
	if writeSpawns.Load() != spawnsBeforeBlocked {
		t.Fatalf("stale guard spawned subprocess unexpectedly")
	}

	updateRes := <-svc.Submit(t.Context(), repo.WriteOp{
		Label:      "Update stale",
		Args:       jj.WorkspaceUpdateStaleArgs(),
		AllowStale: true,
	})
	if updateRes.Err != nil || svc.IsStale() {
		t.Fatalf("AllowStale write failed: err=%v stale=%v", updateRes.Err, svc.IsStale())
	}

	// Subsequent normal write succeeds and surfaces bookmark warning.
	bmRes := <-svc.Submit(t.Context(), repo.WriteOp{
		Label: "Move bookmark",
		Args:  jj.BookmarkMoveArgs("", "c1", "main"),
	})
	if bmRes.Err != nil || !reflect.DeepEqual(bmRes.Warnings, []jj.WarningKind{jj.WarnBookmarkBackwards}) {
		t.Fatalf("bookmark write warnings = %v err=%v", bmRes.Warnings, bmRes.Err)
	}

	warnMu.Lock()
	gotWarns := append([]string(nil), warnEvents...)
	warnMu.Unlock()
	if len(gotWarns) < 2 {
		t.Fatalf("expected OnWarnings callback invocations, got %v", gotWarns)
	}
}

func TestWriteQueue_SnapshotCoalescingAndCloseCancel(t *testing.T) {
	t.Run("coalesces_burst_to_at_most_two_snapshots", func(t *testing.T) {
		var snapCalls atomic.Int32
		var wsNotify atomic.Int32

		fk := &fakejj.Runner{
			OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
				return jj.Result{Stdout: []byte("op1\n")}, nil
			},
			OnWrite: func(_ context.Context, args ...string) (jj.Result, error) {
				if len(args) >= 2 && args[0] == "util" && args[1] == "snapshot" {
					snapCalls.Add(1)
					time.Sleep(15 * time.Millisecond)
				}
				return jj.Result{}, nil
			},
		}

		svc := repo.NewService(repo.ServiceOptions{
			Version:          jj.Version{Major: 0, Minor: 48},
			Runner:           fk,
			SnapshotDebounce: 25 * time.Millisecond,
			OnRepoChanged: func(k repo.ChangeKind) {
				if k == repo.ChangeWorkspace {
					wsNotify.Add(1)
				}
			},
		})
		defer svc.Close()

		// Simulate 20 rapid workspace notifications.
		for i := 0; i < 20; i++ {
			svc.RequestSnapshot()
			time.Sleep(2 * time.Millisecond)
		}

		deadline := time.Now().Add(2 * time.Second)
		for wsNotify.Load() == 0 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(80 * time.Millisecond)

		got := snapCalls.Load()
		if got == 0 || got > 2 {
			t.Fatalf("coalesced snapshot count = %d, want 1 or 2", got)
		}

		// A queued write cancels any pending debounced snapshot before it runs.
		beforeWrite := snapCalls.Load()
		svc.RequestSnapshot()
		writeRes := <-svc.Submit(t.Context(), repo.WriteOp{Label: "Describe", Args: []string{"describe", "-m", "x"}})
		if writeRes.Err != nil {
			t.Fatalf("write after RequestSnapshot failed: %v", writeRes.Err)
		}
		time.Sleep(60 * time.Millisecond)
		if snapCalls.Load() != beforeWrite {
			t.Fatalf("pending snapshot was not dropped by queued write: before=%d after=%d", beforeWrite, snapCalls.Load())
		}
	})

	t.Run("close_cancels_inflight_and_pending_without_goroutine_leak", func(t *testing.T) {
		baseGoroutines := runtime.NumGoroutine()

		started := make(chan struct{})
		fk := &fakejj.Runner{
			OnWrite: func(ctx context.Context, args ...string) (jj.Result, error) {
				close(started)
				<-ctx.Done()
				return jj.Result{}, ctx.Err()
			},
		}
		svc := repo.NewService(repo.ServiceOptions{
			Version: jj.Version{Major: 0, Minor: 48},
			Runner:  fk,
		})

		ch1 := svc.Submit(t.Context(), repo.WriteOp{Label: "slow", Args: []string{"slow"}})
		<-started
		ch2 := svc.Submit(t.Context(), repo.WriteOp{Label: "queued", Args: []string{"queued"}})

		svc.Close()

		r1 := <-ch1
		r2 := <-ch2
		if !errors.Is(r1.Err, context.Canceled) {
			t.Fatalf("in-flight op err = %v, want context.Canceled", r1.Err)
		}
		if !errors.Is(r2.Err, context.Canceled) {
			t.Fatalf("queued pending op err = %v, want context.Canceled", r2.Err)
		}

		// Subsequent Submit after Close fails immediately without hanging.
		r3 := <-svc.Submit(t.Context(), repo.WriteOp{Label: "after-close", Args: []string{"after"}})
		if !errors.Is(r3.Err, context.Canceled) {
			t.Fatalf("after-close submit err = %v, want context.Canceled", r3.Err)
		}

		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			if runtime.NumGoroutine() <= baseGoroutines+2 {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("possible goroutine leak: before=%d after=%d", baseGoroutines, runtime.NumGoroutine())
	})
}

func TestWriteQueue_OnStderrStreamingAndListRemotes(t *testing.T) {
	fk := &fakejj.Runner{
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			if len(args) >= 3 && args[0] == "git" && args[1] == "remote" && args[2] == "list" {
				return jj.Result{Stdout: []byte("origin https://example.com/repo.git\n")}, nil
			}
			return jj.Result{Stdout: []byte("op-1\n")}, nil
		},
	}
	fk.QueueWriteStream(jj.Result{
		Stderr: []byte("Counting objects: 50%\rCounting objects: 100%\r\nDone.\n"),
	}, nil)

	svc := repo.NewService(repo.ServiceOptions{
		Version: jj.Version{Major: 0, Minor: 48},
		Runner:  fk,
	})
	defer svc.Close()

	var (
		mu    sync.Mutex
		lines []string
	)
	res := <-svc.Submit(t.Context(), repo.WriteOp{
		Label: "Git push",
		Args:  jj.GitPushArgs(jj.GitPushOpts{Remote: "origin", Bookmarks: []string{"main"}}),
		OnStderr: func(line string) {
			mu.Lock()
			lines = append(lines, line)
			mu.Unlock()
		},
	})
	if res.Err != nil {
		t.Fatalf("streaming write failed: %v", res.Err)
	}

	mu.Lock()
	gotLines := append([]string(nil), lines...)
	mu.Unlock()
	wantLines := []string{"Counting objects: 50%", "Counting objects: 100%", "Done."}
	if !reflect.DeepEqual(gotLines, wantLines) {
		t.Fatalf("OnStderr lines = %#v, want %#v", gotLines, wantLines)
	}

	remCh := make(chan []jj.GitRemote, 1)
	errCh := make(chan error, 1)
	svc.ListRemotes(func(remotes []jj.GitRemote, err error) {
		if err != nil {
			errCh <- err
			return
		}
		remCh <- remotes
	})
	select {
	case err := <-errCh:
		t.Fatalf("ListRemotes error: %v", err)
	case remotes := <-remCh:
		want := []jj.GitRemote{{Name: "origin", URL: "https://example.com/repo.git"}}
		if !reflect.DeepEqual(remotes, want) {
			t.Fatalf("ListRemotes = %#v, want %#v", remotes, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ListRemotes timed out")
	}
}
