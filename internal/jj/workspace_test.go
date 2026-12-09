package jj_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

func canonicalTestPath(t *testing.T, p string) string {
	t.Helper()
	abs, err := filepath.Abs(p)
	if err != nil {
		t.Fatalf("filepath.Abs(%q): %v", p, err)
	}
	eval, err := filepath.EvalSymlinks(abs)
	if err != nil {
		t.Fatalf("filepath.EvalSymlinks(%q): %v", abs, err)
	}
	return filepath.Clean(eval)
}

// shortTempDir creates a short temporary directory instead of t.TempDir() so
// nested jj paths with 128-character hex IDs stay well under Windows MAX_PATH (260).
func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "jj*")
	if err != nil {
		t.Fatalf("os.MkdirTemp: %v", err)
	}
	t.Cleanup(func() {
		_ = os.RemoveAll(dir)
	})
	return canonicalTestPath(t, dir)
}

func mustMkdirAll(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatalf("MkdirAll(%q): %v", p, err)
	}
}

func mustWriteFile(t *testing.T, p, content string) {
	t.Helper()
	mustMkdirAll(t, filepath.Dir(p))
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile(%q): %v", p, err)
	}
}

func TestResolveWorkspace_SecondaryPointerAndColocatedWorktree(t *testing.T) {
	t.Run("primary_colocated_and_nested_subdir", func(t *testing.T) {
		root := canonicalTestPath(t, t.TempDir())
		mustMkdirAll(t, filepath.Join(root, ".jj", "repo"))
		mustMkdirAll(t, filepath.Join(root, ".git"))
		sub := filepath.Join(root, "pkg", "nested")
		mustMkdirAll(t, sub)

		for _, start := range []string{root, sub} {
			got, err := jj.ResolveWorkspace(start)
			if err != nil {
				t.Fatalf("ResolveWorkspace(%q) failed: %v", start, err)
			}
			want := jj.WorkspaceLayout{
				WorkspaceRoot: root,
				RepoDir:       filepath.Join(root, ".jj", "repo"),
				IsSecondary:   false,
				Colocated:     true,
				GitDir:        filepath.Join(root, ".git"),
			}
			if got != want {
				t.Fatalf("ResolveWorkspace(%q) = %#v, want %#v", start, got, want)
			}
		}
	})

	t.Run("primary_non_colocated", func(t *testing.T) {
		root := canonicalTestPath(t, t.TempDir())
		mustMkdirAll(t, filepath.Join(root, ".jj", "repo"))

		got, err := jj.ResolveWorkspace(root)
		if err != nil {
			t.Fatalf("ResolveWorkspace(%q) failed: %v", root, err)
		}
		want := jj.WorkspaceLayout{
			WorkspaceRoot: root,
			RepoDir:       filepath.Join(root, ".jj", "repo"),
			IsSecondary:   false,
			Colocated:     false,
			GitDir:        "",
		}
		if got != want {
			t.Fatalf("ResolveWorkspace(%q) = %#v, want %#v", root, got, want)
		}
	})

	t.Run("deeply_nested_secondary_workspace_and_colocated_worktree", func(t *testing.T) {
		base := canonicalTestPath(t, t.TempDir())
		mainRoot := filepath.Join(base, "main")
		mainRepo := filepath.Join(mainRoot, ".jj", "repo")
		mainWorktreeGitDir := filepath.Join(mainRoot, ".git", "worktrees", "ws3")
		mustMkdirAll(t, mainRepo)
		mustMkdirAll(t, mainWorktreeGitDir)

		// From base/a/b/ws3/.jj, ../../../../main/.jj/repo resolves to base/main/.jj/repo.
		ws3 := filepath.Join(base, "a", "b", "ws3")
		mustWriteFile(t, filepath.Join(ws3, ".jj", "repo"), "../../../../main/.jj/repo")
		mustWriteFile(t, filepath.Join(ws3, ".git"), "gitdir: ../../../main/.git/worktrees/ws3\n")
		ws3Sub := filepath.Join(ws3, "internal", "sub")
		mustMkdirAll(t, ws3Sub)

		got, err := jj.ResolveWorkspace(ws3Sub)
		if err != nil {
			t.Fatalf("ResolveWorkspace(%q) failed: %v", ws3Sub, err)
		}
		want := jj.WorkspaceLayout{
			WorkspaceRoot: ws3,
			RepoDir:       mainRepo,
			IsSecondary:   true,
			Colocated:     true,
			GitDir:        mainWorktreeGitDir,
		}
		if got != want {
			t.Fatalf("ResolveWorkspace(%q) = %#v, want %#v", ws3Sub, got, want)
		}

		// Also verify sibling gitdir: ../main/.git/worktrees/ws_sib
		sib := filepath.Join(base, "ws_sib")
		sibGitDir := filepath.Join(mainRoot, ".git", "worktrees", "ws_sib")
		mustMkdirAll(t, sibGitDir)
		mustWriteFile(t, filepath.Join(sib, ".jj", "repo"), "../../main/.jj/repo\n")
		mustWriteFile(t, filepath.Join(sib, ".git"), "gitdir: ../main/.git/worktrees/ws_sib\r\n")

		gotSib, err := jj.ResolveWorkspace(sib)
		if err != nil {
			t.Fatalf("ResolveWorkspace(%q) failed: %v", sib, err)
		}
		wantSib := jj.WorkspaceLayout{
			WorkspaceRoot: sib,
			RepoDir:       mainRepo,
			IsSecondary:   true,
			Colocated:     true,
			GitDir:        sibGitDir,
		}
		if gotSib != wantSib {
			t.Fatalf("ResolveWorkspace(%q) = %#v, want %#v", sib, gotSib, wantSib)
		}
	})

	t.Run("missing_jj_returns_clear_error", func(t *testing.T) {
		dir := canonicalTestPath(t, t.TempDir())
		if got, err := jj.ResolveWorkspace(dir); err == nil {
			t.Fatalf("expected error for directory without .jj, got %#v", got)
		} else if !strings.Contains(err.Error(), ".jj") {
			t.Fatalf("expected error mentioning .jj, got: %v", err)
		}
	})

	t.Run("invalid_inputs_and_broken_pointers", func(t *testing.T) {
		if _, err := jj.ResolveWorkspace(""); err == nil {
			t.Fatal("expected error for empty startDir")
		}
		if _, err := jj.ResolveWorkspace(filepath.Join(t.TempDir(), "does-not-exist")); err == nil {
			t.Fatal("expected error for missing startDir")
		}

		fileStart := filepath.Join(t.TempDir(), "plain.txt")
		mustWriteFile(t, fileStart, "hello")
		if _, err := jj.ResolveWorkspace(fileStart); err == nil {
			t.Fatal("expected error when startDir is a file")
		}

		jjAsFile := canonicalTestPath(t, t.TempDir())
		mustWriteFile(t, filepath.Join(jjAsFile, ".jj"), "not-a-dir")
		if _, err := jj.ResolveWorkspace(jjAsFile); err == nil {
			t.Fatal("expected error when .jj is a file")
		}

		emptyPtr := canonicalTestPath(t, t.TempDir())
		mustWriteFile(t, filepath.Join(emptyPtr, ".jj", "repo"), "   \n")
		if _, err := jj.ResolveWorkspace(emptyPtr); err == nil {
			t.Fatal("expected error for empty .jj/repo pointer file")
		}

		danglingPtr := canonicalTestPath(t, t.TempDir())
		mustWriteFile(t, filepath.Join(danglingPtr, ".jj", "repo"), "../missing/.jj/repo")
		if _, err := jj.ResolveWorkspace(danglingPtr); err == nil {
			t.Fatal("expected error for dangling .jj/repo pointer")
		}

		badGitFile := canonicalTestPath(t, t.TempDir())
		mustMkdirAll(t, filepath.Join(badGitFile, ".jj", "repo"))
		mustWriteFile(t, filepath.Join(badGitFile, ".git"), "not-a-gitdir-line")
		if _, err := jj.ResolveWorkspace(badGitFile); err == nil {
			t.Fatal("expected error for malformed .git pointer file")
		}

		danglingGit := canonicalTestPath(t, t.TempDir())
		mustMkdirAll(t, filepath.Join(danglingGit, ".jj", "repo"))
		mustWriteFile(t, filepath.Join(danglingGit, ".git"), "gitdir: ../missing/.git/worktrees/x")
		if _, err := jj.ResolveWorkspace(danglingGit); err == nil {
			t.Fatal("expected error for dangling .git gitdir target")
		}
	})

	t.Run("symlinked_workspace_and_relative_pointer", func(t *testing.T) {
		base := canonicalTestPath(t, t.TempDir())
		mainRepo := filepath.Join(base, "real", "main", ".jj", "repo")
		mainGitWT := filepath.Join(base, "real", "main", ".git", "worktrees", "ws")
		mustMkdirAll(t, mainRepo)
		mustMkdirAll(t, mainGitWT)

		realWS := filepath.Join(base, "real", "a", "b", "ws")
		mustWriteFile(t, filepath.Join(realWS, ".jj", "repo"), "../../../../main/.jj/repo")
		mustWriteFile(t, filepath.Join(realWS, ".git"), "gitdir: ../../../main/.git/worktrees/ws")

		symWS := filepath.Join(base, "sym-ws")
		if err := os.Symlink(realWS, symWS); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("symlink creation unavailable on Windows: %v", err)
			}
			t.Fatalf("os.Symlink(%q, %q): %v", realWS, symWS, err)
		}

		got, err := jj.ResolveWorkspace(symWS)
		if err != nil {
			t.Fatalf("ResolveWorkspace(%q) failed: %v", symWS, err)
		}
		want := jj.WorkspaceLayout{
			WorkspaceRoot: realWS,
			RepoDir:       mainRepo,
			IsSecondary:   true,
			Colocated:     true,
			GitDir:        mainGitWT,
		}
		if got != want {
			t.Fatalf("ResolveWorkspace(%q) = %#v, want %#v", symWS, got, want)
		}
	})

	t.Run("never_spawns_jj", func(t *testing.T) {
		binDir := t.TempDir()
		marker := filepath.Join(t.TempDir(), "jj-spawned")
		trapPath := writeSpawnTrapBinary(t, binDir, "jj", marker)
		t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

		resolved, err := exec.LookPath("jj")
		if err != nil {
			t.Fatalf("exec.LookPath(jj) failed: %v", err)
		}
		if canonicalTestPath(t, resolved) != canonicalTestPath(t, trapPath) {
			t.Fatalf("LookPath(jj) = %q, want trap %q", resolved, trapPath)
		}

		root := canonicalTestPath(t, t.TempDir())
		mustMkdirAll(t, filepath.Join(root, ".jj", "repo"))

		if _, err := jj.ResolveWorkspace(root); err != nil {
			t.Fatalf("ResolveWorkspace failed: %v", err)
		}
		if _, err := os.Stat(marker); err == nil {
			t.Fatalf("ResolveWorkspace spawned jj unexpectedly (marker %s exists)", marker)
		}
	})
}

