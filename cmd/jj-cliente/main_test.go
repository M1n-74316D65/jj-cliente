package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/bridge"
	"github.com/M1n-74316D65/jj-cliente/internal/views/start"
)

func writeFakeJJForCLITest(t *testing.T, dir, versionLine string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	if runtime.GOOS != "windows" {
		p := filepath.Join(dir, "jj")
		script := fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then\n  printf '%%s\\n' %q\n  exit 0\nfi\nexit 1\n", versionLine)
		if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
			t.Fatalf("write fake jj: %v", err)
		}
		return p
	}

	srcDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "main.go")
	src := fmt.Sprintf(`package main
import (
	"fmt"
	"os"
)
func main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println(%q)
		return
	}
	os.Exit(1)
}
`, versionLine)
	if err := os.WriteFile(srcFile, []byte(src), 0o600); err != nil {
		t.Fatalf("write fake jj main.go: %v", err)
	}
	exe := filepath.Join(dir, "jj.exe")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", exe, srcFile).CombinedOutput(); err != nil {
		t.Fatalf("build fake jj.exe: %v\n%s", err, out)
	}
	return exe
}

func TestGUIStartup_IgnoresLeakedSocketEnv(t *testing.T) {
	leaked := []string{
		"PATH=/usr/bin:/bin",
		bridge.EnvSock + "=/tmp/leaked/b.sock",
		bridge.EnvToken + "=leaked-secret-token",
		bridge.EnvRequestID + "=leaked-req-1",
		"GIT_ASKPASS=/usr/bin/leaked-git-askpass",
		"SSH_ASKPASS=/usr/bin/leaked-ssh-askpass",
		"HOME=/home/alice",
		"CUSTOM=a=b=c",
	}
	orig := append([]string(nil), leaked...)

	cleaned := prepareGUIEnv(leaked)
	want := []string{
		"PATH=/usr/bin:/bin",
		"HOME=/home/alice",
		"CUSTOM=a=b=c",
	}
	if !reflect.DeepEqual(cleaned, want) {
		t.Fatalf("prepareGUIEnv() = %#v, want %#v", cleaned, want)
	}
	if !reflect.DeepEqual(leaked, orig) {
		t.Fatalf("prepareGUIEnv mutated input slice")
	}

	tmp := t.TempDir()
	fakeBinDir := filepath.Join(tmp, "bin")
	emptyHome := filepath.Join(tmp, "home")
	if err := os.MkdirAll(emptyHome, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	writeFakeJJForCLITest(t, fakeBinDir, "jj 0.48.0-7c41378fab")

	var launched bool
	var gotCfg guiLaunchConfig
	prevLaunch := startGUIFunc
	startGUIFunc = func(cfg guiLaunchConfig, _ io.Writer) int {
		launched = true
		gotCfg = cfg
		return 0
	}
	t.Cleanup(func() {
		startGUIFunc = prevLaunch
	})

	env := []string{
		"PATH=" + fakeBinDir,
		"HOME=" + emptyHome,
		"USERPROFILE=" + emptyHome,
		"LOCALAPPDATA=" + filepath.Join(emptyHome, "AppData", "Local"),
		bridge.EnvSock + "=/tmp/leaked/b.sock",
		bridge.EnvToken + "=leaked-secret-token",
		bridge.EnvRequestID + "=leaked-req-1",
		"GIT_ASKPASS=/usr/bin/leaked-git-askpass",
		"SSH_ASKPASS=/usr/bin/leaked-ssh-askpass",
	}

	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"/path/to/repo"}, env, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("runCLI GUI startup exit=%d, stderr=%q", code, stderr.String())
	}
	if !launched {
		t.Fatalf("expected GUI launcher to be invoked for /path/to/repo")
	}
	if gotCfg.RepoPath != "/path/to/repo" {
		t.Fatalf("RepoPath = %q, want %q", gotCfg.RepoPath, "/path/to/repo")
	}
	if gotCfg.JJStatus != "jj 0.48.0" {
		t.Fatalf("JJStatus = %q, want %q", gotCfg.JJStatus, "jj 0.48.0")
	}
	for _, entry := range gotCfg.Env {
		k, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(k) {
		case bridge.EnvSock, bridge.EnvToken, bridge.EnvRequestID, "GIT_ASKPASS", "SSH_ASKPASS":
			t.Fatalf("leaked env var %q survived prepareGUIEnv in GUI config", entry)
		}
	}
	if stdout.Len() != 0 {
		t.Fatalf("unexpected askpass/tool stdout in GUI startup: %q", stdout.String())
	}
}

