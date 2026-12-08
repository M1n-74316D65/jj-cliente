package app_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

func writeFakeExecutable(t *testing.T, dir, name string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	if runtime.GOOS == "windows" {
		p := filepath.Join(dir, name+".cmd")
		if err := os.WriteFile(p, []byte("@echo off\r\nexit /b 0\r\n"), 0o755); err != nil {
			t.Fatalf("write fake windows cmd: %v", err)
		}
		return p
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake unix exe: %v", err)
	}
	return p
}

func containsCleanPath(pathList, want string) bool {
	wantClean := filepath.Clean(want)
	for _, entry := range filepath.SplitList(pathList) {
		if runtime.GOOS == "windows" {
			if strings.EqualFold(filepath.Clean(entry), wantClean) {
				return true
			}
		} else if filepath.Clean(entry) == wantClean {
			return true
		}
	}
	return false
}

func assertNoEmptyOrDuplicateEntries(t *testing.T, pathList string) {
	t.Helper()
	seen := make(map[string]int)
	entries := filepath.SplitList(pathList)
	for i, entry := range entries {
		if strings.TrimSpace(entry) == "" {
			t.Fatalf("resolved PATH %q contains empty entry at index %d", pathList, i)
		}
		if entry == "." {
			t.Fatalf("resolved PATH %q unexpectedly contains '.' entry at index %d", pathList, i)
		}
		clean := filepath.Clean(entry)
		key := clean
		if runtime.GOOS == "windows" {
			key = strings.ToLower(clean)
		}
		if prevIdx, dup := seen[key]; dup {
			t.Fatalf("resolved PATH %q has duplicate entry %q at indices %d and %d", pathList, clean, prevIdx, i)
		}
		seen[key] = i
	}
}

func isolatedStandardDirsForTest(t *testing.T, home string) []string {
	t.Helper()
	fakeRoot := t.TempDir()
	if runtime.GOOS == "windows" {
		return []string{
			filepath.Join(fakeRoot, "cargo-home", "bin"),
			filepath.Join(home, ".cargo", "bin"),
			filepath.Join(fakeRoot, "scoop", "shims"),
			filepath.Join(home, "scoop", "shims"),
			filepath.Join(home, "AppData", "Local", "Microsoft", "WinGet", "Links"),
			filepath.Join(fakeRoot, "ProgramFiles", "WinGet", "Links"),
			filepath.Join(fakeRoot, "ProgramFiles", "Jujutsu"),
			filepath.Join(fakeRoot, "ProgramFiles", "jj"),
			filepath.Join(fakeRoot, "ProgramFiles", "Git", "cmd"),
			filepath.Join(fakeRoot, "ProgramData", "chocolatey", "bin"),
		}
	}
	return []string{
		filepath.Join(fakeRoot, "opt-homebrew-bin"),
		filepath.Join(fakeRoot, "usr-local-bin"),
		filepath.Join(fakeRoot, "linuxbrew-bin"),
		filepath.Join(home, ".cargo", "bin"),
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, ".nix-profile", "bin"),
		filepath.Join(fakeRoot, "nix-default-bin"),
		filepath.Join(fakeRoot, "usr-bin"),
		filepath.Join(fakeRoot, "bin"),
	}
}

