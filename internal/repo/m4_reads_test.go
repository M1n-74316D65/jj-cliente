package repo_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/M1n-74316D65/jj-cliente/internal/fakejj"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
)

type readRecordingRunner struct {
	*fakejj.Runner
	record func([]string)
}

func (r *readRecordingRunner) Read(ctx context.Context, args ...string) (jj.Result, error) {
	if r.record != nil {
		r.record(args)
	}
	return r.Runner.Read(ctx, args...)
}

func TestM4Reads_ListOpsShowDiffDoNotInjectAtOp(t *testing.T) {
	fr := &fakejj.Runner{}
	var (
		mu    sync.Mutex
		calls [][]string
	)
	fr.QueueRead(jj.Result{Stdout: []byte(`{"id":"op2","parents":["op1"],"time":{"start":"2026-12-09T10:00:00Z","end":"2026-12-09T10:00:01Z"},"description":"describe","hostname":"h","username":"u","workspace_name":"default","is_snapshot":false}` + "\n" +
		`{"id":"op1","parents":["000"],"time":{"start":"2026-12-09T09:00:00Z","end":"2026-12-09T09:00:01Z"},"description":"snapshot","hostname":"h","username":"u","workspace_name":"default","is_snapshot":true}` + "\n")}, nil)
	fr.QueueRead(jj.Result{Stdout: []byte("show op1 output\n")}, nil)
	fr.QueueRead(jj.Result{Stdout: []byte("diff op1..op2 output\n")}, nil)

	wrapped := &readRecordingRunner{Runner: fr, record: func(args []string) {
		mu.Lock()
		calls = append(calls, slices.Clone(args))
		mu.Unlock()
	}}

	svc := repo.NewService(repo.ServiceOptions{
		Layout: jj.WorkspaceLayout{WorkspaceRoot: t.TempDir()},
		Runner: wrapped,
	})
	defer svc.Close()

	svc.SetAtOp("op1")

	opsCh := make(chan []jj.OpEntry, 1)
	errCh := make(chan error, 4)
	_ = svc.ListOps(50, func(ops []jj.OpEntry, err error) {
		if err != nil {
			errCh <- err
			return
		}
		opsCh <- ops
	})
	var ops []jj.OpEntry
	select {
	case err := <-errCh:
		t.Fatalf("ListOps failed: %v", err)
	case ops = <-opsCh:
	case <-time.After(3 * time.Second):
		t.Fatal("ListOps timed out")
	}
	if len(ops) != 2 || ops[0].ID != "op2" || !ops[1].IsSnapshot {
		t.Fatalf("unexpected ops: %+v", ops)
	}

	strCh := make(chan string, 1)
	_ = svc.OpShow("op1", true, func(out string, err error) {
		if err != nil {
			errCh <- err
			return
		}
		strCh <- out
	})
	select {
	case err := <-errCh:
		t.Fatalf("OpShow failed: %v", err)
	case got := <-strCh:
		if got != "show op1 output" {
			t.Fatalf("OpShow = %q, want %q", got, "show op1 output")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("OpShow timed out")
	}

	_ = svc.OpDiff("op1", "op2", false, func(out string, err error) {
		if err != nil {
			errCh <- err
			return
		}
		strCh <- out
	})
	select {
	case err := <-errCh:
		t.Fatalf("OpDiff failed: %v", err)
	case got := <-strCh:
		if got != "diff op1..op2 output" {
			t.Fatalf("OpDiff = %q, want %q", got, "diff op1..op2 output")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("OpDiff timed out")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(calls) != 3 {
		t.Fatalf("expected 3 read calls, got %d: %+v", len(calls), calls)
	}
	for _, args := range calls {
		for _, a := range args {
			if strings.HasPrefix(a, "--at-op") {
				t.Fatalf("op history read unexpectedly received %q: %v", a, args)
			}
		}
	}
}

func TestM4Reads_LoadEvologUsesAtOp(t *testing.T) {
	fr := &fakejj.Runner{}
	var (
		mu    sync.Mutex
		calls [][]string
	)
	fr.QueueRead(jj.Result{Stdout: []byte(`{"commit":{"commit_id":"c2","parents":["p1"],"change_id":"ch1","description":"v2","author":{"name":"A","email":"a@x.io","timestamp":"2026-12-09T10:00:00Z"},"committer":{"name":"A","email":"a@x.io","timestamp":"2026-12-09T10:00:00Z"}},"operation":null,"predecessors":["c1"],"inter_diff":"diff --git a/x.txt b/x.txt\n"}` + "\n")}, nil)

	wrapped := &readRecordingRunner{Runner: fr, record: func(args []string) {
		mu.Lock()
		calls = append(calls, slices.Clone(args))
		mu.Unlock()
	}}

	svc := repo.NewService(repo.ServiceOptions{
		Layout: jj.WorkspaceLayout{WorkspaceRoot: t.TempDir()},
		Runner: wrapped,
	})
	defer svc.Close()

	svc.SetAtOp("op1")

	ch := make(chan []jj.EvologEntry, 1)
	errCh := make(chan error, 1)
	_ = svc.LoadEvolog("c2", 50, func(entries []jj.EvologEntry, err error) {
		if err != nil {
			errCh <- err
			return
		}
		ch <- entries
	})

	select {
	case err := <-errCh:
		t.Fatalf("LoadEvolog failed: %v", err)
	case got := <-ch:
		if len(got) != 1 || got[0].Commit.CommitID != "c2" || got[0].Operation != nil {
			t.Fatalf("unexpected evolog entries: %+v", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("LoadEvolog timed out")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(calls) != 1 || !slices.Contains(calls[0], "--at-op=op1") {
		t.Fatalf("expected --at-op=op1 on LoadEvolog call, got %+v", calls)
	}
}

func TestM4Reads_LoadAnnotateUsesAtOp(t *testing.T) {
	fr := &fakejj.Runner{}
	var (
		mu    sync.Mutex
		calls [][]string
	)
	fr.QueueRead(jj.Result{Stdout: []byte(`{"commit_id":"c2","change_id":"ch1","change_short":{"prefix":"c","rest":"h1"},"author":{"name":"Alice","email":"a@x.io","timestamp":"2026-12-09T10:00:00Z"},"line_number":1,"original_line_number":1,"first_line_in_hunk":true,"hunk_index":0,"content":"hello\n"}` + "\n")}, nil)

	wrapped := &readRecordingRunner{Runner: fr, record: func(args []string) {
		mu.Lock()
		calls = append(calls, slices.Clone(args))
		mu.Unlock()
	}}

	svc := repo.NewService(repo.ServiceOptions{
		Layout: jj.WorkspaceLayout{WorkspaceRoot: t.TempDir()},
		Runner: wrapped,
	})
	defer svc.Close()

	svc.SetAtOp("op7")

	ch := make(chan []jj.AnnotationLine, 1)
	errCh := make(chan error, 1)
	_ = svc.LoadAnnotate("c2", "sub/hello.txt", func(lines []jj.AnnotationLine, err error) {
		if err != nil {
			errCh <- err
			return
		}
		ch <- lines
	})

	select {
	case err := <-errCh:
		t.Fatalf("LoadAnnotate failed: %v", err)
	case got := <-ch:
		if len(got) != 1 || got[0].CommitID != "c2" || got[0].Content != "hello" {
			t.Fatalf("unexpected annotate lines: %+v", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("LoadAnnotate timed out")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(calls) != 1 || !slices.Contains(calls[0], "--at-op=op7") || !slices.Contains(calls[0], "sub/hello.txt") {
		t.Fatalf("expected --at-op=op7 and sub/hello.txt on LoadAnnotate call, got %+v", calls)
	}
}
