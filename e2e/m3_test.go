package e2e_test

import (
	"bytes"
	"context"
	"fmt"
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
	"github.com/M1n-74316D65/jj-cliente/internal/views/hunkpicker"
	"github.com/M1n-74316D65/jj-cliente/internal/views/toast"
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

type m3UIHarness struct {
	jjBin   string
	repoDir string
	svc     *repo.Service
	model   *workspace.Model
	tt      *ui.Tester
}

func newM3UITest(t *testing.T, clienteBin string, prepare func(jjBin, repoDir string)) *m3UIHarness {
	t.Helper()
	jjBin, gitBin := requireJJAndGit(t)
	tmpRoot := shortTempDir(t)
	_, _, _ = setupIsolatedJJEnv(t, tmpRoot)

	repoDir := filepath.Join(tmpRoot, "repo")
	initColocatedJJ(t, jjBin, repoDir)
	if prepare != nil {
		prepare(jjBin, repoDir)
	}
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

	waitLogReady(t, tt, m)
	return &m3UIHarness{
		jjBin:   jjBin,
		repoDir: repoDir,
		svc:     svc,
		model:   m,
		tt:      tt,
	}
}

func writeOpCount(m *workspace.Model) int {
	n := 0
	for _, e := range m.CmdEntries.Peek() {
		if e.IsWrite {
			n++
		}
	}
	return n
}

func currentWCRow(t *testing.T, m *workspace.Model) jj.LogRow {
	t.Helper()
	for _, r := range m.RawRows.Peek() {
		if r.WC {
			return r
		}
	}
	t.Fatalf("working copy (@) row not found in RawRows")
	return jj.LogRow{}
}

func waitInteractiveWriteDone(t *testing.T, tt *ui.Tester, m *workspace.Model, prevWrites int) {
	t.Helper()
	waitUIE2E(t, tt, fmt.Sprintf("interactive write > %d done", prevWrites), func() bool {
		return !m.HunkPicker.Open.Peek() &&
			writeOpCount(m) > prevWrites &&
			!m.LoadingLog.Peek() &&
			!m.LoadingRev.Peek()
	})
}

func TestE2E_M3_InteractiveHunkPickerFlows(t *testing.T) {
	clienteBin := buildClienteBin(t)

	t.Run("split_one_of_two_files", func(t *testing.T) {
		h := newM3UITest(t, clienteBin, func(jjBin, repoDir string) {
			mustWriteFile(t, filepath.Join(repoDir, "alpha.txt"), "a1\n")
			mustWriteFile(t, filepath.Join(repoDir, "beta.txt"), "b1\n")
			runRawJJ(t, jjBin, repoDir, "commit", "-m", "base")
			mustWriteFile(t, filepath.Join(repoDir, "alpha.txt"), "a2\n")
			mustWriteFile(t, filepath.Join(repoDir, "beta.txt"), "b2\n")
		})

		prev := writeOpCount(h.model)
		h.model.SplitRevision(currentWCRow(t, h.model), "part alpha")
		waitUIE2E(t, h.tt, "hunk picker open for split", func() bool {
			_, ok := h.tt.Find("Include beta.txt")
			return h.model.HunkPicker.Open.Peek() && ok
		})

		if err := h.tt.Click("Include beta.txt"); err != nil {
			t.Fatalf("Click Include beta.txt: %v", err)
		}
		if err := h.tt.Click("Apply"); err != nil {
			t.Fatalf("Click Apply: %v", err)
		}
		waitInteractiveWriteDone(t, h.tt, h.model, prev)

		descParent := strings.TrimSpace(runRawJJ(t, h.jjBin, h.repoDir, "log", "--ignore-working-copy", "--no-graph", "-r", "@-", "-T", "description"))
		if descParent != "part alpha" {
			t.Fatalf("expected parent description %q, got %q", "part alpha", descParent)
		}
		if got := runRawJJ(t, h.jjBin, h.repoDir, "file", "show", "--ignore-working-copy", "-r", "@-", jj.FilesetRootFile("alpha.txt")); got != "a2\n" {
			t.Fatalf("@- alpha.txt = %q, want %q", got, "a2\n")
		}
		if got := runRawJJ(t, h.jjBin, h.repoDir, "file", "show", "--ignore-working-copy", "-r", "@-", jj.FilesetRootFile("beta.txt")); got != "b1\n" {
			t.Fatalf("@- beta.txt = %q, want %q", got, "b1\n")
		}
		if got := runRawJJ(t, h.jjBin, h.repoDir, "file", "show", "--ignore-working-copy", "-r", "@", jj.FilesetRootFile("alpha.txt")); got != "a2\n" {
			t.Fatalf("@ alpha.txt = %q, want %q", got, "a2\n")
		}
		if got := runRawJJ(t, h.jjBin, h.repoDir, "file", "show", "--ignore-working-copy", "-r", "@", jj.FilesetRootFile("beta.txt")); got != "b2\n" {
			t.Fatalf("@ beta.txt = %q, want %q", got, "b2\n")
		}
	})

	t.Run("squash_interactive_partial", func(t *testing.T) {
		h := newM3UITest(t, clienteBin, func(jjBin, repoDir string) {
			mustWriteFile(t, filepath.Join(repoDir, "a.txt"), "a1\n")
			mustWriteFile(t, filepath.Join(repoDir, "b.txt"), "b1\n")
			runRawJJ(t, jjBin, repoDir, "commit", "-m", "base")
			mustWriteFile(t, filepath.Join(repoDir, "a.txt"), "a2\n")
			mustWriteFile(t, filepath.Join(repoDir, "b.txt"), "b2\n")
		})

		prev := writeOpCount(h.model)
		h.model.SquashInteractive(currentWCRow(t, h.model))
		waitUIE2E(t, h.tt, "hunk picker open for squash -i", func() bool {
			_, ok := h.tt.Find("Include b.txt")
			return h.model.HunkPicker.Open.Peek() && ok
		})

		if err := h.tt.Click("Include b.txt"); err != nil {
			t.Fatalf("Click Include b.txt: %v", err)
		}
		if err := h.tt.Click("Apply"); err != nil {
			t.Fatalf("Click Apply: %v", err)
		}
		waitInteractiveWriteDone(t, h.tt, h.model, prev)

		if got := runRawJJ(t, h.jjBin, h.repoDir, "file", "show", "--ignore-working-copy", "-r", "@-", jj.FilesetRootFile("a.txt")); got != "a2\n" {
			t.Fatalf("@- a.txt = %q, want %q", got, "a2\n")
		}
		if got := runRawJJ(t, h.jjBin, h.repoDir, "file", "show", "--ignore-working-copy", "-r", "@-", jj.FilesetRootFile("b.txt")); got != "b1\n" {
			t.Fatalf("@- b.txt = %q, want %q", got, "b1\n")
		}
		if got := runRawJJ(t, h.jjBin, h.repoDir, "file", "show", "--ignore-working-copy", "-r", "@", jj.FilesetRootFile("b.txt")); got != "b2\n" {
			t.Fatalf("@ b.txt = %q, want %q", got, "b2\n")
		}
	})

	t.Run("restore_interactive_partial", func(t *testing.T) {
		h := newM3UITest(t, clienteBin, func(jjBin, repoDir string) {
			mustWriteFile(t, filepath.Join(repoDir, "a.txt"), "a1\n")
			mustWriteFile(t, filepath.Join(repoDir, "b.txt"), "b1\n")
			runRawJJ(t, jjBin, repoDir, "commit", "-m", "base")
			mustWriteFile(t, filepath.Join(repoDir, "a.txt"), "a2\n")
			mustWriteFile(t, filepath.Join(repoDir, "b.txt"), "b2\n")
		})

		prev := writeOpCount(h.model)
		h.model.RestoreInteractive(currentWCRow(t, h.model))
		waitUIE2E(t, h.tt, "hunk picker open for restore -i", func() bool {
			_, ok := h.tt.Find("Include b.txt")
			return h.model.HunkPicker.Open.Peek() && ok
		})

		// Uncheck b.txt so it keeps @'s change (a2/b2 left), while a.txt stays checked to restore parent (a1).
		if err := h.tt.Click("Include b.txt"); err != nil {
			t.Fatalf("Click Include b.txt: %v", err)
		}
		if err := h.tt.Click("Apply"); err != nil {
			t.Fatalf("Click Apply: %v", err)
		}
		waitInteractiveWriteDone(t, h.tt, h.model, prev)

		if got := runRawJJ(t, h.jjBin, h.repoDir, "file", "show", "--ignore-working-copy", "-r", "@", jj.FilesetRootFile("a.txt")); got != "a1\n" {
			t.Fatalf("@ a.txt = %q, want %q", got, "a1\n")
		}
		if got := runRawJJ(t, h.jjBin, h.repoDir, "file", "show", "--ignore-working-copy", "-r", "@", jj.FilesetRootFile("b.txt")); got != "b2\n" {
			t.Fatalf("@ b.txt = %q, want %q", got, "b2\n")
		}
	})

	t.Run("diffedit_partial_hunk", func(t *testing.T) {
		makeMulti := func(h0, h1 string) string {
			return strings.Join([]string{
				"head",
				h0,
				"c01", "c02", "c03", "c04", "c05",
				"c06", "c07", "c08", "c09", "c10",
				h1,
				"tail",
			}, "\n") + "\n"
		}
		h := newM3UITest(t, clienteBin, func(jjBin, repoDir string) {
			mustWriteFile(t, filepath.Join(repoDir, "multi.txt"), makeMulti("old-hunk-0", "old-hunk-1"))
			runRawJJ(t, jjBin, repoDir, "commit", "-m", "base")
			mustWriteFile(t, filepath.Join(repoDir, "multi.txt"), makeMulti("new-hunk-0", "new-hunk-1"))
		})

		prev := writeOpCount(h.model)
		h.model.DiffEditRevision(currentWCRow(t, h.model))
		waitUIE2E(t, h.tt, "hunk picker open for diffedit", func() bool {
			return h.model.HunkPicker.Open.Peek() && len(h.model.HunkPicker.Files.Peek()) == 1
		})

		entry := h.model.HunkPicker.Files.Peek()[0]
		hunkpicker.RevertHunk(entry, 0)
		h.tt.Frame()
		if err := h.tt.Click("Apply"); err != nil {
			t.Fatalf("Click Apply: %v", err)
		}
		waitInteractiveWriteDone(t, h.tt, h.model, prev)

		got := runRawJJ(t, h.jjBin, h.repoDir, "file", "show", "--ignore-working-copy", "-r", "@", jj.FilesetRootFile("multi.txt"))
		if !strings.Contains(got, "old-hunk-0") || !strings.Contains(got, "new-hunk-1") || strings.Contains(got, "new-hunk-0") {
			t.Fatalf("unexpected multi.txt after partial hunk revert:\n%s", got)
		}
	})

	t.Run("cancel_all_four_zero_ops", func(t *testing.T) {
		h := newM3UITest(t, clienteBin, func(jjBin, repoDir string) {
			mustWriteFile(t, filepath.Join(repoDir, "a.txt"), "a1\n")
			mustWriteFile(t, filepath.Join(repoDir, "b.txt"), "b1\n")
			runRawJJ(t, jjBin, repoDir, "commit", "-m", "base")
			mustWriteFile(t, filepath.Join(repoDir, "a.txt"), "a2\n")
			mustWriteFile(t, filepath.Join(repoDir, "b.txt"), "b2\n")
		})

		opBefore := strings.TrimSpace(runRawJJ(t, h.jjBin, h.repoDir, "op", "log", "--ignore-working-copy", "--no-graph", "--limit", "1", "-T", "id"))
		row := currentWCRow(t, h.model)

		steps := []struct {
			name string
			fn   func()
		}{
			{"split", func() { h.model.SplitRevision(row, "cancelled") }},
			{"squash_i", func() { h.model.SquashInteractive(row) }},
			{"restore_i", func() { h.model.RestoreInteractive(row) }},
			{"diffedit", func() { h.model.DiffEditRevision(row) }},
		}
		for _, st := range steps {
			prev := writeOpCount(h.model)
			st.fn()
			waitUIE2E(t, h.tt, "hunk picker open for "+st.name, func() bool {
				return h.model.HunkPicker.Open.Peek()
			})
			if err := h.tt.Click("Cancel"); err != nil {
				t.Fatalf("%s Click Cancel: %v", st.name, err)
			}
			waitInteractiveWriteDone(t, h.tt, h.model, prev)
			opAfter := strings.TrimSpace(runRawJJ(t, h.jjBin, h.repoDir, "op", "log", "--ignore-working-copy", "--no-graph", "--limit", "1", "-T", "id"))
			if opAfter != opBefore {
				t.Fatalf("%s Cancel recorded op: before=%q after=%q", st.name, opBefore, opAfter)
			}
		}
	})

	t.Run("review_focus_3_binary_symlink_exec_crlf", func(t *testing.T) {
		makeCRLF := func(h0, h1 string) []byte {
			return []byte(strings.Join([]string{
				"header",
				h0,
				"c01", "c02", "c03", "c04", "c05",
				"c06", "c07", "c08", "c09", "c10",
				h1,
				"footer",
			}, "\r\n") + "\r\n")
		}
		binV1 := []byte{0x00, 0x01, 0x02}
		binV2 := []byte{0x00, 0xfe, 0xff, 'B'}
		crlfV1 := makeCRLF("old-hunk-0", "old-hunk-1")
		crlfV2 := makeCRLF("new-hunk-0", "new-hunk-1")

		h := newM3UITest(t, clienteBin, func(jjBin, repoDir string) {
			if err := os.WriteFile(filepath.Join(repoDir, "bin.dat"), binV1, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(repoDir, "win.txt"), crlfV1, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(repoDir, "run.sh"), []byte("#!/bin/sh\necho v1\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if runtime.GOOS != "windows" {
				if err := os.Symlink("target_v1", filepath.Join(repoDir, "link.txt")); err != nil {
					t.Fatal(err)
				}
			}
			runRawJJ(t, jjBin, repoDir, "commit", "-m", "base")

			if err := os.WriteFile(filepath.Join(repoDir, "bin.dat"), binV2, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(repoDir, "win.txt"), crlfV2, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(repoDir, "run.sh"), []byte("#!/bin/sh\necho v2\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			if runtime.GOOS != "windows" {
				if err := os.Chmod(filepath.Join(repoDir, "run.sh"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if runtime.GOOS != "windows" {
				_ = os.Remove(filepath.Join(repoDir, "link.txt"))
				if err := os.Symlink("target_v2", filepath.Join(repoDir, "link.txt")); err != nil {
					t.Fatal(err)
				}
			}
		})

		// Pass 1: revert hunk 0 of win.txt while keeping bin.dat, run.sh (+x), and link.txt intact.
		pass1Row := currentWCRow(t, h.model)
		prev := writeOpCount(h.model)
		h.model.DiffEditRevision(pass1Row)
		waitUIE2E(t, h.tt, "RF#3 pass 1 open", func() bool {
			return h.model.HunkPicker.Open.Peek() && len(h.model.HunkPicker.Files.Peek()) >= 3
		})

		var winEntry *hunkpicker.FileEntry
		for _, f := range h.model.HunkPicker.Files.Peek() {
			if f.Path == "win.txt" {
				winEntry = f
				break
			}
		}
		if winEntry == nil {
			t.Fatal("missing win.txt in HunkPicker")
		}
		hunkpicker.RevertHunk(winEntry, 0)
		h.tt.Frame()
		if err := h.tt.Click("Apply"); err != nil {
			t.Fatalf("Pass 1 Apply: %v", err)
		}
		waitInteractiveWriteDone(t, h.tt, h.model, prev)
		waitUIE2E(t, h.tt, "RF#3 pass 1 refreshed @", func() bool {
			if h.model.LoadingLog.Peek() {
				return false
			}
			for _, r := range h.model.RawRows.Peek() {
				if r.WC {
					return r.CommitID != pass1Row.CommitID
				}
			}
			return false
		})

		gotBin, err := os.ReadFile(filepath.Join(h.repoDir, "bin.dat"))
		if err != nil || !bytes.Equal(gotBin, binV2) {
			t.Fatalf("bin.dat mismatch: got=%v want=%v err=%v", gotBin, binV2, err)
		}
		gotWin, err := os.ReadFile(filepath.Join(h.repoDir, "win.txt"))
		if err != nil {
			t.Fatalf("read win.txt: %v", err)
		}
		wantWin := makeCRLF("old-hunk-0", "new-hunk-1")
		if !bytes.Equal(gotWin, wantWin) {
			t.Fatalf("win.txt CRLF mismatch:\ngot:  %q\nwant: %q", gotWin, wantWin)
		}
		if runtime.GOOS != "windows" {
			shInfo, err := os.Lstat(filepath.Join(h.repoDir, "run.sh"))
			if err != nil || shInfo.Mode().Perm()&0o111 == 0 {
				t.Fatalf("run.sh lost +x bit: mode=%v err=%v", shInfo, err)
			}
			linkInfo, err := os.Lstat(filepath.Join(h.repoDir, "link.txt"))
			if err != nil || linkInfo.Mode()&os.ModeSymlink == 0 {
				t.Fatalf("link.txt is not symlink after pass 1: info=%v err=%v", linkInfo, err)
			}
			tgt, err := os.Readlink(filepath.Join(h.repoDir, "link.txt"))
			if err != nil || tgt != "target_v2" {
				t.Fatalf("link.txt target = %q, want target_v2 (err=%v)", tgt, err)
			}
		}

		// Pass 2: uncheck bin.dat (and link.txt on non-Windows) and verify both revert cleanly.
		pass2Row := currentWCRow(t, h.model)
		prev2 := writeOpCount(h.model)
		h.model.DiffEditRevision(pass2Row)
		waitUIE2E(t, h.tt, "RF#3 pass 2 open", func() bool {
			_, ok := h.tt.Find("Include bin.dat")
			return h.model.HunkPicker.Open.Peek() && ok
		})
		if err := h.tt.Click("Include bin.dat"); err != nil {
			t.Fatalf("uncheck bin.dat: %v", err)
		}
		h.tt.Frame()
		for _, f := range h.model.HunkPicker.Files.Peek() {
			if f.Path == "bin.dat" && f.Check.Peek() != ui.CheckOff {
				t.Fatalf("bin.dat check=%v after Click('Include bin.dat'), want CheckOff", f.Check.Peek())
			}
		}
		if runtime.GOOS != "windows" {
			if err := h.tt.Click("Include link.txt"); err != nil {
				t.Fatalf("uncheck link.txt: %v", err)
			}
			h.tt.Frame()
		}
		if err := h.tt.Click("Apply"); err != nil {
			t.Fatalf("Pass 2 Apply: %v", err)
		}
		waitInteractiveWriteDone(t, h.tt, h.model, prev2)
		waitUIE2E(t, h.tt, "RF#3 pass 2 refreshed @", func() bool {
			if h.model.LoadingLog.Peek() {
				return false
			}
			for _, r := range h.model.RawRows.Peek() {
				if r.WC {
					return r.CommitID != pass2Row.CommitID
				}
			}
			return false
		})

		gotBin2, err := os.ReadFile(filepath.Join(h.repoDir, "bin.dat"))
		if err != nil || !bytes.Equal(gotBin2, binV1) {
			t.Fatalf("reverted bin.dat mismatch: got=%v want=%v err=%v", gotBin2, binV1, err)
		}
		if runtime.GOOS != "windows" {
			linkInfo, err := os.Lstat(filepath.Join(h.repoDir, "link.txt"))
			if err != nil || linkInfo.Mode()&os.ModeSymlink == 0 {
				t.Fatalf("link.txt is not symlink after revert: info=%v err=%v", linkInfo, err)
			}
			tgt, err := os.Readlink(filepath.Join(h.repoDir, "link.txt"))
			if err != nil || tgt != "target_v1" {
				t.Fatalf("reverted link.txt target = %q, want target_v1 (err=%v)", tgt, err)
			}
		}
		if u := h.tt.Untracked(); len(u) != 0 {
			t.Fatalf("untracked UI elements in interactive flow: %v", u)
		}
	})
}

func TestE2E_M3_SplitMultiSectionEditorAndCancel(t *testing.T) {
	clienteBin := buildClienteBin(t)

	t.Run("split_two_sections_multiline", func(t *testing.T) {
		h := newM3UITest(t, clienteBin, func(jjBin, repoDir string) {
			mustWriteFile(t, filepath.Join(repoDir, "alpha.txt"), "a1\n")
			mustWriteFile(t, filepath.Join(repoDir, "beta.txt"), "b1\n")
			runRawJJ(t, jjBin, repoDir, "commit", "-m", "base")
			mustWriteFile(t, filepath.Join(repoDir, "alpha.txt"), "a2\n")
			mustWriteFile(t, filepath.Join(repoDir, "beta.txt"), "b2\n")
			runRawJJ(t, jjBin, repoDir, "describe", "-m", "original commit")
		})

		prev := writeOpCount(h.model)
		h.model.SplitRevision(currentWCRow(t, h.model), "")

		waitUIE2E(t, h.tt, "hunk picker open for split editor flow", func() bool {
			_, ok := h.tt.Find("Include beta.txt")
			return h.model.HunkPicker.Open.Peek() && ok
		})
		if err := h.tt.Click("Include beta.txt"); err != nil {
			t.Fatalf("Click Include beta.txt: %v", err)
		}
		if err := h.tt.Click("Apply"); err != nil {
			t.Fatalf("Click Apply: %v", err)
		}

		waitUIE2E(t, h.tt, "multi-section msg editor open", func() bool {
			return h.model.MsgEditor.Open.Peek() &&
				len(h.model.MsgEditor.Editors) == 2 &&
				h.model.MsgEditor.Doc != nil &&
				len(h.model.MsgEditor.Doc.Sections) == 2
		})

		h.model.MsgEditor.Editors[0].Buffer.Reset("first split header\n\nfirst split body")
		h.tt.Frame()

		tab2Title := h.model.MsgEditor.Doc.Sections[1].Title(1)
		if err := h.tt.Click(tab2Title); err != nil {
			t.Fatalf("Click tab %q: %v", tab2Title, err)
		}
		h.tt.Frame()
		h.model.MsgEditor.Editors[1].Buffer.Reset("second split header\n\nsecond split body")
		h.tt.Frame()

		if err := h.tt.Click("Save"); err != nil {
			t.Fatalf("Click Save in MsgEditor: %v", err)
		}
		waitUIE2E(t, h.tt, "split with editor finished", func() bool {
			return !h.model.MsgEditor.Open.Peek() &&
				!h.model.HunkPicker.Open.Peek() &&
				writeOpCount(h.model) > prev &&
				!h.model.LoadingLog.Peek() &&
				!h.model.LoadingRev.Peek()
		})

		descFirst := strings.TrimSpace(runRawJJ(t, h.jjBin, h.repoDir, "log", "--ignore-working-copy", "--no-graph", "-r", "@-", "-T", "description"))
		wantFirst := "first split header\n\nfirst split body"
		if descFirst != wantFirst {
			t.Fatalf("@- description mismatch:\ngot:  %q\nwant: %q", descFirst, wantFirst)
		}
		descSecond := strings.TrimSpace(runRawJJ(t, h.jjBin, h.repoDir, "log", "--ignore-working-copy", "--no-graph", "-r", "@", "-T", "description"))
		wantSecond := "second split header\n\nsecond split body"
		if descSecond != wantSecond {
			t.Fatalf("@ description mismatch:\ngot:  %q\nwant: %q", descSecond, wantSecond)
		}
		if got := runRawJJ(t, h.jjBin, h.repoDir, "file", "show", "--ignore-working-copy", "-r", "@-", jj.FilesetRootFile("alpha.txt")); got != "a2\n" {
			t.Fatalf("@- alpha.txt = %q, want %q", got, "a2\n")
		}
		if got := runRawJJ(t, h.jjBin, h.repoDir, "file", "show", "--ignore-working-copy", "-r", "@-", jj.FilesetRootFile("beta.txt")); got != "b1\n" {
			t.Fatalf("@- beta.txt = %q, want %q", got, "b1\n")
		}
		if u := h.tt.Untracked(); len(u) != 0 {
			t.Fatalf("untracked UI elements after multi-section editor split: %v", u)
		}
	})

	t.Run("split_editor_cancel_zero_ops", func(t *testing.T) {
		h := newM3UITest(t, clienteBin, func(jjBin, repoDir string) {
			mustWriteFile(t, filepath.Join(repoDir, "alpha.txt"), "a1\n")
			mustWriteFile(t, filepath.Join(repoDir, "beta.txt"), "b1\n")
			runRawJJ(t, jjBin, repoDir, "commit", "-m", "base")
			mustWriteFile(t, filepath.Join(repoDir, "alpha.txt"), "a2\n")
			mustWriteFile(t, filepath.Join(repoDir, "beta.txt"), "b2\n")
		})

		_, opBefore := h.svc.RefreshMetadata(t.Context())
		prev := writeOpCount(h.model)
		h.model.SplitRevision(currentWCRow(t, h.model), "")

		waitUIE2E(t, h.tt, "hunk picker open for editor cancel", func() bool {
			_, ok := h.tt.Find("Include beta.txt")
			return h.model.HunkPicker.Open.Peek() && ok
		})
		if err := h.tt.Click("Include beta.txt"); err != nil {
			t.Fatalf("Click Include beta.txt: %v", err)
		}
		if err := h.tt.Click("Apply"); err != nil {
			t.Fatalf("Click Apply: %v", err)
		}

		waitUIE2E(t, h.tt, "msg editor open before cancel", func() bool {
			return h.model.MsgEditor.Open.Peek() && len(h.model.MsgEditor.Editors) == 2
		})
		h.model.MsgEditor.Editors[0].Buffer.Reset("cancelled draft")
		h.tt.Frame()
		if err := h.tt.Click("Cancel"); err != nil {
			t.Fatalf("Click Cancel in MsgEditor: %v", err)
		}
		waitUIE2E(t, h.tt, "cancelled split editor done", func() bool {
			return !h.model.MsgEditor.Open.Peek() && writeOpCount(h.model) > prev
		})

		_, opAfter := h.svc.RefreshMetadata(t.Context())
		if opAfter != opBefore {
			t.Fatalf("expected 0 jj ops on MsgEditor Cancel: before=%q after=%q", opBefore, opAfter)
		}
		if u := h.tt.Untracked(); len(u) != 0 {
			t.Fatalf("untracked UI elements after MsgEditor cancel: %v", u)
		}
	})
}

func TestE2E_M3_MergeEditorResolve(t *testing.T) {
	clienteBin := buildClienteBin(t)

	prepareTwoWay := func(file string, base, sideA, sideB string) func(jjBin, repoDir string) {
		return func(jjBin, repoDir string) {
			mustWriteFile(t, filepath.Join(repoDir, file), base)
			runRawJJ(t, jjBin, repoDir, "commit", "-m", "base")
			baseID := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--ignore-working-copy", "--no-graph", "-r", "@-", "-T", "commit_id"))

			mustWriteFile(t, filepath.Join(repoDir, file), sideA)
			runRawJJ(t, jjBin, repoDir, "describe", "-m", "branchA")
			idA := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--ignore-working-copy", "--no-graph", "-r", "@", "-T", "commit_id"))

			runRawJJ(t, jjBin, repoDir, "new", baseID)
			mustWriteFile(t, filepath.Join(repoDir, file), sideB)
			runRawJJ(t, jjBin, repoDir, "describe", "-m", "branchB")
			idB := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--ignore-working-copy", "--no-graph", "-r", "@", "-T", "commit_id"))

			runRawJJ(t, jjBin, repoDir, "new", "-m", "merge 2way", idA, idB)
		}
	}

	t.Run("resolve_single_2way_conflict", func(t *testing.T) {
		h := newM3UITest(t, clienteBin, prepareTwoWay("note.txt", "base\n", "side A\n", "side B\n"))

		waitUIE2E(t, h.tt, "2-way conflicted revision loaded", func() bool {
			b := h.model.Revision.Peek()
			_, ok := h.tt.Find("Resolve file")
			return b != nil && b.Details.Conflict && !h.model.LoadingRev.Peek() && ok
		})
		if h.tt.HasText("arrives in M3") {
			t.Fatalf("unexpected stale M3 placeholder in UI texts: %v", h.tt.Texts())
		}

		prev := writeOpCount(h.model)
		if err := h.tt.Click("Resolve file"); err != nil {
			t.Fatalf("Click Resolve file: %v", err)
		}

		waitUIE2E(t, h.tt, "MergeEditor open for 2-way conflict", func() bool {
			_, ok := h.tt.Find("Take A")
			return h.model.MergeEditor.Open.Peek() && h.model.MergeEditor.HunkCount.Peek() == 1 && ok
		})
		if err := h.tt.Click("Take A"); err != nil {
			t.Fatalf("Click Take A: %v", err)
		}
		h.tt.Frame()
		if h.model.MergeEditor.HunkCount.Peek() != 0 {
			t.Fatalf("expected HunkCount=0 after Take A, got %d", h.model.MergeEditor.HunkCount.Peek())
		}
		if err := h.tt.Click("Save"); err != nil {
			t.Fatalf("Click Save in MergeEditor: %v", err)
		}

		waitUIE2E(t, h.tt, "2-way conflict resolved and refreshed", func() bool {
			b := h.model.Revision.Peek()
			return !h.model.MergeEditor.Open.Peek() &&
				writeOpCount(h.model) > prev &&
				!h.model.LoadingLog.Peek() &&
				!h.model.LoadingRev.Peek() &&
				b != nil && !b.Details.Conflict
		})

		if cf := strings.TrimSpace(runRawJJ(t, h.jjBin, h.repoDir, "log", "--ignore-working-copy", "--no-graph", "-r", "@", "-T", "conflict")); cf != "false" {
			t.Fatalf("@ conflict = %q, want false", cf)
		}
		got, err := os.ReadFile(filepath.Join(h.repoDir, "note.txt"))
		if err != nil || string(got) != "side A\n" {
			t.Fatalf("note.txt = %q (err=%v), want %q", got, err, "side A\n")
		}
		if u := h.tt.Untracked(); len(u) != 0 {
			t.Fatalf("untracked UI elements after 2-way resolve: %v", u)
		}
	})

	t.Run("resolve_3way_conflict_via_editor_tool", func(t *testing.T) {
		h := newM3UITest(t, clienteBin, func(jjBin, repoDir string) {
			mustWriteFile(t, filepath.Join(repoDir, "tri.txt"), "base\n")
			runRawJJ(t, jjBin, repoDir, "commit", "-m", "base")
			baseID := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--ignore-working-copy", "--no-graph", "-r", "@-", "-T", "commit_id"))

			mustWriteFile(t, filepath.Join(repoDir, "tri.txt"), "alpha\n")
			runRawJJ(t, jjBin, repoDir, "describe", "-m", "A")
			idA := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--ignore-working-copy", "--no-graph", "-r", "@", "-T", "commit_id"))

			runRawJJ(t, jjBin, repoDir, "new", baseID)
			mustWriteFile(t, filepath.Join(repoDir, "tri.txt"), "beta\n")
			runRawJJ(t, jjBin, repoDir, "describe", "-m", "B")
			idB := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--ignore-working-copy", "--no-graph", "-r", "@", "-T", "commit_id"))

			runRawJJ(t, jjBin, repoDir, "new", baseID)
			mustWriteFile(t, filepath.Join(repoDir, "tri.txt"), "gamma\n")
			runRawJJ(t, jjBin, repoDir, "describe", "-m", "C")
			idC := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--ignore-working-copy", "--no-graph", "-r", "@", "-T", "commit_id"))

			runRawJJ(t, jjBin, repoDir, "new", "-m", "merge 3way", idA, idB, idC)
		})

		waitUIE2E(t, h.tt, "3-way conflicted revision loaded", func() bool {
			b := h.model.Revision.Peek()
			return b != nil && b.Details.Conflict && len(b.Files) == 1 && b.Files[0].Meta.ConflictSides >= 3 && !h.model.LoadingRev.Peek()
		})
		if !h.tt.HasText("Conflict (3 sides)") {
			t.Fatalf("expected 'Conflict (3 sides)' banner, texts=%v", h.tt.Texts())
		}

		prev := writeOpCount(h.model)
		if err := h.tt.Click("Resolve file"); err != nil {
			t.Fatalf("Click Resolve file (3-way): %v", err)
		}

		waitUIE2E(t, h.tt, "MergeEditor open via :editor for 3-way conflict", func() bool {
			_, ok := h.tt.Find("Take C")
			return h.model.MergeEditor.Open.Peek() && ok
		})
		if err := h.tt.Click("Take C"); err != nil {
			t.Fatalf("Click Take C: %v", err)
		}
		h.tt.Frame()
		if err := h.tt.Click("Save"); err != nil {
			t.Fatalf("Click Save (3-way): %v", err)
		}

		waitUIE2E(t, h.tt, "3-way conflict resolved and refreshed", func() bool {
			b := h.model.Revision.Peek()
			return !h.model.MergeEditor.Open.Peek() &&
				writeOpCount(h.model) > prev &&
				!h.model.LoadingLog.Peek() &&
				!h.model.LoadingRev.Peek() &&
				b != nil && !b.Details.Conflict
		})

		got, err := os.ReadFile(filepath.Join(h.repoDir, "tri.txt"))
		if err != nil || string(got) != "gamma\n" {
			t.Fatalf("tri.txt = %q (err=%v), want %q", got, err, "gamma\n")
		}
		if u := h.tt.Untracked(); len(u) != 0 {
			t.Fatalf("untracked UI elements after 3-way resolve: %v", u)
		}
	})

	t.Run("resolve_batch_two_files_cancel_second", func(t *testing.T) {
		h := newM3UITest(t, clienteBin, func(jjBin, repoDir string) {
			mustWriteFile(t, filepath.Join(repoDir, "a.txt"), "a0\n")
			mustWriteFile(t, filepath.Join(repoDir, "b.txt"), "b0\n")
			runRawJJ(t, jjBin, repoDir, "commit", "-m", "base")
			baseID := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--ignore-working-copy", "--no-graph", "-r", "@-", "-T", "commit_id"))

			mustWriteFile(t, filepath.Join(repoDir, "a.txt"), "a1\n")
			mustWriteFile(t, filepath.Join(repoDir, "b.txt"), "b1\n")
			runRawJJ(t, jjBin, repoDir, "describe", "-m", "branchA")
			idA := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--ignore-working-copy", "--no-graph", "-r", "@", "-T", "commit_id"))

			runRawJJ(t, jjBin, repoDir, "new", baseID)
			mustWriteFile(t, filepath.Join(repoDir, "a.txt"), "a2\n")
			mustWriteFile(t, filepath.Join(repoDir, "b.txt"), "b2\n")
			runRawJJ(t, jjBin, repoDir, "describe", "-m", "branchB")
			idB := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--ignore-working-copy", "--no-graph", "-r", "@", "-T", "commit_id"))

			runRawJJ(t, jjBin, repoDir, "new", "-m", "merge batch", idA, idB)
		})

		waitUIE2E(t, h.tt, "2 conflicted files loaded", func() bool {
			b := h.model.Revision.Peek()
			_, ok := h.tt.Find("Resolve all")
			return b != nil && b.Details.Conflict && len(b.Files) == 2 && !h.model.LoadingRev.Peek() && ok
		})

		prev := writeOpCount(h.model)
		if err := h.tt.Click("Resolve all"); err != nil {
			t.Fatalf("Click Resolve all: %v", err)
		}

		// File 1: resolve a.txt via Take A + Save.
		waitUIE2E(t, h.tt, "MergeEditor open for first file a.txt", func() bool {
			_, ok := h.tt.Find("Take A")
			return h.model.MergeEditor.Open.Peek() && strings.Contains(h.model.MergeEditor.FileLabel.Peek(), "a.txt") && ok
		})
		if err := h.tt.Click("Take A"); err != nil {
			t.Fatalf("Click Take A on a.txt: %v", err)
		}
		h.tt.Frame()
		if err := h.tt.Click("Save"); err != nil {
			t.Fatalf("Click Save on a.txt: %v", err)
		}

		// File 2: wait for b.txt in MergeEditor and Cancel.
		waitUIE2E(t, h.tt, "MergeEditor open for second file b.txt", func() bool {
			return h.model.MergeEditor.Open.Peek() && strings.Contains(h.model.MergeEditor.FileLabel.Peek(), "b.txt")
		})
		if err := h.tt.Click("Cancel"); err != nil {
			t.Fatalf("Click Cancel on b.txt: %v", err)
		}

		waitUIE2E(t, h.tt, "partial batch resolve cancel toast and refresh", func() bool {
			if h.model.MergeEditor.Open.Peek() || h.model.LoadingLog.Peek() || h.model.LoadingRev.Peek() {
				return false
			}
			for _, it := range h.model.Toasts.Items.Peek() {
				if strings.Contains(it.Message, "Resolved 1 of 2") {
					return true
				}
			}
			return false
		})

		gotA, err := os.ReadFile(filepath.Join(h.repoDir, "a.txt"))
		if err != nil || string(gotA) != "a1\n" {
			t.Fatalf("a.txt after partial resolve = %q (err=%v), want %q", gotA, err, "a1\n")
		}
		if cf := strings.TrimSpace(runRawJJ(t, h.jjBin, h.repoDir, "log", "--ignore-working-copy", "--no-graph", "-r", "@", "-T", "conflict")); cf != "true" {
			t.Fatalf("@ should still have conflict on b.txt, conflict=%q", cf)
		}

		// Write queue must remain unblocked.
		prev2 := writeOpCount(h.model)
		_ = prev
		h.model.DescribeRevision(currentWCRow(t, h.model).CommitID, "after partial cancel")
		waitUIE2E(t, h.tt, "describe after partial cancel", func() bool {
			return writeOpCount(h.model) > prev2 && !h.model.LoadingLog.Peek()
		})
		if d := strings.TrimSpace(runRawJJ(t, h.jjBin, h.repoDir, "log", "--ignore-working-copy", "--no-graph", "-r", "@", "-T", "description")); d != "after partial cancel" {
			t.Fatalf("expected describe after partial cancel, got %q", d)
		}
	})

	t.Run("resolve_unchanged_output_notice", func(t *testing.T) {
		h := newM3UITest(t, clienteBin, prepareTwoWay("keep.txt", "base\n", "left\n", "right\n"))

		waitUIE2E(t, h.tt, "unchanged test conflict loaded", func() bool {
			b := h.model.Revision.Peek()
			_, ok := h.tt.Find("Resolve file")
			return b != nil && b.Details.Conflict && !h.model.LoadingRev.Peek() && ok
		})

		prev := writeOpCount(h.model)
		if err := h.tt.Click("Resolve file"); err != nil {
			t.Fatalf("Click Resolve file: %v", err)
		}
		waitUIE2E(t, h.tt, "MergeEditor open for unchanged save test", func() bool {
			return h.model.MergeEditor.Open.Peek() && h.model.MergeEditor.HunkCount.Peek() == 1
		})

		if err := h.tt.Click("Allow saving unresolved markers"); err != nil {
			t.Fatalf("Click Allow saving unresolved markers: %v", err)
		}
		h.tt.Frame()
		if err := h.tt.Click("Save"); err != nil {
			t.Fatalf("Click Save unchanged: %v", err)
		}

		waitUIE2E(t, h.tt, "unchanged output notice shown", func() bool {
			if h.model.MergeEditor.Open.Peek() || writeOpCount(h.model) <= prev || h.model.LoadingLog.Peek() {
				return false
			}
			for _, it := range h.model.Toasts.Items.Peek() {
				if strings.Contains(it.Message, "No changes written") {
					return true
				}
			}
			return false
		})

		for _, it := range h.model.Toasts.Items.Peek() {
			if it.Severity == toast.SeverityError {
				t.Fatalf("ErrUnchangedResolveOutput should surface as warning notice, got SeverityError toast: %+v", it)
			}
		}
	})
}

func TestE2E_M3_TwoReposSimultaneousBridges(t *testing.T) {
	clienteBin := buildClienteBin(t)
	jjBin, gitBin := requireJJAndGit(t)
	tmpRoot := shortTempDir(t)
	_, _, _ = setupIsolatedJJEnv(t, tmpRoot)

	ver, err := jj.CheckBinaryVersion(t.Context(), jjBin)
	if err != nil {
		t.Fatalf("CheckBinaryVersion: %v", err)
	}

	makeWindow := func(name, file, v0, v1 string) *m3UIHarness {
		repoDir := filepath.Join(tmpRoot, name)
		initColocatedJJ(t, jjBin, repoDir)
		mustWriteFile(t, filepath.Join(repoDir, file), v0)
		runRawJJ(t, jjBin, repoDir, "commit", "-m", "base "+name)
		mustWriteFile(t, filepath.Join(repoDir, file), v1)
		runRawJJ(t, jjBin, repoDir, "status")

		layout, err := jj.ResolveWorkspace(repoDir)
		if err != nil {
			t.Fatalf("ResolveWorkspace(%s): %v", name, err)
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
		waitLogReady(t, tt, m)
		return &m3UIHarness{
			jjBin:   jjBin,
			repoDir: repoDir,
			svc:     svc,
			model:   m,
			tt:      tt,
		}
	}

	hA := makeWindow("repoA", "a.txt", "a0\n", "a1\n")
	hB := makeWindow("repoB", "b.txt", "b0\n", "b1\n")

	// 1. Open interactive diffedit in Repo A and leave it open.
	prevA := writeOpCount(hA.model)
	hA.model.DiffEditRevision(currentWCRow(t, hA.model))
	waitUIE2E(t, hA.tt, "Repo A HunkPicker open", func() bool {
		_, ok := hA.tt.Find("Include a.txt")
		return hA.model.HunkPicker.Open.Peek() && ok
	})

	// 2. Simultaneously open & complete interactive diffedit in Repo B while Repo A is mid-session.
	prevB := writeOpCount(hB.model)
	hB.model.DiffEditRevision(currentWCRow(t, hB.model))
	waitUIE2E(t, hB.tt, "Repo B HunkPicker open concurrently with Repo A", func() bool {
		_, ok := hB.tt.Find("Include b.txt")
		return hB.model.HunkPicker.Open.Peek() && ok
	})
	if !hA.model.HunkPicker.Open.Peek() {
		t.Fatalf("Repo A HunkPicker closed unexpectedly when Repo B opened its bridge")
	}

	if err := hB.tt.Click("Include b.txt"); err != nil {
		t.Fatalf("Repo B Click Include b.txt: %v", err)
	}
	if err := hB.tt.Click("Apply"); err != nil {
		t.Fatalf("Repo B Click Apply: %v", err)
	}
	waitInteractiveWriteDone(t, hB.tt, hB.model, prevB)

	gotB, err := os.ReadFile(filepath.Join(hB.repoDir, "b.txt"))
	if err != nil || string(gotB) != "b0\n" {
		t.Fatalf("Repo B b.txt = %q (err=%v), want %q", gotB, err, "b0\n")
	}
	// Repo A must still be open and unmodified until user Applies Repo A.
	if !hA.model.HunkPicker.Open.Peek() {
		t.Fatalf("Repo A HunkPicker did not stay open after Repo B finished")
	}
	gotAMid, err := os.ReadFile(filepath.Join(hA.repoDir, "a.txt"))
	if err != nil || string(gotAMid) != "a1\n" {
		t.Fatalf("Repo A a.txt modified prematurely while Repo B ran: %q (err=%v)", gotAMid, err)
	}

	// 3. Now complete Repo A's diffedit.
	if err := hA.tt.Click("Include a.txt"); err != nil {
		t.Fatalf("Repo A Click Include a.txt: %v", err)
	}
	if err := hA.tt.Click("Apply"); err != nil {
		t.Fatalf("Repo A Click Apply: %v", err)
	}
	waitInteractiveWriteDone(t, hA.tt, hA.model, prevA)

	gotA, err := os.ReadFile(filepath.Join(hA.repoDir, "a.txt"))
	if err != nil || string(gotA) != "a0\n" {
		t.Fatalf("Repo A a.txt = %q (err=%v), want %q", gotA, err, "a0\n")
	}
	gotBAfter, err := os.ReadFile(filepath.Join(hB.repoDir, "b.txt"))
	if err != nil || string(gotBAfter) != "b0\n" {
		t.Fatalf("Repo B b.txt changed after Repo A finished: %q (err=%v)", gotBAfter, err)
	}
	if u := hA.tt.Untracked(); len(u) != 0 {
		t.Fatalf("Repo A untracked elements: %v", u)
	}
	if u := hB.tt.Untracked(); len(u) != 0 {
		t.Fatalf("Repo B untracked elements: %v", u)
	}
}
