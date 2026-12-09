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

	"github.com/M1n-74316D65/jj-cliente/internal/bridge"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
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
