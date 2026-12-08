package jj_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

func TestParseVersion(t *testing.T) {
	valid := []struct {
		name    string
		in      string
		want    jj.Version
		atLeast bool
	}{
		{
			name:    "release_hash_with_newline",
			in:      "jj 0.48.0-7c41378fab\n",
			want:    jj.Version{Major: 0, Minor: 48, Patch: 0, Raw: "jj 0.48.0-7c41378fab"},
			atLeast: true,
		},
		{
			name:    "crlf_release",
			in:      "jj 0.48.0\r\n",
			want:    jj.Version{Major: 0, Minor: 48, Patch: 0, Raw: "jj 0.48.0"},
			atLeast: true,
		},
		{
			name:    "below_minimum",
			in:      "jj 0.47.9",
			want:    jj.Version{Major: 0, Minor: 47, Patch: 9, Raw: "jj 0.47.9"},
			atLeast: false,
		},
		{
			name:    "major_1",
			in:      "jj 1.0.0",
			want:    jj.Version{Major: 1, Minor: 0, Patch: 0, Raw: "jj 1.0.0"},
			atLeast: true,
		},
		{
			name:    "build_metadata",
			in:      "jj 0.48.1+build.42",
			want:    jj.Version{Major: 0, Minor: 48, Patch: 1, Raw: "jj 0.48.1+build.42"},
			atLeast: true,
		},
	}

	for _, tc := range valid {
		t.Run(tc.name, func(t *testing.T) {
			got, err := jj.ParseVersion(tc.in)
			if err != nil {
				t.Fatalf("ParseVersion(%q) unexpected error: %v", tc.in, err)
			}
			if got != tc.want {
				t.Fatalf("ParseVersion(%q) = %#v, want %#v", tc.in, got, tc.want)
			}
			if got.AtLeast(jj.MinVersion) != tc.atLeast {
				t.Fatalf("(%#v).AtLeast(MinVersion) = %v, want %v", got, got.AtLeast(jj.MinVersion), tc.atLeast)
			}
		})
	}

	invalid := []string{
		"",
		"   \n",
		"git 2.40",
		"jj",
		"jj 0.48",
		"jj 0.48.0.1",
		"jj v0.48.0",
		"jj -1.48.0",
		"jj +0.48.0",
		"jj 0.48.0-",
		"jj 0.48.0+",
		"jj 0.48.x",
		"jj 0.48.0 extra",
	}
	for _, in := range invalid {
		t.Run("invalid_"+in, func(t *testing.T) {
			if got, err := jj.ParseVersion(in); err == nil {
				t.Fatalf("ParseVersion(%q) succeeded with %#v, expected error", in, got)
			}
		})
	}
}

func TestVersionAtLeastAndString(t *testing.T) {
	if got, want := jj.MinVersion, (jj.Version{Major: 0, Minor: 48, Patch: 0}); got != want {
		t.Fatalf("MinVersion = %#v, want %#v", got, want)
	}
	if got := jj.MinVersion.String(); got != "0.48.0" {
		t.Fatalf("MinVersion.String() = %q, want %q", got, "0.48.0")
	}
	if got := (jj.Version{Major: 1, Minor: 2, Patch: 3, Raw: "jj 1.2.3-abc"}).String(); got != "1.2.3" {
		t.Fatalf("Version.String() = %q, want %q", got, "1.2.3")
	}

	cases := []struct {
		v, min jj.Version
		want   bool
	}{
		{jj.Version{Major: 0, Minor: 47, Patch: 9}, jj.MinVersion, false},
		{jj.Version{Major: 0, Minor: 47, Patch: 999}, jj.MinVersion, false},
		{jj.Version{Major: 0, Minor: 48, Patch: 0}, jj.MinVersion, true},
		{jj.Version{Major: 0, Minor: 48, Patch: 1}, jj.MinVersion, true},
		{jj.Version{Major: 0, Minor: 49, Patch: 0}, jj.MinVersion, true},
		{jj.Version{Major: 1, Minor: 0, Patch: 0}, jj.MinVersion, true},
		{jj.Version{Major: 0, Minor: 48, Patch: 0}, jj.Version{Major: 1, Minor: 0, Patch: 0}, false},
		{jj.Version{Major: 2, Minor: 0, Patch: 0}, jj.Version{Major: 1, Minor: 99, Patch: 99}, true},
	}
	for _, tc := range cases {
		if got := tc.v.AtLeast(tc.min); got != tc.want {
			t.Fatalf("%s.AtLeast(%s) = %v, want %v", tc.v, tc.min, got, tc.want)
		}
	}
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

func writeFakeJJBinary(t *testing.T, name, stdout, stderr string, exitCode int) string {
	t.Helper()
	dir := t.TempDir()
	if runtime.GOOS != "windows" {
		p := filepath.Join(dir, name)
		script := fmt.Sprintf("#!/bin/sh\nprintf '%%s' %s\nprintf '%%s' %s >&2\nexit %d\n", shellQuote(stdout), shellQuote(stderr), exitCode)
		if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
			t.Fatalf("write fake script: %v", err)
		}
		return p
	}

	srcDir := filepath.Join(dir, "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatalf("mkdir src: %v", err)
	}
	mainGo := fmt.Sprintf(`package main
import (
	"fmt"
	"os"
)
func main() {
	fmt.Print(%q)
	fmt.Fprint(os.Stderr, %q)
	os.Exit(%d)
}
`, stdout, stderr, exitCode)
	srcFile := filepath.Join(srcDir, "main.go")
	if err := os.WriteFile(srcFile, []byte(mainGo), 0o600); err != nil {
		t.Fatalf("write helper main.go: %v", err)
	}
	exe := filepath.Join(dir, name+".exe")
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", exe, srcFile)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake windows binary: %v\n%s", err, out)
	}
	return exe
}

