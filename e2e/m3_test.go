package e2e_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/bridge"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/views/workspace"
)

func buildClienteBin(t *testing.T) string {
	t.Helper()
	exeExt := ""
	if runtime.GOOS == "windows" {
		exeExt = ".exe"
	}
	binDir := filepath.Join(shortTempDir(t), "bin")
	mustMkdirAll(t, binDir)
	return buildModuleBinary(t, "github.com/M1n-74316D65/jj-cliente/cmd/jj-cliente", filepath.Join(binDir, "jj-cliente"+exeExt))
}

func setupM3RepoService(t *testing.T, clienteBin string) (jjBin, repoDir string, svc *repo.Service) {
	t.Helper()
	var gitBin string
	jjBin, gitBin = requireJJAndGit(t)
	tmpRoot := shortTempDir(t)
	_, _, _ = setupIsolatedJJEnv(t, tmpRoot)

	repoDir = filepath.Join(tmpRoot, "repo")
	initColocatedJJ(t, jjBin, repoDir)

	mustWriteFile(t, filepath.Join(repoDir, "keep.txt"), "keep v1\n")
	mustWriteFile(t, filepath.Join(repoDir, "drop.txt"), "drop v1\n")
	runRawJJ(t, jjBin, repoDir, "commit", "-m", "base")

	mustWriteFile(t, filepath.Join(repoDir, "keep.txt"), "keep v2\n")
	mustWriteFile(t, filepath.Join(repoDir, "drop.txt"), "drop v2\n")
	runRawJJ(t, jjBin, repoDir, "status")

	layout, err := jj.ResolveWorkspace(repoDir)
	if err != nil {
		t.Fatalf("ResolveWorkspace: %v", err)
	}
	ver, err := jj.CheckBinaryVersion(t.Context(), jjBin)
	if err != nil {
		t.Fatalf("CheckBinaryVersion: %v", err)
	}
	runner := &jj.ExecRunner{
		Bin:    jjBin,
		Repo:   layout.WorkspaceRoot,
		GitBin: gitBin,
	}
	svc = repo.NewService(repo.ServiceOptions{
		Layout:     layout,
		Version:    ver,
		Runner:     runner,
		ToolBinary: clienteBin,
	})
	return jjBin, repoDir, svc
}

