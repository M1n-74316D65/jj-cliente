package e2e_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runCommandWithEnv(t *testing.T, bin string, args, extraEnv []string) (stdout, stderr string, exitCode int) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), bin, args...)
	cmd.Env = append(os.Environ(), extraEnv...)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err == nil {
		return outBuf.String(), errBuf.String(), 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return outBuf.String(), errBuf.String(), exitErr.ExitCode()
	}
	t.Fatalf("exec %q %v failed: %v", bin, args, err)
	return "", "", -1
}

func requireJJAndGit(t *testing.T) (jjBin, gitBin string) {
	t.Helper()
	isCI := os.Getenv("CI") == "true"

	var err error
	jjBin, err = exec.LookPath("jj")
	if err != nil {
		if isCI {
			t.Fatalf("jj binary required on PATH when CI=true: %v", err)
		}
		t.Skipf("jj binary not found on PATH: %v", err)
	}

	gitBin, err = exec.LookPath("git")
	if err != nil {
		if isCI {
			t.Fatalf("git binary required on PATH when CI=true: %v", err)
		}
		t.Skipf("git binary not found on PATH: %v", err)
	}

	return jjBin, gitBin
}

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

func mustMkdirAll(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%q): %v", dir, err)
	}
}

func mustWriteFile(t *testing.T, path, content string) {
	t.Helper()
	mustMkdirAll(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile(%q): %v", path, err)
	}
}

// setupIsolatedJJEnv isolates jj/git config paths inside tmpRoot via JJ_CONFIG,
// HOME, XDG_CONFIG_HOME, USERPROFILE, and APPDATA so tests never read or mutate
// the user's real ~/.config/jj or %APPDATA%\jj, while preserving Go build/module caches.
func setupIsolatedJJEnv(t *testing.T, tmpRoot string) (homeDir, xdgDir, jjConfigFile string) {
	t.Helper()
	preserveGoEnvVars(t)

	homeDir = filepath.Join(tmpRoot, "home")
	xdgDir = filepath.Join(tmpRoot, "xdg")
	localAppData := filepath.Join(tmpRoot, "localappdata")
	jjConfigFile = filepath.Join(tmpRoot, "jj-config.toml")

	mustMkdirAll(t, homeDir)
	mustMkdirAll(t, xdgDir)
	mustMkdirAll(t, localAppData)
	mustWriteFile(t, jjConfigFile, "user.name = \"Alice\"\nuser.email = \"alice@example.com\"\n")

	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	t.Setenv("XDG_CONFIG_HOME", xdgDir)
	t.Setenv("APPDATA", xdgDir)
	t.Setenv("LOCALAPPDATA", localAppData)
	t.Setenv("JJ_CONFIG", jjConfigFile)
	t.Setenv("GIT_AUTHOR_NAME", "Test User")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Test User")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.com")
	return homeDir, xdgDir, jjConfigFile
}

func preserveGoEnvVars(t *testing.T) {
	t.Helper()
	keys := []string{"GOCACHE", "GOMODCACHE", "GOPATH"}
	out, err := exec.CommandContext(t.Context(), "go", append([]string{"env"}, keys...)...).Output()
	if err != nil {
		return
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for i, key := range keys {
		if i >= len(lines) {
			break
		}
		if val := strings.TrimSpace(lines[i]); val != "" && os.Getenv(key) == "" {
			t.Setenv(key, val)
		}
	}
}

func runGit(t *testing.T, gitBin, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), gitBin, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %q failed: %v\n%s", args, dir, err, out)
	}
	return string(out)
}

func runRawJJ(t *testing.T, jjBin, repoDir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), jjBin, append([]string{"-R", repoDir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("jj %v in %q failed: %v\n%s", args, repoDir, err, out)
	}
	return string(out)
}

func initColocatedJJ(t *testing.T, jjBin, repoDir string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), jjBin, "git", "init", "--colocate", repoDir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("jj git init --colocate %q failed: %v\n%s", repoDir, err, out)
	}
}

func buildModuleBinary(t *testing.T, pkgImportPath, outPath string) string {
	t.Helper()
	mustMkdirAll(t, filepath.Dir(outPath))
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", outPath, pkgImportPath)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build %s -> %s failed: %v\n%s", pkgImportPath, outPath, err, out)
	}
	return outPath
}
