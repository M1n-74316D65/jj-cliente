package jj_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

const fakeRunnerHelperSource = `package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func main() {
	if marker := os.Getenv("FAKE_JJ_MARKER"); marker != "" {
		_ = os.WriteFile(marker, []byte("spawned"), 0o600)
	}

	mode := os.Getenv("FAKE_JJ_MODE")
	switch mode {
	case "dump-args":
		for _, a := range os.Args[1:] {
			fmt.Println(a)
		}
		if v := os.Getenv("JJ_TEST_ENV"); v != "" {
			fmt.Printf("ENV:JJ_TEST_ENV=%s\n", v)
		}
		if v := os.Getenv("JJ_OVERRIDE_ENV"); v != "" {
			fmt.Printf("ENV:JJ_OVERRIDE_ENV=%s\n", v)
		}
	case "exit0-stderr":
		fmt.Fprint(os.Stderr, os.Getenv("FAKE_JJ_STDERR"))
	case "fail-stderr":
		fmt.Fprint(os.Stderr, os.Getenv("FAKE_JJ_STDERR"))
		code := 1
		if raw := os.Getenv("FAKE_JJ_EXIT_CODE"); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil {
				code = n
			}
		}
		os.Exit(code)
	case "stream-and-wait":
		fmt.Println("line-1")
		fmt.Println("line-2")
		_ = os.Stdout.Sync()
		time.Sleep(30 * time.Second)
		fmt.Println("line-3")
	case "stream-long-line":
		fmt.Println(strings.Repeat("x", 128*1024))
		fmt.Print("tail-no-newline")
	case "spawn-grandchild":
		if len(os.Args) > 1 && os.Args[1] == "--child-sleep" {
			time.Sleep(30 * time.Second)
			return
		}
		exe, err := os.Executable()
		if err != nil {
			os.Exit(2)
		}
		child := exec.Command(exe, "--child-sleep")
		child.Stdout = os.Stdout
		child.Stderr = os.Stderr
		if err := child.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "spawn child: %v\n", err)
			os.Exit(3)
		}
		if pidFile := os.Getenv("FAKE_JJ_PIDFILE"); pidFile != "" {
			tmp := pidFile + ".tmp"
			if err := os.WriteFile(tmp, []byte(strconv.Itoa(child.Process.Pid)), 0o600); err == nil {
				_ = os.Rename(tmp, pidFile)
			}
		}
		_ = child.Wait()
	case "ignore-sigterm-wait":
		signal.Ignore(syscall.SIGTERM)
		time.Sleep(30 * time.Second)
	case "read-stdin":
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			fmt.Println(sc.Text())
		}
	case "write-stream-cr-lf":
		if in, err := io.ReadAll(os.Stdin); err == nil && len(in) > 0 {
			fmt.Print(string(in))
		}
		if v := os.Getenv("JJ_TEST_ENV"); v != "" {
			fmt.Printf("|ENV=%s", v)
		}
		fmt.Fprint(os.Stderr, "Receiving: 10%\rReceiving: 50%\r\nDone!\nTailNoNL")
	case "write-stream-and-wait":
		fmt.Fprint(os.Stderr, "step-1\rstep-2\n")
		_ = os.Stderr.Sync()
		time.Sleep(30 * time.Second)
	default:
		// Check for any accidental unknown mode.
		if abs, err := filepath.Abs(os.Args[0]); err == nil {
			fmt.Fprintf(os.Stderr, "unknown FAKE_JJ_MODE %q in %s\n", mode, abs)
		}
		os.Exit(99)
	}
}
`

func buildFakeRunnerBinary(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	srcDir := filepath.Join(dir, "helper")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatalf("mkdir helper: %v", err)
	}
	srcFile := filepath.Join(srcDir, "main.go")
	if err := os.WriteFile(srcFile, []byte(fakeRunnerHelperSource), 0o600); err != nil {
		t.Fatalf("write helper main.go: %v", err)
	}
	bin := filepath.Join(dir, "fake-jj")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", bin, srcFile)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake-jj helper: %v\n%s", err, out)
	}
	return bin
}

func isPIDAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	if runtime.GOOS == "windows" {
		out, err := exec.Command("tasklist", "/NH", "/FO", "CSV", "/FI", fmt.Sprintf("PID eq %d", pid)).Output()
		if err != nil {
			return false
		}
		return strings.Contains(string(out), fmt.Sprintf("%q", strconv.Itoa(pid)))
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	if err := proc.Signal(syscall.Signal(0)); err != nil {
		return false
	}
	if runtime.GOOS == "linux" {
		if data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); err == nil {
			s := string(data)
			if rparen := strings.LastIndexByte(s, ')'); rparen >= 0 && rparen+2 < len(s) {
				if s[rparen+2] == 'Z' {
					return false
				}
			}
		}
	}
	return true
}

func waitForPIDFile(t *testing.T, pidFile string, timeout time.Duration) int {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(pidFile); err == nil {
			s := strings.TrimSpace(string(data))
			if pid, err := strconv.Atoi(s); err == nil && pid > 0 {
				return pid
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for pid file %s", pidFile)
	return 0
}

func waitForPIDExit(t *testing.T, pid int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !isPIDAlive(pid) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("grandchild PID %d still alive after %v (process leak)", pid, timeout)
}

func TestRunner_ProcessGroupKillAndExit0Stderr(t *testing.T) {
	fakeBin := buildFakeRunnerBinary(t)

	t.Run("read_injects_required_flags_configs_and_env", func(t *testing.T) {
		t.Setenv("JJ_OVERRIDE_ENV", "original")
		repoPath := filepath.Join(t.TempDir(), "repo dir")
		gitPath := `C:\Program Files\Git\cmd\git.exe`

		var recorded []jj.Invocation
		var mu sync.Mutex
		r := &jj.ExecRunner{
			Bin:    fakeBin,
			Repo:   repoPath,
			GitBin: gitPath,
			ExtraEnv: []string{
				"FAKE_JJ_MODE=dump-args",
				"JJ_TEST_ENV=from-runner",
				"JJ_OVERRIDE_ENV=overridden",
			},
			OnRecord: func(inv jj.Invocation) {
				mu.Lock()
				defer mu.Unlock()
				recorded = append(recorded, inv)
			},
		}

		// Verify ExecRunner satisfies jj.Runner interface.
		var iface jj.Runner = r

		res, err := iface.Read(t.Context(), "log", "-r", "@")
		if err != nil {
			t.Fatalf("Read failed: %v", err)
		}

		lines := strings.Split(strings.TrimSpace(string(res.Stdout)), "\n")
		for i := range lines {
			lines[i] = strings.TrimRight(lines[i], "\r")
		}
		if len(lines) < 2 {
			t.Fatalf("unexpected stdout: %q", string(res.Stdout))
		}
		envLines := lines[len(lines)-2:]
		gotArgs := lines[:len(lines)-2]

		wantArgs := []string{
			"--ignore-working-copy",
			"--color=never",
			"--no-pager",
			"-R", repoPath,
			"--config", "ui.log-word-wrap=false",
			"--config", `ui.paginate="never"`,
			"--config", `ui.graph.style="curved"`,
			"--config", `fsmonitor.backend="none"`,
			"--config", `ui.diff-formatter=":git"`,
			"--config", `git.executable-path="C:\\Program Files\\Git\\cmd\\git.exe"`,
			"log", "-r", "@",
		}
		if !reflect.DeepEqual(gotArgs, wantArgs) {
			t.Fatalf("injected args mismatch:\n got: %#v\nwant: %#v", gotArgs, wantArgs)
		}
		wantEnv := []string{"ENV:JJ_TEST_ENV=from-runner", "ENV:JJ_OVERRIDE_ENV=overridden"}
		if !reflect.DeepEqual(envLines, wantEnv) {
			t.Fatalf("ExtraEnv mismatch:\n got: %#v\nwant: %#v", envLines, wantEnv)
		}

		mu.Lock()
		defer mu.Unlock()
		if len(recorded) != 1 {
			t.Fatalf("OnRecord calls = %d, want 1", len(recorded))
		}
		if !reflect.DeepEqual(recorded[0].Args, wantArgs) {
			t.Fatalf("Invocation.Args mismatch:\n got: %#v\nwant: %#v", recorded[0].Args, wantArgs)
		}
		if recorded[0].ExitCode != 0 {
			t.Fatalf("Invocation.ExitCode = %d, want 0", recorded[0].ExitCode)
		}
		if res.Command == "" {
			t.Fatal("Result.Command must be non-empty")
		}
	})

	t.Run("write_omits_ignore_working_copy", func(t *testing.T) {
		repoPath := t.TempDir()
		r := &jj.ExecRunner{
			Bin:      fakeBin,
			Repo:     repoPath,
			ExtraEnv: []string{"FAKE_JJ_MODE=dump-args"},
		}
		res, err := r.Write(t.Context(), "describe", "-m", "hello")
		if err != nil {
			t.Fatalf("Write failed: %v", err)
		}
		gotArgs := strings.Split(strings.TrimSpace(string(res.Stdout)), "\n")
		for i := range gotArgs {
			gotArgs[i] = strings.TrimRight(gotArgs[i], "\r")
			if gotArgs[i] == "--ignore-working-copy" {
				t.Fatalf("Write must NOT inject --ignore-working-copy; got %#v", gotArgs)
			}
		}
		wantPrefix := []string{
			"--color=never",
			"--no-pager",
			"-R", repoPath,
			"--config", "ui.log-word-wrap=false",
			"--config", `ui.paginate="never"`,
			"--config", `ui.graph.style="curved"`,
			"--config", `fsmonitor.backend="none"`,
			"--config", `ui.diff-formatter=":git"`,
			"--config", `git.executable-path="git"`,
			"describe", "-m", "hello",
		}
		if !reflect.DeepEqual(gotArgs, wantPrefix) {
			t.Fatalf("Write args mismatch:\n got: %#v\nwant: %#v", gotArgs, wantPrefix)
		}
	})

	t.Run("exit0_stderr_only_and_on_record", func(t *testing.T) {
		wantStderr := "Dry-run requested, not pushing.\nWarning: Refused to snapshot some files:\n"
		var recorded jj.Invocation
		recordCalls := 0
		r := &jj.ExecRunner{
			Bin:  fakeBin,
			Repo: t.TempDir(),
			ExtraEnv: []string{
				"FAKE_JJ_MODE=exit0-stderr",
				"FAKE_JJ_STDERR=" + wantStderr,
			},
			OnRecord: func(inv jj.Invocation) {
				recorded = inv
				recordCalls++
			},
		}

		res, err := r.Read(t.Context(), "git", "push", "--dry-run")
		if err != nil {
			t.Fatalf("Read failed on exit 0 stderr-only command: %v", err)
		}
		if len(res.Stdout) != 0 {
			t.Fatalf("expected empty Stdout, got %q", string(res.Stdout))
		}
		if string(res.Stderr) != wantStderr {
			t.Fatalf("Result.Stderr = %q, want %q", string(res.Stderr), wantStderr)
		}
		if res.Duration <= 0 {
			t.Fatalf("Result.Duration = %v, want > 0", res.Duration)
		}
		if recordCalls != 1 {
			t.Fatalf("OnRecord calls = %d, want 1", recordCalls)
		}
		if recorded.ExitCode != 0 {
			t.Fatalf("Invocation.ExitCode = %d, want 0", recorded.ExitCode)
		}
		if recorded.Stderr != wantStderr {
			t.Fatalf("Invocation.Stderr = %q, want %q", recorded.Stderr, wantStderr)
		}
		if recorded.Duration != res.Duration {
			t.Fatalf("Invocation.Duration = %v, Result.Duration = %v; want exact match", recorded.Duration, res.Duration)
		}
		if recorded.Timestamp.IsZero() {
			t.Fatal("Invocation.Timestamp must not be zero")
		}
		warnings := jj.ClassifyWarnings(string(res.Stderr))
		if !reflect.DeepEqual(warnings, []jj.WarningKind{jj.WarnSnapshotRefusedSize}) {
			t.Fatalf("ClassifyWarnings = %v, want [WarnSnapshotRefusedSize]", warnings)
		}
	})

	t.Run("write_read_only_at_op_rejects_without_spawning", func(t *testing.T) {
		marker := filepath.Join(t.TempDir(), "should-not-exist")
		recordCalls := 0
		r := &jj.ExecRunner{
			Bin:          fakeBin,
			Repo:         t.TempDir(),
			ReadOnlyAtOp: true,
			ExtraEnv: []string{
				"FAKE_JJ_MODE=dump-args",
				"FAKE_JJ_MARKER=" + marker,
			},
			OnRecord: func(jj.Invocation) {
				recordCalls++
			},
		}

		_, err := r.Write(t.Context(), "describe", "-m", "blocked")
		if err == nil {
			t.Fatal("expected error from Write when ReadOnlyAtOp == true")
		}
		var cliErr *jj.CLIError
		if !errors.As(err, &cliErr) {
			t.Fatalf("expected *jj.CLIError, got %T: %v", err, err)
		}
		if cliErr.Kind != jj.ErrReadOnlyAtOp {
			t.Fatalf("CLIError.Kind = %v, want ErrReadOnlyAtOp", cliErr.Kind)
		}
		if _, statErr := os.Stat(marker); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("expected no subprocess spawned, but marker %s exists (stat err: %v)", marker, statErr)
		}
		if recordCalls != 0 {
			t.Fatalf("OnRecord calls = %d, want 0 when Write is blocked locally", recordCalls)
		}

		// Read and Stream must still succeed when ReadOnlyAtOp == true.
		if _, err := r.Read(t.Context(), "log"); err != nil {
			t.Fatalf("Read should be permitted when ReadOnlyAtOp == true: %v", err)
		}
		if _, err := r.Stream(t.Context(), func([]byte) error { return nil }, "log"); err != nil {
			t.Fatalf("Stream should be permitted when ReadOnlyAtOp == true: %v", err)
		}

		// Explicit --at-op on Write must also be rejected locally without spawning.
		rWritable := &jj.ExecRunner{
			Bin:      fakeBin,
			Repo:     t.TempDir(),
			ExtraEnv: []string{"FAKE_JJ_MODE=dump-args", "FAKE_JJ_MARKER=" + marker},
		}
		if err := os.Remove(marker); err != nil {
			t.Fatalf("remove marker: %v", err)
		}
		_, err = rWritable.Write(t.Context(), "--at-op=@-", "describe", "-m", "sneaky")
		if !errors.As(err, &cliErr) || cliErr.Kind != jj.ErrReadOnlyAtOp {
			t.Fatalf("expected ErrReadOnlyAtOp for --at-op in Write, got %v", err)
		}
		if _, statErr := os.Stat(marker); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("expected no subprocess spawned for --at-op Write")
		}

		// WriteStdin must also be blocked without spawning.
		_, err = r.WriteStdin(t.Context(), []byte("hello"), "describe", "-r", "@", "--stdin")
		if !errors.As(err, &cliErr) || cliErr.Kind != jj.ErrReadOnlyAtOp {
			t.Fatalf("expected ErrReadOnlyAtOp for WriteStdin when ReadOnlyAtOp=true, got %v", err)
		}
		if _, statErr := os.Stat(marker); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("expected no subprocess spawned for ReadOnlyAtOp WriteStdin")
		}
	})

	t.Run("write_stdin_passes_exact_bytes", func(t *testing.T) {
		r := &jj.ExecRunner{
			Bin:      fakeBin,
			Repo:     t.TempDir(),
			ExtraEnv: []string{"FAKE_JJ_MODE=read-stdin"},
		}
		var sw jj.StdinWriter = r
		input := []byte("Line 1\nJJ: literal trailer\nLast line")
		res, err := sw.WriteStdin(t.Context(), input, "describe", "-r", "@", "--stdin")
		if err != nil {
			t.Fatalf("WriteStdin failed: %v", err)
		}
		got := strings.ReplaceAll(strings.TrimSuffix(string(res.Stdout), "\r\n"), "\r\n", "\n")
		got = strings.TrimSuffix(got, "\n")
		if got != string(input) {
			t.Fatalf("WriteStdin echoed %q, want %q", got, string(input))
		}
	})

	t.Run("stream_incremental_and_ctx_cancel", func(t *testing.T) {
		r := &jj.ExecRunner{
			Bin:      fakeBin,
			Repo:     t.TempDir(),
			ExtraEnv: []string{"FAKE_JJ_MODE=stream-and-wait"},
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		start := time.Now()
		var gotLines []string
		_, err := r.Stream(ctx, func(line []byte) error {
			gotLines = append(gotLines, string(line))
			if len(gotLines) == 2 {
				cancel()
			}
			return nil
		}, "log")
		elapsed := time.Since(start)

		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if elapsed >= 2*time.Second {
			t.Fatalf("Stream took %v to stop after cancel; expected immediate cancellation", elapsed)
		}
		if !reflect.DeepEqual(gotLines, []string{"line-1", "line-2"}) {
			t.Fatalf("streamed lines = %#v, want [line-1 line-2]", gotLines)
		}
	})

	t.Run("stream_long_lines_and_callback_error", func(t *testing.T) {
		rLong := &jj.ExecRunner{
			Bin:      fakeBin,
			Repo:     t.TempDir(),
			ExtraEnv: []string{"FAKE_JJ_MODE=stream-long-line"},
		}
		var lines []string
		if _, err := rLong.Stream(t.Context(), func(line []byte) error {
			lines = append(lines, string(line))
			return nil
		}, "log"); err != nil {
			t.Fatalf("Stream long line failed: %v", err)
		}
		if len(lines) != 2 || len(lines[0]) != 128*1024 || lines[1] != "tail-no-newline" {
			t.Fatalf("unexpected long-line stream result: len=%d firstLen=%d second=%q", len(lines), len(lines[0]), lines[1])
		}

		// Callback error must also abort the waiting child promptly.
		stopErr := errors.New("stop stream")
		rStop := &jj.ExecRunner{
			Bin:      fakeBin,
			Repo:     t.TempDir(),
			ExtraEnv: []string{"FAKE_JJ_MODE=stream-and-wait"},
		}
		start := time.Now()
		_, err := rStop.Stream(t.Context(), func(line []byte) error {
			return stopErr
		}, "log")
		if !errors.Is(err, stopErr) {
			t.Fatalf("expected %v, got %v", stopErr, err)
		}
		if time.Since(start) >= 2*time.Second {
			t.Fatalf("Stream callback error took too long to terminate child: %v", time.Since(start))
		}
	})

	t.Run("write_stream_cr_lf_stdin_env_and_readonly", func(t *testing.T) {
		rRO := &jj.ExecRunner{
			Bin:          fakeBin,
			Repo:         t.TempDir(),
			ReadOnlyAtOp: true,
		}
		var roErr *jj.CLIError
		if _, err := rRO.WriteStream(t.Context(), func([]byte) error { return nil }, nil, false, nil, "git", "fetch"); !errors.As(err, &roErr) || roErr.Kind != jj.ErrReadOnlyAtOp {
			t.Fatalf("expected ErrReadOnlyAtOp for WriteStream with ReadOnlyAtOp=true, got %v", err)
		}

		r := &jj.ExecRunner{
			Bin:      fakeBin,
			Repo:     t.TempDir(),
			ExtraEnv: []string{"FAKE_JJ_MODE=write-stream-cr-lf"},
		}
		var chunks []string
		res, err := r.WriteStream(t.Context(), func(line []byte) error {
			chunks = append(chunks, string(line))
			return nil
		}, []byte("stdin-payload"), true, []string{"JJ_TEST_ENV=streamed"}, "git", "push")
		if err != nil {
			t.Fatalf("WriteStream failed: %v", err)
		}
		wantChunks := []string{"Receiving: 10%", "Receiving: 50%", "Done!", "TailNoNL"}
		if !reflect.DeepEqual(chunks, wantChunks) {
			t.Fatalf("WriteStream stderr chunks = %#v, want %#v", chunks, wantChunks)
		}
		if string(res.Stdout) != "stdin-payload|ENV=streamed" {
			t.Fatalf("WriteStream stdout = %q, want %q", string(res.Stdout), "stdin-payload|ENV=streamed")
		}
		if string(res.Stderr) != "Receiving: 10%\rReceiving: 50%\r\nDone!\nTailNoNL" {
			t.Fatalf("WriteStream preserved Result.Stderr mismatch: %q", string(res.Stderr))
		}

		if _, err := r.WriteStream(t.Context(), nil, nil, false, nil, "--at-op=@-", "git", "push"); !errors.As(err, &roErr) || roErr.Kind != jj.ErrReadOnlyAtOp {
			t.Fatalf("expected ErrReadOnlyAtOp for --at-op in WriteStream, got %v", err)
		}
	})

	t.Run("write_stream_cancel_stops_promptly", func(t *testing.T) {
		r := &jj.ExecRunner{
			Bin:      fakeBin,
			Repo:     t.TempDir(),
			ExtraEnv: []string{"FAKE_JJ_MODE=write-stream-and-wait"},
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		start := time.Now()
		var got []string
		_, err := r.WriteStream(ctx, func(line []byte) error {
			got = append(got, string(line))
			if len(got) == 2 {
				cancel()
			}
			return nil
		}, nil, false, nil, "git", "fetch")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if elapsed := time.Since(start); elapsed >= 2*time.Second {
			t.Fatalf("WriteStream cancel took %v (want < 2s)", elapsed)
		}
		if !reflect.DeepEqual(got, []string{"step-1", "step-2"}) {
			t.Fatalf("WriteStream lines = %#v, want [step-1 step-2]", got)
		}
	})

	t.Run("cancel_kills_process_group_and_grandchild", func(t *testing.T) {
		tmp := t.TempDir()
		pidFile := filepath.Join(tmp, "grandchild.pid")

		binToRun := fakeBin
		extraEnv := []string{
			"FAKE_JJ_MODE=spawn-grandchild",
			"FAKE_JJ_PIDFILE=" + pidFile,
		}
		if runtime.GOOS != "windows" {
			// On Unix, explicitly exercise a POSIX wrapper shell script spawning `sleep 30 &` as grandchild.
			wrapper := filepath.Join(tmp, "wrapper-jj.sh")
			script := fmt.Sprintf("#!/bin/sh\nsleep 30 &\npid=$!\nprintf '%%s' \"$pid\" > %s\nmv %s %s\nwait\n",
				shellQuote(pidFile+".tmp"), shellQuote(pidFile+".tmp"), shellQuote(pidFile))
			if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
				t.Fatalf("write wrapper script: %v", err)
			}
			binToRun = wrapper
			extraEnv = nil
		}

		r := &jj.ExecRunner{
			Bin:      binToRun,
			Repo:     tmp,
			ExtraEnv: extraEnv,
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		type readOut struct {
			res jj.Result
			err error
		}
		done := make(chan readOut, 1)
		go func() {
			res, err := r.Read(ctx, "log")
			done <- readOut{res: res, err: err}
		}()

		grandPID := waitForPIDFile(t, pidFile, 5*time.Second)
		if !isPIDAlive(grandPID) {
			t.Fatalf("expected grandchild PID %d to be alive before cancel", grandPID)
		}

		cancelStart := time.Now()
		cancel()

		select {
		case out := <-done:
			if !errors.Is(out.err, context.Canceled) {
				t.Fatalf("expected context.Canceled, got %v", out.err)
			}
			if elapsed := time.Since(cancelStart); elapsed >= time.Second {
				t.Fatalf("Read took %v after cancel (want < 1s)", elapsed)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("Read hung after ctx cancel")
		}

		waitForPIDExit(t, grandPID, time.Second)
	})

	if runtime.GOOS != "windows" {
		t.Run("cancel_escalates_sigterm_to_sigkill_after_grace", func(t *testing.T) {
			r := &jj.ExecRunner{
				Bin:      fakeBin,
				Repo:     t.TempDir(),
				ExtraEnv: []string{"FAKE_JJ_MODE=ignore-sigterm-wait"},
			}
			ctx, cancel := context.WithTimeout(t.Context(), 80*time.Millisecond)
			defer cancel()

			start := time.Now()
			_, err := r.Read(ctx, "log")
			elapsed := time.Since(start)
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("expected context.DeadlineExceeded, got %v", err)
			}
			if elapsed >= time.Second {
				t.Fatalf("SIGKILL escalation took %v (want < 1s)", elapsed)
			}
		})
	}

	t.Run("nonzero_exit_returns_classified_cli_error", func(t *testing.T) {
		wantStderr := "Error: The working copy is stale\n"
		var recorded jj.Invocation
		r := &jj.ExecRunner{
			Bin:  fakeBin,
			Repo: t.TempDir(),
			ExtraEnv: []string{
				"FAKE_JJ_MODE=fail-stderr",
				"FAKE_JJ_STDERR=" + wantStderr,
				"FAKE_JJ_EXIT_CODE=3",
			},
			OnRecord: func(inv jj.Invocation) {
				recorded = inv
			},
		}

		res, err := r.Read(t.Context(), "status")
		if err == nil {
			t.Fatal("expected error for non-zero exit")
		}
		var cliErr *jj.CLIError
		if !errors.As(err, &cliErr) {
			t.Fatalf("expected *jj.CLIError, got %T: %v", err, err)
		}
		if cliErr.Kind != jj.ErrStaleWorkingCopy {
			t.Fatalf("CLIError.Kind = %v, want ErrStaleWorkingCopy", cliErr.Kind)
		}
		if cliErr.ExitCode != 3 {
			t.Fatalf("CLIError.ExitCode = %d, want 3", cliErr.ExitCode)
		}
		if string(res.Stderr) != wantStderr {
			t.Fatalf("Result.Stderr = %q, want %q", string(res.Stderr), wantStderr)
		}
		if recorded.ExitCode != 3 || recorded.Stderr != wantStderr {
			t.Fatalf("OnRecord mismatch: %#v", recorded)
		}
	})
}

func TestRunner_RealJJ(t *testing.T) {
	jjBin, err := exec.LookPath("jj")
	if err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatalf("jj binary required on PATH in CI: %v", err)
		}
		t.Skipf("jj binary not found on PATH: %v", err)
	}
	gitBin, err := exec.LookPath("git")
	if err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatalf("git binary required on PATH in CI: %v", err)
		}
		t.Skipf("git binary not found on PATH: %v", err)
	}

	tmp := shortTempDir(t)
	homeDir := filepath.Join(tmp, "home")
	xdgDir := filepath.Join(tmp, "xdg")
	cfgFile := filepath.Join(tmp, "jj-config.toml")
	repoDir := filepath.Join(tmp, "repo")
	remoteDir := filepath.Join(tmp, "remote.git")
	mustMkdirAll(t, homeDir)
	mustMkdirAll(t, xdgDir)
	mustWriteFile(t, cfgFile, "user.name = \"Test User\"\nuser.email = \"test@example.com\"\n")

	t.Setenv("HOME", homeDir)
	t.Setenv("XDG_CONFIG_HOME", xdgDir)
	t.Setenv("JJ_CONFIG", cfgFile)

	if out, err := exec.CommandContext(t.Context(), jjBin, "git", "init", repoDir).CombinedOutput(); err != nil {
		t.Fatalf("jj git init failed: %v\n%s", err, out)
	}
	if out, err := exec.CommandContext(t.Context(), gitBin, "init", "--bare", remoteDir).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare failed: %v\n%s", err, out)
	}

	r := &jj.ExecRunner{
		Bin:    jjBin,
		Repo:   repoDir,
		GitBin: gitBin,
	}

	if _, err := r.Write(t.Context(), "git", "remote", "add", "origin", remoteDir); err != nil {
		t.Fatalf("git remote add: %v", err)
	}
	mustWriteFile(t, filepath.Join(repoDir, "hello.txt"), "hello\n")
	if _, err := r.Write(t.Context(), "describe", "-m", "initial commit"); err != nil {
		t.Fatalf("describe: %v", err)
	}
	if _, err := r.Write(t.Context(), "bookmark", "create", "main", "-r", "@"); err != nil {
		t.Fatalf("bookmark create: %v", err)
	}

	// Verify exit-0 stderr capture on real `jj git push --dry-run`.
	dryRes, err := r.Write(t.Context(), "git", "push", "--bookmark", "main", "--dry-run")
	if err != nil {
		t.Fatalf("git push --dry-run failed: %v", err)
	}
	if !strings.Contains(string(dryRes.Stderr), "Dry-run requested, not pushing.") {
		t.Fatalf("expected dry-run message on Result.Stderr, got stdout=%q stderr=%q", string(dryRes.Stdout), string(dryRes.Stderr))
	}

	// Verify Read + Stream work and ClassifyError catches ErrImmutable on root().
	var streamed int
	if _, err := r.Stream(t.Context(), func(line []byte) error {
		if len(bytes.TrimSpace(line)) > 0 {
			streamed++
		}
		return nil
	}, "log", "--no-graph", "-T", `commit_id ++ "\n"`); err != nil {
		t.Fatalf("Stream log failed: %v", err)
	}
	if streamed < 2 {
		t.Fatalf("expected >= 2 streamed commits, got %d", streamed)
	}

	_, err = r.Write(t.Context(), "abandon", "root()")
	var cliErr *jj.CLIError
	if !errors.As(err, &cliErr) || cliErr.Kind != jj.ErrImmutable {
		t.Fatalf("expected ErrImmutable abandoning root(), got %v", err)
	}

	// Verify WarnSnapshotRefusedSize on exit 0 stderr.
	bigData := make([]byte, 2048)
	if err := os.WriteFile(filepath.Join(repoDir, "big.bin"), bigData, 0o600); err != nil {
		t.Fatalf("write big.bin: %v", err)
	}
	snapRes, err := r.Write(t.Context(), "status", "--config", "snapshot.max-new-file-size=512")
	if err != nil {
		t.Fatalf("status with max-new-file-size failed: %v", err)
	}
	warnings := jj.ClassifyWarnings(string(snapRes.Stderr))
	if !reflect.DeepEqual(warnings, []jj.WarningKind{jj.WarnSnapshotRefusedSize}) {
		t.Fatalf("expected [WarnSnapshotRefusedSize], got %v (stderr: %q)", warnings, string(snapRes.Stderr))
	}
}