func TestE2E_M3_SubmitInteractiveCancelAndWindowClose(t *testing.T) {
	clienteBin := buildClienteBin(t)

	t.Run("context_cancel", func(t *testing.T) {
		_, _, svc := setupM3RepoService(t, clienteBin)
		defer svc.Close()

		_, opBefore := svc.RefreshMetadata(t.Context())
		if strings.TrimSpace(opBefore) == "" {
			t.Fatal("expected non-empty initial opBefore")
		}

		entered := make(chan struct{})
		var enterOnce sync.Once
		callCtx, cancelCall := context.WithCancel(t.Context())
		defer cancelCall()

		resCh := svc.SubmitInteractive(callCtx, repo.WriteOp{
			Label:    "Split",
			Args:     []string{"split", "--tool", "jj-cliente", "-m", "cancelled"},
			Undoable: true,
		}, func(hctx context.Context, req bridge.Request) bridge.Response {
			if req.Kind != "diffedit" {
				return bridge.Response{OK: false, Error: "unexpected tool kind: " + req.Kind}
			}
			enterOnce.Do(func() { close(entered) })
			<-hctx.Done()
			return bridge.Response{OK: false, Error: "bridge cancelled"}
		})

		select {
		case <-entered:
		case <-time.After(15 * time.Second):
			t.Fatal("timed out waiting for real jj split to invoke bridge diffedit")
		}

		cancelCall()

		select {
		case res := <-resCh:
			if res.Err == nil {
				t.Fatalf("expected error from cancelled SubmitInteractive, got nil (%+v)", res)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("timed out waiting for SubmitInteractive result after context cancel")
		}

		_, opAfter := svc.RefreshMetadata(t.Context())
		if opAfter != opBefore {
			t.Fatalf("cancelled interactive split recorded unexpected op: before=%q after=%q", opBefore, opAfter)
		}

		// Write queue must remain unblocked for subsequent writes.
		descRes := <-svc.Submit(t.Context(), repo.WriteOp{
			Label:    "DescribeAfterCancel",
			Args:     jj.DescribeStdinArgs("@"),
			Stdin:    []byte("after-cancel\n"),
			HasStdin: true,
			Undoable: true,
		})
		if descRes.Err != nil {
			t.Fatalf("subsequent Submit after interactive cancel failed: %v", descRes.Err)
		}
		_, opFinal := svc.RefreshMetadata(t.Context())
		if opFinal == opBefore {
			t.Fatalf("expected op ID to advance after subsequent describe, still %q", opFinal)
		}
	})

	t.Run("window_close_service_close", func(t *testing.T) {
		jjBin, repoDir, svc := setupM3RepoService(t, clienteBin)
		defer svc.Close()

		_, opBefore := svc.RefreshMetadata(t.Context())
		if strings.TrimSpace(opBefore) == "" {
			t.Fatal("expected non-empty initial opBefore")
		}

		entered := make(chan struct{})
		var enterOnce sync.Once
		resCh := svc.SubmitInteractive(t.Context(), repo.WriteOp{
			Label:    "Split",
			Args:     []string{"split", "--tool", "jj-cliente", "-m", "closed"},
			Undoable: true,
		}, func(hctx context.Context, req bridge.Request) bridge.Response {
			if req.Kind != "diffedit" {
				return bridge.Response{OK: false, Error: "unexpected tool kind: " + req.Kind}
			}
			enterOnce.Do(func() { close(entered) })
			<-hctx.Done()
			return bridge.Response{OK: false, Error: "bridge cancelled"}
		})

		select {
		case <-entered:
		case <-time.After(15 * time.Second):
			t.Fatal("timed out waiting for real jj split to invoke bridge diffedit")
		}

		srvPath := ""
		if srv := svc.BridgeServer(); srv != nil {
			srvPath = srv.Path
		}

		closeDone := make(chan struct{})
		go func() {
			svc.Close()
			close(closeDone)
		}()
		select {
		case <-closeDone:
		case <-time.After(5 * time.Second):
			t.Fatal("Service.Close() deadlocked while interactive split was in flight")
		}

		select {
		case res := <-resCh:
			if res.Err == nil {
				t.Fatalf("expected error from SubmitInteractive aborted by Close(), got nil (%+v)", res)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for SubmitInteractive result after Service.Close()")
		}

		if svc.BridgeServer() != nil {
			t.Fatal("expected Service.BridgeServer() to be nil after Close()")
		}
		if runtime.GOOS != "windows" && srvPath != "" {
			if _, err := os.Stat(srvPath); err == nil {
				t.Fatalf("expected unix socket %q to be removed on Close()", srvPath)
			}
		}

		opAfter := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "op", "log", "--ignore-working-copy", "--no-graph", "--limit", "1", "-T", "id"))
		if opAfter != opBefore {
			t.Fatalf("window close interactive split recorded unexpected op: before=%q after=%q", opBefore, opAfter)
		}
	})
}

