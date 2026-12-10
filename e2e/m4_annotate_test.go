package e2e_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/views/workspace"
)

func TestE2E_M4_AnnotateViewAndBinarySymlinkDisabled(t *testing.T) {
	jjBin, gitBin := requireJJAndGit(t)
	tmpRoot := shortTempDir(t)
	_, _, _ = setupIsolatedJJEnv(t, tmpRoot)

	repoDir := filepath.Join(tmpRoot, "repo")
	initColocatedJJ(t, jjBin, repoDir)

	mustWriteFile(t, filepath.Join(repoDir, "notes.txt"), "first line\nsecond line\n")
	runRawJJ(t, jjBin, repoDir, "commit", "-m", "commit one")
	c1 := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--no-graph", "-r", "@-", "-T", "commit_id"))
	c1Short := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--no-graph", "-r", "@-", "-T", "change_id.shortest(8)"))

	mustWriteFile(t, filepath.Join(repoDir, "notes.txt"), "first line\nsecond line edited\nthird line\n")
	if err := os.WriteFile(filepath.Join(repoDir, "blob.bin"), []byte{0x00, 0x01, 0x02, 0xff, 0x00, 'b', 'i', 'n'}, 0o644); err != nil {
		t.Fatalf("write blob.bin: %v", err)
	}
	symErr := os.Symlink("notes.txt", filepath.Join(repoDir, "link.txt"))
	runRawJJ(t, jjBin, repoDir, "describe", "-m", "commit two")
	c2 := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--no-graph", "-r", "@", "-T", "commit_id"))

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
		Layout:  layout,
		Version: ver,
		Runner:  runner,
	})
	prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
	m := workspace.NewModel(svc, prefs, nil)
	t.Cleanup(func() {
		m.Close()
		svc.Close()
	})

	tt := ui.NewTester(m.View, 1280, 900)
	t.Cleanup(tt.Close)

	waitLogReady(t, tt, m, c1, c2)
	m.SelectedCommitID.Set(c2)
	waitUIE2E(t, tt, "commit two loaded with notes.txt", func() bool {
		b := m.Revision.Peek()
		return !m.LoadingRev.Peek() && b != nil && b.Details.CommitID == c2 && len(b.Files) >= 2
	})

	m.SelectedFile.Set("notes.txt")
	tt.Frame()
	if err := tt.Click("Annotate"); err != nil {
		t.Fatalf("Click Annotate tab: %v", err)
	}
	waitUIE2E(t, tt, "Annotate tab loads all 3 lines across both commits", func() bool {
		return m.RightTab.Peek() == 2 &&
			!m.AnnotateState.Loading.Peek() &&
			len(m.AnnotateState.Lines.Peek()) == 3 &&
			tt.HasText("Annotate: notes.txt (3 lines)") &&
			tt.HasText("first line") &&
			tt.HasText("second line edited") &&
			tt.HasText("third line")
	})

	// Clicking commit 1's short change-id selects c1 in the revision log.
	if err := tt.Click(c1Short); err != nil {
		t.Fatalf("Click change-id %q in Annotate: %v", c1Short, err)
	}
	waitUIE2E(t, tt, "SelectedCommitID switches to c1", func() bool {
		return m.SelectedCommitID.Peek() == c1 && !m.LoadingRev.Peek() && m.Revision.Peek() != nil && m.Revision.Peek().Details.CommitID == c1
	})

	// Return to c2 and switch to binary file -> disabled without spawning `jj file annotate`.
	m.SelectedCommitID.Set(c2)
	waitUIE2E(t, tt, "returned to c2", func() bool {
		b := m.Revision.Peek()
		return !m.LoadingRev.Peek() && b != nil && b.Details.CommitID == c2
	})
	if err := tt.Click("Annotate file blob.bin"); err != nil {
		t.Fatalf("Click Annotate file blob.bin: %v", err)
	}
	waitUIE2E(t, tt, "binary file shows disabled notice", func() bool {
		return m.AnnotateState.DisabledReason.Peek() == "Annotate is disabled for binary files." &&
			tt.HasText("Annotate Unavailable") &&
			tt.HasText("Annotate is disabled for binary files.")
	})

	// If symlink creation succeeded on this OS, switch to symlink -> disabled without spawning.
	if symErr == nil {
		if err := tt.Click("Annotate file link.txt"); err != nil {
			t.Fatalf("Click Annotate file link.txt: %v", err)
		}
		waitUIE2E(t, tt, "symlink shows disabled notice", func() bool {
			return m.AnnotateState.DisabledReason.Peek() == "Annotate is disabled for symbolic links." &&
				tt.HasText("Annotate is disabled for symbolic links.")
		})
	}

	// Verify CommandLog never recorded `jj file annotate` for blob.bin or link.txt.
	for _, entry := range svc.CommandLog().Entries() {
		if slices.Contains(entry.Args, "annotate") &&
			(slices.Contains(entry.Args, "blob.bin") || slices.Contains(entry.Args, "link.txt")) {
			t.Fatalf("unexpected `jj file annotate` spawn for binary/symlink: %v", entry.Args)
		}
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked UI elements in E2E Annotate flow: %v", u)
	}
}