func TestCheckBinaryVersion(t *testing.T) {
	t.Run("rejects_0_47_0", func(t *testing.T) {
		bin := writeFakeJJBinary(t, "jj-old", "jj 0.47.0\n", "", 0)
		if v, err := jj.CheckBinaryVersion(t.Context(), bin); err == nil {
			t.Fatalf("expected error for 0.47.0, got %#v", v)
		}
	})

	t.Run("accepts_0_48_0", func(t *testing.T) {
		bin := writeFakeJJBinary(t, "jj-min", "jj 0.48.0\n", "", 0)
		v, err := jj.CheckBinaryVersion(t.Context(), bin)
		if err != nil {
			t.Fatalf("unexpected error for 0.48.0: %v", err)
		}
		want := jj.Version{Major: 0, Minor: 48, Patch: 0, Raw: "jj 0.48.0"}
		if v != want {
			t.Fatalf("got %#v, want %#v", v, want)
		}
	})

	t.Run("accepts_0_48_0_hash_with_stderr_noise", func(t *testing.T) {
		bin := writeFakeJJBinary(t, "jj-hash", "jj 0.48.0-7c41378fab\n", "warning: test\n", 0)
		v, err := jj.CheckBinaryVersion(t.Context(), bin)
		if err != nil {
			t.Fatalf("unexpected error for 0.48.0-7c41378fab: %v", err)
		}
		want := jj.Version{Major: 0, Minor: 48, Patch: 0, Raw: "jj 0.48.0-7c41378fab"}
		if v != want {
			t.Fatalf("got %#v, want %#v", v, want)
		}
	})

	t.Run("rejects_non_jj_output", func(t *testing.T) {
		bin := writeFakeJJBinary(t, "git-fake", "git 2.40.0\n", "", 0)
		if v, err := jj.CheckBinaryVersion(t.Context(), bin); err == nil {
			t.Fatalf("expected error for non-jj output, got %#v", v)
		}
	})

	t.Run("rejects_nonzero_exit", func(t *testing.T) {
		bin := writeFakeJJBinary(t, "jj-fail", "", "fatal: broken\n", 2)
		if v, err := jj.CheckBinaryVersion(t.Context(), bin); err == nil {
			t.Fatalf("expected error for nonzero exit, got %#v", v)
		}
	})

	t.Run("rejects_empty_and_missing_binary", func(t *testing.T) {
		if _, err := jj.CheckBinaryVersion(t.Context(), ""); err == nil {
			t.Fatal("expected error for empty binary path")
		}
		missing := filepath.Join(t.TempDir(), "no-such-jj")
		if _, err := jj.CheckBinaryVersion(t.Context(), missing); err == nil {
			t.Fatalf("expected error for missing binary %s", missing)
		}
	})

	t.Run("respects_cancelled_context", func(t *testing.T) {
		bin := writeFakeJJBinary(t, "jj-ok", "jj 0.48.0\n", "", 0)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := jj.CheckBinaryVersion(ctx, bin); err == nil {
			t.Fatal("expected error for cancelled context")
		}
	})
}

func TestCheckBinaryVersion_RealJJ(t *testing.T) {
	jjBin, err := exec.LookPath("jj")
	if err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatalf("jj binary required on PATH in CI: %v", err)
		}
		t.Skipf("jj binary not found on PATH: %v", err)
	}

	v, err := jj.CheckBinaryVersion(t.Context(), jjBin)
	if err != nil {
		t.Fatalf("CheckBinaryVersion(%s) failed: %v", jjBin, err)
	}
	if !v.AtLeast(jj.MinVersion) {
		t.Fatalf("real jj version %s is below minimum %s", v, jj.MinVersion)
	}
	if v.Raw == "" {
		t.Fatal("expected non-empty Raw version string")
	}
}