func TestE2E_M3_MergeFullDiffViaDiffDump(t *testing.T) {
	clienteBin := buildClienteBin(t)
	jjBin, gitBin := requireJJAndGit(t)
	tmpRoot := shortTempDir(t)
	_, _, _ = setupIsolatedJJEnv(t, tmpRoot)

	repoDir := filepath.Join(tmpRoot, "repo")
	initColocatedJJ(t, jjBin, repoDir)

	makeNotes := func(midLine string) string {
		lines := []string{
			"TOP-HEADER-UNCHANGED-OUTSIDE-PATCH-CONTEXT",
			"ctx-line-02",
			"ctx-line-03",
			"ctx-line-04",
			"ctx-line-05",
			"ctx-line-06",
			"ctx-line-07",
			midLine,
			"ctx-line-09",
			"ctx-line-10",
			"ctx-line-11",
			"ctx-line-12",
			"ctx-line-13",
			"ctx-line-14",
			"BOTTOM-FOOTER-UNCHANGED-OUTSIDE-PATCH-CONTEXT",
		}
		return strings.Join(lines, "\n") + "\n"
	}

	notesPath := filepath.Join(repoDir, "notes.txt")
	mustWriteFile(t, notesPath, makeNotes("base-line-8"))
	runRawJJ(t, jjBin, repoDir, "commit", "-m", "base")
	baseID := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--ignore-working-copy", "--no-graph", "-r", "@-", "-T", "commit_id"))

	mustWriteFile(t, notesPath, makeNotes("side-A"))
	runRawJJ(t, jjBin, repoDir, "commit", "-m", "branch A")
	aID := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--ignore-working-copy", "--no-graph", "-r", "@-", "-T", "commit_id"))

	runRawJJ(t, jjBin, repoDir, "new", baseID)
	mustWriteFile(t, notesPath, makeNotes("side-B"))
	runRawJJ(t, jjBin, repoDir, "commit", "-m", "branch B")
	bID := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--ignore-working-copy", "--no-graph", "-r", "@-", "-T", "commit_id"))

	// Create a 2-parent merge commit with a conflict and resolve it manually.
	runRawJJ(t, jjBin, repoDir, "new", aID, bID)
	mustWriteFile(t, notesPath, makeNotes("resolved A+B"))
	runRawJJ(t, jjBin, repoDir, "describe", "-m", "merge resolved")
	runRawJJ(t, jjBin, repoDir, "status")
	mergeID := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--ignore-working-copy", "--no-graph", "-r", "@", "-T", "commit_id"))

	layout, err := jj.ResolveWorkspace(repoDir)
	if err != nil {
		t.Fatalf("ResolveWorkspace: %v", err)
	}
	ver, err := jj.CheckBinaryVersion(t.Context(), jjBin)
	if err != nil {
		t.Fatalf("CheckBinaryVersion: %v", err)
	}
	runner := &jj.ExecRunner{
		Bin:    jjBin,
		Repo:   layout.WorkspaceRoot,
		GitBin: gitBin,
	}
	svc := repo.NewService(repo.ServiceOptions{
		Layout:     layout,
		Version:    ver,
		Runner:     runner,
		ToolBinary: clienteBin,
	})
	prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
	m := workspace.NewModel(svc, prefs, nil)
	t.Cleanup(func() {
		m.Close()
		svc.Close()
	})

	tt := ui.NewTester(m.View, 1280, 900)
	t.Cleanup(tt.Close)

	waitLogReady(t, tt, m, mergeID)
	m.SelectedCommitID.Set(mergeID)
	tt.Frame()

	waitUIE2E(t, tt, "merge revision bundle loaded", func() bool {
		b := m.Revision.Peek()
		return b != nil && b.Details.CommitID == mergeID && !m.LoadingRev.Peek()
	})

	b := m.Revision.Peek()
	if !b.IsMerge {
		t.Fatalf("expected merge bundle, got IsMerge=false (parents=%v)", b.Details.Parents)
	}
	if len(b.Files) != 1 {
		t.Fatalf("expected 1 file in merge diff, got %d: %+v", len(b.Files), b.Files)
	}
	f := b.Files[0]
	if f.DisplayPath() != "notes.txt" {
		t.Fatalf("unexpected file path %q", f.DisplayPath())
	}
	if f.Kind != repo.DiffKindFullText {
		t.Fatalf("expected DiffKindFullText via diff-dump for merge commit, got %v (reason=%q)", f.Kind, f.Reason)
	}
	if !strings.Contains(f.OldText, "TOP-HEADER-UNCHANGED-OUTSIDE-PATCH-CONTEXT") ||
		!strings.Contains(f.OldText, "BOTTOM-FOOTER-UNCHANGED-OUTSIDE-PATCH-CONTEXT") {
		t.Fatalf("merge OldText missing full-file outside-hunk context lines: %q", f.OldText)
	}
	if !strings.Contains(f.NewText, "TOP-HEADER-UNCHANGED-OUTSIDE-PATCH-CONTEXT") ||
		!strings.Contains(f.NewText, "resolved A+B") ||
		!strings.Contains(f.NewText, "BOTTOM-FOOTER-UNCHANGED-OUTSIDE-PATCH-CONTEXT") {
		t.Fatalf("merge NewText missing full-file content: %q", f.NewText)
	}

	waitUIE2E(t, tt, "merge header badge rendered", func() bool {
		return tt.HasExactText("Files (1) · merge")
	})
	if tt.HasText("merge patch") {
		t.Fatalf("unexpected fallback 'merge patch' label in UI texts: %v", tt.Texts())
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked elements in merge diff view: %v", u)
	}
}
