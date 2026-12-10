package e2e_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/views/askpass"
	"github.com/M1n-74316D65/jj-cliente/internal/views/start"
)

func TestE2E_M4_CloneAndInitFlows(t *testing.T) {
	jjBin, gitBin := requireJJAndGit(t)
	tmpRoot := shortTempDir(t)
	_, _, _ = setupIsolatedJJEnv(t, tmpRoot)

	// 1. Seed a real bare Git remote repository.
	srcRepo := filepath.Join(tmpRoot, "src-git")
	bareRemote := filepath.Join(tmpRoot, "bare.git")
	mustMkdirAll(t, srcRepo)
	runGit(t, gitBin, srcRepo, "init", "-b", "main")
	runGit(t, gitBin, srcRepo, "config", "user.name", "E2E Tester")
	runGit(t, gitBin, srcRepo, "config", "user.email", "e2e@example.com")
	mustWriteFile(t, filepath.Join(srcRepo, "readme.txt"), "hello bare\n")
	runGit(t, gitBin, srcRepo, "add", "readme.txt")
	runGit(t, gitBin, srcRepo, "commit", "-m", "initial-from-bare")
	runGit(t, gitBin, tmpRoot, "clone", "--bare", srcRepo, bareRemote)

	// 2. Prepare existing .git repo (with commit) and plain empty folder for Init.
	existingGit := filepath.Join(tmpRoot, "existing-git")
	plainDir := filepath.Join(tmpRoot, "plain-init")
	mustMkdirAll(t, existingGit)
	mustMkdirAll(t, plainDir)
	runGit(t, gitBin, existingGit, "init", "-b", "main")
	runGit(t, gitBin, existingGit, "config", "user.name", "E2E Tester")
	runGit(t, gitBin, existingGit, "config", "user.email", "e2e@example.com")
	mustWriteFile(t, filepath.Join(existingGit, "app.txt"), "existing\n")
	runGit(t, gitBin, existingGit, "add", "app.txt")
	runGit(t, gitBin, existingGit, "commit", "-m", "git-existing-commit")

	cloneDest := filepath.Join(tmpRoot, "cloned-coloc")

	m := start.NewModel("jj 0.48.0", true, nil, nil)
	m.JJBin = jjBin
	m.GitBin = gitBin
	m.AskpassState.SetStore(askpass.NewFallbackStore(askpass.NewMemorySecretStore()))
	t.Cleanup(m.Close)

	var opened []string
	m.OnOpenPath = func(p string) {
		opened = append(opened, p)
	}

	tt := ui.NewTester(func() { start.View(m) }, 960, 700)
	t.Cleanup(tt.Close)

	// Flow A: Clone bare remote into cloneDest (colocate enabled by default).
	if err := tt.Click("Clone Repository…"); err != nil {
		t.Fatalf("Click Clone Repository: %v", err)
	}
	if err := tt.Focus("Clone URL"); err != nil {
		t.Fatalf("Focus Clone URL: %v", err)
	}
	tt.Type(bareRemote)
	if err := tt.Focus("Clone Destination"); err != nil {
		t.Fatalf("Focus Clone Destination: %v", err)
	}
	tt.Type(cloneDest)
	if !m.CloneColocate.Peek() {
		t.Fatal("expected CloneColocate to default true")
	}
	if err := tt.Click("Clone"); err != nil {
		t.Fatalf("Click Clone: %v", err)
	}
	waitUIE2E(t, tt, "real jj git clone finishes and opens dest", func() bool {
		return !m.CloneRunning.Peek() && !m.CloneOpen.Peek() && len(opened) == 1
	})
	if got := m.CloneErr.Peek(); got != "" {
		t.Fatalf("unexpected CloneErr: %s", got)
	}
	clonedLayout, err := jj.ResolveWorkspace(cloneDest)
	if err != nil {
		t.Fatalf("ResolveWorkspace(%s): %v", cloneDest, err)
	}
	if !clonedLayout.Colocated {
		t.Fatalf("expected cloned workspace to be colocated (.git present)")
	}
	clonedLog := runRawJJ(t, jjBin, cloneDest, "log", "--no-graph", "-T", `description ++ "\n"`)
	if !strings.Contains(clonedLog, "initial-from-bare") {
		t.Fatalf("cloned repo log missing initial-from-bare: %s", clonedLog)
	}

	// Flow B: Initialize in folder WITH .git -> colocate auto-enabled, preserves Git commit.
	if err := tt.Click("Initialize Repository…"); err != nil {
		t.Fatalf("Click Initialize Repository (git): %v", err)
	}
	if err := tt.Focus("Init Folder"); err != nil {
		t.Fatalf("Focus Init Folder (git): %v", err)
	}
	tt.Type(existingGit)
	waitUIE2E(t, tt, ".git detection banner visible", func() bool {
		return m.InitHasGit.Peek() && m.InitColocate.Peek() && tt.HasText("Existing .git directory detected")
	})
	if err := tt.Click("Initialize"); err != nil {
		t.Fatalf("Click Initialize (git): %v", err)
	}
	waitUIE2E(t, tt, "real jj git init --colocate finishes", func() bool {
		return !m.InitRunning.Peek() && !m.InitOpen.Peek() && len(opened) == 2
	})
	gitInitLayout, err := jj.ResolveWorkspace(existingGit)
	if err != nil {
		t.Fatalf("ResolveWorkspace(%s): %v", existingGit, err)
	}
	if !gitInitLayout.Colocated {
		t.Fatalf("expected %s to remain colocated after init", existingGit)
	}
	initLog := runRawJJ(t, jjBin, existingGit, "log", "--no-graph", "-T", `description ++ "\n"`)
	if !strings.Contains(initLog, "git-existing-commit") {
		t.Fatalf("existing git repo log missing git-existing-commit: %s", initLog)
	}

	// Flow C: Initialize in plain folder WITHOUT .git -> colocate unchecked, creates .jj only.
	if err := tt.Click("Initialize Repository…"); err != nil {
		t.Fatalf("Click Initialize Repository (plain): %v", err)
	}
	if err := tt.Focus("Init Folder"); err != nil {
		t.Fatalf("Focus Init Folder (plain): %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(plainDir)
	waitUIE2E(t, tt, "plain folder sets InitHasGit=false, InitColocate=false", func() bool {
		return m.InitDest.Peek() == plainDir && !m.InitHasGit.Peek() && !m.InitColocate.Peek()
	})
	if err := tt.Click("Initialize"); err != nil {
		t.Fatalf("Click Initialize (plain): %v", err)
	}
	waitUIE2E(t, tt, "real jj git init --no-colocate finishes", func() bool {
		return !m.InitRunning.Peek() && !m.InitOpen.Peek() && len(opened) == 3
	})
	plainLayout, err := jj.ResolveWorkspace(plainDir)
	if err != nil {
		t.Fatalf("ResolveWorkspace(%s): %v", plainDir, err)
	}
	if plainLayout.Colocated {
		t.Fatalf("expected %s to be non-colocated (--no-colocate)", plainDir)
	}
	if _, err := os.Stat(filepath.Join(plainDir, ".git")); !os.IsNotExist(err) {
		t.Fatalf("expected no top-level .git in %s, stat err=%v", plainDir, err)
	}

	wantOpened := []string{cloneDest, existingGit, plainDir}
	if !reflect.DeepEqual(opened, wantOpened) {
		t.Fatalf("opened paths = %#v, want %#v", opened, wantOpened)
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked UI elements in E2E Clone/Init flow: %v", u)
	}
}