func TestResolveUserPATH_MinimalAndEmptyEnv(t *testing.T) {
	home := t.TempDir()
	cargoBin := filepath.Join(home, ".cargo", "bin")
	wantJJ := writeFakeExecutable(t, cargoBin, "jj")

	t.Run("real_standard_dirs_for_empty_and_nil_env", func(t *testing.T) {
		gotNil := app.ResolveUserPATH(nil)
		if gotNil == "" {
			t.Fatal("ResolveUserPATH(nil) returned empty string")
		}
		assertNoEmptyOrDuplicateEntries(t, gotNil)

		var baseEnv []string
		if runtime.GOOS == "windows" {
			baseEnv = []string{
				"USERPROFILE=" + home,
				"LOCALAPPDATA=" + filepath.Join(home, "AppData", "Local"),
				"ProgramFiles=" + filepath.Join(home, "Program Files"),
				"ProgramData=" + filepath.Join(home, "ProgramData"),
			}
		} else {
			baseEnv = []string{"HOME=" + home}
		}
		got := app.ResolveUserPATH(baseEnv)
		if got == "" {
			t.Fatal("ResolveUserPATH returned empty string")
		}
		assertNoEmptyOrDuplicateEntries(t, got)
		if !containsCleanPath(got, cargoBin) {
			t.Fatalf("resolved PATH %q missing cargo bin %q", got, cargoBin)
		}
	})

	t.Run("minimal_launchd_with_empty_segments_and_duplicates", func(t *testing.T) {
		var baseEnv []string
		if runtime.GOOS == "windows" {
			sysDir := filepath.Join(t.TempDir(), "System32")
			baseEnv = []string{
				"Path=" + sysDir + ";" + sysDir + string(os.PathListSeparator) + ";" + sysDir + "\\.",
				"USERPROFILE=" + home,
				"LOCALAPPDATA=" + filepath.Join(home, "AppData", "Local"),
				"ProgramFiles=" + filepath.Join(home, "Program Files"),
				"ProgramData=" + filepath.Join(home, "ProgramData"),
			}
		} else {
			baseEnv = []string{
				"PATH=:/usr/bin:/bin::/usr/bin/:/bin/.:",
				"HOME=" + home,
			}
		}

		got := app.ResolveUserPATH(baseEnv)
		assertNoEmptyOrDuplicateEntries(t, got)

		if runtime.GOOS == "windows" {
			for _, stdDir := range []string{
				cargoBin,
				filepath.Join(home, "scoop", "shims"),
				filepath.Join(home, "AppData", "Local", "Microsoft", "WinGet", "Links"),
			} {
				if !containsCleanPath(got, stdDir) {
					t.Fatalf("resolved PATH %q missing Windows standard dir %q", got, stdDir)
				}
			}
		} else {
			for _, stdDir := range []string{
				"/opt/homebrew/bin",
				"/usr/local/bin",
				cargoBin,
				filepath.Join(home, ".local", "bin"),
				filepath.Join(home, ".nix-profile", "bin"),
				"/nix/var/nix/profiles/default/bin",
				"/usr/bin",
				"/bin",
			} {
				if !containsCleanPath(got, stdDir) {
					t.Fatalf("resolved PATH %q missing standard dir %q", got, stdDir)
				}
			}
		}
	})

	t.Run("recovers_jj_from_cargo_fallback_isolated_from_host", func(t *testing.T) {
		restore := app.SetStandardPATHDirsForTest(func(env []string) []string {
			return isolatedStandardDirsForTest(t, home)
		})
		t.Cleanup(restore)

		cases := []struct {
			name    string
			baseEnv []string
		}{
			{
				name: "empty_env",
				baseEnv: func() []string {
					if runtime.GOOS == "windows" {
						return []string{"USERPROFILE=" + home}
					}
					return []string{"HOME=" + home}
				}(),
			},
			{
				name: "minimal_launchd_env",
				baseEnv: func() []string {
					if runtime.GOOS == "windows" {
						sysDir := filepath.Join(t.TempDir(), "System32")
						return []string{
							"Path=" + sysDir + ";" + sysDir + string(os.PathListSeparator) + ";" + sysDir + "\\.",
							"USERPROFILE=" + home,
						}
					}
					return []string{
						"PATH=:/usr/bin:/bin::/usr/bin/:/bin/.:",
						"HOME=" + home,
					}
				}(),
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got := app.ResolveUserPATH(tc.baseEnv)
				assertNoEmptyOrDuplicateEntries(t, got)
				bin, err := app.FindJJBinary(got)
				if err != nil {
					t.Fatalf("FindJJBinary(%q) failed: %v", got, err)
				}
				if filepath.Clean(bin) != filepath.Clean(wantJJ) {
					t.Fatalf("FindJJBinary = %q, want %q", bin, wantJJ)
				}
			})
		}
	})
}