func TestRunCLI_VersionAndToolDispatch(t *testing.T) {
	t.Run("version_with_valid_jj_does_not_start_gui", func(t *testing.T) {
		tmp := t.TempDir()
		fakeBinDir := filepath.Join(tmp, "bin")
		emptyHome := filepath.Join(tmp, "home")
		if err := os.MkdirAll(emptyHome, 0o755); err != nil {
			t.Fatalf("mkdir home: %v", err)
		}
		writeFakeJJForCLITest(t, fakeBinDir, "jj 0.48.0")

		launched := false
		prevLaunch := startGUIFunc
		startGUIFunc = func(guiLaunchConfig, io.Writer) int {
			launched = true
			return 0
		}
		t.Cleanup(func() {
			startGUIFunc = prevLaunch
		})

		env := []string{
			"PATH=" + fakeBinDir,
			"HOME=" + emptyHome,
			"USERPROFILE=" + emptyHome,
			"LOCALAPPDATA=" + filepath.Join(emptyHome, "AppData", "Local"),
		}
		var stdout, stderr bytes.Buffer
		code := runCLI([]string{"--version"}, env, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("--version exit=%d stderr=%q", code, stderr.String())
		}
		if launched {
			t.Fatalf("--version must not initialize GUI")
		}
		out := stdout.String()
		if !strings.Contains(out, "v0.1.0") {
			t.Fatalf("--version stdout %q missing app version v0.1.0", out)
		}
		if !strings.Contains(out, "jj 0.48.0") {
			t.Fatalf("--version stdout %q missing jj 0.48.0 status", out)
		}
	})

	t.Run("version_with_incompatible_jj_reports_status_cleanly", func(t *testing.T) {
		tmp := t.TempDir()
		fakeBinDir := filepath.Join(tmp, "bin")
		emptyHome := filepath.Join(tmp, "home")
		if err := os.MkdirAll(emptyHome, 0o755); err != nil {
			t.Fatalf("mkdir home: %v", err)
		}
		writeFakeJJForCLITest(t, fakeBinDir, "jj 0.47.0")

		launched := false
		prevLaunch := startGUIFunc
		startGUIFunc = func(guiLaunchConfig, io.Writer) int {
			launched = true
			return 0
		}
		t.Cleanup(func() {
			startGUIFunc = prevLaunch
		})

		env := []string{
			"PATH=" + fakeBinDir,
			"HOME=" + emptyHome,
			"USERPROFILE=" + emptyHome,
			"LOCALAPPDATA=" + filepath.Join(emptyHome, "AppData", "Local"),
		}
		var stdout, stderr bytes.Buffer
		code := runCLI([]string{"--version"}, env, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("--version exit=%d stderr=%q", code, stderr.String())
		}
		if launched {
			t.Fatalf("--version must not initialize GUI")
		}
		out := stdout.String()
		if !strings.Contains(out, "v0.1.0") || !strings.Contains(out, "jj") {
			t.Fatalf("--version stdout %q missing expected app version / jj status", out)
		}
	})

	t.Run("jj_tool_diff_dump_runs_headless", func(t *testing.T) {
		work := t.TempDir()
		left := filepath.Join(work, "left")
		right := filepath.Join(work, "right")
		if err := os.MkdirAll(left, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(right, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(left, "a.txt"), []byte("old\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(right, "a.txt"), []byte("new\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		launched := false
		prevLaunch := startGUIFunc
		startGUIFunc = func(guiLaunchConfig, io.Writer) int {
			launched = true
			return 0
		}
		t.Cleanup(func() {
			startGUIFunc = prevLaunch
		})

		var stdout, stderr bytes.Buffer
		code := runCLI([]string{"--jj-tool", "diff-dump", left, right}, nil, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("--jj-tool diff-dump exit=%d stderr=%q", code, stderr.String())
		}
		if launched {
			t.Fatalf("--jj-tool diff-dump must not initialize GUI")
		}
		entries, err := bridge.DecodeDiffDump(&stdout)
		if err != nil {
			t.Fatalf("DecodeDiffDump: %v", err)
		}
		if len(entries) != 1 || entries[0].Path != "a.txt" || string(entries[0].LeftData) != "old\n" || string(entries[0].RightData) != "new\n" {
			t.Fatalf("unexpected diff-dump entries: %#v", entries)
		}
	})

	t.Run("jj_tool_editor_dispatches_to_bridge_without_gui", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		var mu sync.Mutex
		var gotReqs []bridge.Request
		srv, err := bridge.Listen(ctx, t.TempDir(), func(_ context.Context, req bridge.Request) bridge.Response {
			mu.Lock()
			gotReqs = append(gotReqs, req)
			mu.Unlock()
			return bridge.Response{OK: true}
		})
		if err != nil {
			t.Fatalf("bridge.Listen: %v", err)
		}
		defer srv.Close()

		t.Setenv(bridge.EnvSock, srv.Path)
		t.Setenv(bridge.EnvToken, srv.Token)
		t.Setenv(bridge.EnvRequestID, "cli-editor-1")

		launched := false
		prevLaunch := startGUIFunc
		startGUIFunc = func(guiLaunchConfig, io.Writer) int {
			launched = true
			return 0
		}
		t.Cleanup(func() {
			startGUIFunc = prevLaunch
		})

		msgFile := filepath.Join(t.TempDir(), "COMMIT_EDITMSG")
		if err := os.WriteFile(msgFile, []byte("hello"), 0o600); err != nil {
			t.Fatal(err)
		}

		var stdout, stderr bytes.Buffer
		code := runCLI([]string{"--jj-tool", "editor", msgFile}, os.Environ(), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("--jj-tool editor exit=%d stderr=%q", code, stderr.String())
		}
		if launched {
			t.Fatalf("--jj-tool editor must not initialize GUI")
		}
		mu.Lock()
		defer mu.Unlock()
		if len(gotReqs) != 1 || gotReqs[0].Kind != "editor" || gotReqs[0].RequestID != "cli-editor-1" {
			t.Fatalf("unexpected bridge requests: %#v", gotReqs)
		}
	})

	t.Run("jj_tool_invalid_usage_returns_nonzero", func(t *testing.T) {
		launched := false
		prevLaunch := startGUIFunc
		startGUIFunc = func(guiLaunchConfig, io.Writer) int {
			launched = true
			return 0
		}
		t.Cleanup(func() {
			startGUIFunc = prevLaunch
		})

		for _, args := range [][]string{
			{"--jj-tool"},
			{"--jj-tool", "unknown-kind"},
			{"--jj-tool="},
		} {
			var stdout, stderr bytes.Buffer
			if code := runCLI(args, nil, &stdout, &stderr); code == 0 {
				t.Fatalf("runCLI(%v) unexpectedly succeeded", args)
			}
			if launched {
				t.Fatalf("runCLI(%v) unexpectedly started GUI", args)
			}
			if strings.TrimSpace(stderr.String()) == "" {
				t.Fatalf("runCLI(%v) missing stderr error", args)
			}
		}
	})
}

func TestStartView_Tester(t *testing.T) {
	m := newStartViewModel(guiLaunchConfig{
		JJStatus: "jj 0.48.0",
		JJOK:     true,
	}, nil, &app.FakeFolderPicker{})
	tt := ui.NewTester(func() { start.View(m) }, 760, 580)
	t.Cleanup(tt.Close)

	for _, want := range []string{"jj-cliente", "jj 0.48.0", "Open Repository…", "RECENT REPOSITORIES"} {
		if !tt.HasExactText(want) {
			t.Fatalf("start view texts %q missing exact %q", tt.Texts(), want)
		}
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("start view reported untracked signal reads: %v", u)
	}
}