func writeSpawnTrapBinary(t *testing.T, binDir, name, markerPath string) string {
	t.Helper()
	if runtime.GOOS != "windows" {
		p := filepath.Join(binDir, name)
		script := "#!/bin/sh\ntouch " + shellQuote(markerPath) + "\nexit 99\n"
		if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
			t.Fatalf("write trap script %s: %v", p, err)
		}
		return p
	}

	srcDir := t.TempDir()
	mainGo := "package main\nimport \"os\"\nfunc main() {\n\t_ = os.WriteFile(" +
		strconv.Quote(markerPath) + ", []byte(\"spawned\"), 0o600)\n\tos.Exit(99)\n}\n"
	srcFile := filepath.Join(srcDir, "main.go")
	if err := os.WriteFile(srcFile, []byte(mainGo), 0o600); err != nil {
		t.Fatalf("write trap main.go: %v", err)
	}
	exe := filepath.Join(binDir, name+".exe")
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", exe, srcFile)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build trap binary %s: %v\n%s", exe, err, out)
	}
	return exe
}

func TestResolveWorkspace_RealJJ(t *testing.T) {
	jjBin, err := exec.LookPath("jj")
	if err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatalf("jj binary required on PATH in CI: %v", err)
		}
		t.Skipf("jj binary not found on PATH: %v", err)
	}

	tmp := shortTempDir(t)
	homeDir := filepath.Join(tmp, "home")
	xdgDir := filepath.Join(tmp, "xdg")
	emptyCfg := filepath.Join(tmp, "empty.toml")
	mustMkdirAll(t, homeDir)
	mustMkdirAll(t, xdgDir)
	mustWriteFile(t, emptyCfg, "")

	t.Setenv("HOME", homeDir)
	t.Setenv("XDG_CONFIG_HOME", xdgDir)
	t.Setenv("JJ_CONFIG", emptyCfg)

	mainRoot := filepath.Join(tmp, "main")
	runJJ := func(dir string, args ...string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		cmd := exec.CommandContext(t.Context(), jjBin, args...)
		cmd.Dir = dir
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("jj %v in %s failed: %v\nstdout: %s\nstderr: %s", args, dir, err, stdout.String(), stderr.String())
		}
	}

	runJJ(tmp, "git", "init", "--colocate", mainRoot)
	ws2 := filepath.Join(tmp, "deep", "a", "ws2")
	mustMkdirAll(t, filepath.Dir(ws2))
	runJJ(mainRoot, "workspace", "add", ws2)
	ws2Sub := filepath.Join(ws2, "sub")
	mustMkdirAll(t, ws2Sub)

	mainLayout, err := jj.ResolveWorkspace(mainRoot)
	if err != nil {
		t.Fatalf("ResolveWorkspace(main) failed: %v", err)
	}
	if mainLayout.WorkspaceRoot != mainRoot || mainLayout.IsSecondary || !mainLayout.Colocated {
		t.Fatalf("unexpected main layout: %#v", mainLayout)
	}
	if mainLayout.RepoDir != filepath.Join(mainRoot, ".jj", "repo") {
		t.Fatalf("main RepoDir = %q, want %q", mainLayout.RepoDir, filepath.Join(mainRoot, ".jj", "repo"))
	}
	if mainLayout.GitDir != filepath.Join(mainRoot, ".git") {
		t.Fatalf("main GitDir = %q, want %q", mainLayout.GitDir, filepath.Join(mainRoot, ".git"))
	}

	ws2Layout, err := jj.ResolveWorkspace(ws2Sub)
	if err != nil {
		t.Fatalf("ResolveWorkspace(ws2Sub) failed: %v", err)
	}
	if ws2Layout.WorkspaceRoot != ws2 || !ws2Layout.IsSecondary || !ws2Layout.Colocated {
		t.Fatalf("unexpected ws2 layout: %#v", ws2Layout)
	}
	if ws2Layout.RepoDir != mainLayout.RepoDir {
		t.Fatalf("ws2 RepoDir = %q, want %q", ws2Layout.RepoDir, mainLayout.RepoDir)
	}
	if ws2Layout.GitDir != filepath.Join(mainRoot, ".git", "worktrees", "ws2") {
		t.Fatalf("ws2 GitDir = %q, want %q", ws2Layout.GitDir, filepath.Join(mainRoot, ".git", "worktrees", "ws2"))
	}

	nonColoc := filepath.Join(tmp, "noncoloc")
	runJJ(tmp, "git", "init", "--no-colocate", nonColoc)
	nonColocLayout, err := jj.ResolveWorkspace(nonColoc)
	if err != nil {
		t.Fatalf("ResolveWorkspace(nonColoc) failed: %v", err)
	}
	if nonColocLayout.WorkspaceRoot != nonColoc || nonColocLayout.IsSecondary || nonColocLayout.Colocated || nonColocLayout.GitDir != "" {
		t.Fatalf("unexpected non-colocated layout: %#v", nonColocLayout)
	}
}