func TestResolveUserPATH_PreservesOrderAndExplicitPrecedence(t *testing.T) {
	root := t.TempDir()
	firstDir := filepath.Join(root, "first")
	secondDir := filepath.Join(root, "second")
	thirdDir := filepath.Join(root, "third")

	firstJJ := writeFakeExecutable(t, firstDir, "jj")
	_ = writeFakeExecutable(t, thirdDir, "jj")

	sep := string(os.PathListSeparator)
	basePATH := strings.Join([]string{
		firstDir + string(os.PathSeparator),
		secondDir,
		filepath.Join(firstDir, "."),
		thirdDir,
	}, sep)

	env := []string{
		"PATH=" + basePATH,
		"HOME=" + root,
		"USERPROFILE=" + root,
	}

	got := app.ResolveUserPATH(env)
	assertNoEmptyOrDuplicateEntries(t, got)

	parts := filepath.SplitList(got)
	if len(parts) < 3 {
		t.Fatalf("expected at least 3 entries in %q, got %v", got, parts)
	}
	if parts[0] != filepath.Clean(firstDir) || parts[1] != filepath.Clean(secondDir) || parts[2] != filepath.Clean(thirdDir) {
		t.Fatalf("order not preserved: got prefix %v, want [%q %q %q]", parts[:3], firstDir, secondDir, thirdDir)
	}

	bin, err := app.FindJJBinary(got)
	if err != nil {
		t.Fatalf("FindJJBinary failed: %v", err)
	}
	if filepath.Clean(bin) != filepath.Clean(firstJJ) {
		t.Fatalf("FindJJBinary = %q, want %q (explicit PATH entry must win)", bin, firstJJ)
	}
}

func TestFindJJBinary(t *testing.T) {
	t.Run("empty_path", func(t *testing.T) {
		bin, err := app.FindJJBinary("")
		if err == nil {
			t.Fatalf("expected error for empty PATH, got %q", bin)
		}
		if !errors.Is(err, exec.ErrNotFound) {
			t.Fatalf("expected exec.ErrNotFound, got %v", err)
		}
	})

	t.Run("skips_directory_and_non_executable", func(t *testing.T) {
		root := t.TempDir()
		dirOnly := filepath.Join(root, "dir_only")
		nonExecDir := filepath.Join(root, "non_exec")
		validDir := filepath.Join(root, "valid")

		jjDirName := "jj"
		if runtime.GOOS == "windows" {
			jjDirName = "jj.exe"
		}
		if err := os.MkdirAll(filepath.Join(dirOnly, jjDirName), 0o755); err != nil {
			t.Fatalf("mkdir dir_only/jj: %v", err)
		}
		if err := os.MkdirAll(nonExecDir, 0o755); err != nil {
			t.Fatalf("mkdir non_exec: %v", err)
		}
		if err := os.WriteFile(filepath.Join(nonExecDir, "jj"), []byte("not executable"), 0o644); err != nil {
			t.Fatalf("write non-exec jj: %v", err)
		}

		wantJJ := writeFakeExecutable(t, validDir, "jj")
		missingDir := filepath.Join(root, "does-not-exist")

		userPATH := strings.Join([]string{missingDir, dirOnly, nonExecDir, validDir}, string(os.PathListSeparator))
		bin, err := app.FindJJBinary(userPATH)
		if err != nil {
			t.Fatalf("FindJJBinary(%q) failed: %v", userPATH, err)
		}
		if filepath.Clean(bin) != filepath.Clean(wantJJ) {
			t.Fatalf("FindJJBinary = %q, want %q", bin, wantJJ)
		}
	})

	t.Run("dot_entry_does_not_leak_process_path", func(t *testing.T) {
		emptyDir := t.TempDir()
		t.Chdir(emptyDir)

		bin, err := app.FindJJBinary(".")
		if err == nil {
			t.Fatalf("FindJJBinary(\".\") unexpectedly resolved %q from process PATH", bin)
		}
	})

	t.Run("real_jj_from_env", func(t *testing.T) {
		if _, err := exec.LookPath("jj"); err != nil {
			if os.Getenv("CI") == "true" {
				t.Fatalf("jj binary required on PATH in CI: %v", err)
			}
			t.Skipf("jj binary not on PATH: %v", err)
		}

		userPATH := app.ResolveUserPATH(os.Environ())
		bin, err := app.FindJJBinary(userPATH)
		if err != nil {
			t.Fatalf("FindJJBinary(%q) failed: %v", userPATH, err)
		}
		v, err := jj.CheckBinaryVersion(t.Context(), bin)
		if err != nil {
			t.Fatalf("CheckBinaryVersion(%q) failed: %v", bin, err)
		}
		if !v.AtLeast(jj.MinVersion) {
			t.Fatalf("jj version %s < %s", v, jj.MinVersion)
		}
	})
}
