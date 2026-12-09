package jj

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Result holds the captured output and execution metadata of a Runner call.
type Result struct {
	Stdout   []byte
	Stderr   []byte
	Command  string
	Duration time.Duration
}

// Invocation records a single executed jj CLI invocation for diagnostics and command logs.
type Invocation struct {
	Timestamp time.Time
	Args      []string
	Duration  time.Duration
	ExitCode  int
	Stderr    string
}

// StreamFunc receives a single stdout line (without trailing CR/LF) during Runner.Stream.
type StreamFunc func(line []byte) error

// Runner executes read, write, and streaming Jujutsu CLI operations.
type Runner interface {
	Read(ctx context.Context, args ...string) (Result, error)
	Write(ctx context.Context, args ...string) (Result, error)
	Stream(ctx context.Context, fn StreamFunc, args ...string) (Result, error)
}

// StdinWriter is implemented by runners that supply stdin bytes to write commands.
type StdinWriter interface {
	WriteStdin(ctx context.Context, stdin []byte, args ...string) (Result, error)
}

// EnvWriter is implemented by runners that supply per-command environment
// overrides (and optional stdin) to write commands without mutating os.Environ.
type EnvWriter interface {
	WriteEnv(ctx context.Context, stdin []byte, hasStdin bool, extraEnv []string, args ...string) (Result, error)
}

// StreamWriter executes mutating commands while streaming stderr lines split on \r and \n.
type StreamWriter interface {
	WriteStream(ctx context.Context, onStderr StreamFunc, stdin []byte, hasStdin bool, extraEnv []string, args ...string) (Result, error)
}

var _ StreamWriter = (*ExecRunner)(nil)

// ExecRunner executes jj subprocesses with per-invocation TOML safety overrides,
// process-group/job-object cancellation, and exit-0 stderr capture.
type ExecRunner struct {
	Bin          string
	Repo         string
	GitBin       string
	ExtraEnv     []string
	ReadOnlyAtOp bool
	OnRecord     func(Invocation)
}

var (
	_ Runner      = (*ExecRunner)(nil)
	_ StdinWriter = (*ExecRunner)(nil)
	_ EnvWriter   = (*ExecRunner)(nil)
)

// Read executes a read-only jj command with --ignore-working-copy and forced safety overrides.
func (r *ExecRunner) Read(ctx context.Context, args ...string) (Result, error) {
	return r.runBuffered(ctx, true, nil, false, nil, args...)
}

// Write executes a mutating jj command unless ReadOnlyAtOp or --at-op is active,
// in which case it fails locally with *CLIError{Kind: ErrReadOnlyAtOp} without spawning.
func (r *ExecRunner) Write(ctx context.Context, args ...string) (Result, error) {
	return r.writeWithStdinAndEnv(ctx, nil, false, nil, args...)
}

// WriteStdin executes a mutating jj command feeding stdin unless ReadOnlyAtOp
// or --at-op is active, in which case it fails locally with *CLIError{Kind: ErrReadOnlyAtOp}.
func (r *ExecRunner) WriteStdin(ctx context.Context, stdin []byte, args ...string) (Result, error) {
	return r.writeWithStdinAndEnv(ctx, stdin, true, nil, args...)
}

// WriteEnv executes a mutating jj command with per-call extraEnv and optional stdin.
func (r *ExecRunner) WriteEnv(ctx context.Context, stdin []byte, hasStdin bool, extraEnv []string, args ...string) (Result, error) {
	return r.writeWithStdinAndEnv(ctx, stdin, hasStdin, extraEnv, args...)
}

func (r *ExecRunner) writeWithStdinAndEnv(ctx context.Context, stdin []byte, hasStdin bool, extraEnv []string, args ...string) (Result, error) {
	if r == nil {
		return Result{}, errors.New("jj: nil ExecRunner")
	}
	if r.ReadOnlyAtOp || hasAtOpFlag(args) {
		return Result{}, &CLIError{
			Kind:     ErrReadOnlyAtOp,
			Args:     copyStrings(args),
			ExitCode: -1,
			Stderr:   "write operations are disabled in read-only --at-op mode",
		}
	}
	return r.runBuffered(ctx, false, stdin, hasStdin, extraEnv, args...)
}

// Stream executes a read-only jj command and delivers stdout lines incrementally to fn.
func (r *ExecRunner) Stream(ctx context.Context, fn StreamFunc, args ...string) (Result, error) {
	if r == nil {
		return Result{}, errors.New("jj: nil ExecRunner")
	}
	if strings.TrimSpace(r.Bin) == "" {
		return Result{}, errors.New("jj binary path is empty")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	fullArgs := r.buildArgs(true, args)
	cmdStr := formatCommand(r.Bin, fullArgs)
	cmd := exec.Command(r.Bin, fullArgs...)
	prepareCmd(cmd)
	if strings.TrimSpace(r.Repo) != "" {
		if info, statErr := os.Stat(r.Repo); statErr == nil && info.IsDir() {
			cmd.Dir = r.Repo
		}
	}
	if len(r.ExtraEnv) > 0 {
		cmd.Env = mergeEnv(os.Environ(), r.ExtraEnv)
	}

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return Result{Command: cmdStr}, fmt.Errorf("create stdout pipe for %s: %w", r.Bin, err)
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf

	startTime := time.Now()
	if err := cmd.Start(); err != nil {
		dur := time.Since(startTime)
		r.record(startTime, fullArgs, dur, -1, err.Error())
		return Result{Command: cmdStr, Duration: dur}, fmt.Errorf("start %s: %w", r.Bin, err)
	}

	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()

	ctrl := attachProcess(cmd)
	watchDone := startCancelWatcher(runCtx, ctrl)

	var cbErr error
	reader := bufio.NewReader(stdoutPipe)
	for {
		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := trimLineEnding(line)
			if runCtx.Err() == nil && fn != nil {
				if err := fn(trimmed); err != nil {
					cbErr = err
					cancelRun()
					break
				}
			}
		}
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) && runCtx.Err() == nil && cbErr == nil {
				cbErr = readErr
				cancelRun()
			}
			break
		}
		if runCtx.Err() != nil {
			break
		}
	}

	// Drain pipe before Wait per os/exec StdoutPipe contract.
	if cbErr != nil || ctx.Err() != nil {
		_, _ = io.Copy(io.Discard, reader)
	}

	waitErr := cmd.Wait()
	ctrl.markDone()
	<-watchDone

	dur := time.Since(startTime)
	stderrBytes := stderrBuf.Bytes()
	res := Result{
		Stderr:   stderrBytes,
		Command:  cmdStr,
		Duration: dur,
	}

	exitCode := exitCodeFromWait(waitErr)
	r.record(startTime, fullArgs, dur, exitCode, string(stderrBytes))

	if ctxErr := ctx.Err(); ctxErr != nil {
		return res, ctxErr
	}
	if cbErr != nil {
		return res, cbErr
	}
	if waitErr != nil {
		return res, ClassifyError(fullArgs, exitCode, string(stderrBytes))
	}
	return res, nil
}

func (r *ExecRunner) runBuffered(ctx context.Context, ignoreWorkingCopy bool, stdin []byte, hasStdin bool, extraEnv []string, args ...string) (Result, error) {
	if r == nil {
		return Result{}, errors.New("jj: nil ExecRunner")
	}
	if strings.TrimSpace(r.Bin) == "" {
		return Result{}, errors.New("jj binary path is empty")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	fullArgs := r.buildArgs(ignoreWorkingCopy, args)
	cmdStr := formatCommand(r.Bin, fullArgs)
	cmd := exec.Command(r.Bin, fullArgs...)
	prepareCmd(cmd)
	if strings.TrimSpace(r.Repo) != "" {
		if info, statErr := os.Stat(r.Repo); statErr == nil && info.IsDir() {
			cmd.Dir = r.Repo
		}
	}
	if len(r.ExtraEnv) > 0 || len(extraEnv) > 0 {
		env := os.Environ()
		if len(r.ExtraEnv) > 0 {
			env = mergeEnv(env, r.ExtraEnv)
		}
		if len(extraEnv) > 0 {
			env = mergeEnv(env, extraEnv)
		}
		cmd.Env = env
	}
	if hasStdin {
		cmd.Stdin = bytes.NewReader(stdin)
	}

	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf

	startTime := time.Now()
	if err := cmd.Start(); err != nil {
		dur := time.Since(startTime)
		r.record(startTime, fullArgs, dur, -1, err.Error())
		return Result{Command: cmdStr, Duration: dur}, fmt.Errorf("start %s: %w", r.Bin, err)
	}

	ctrl := attachProcess(cmd)
	watchDone := startCancelWatcher(ctx, ctrl)

	waitErr := cmd.Wait()
	ctrl.markDone()
	<-watchDone

	dur := time.Since(startTime)
	stdoutBytes := stdoutBuf.Bytes()
	stderrBytes := stderrBuf.Bytes()
	res := Result{
		Stdout:   stdoutBytes,
		Stderr:   stderrBytes,
		Command:  cmdStr,
		Duration: dur,
	}

	exitCode := exitCodeFromWait(waitErr)
	r.record(startTime, fullArgs, dur, exitCode, string(stderrBytes))

	if ctxErr := ctx.Err(); ctxErr != nil {
		return res, ctxErr
	}
	if waitErr != nil {
		return res, ClassifyError(fullArgs, exitCode, string(stderrBytes))
	}
	return res, nil
}

// WriteStream executes a mutating jj command with optional stdin and extraEnv,
// streaming stderr chunks delimited by '\r' or '\n' (treating "\r\n" as one break).
func (r *ExecRunner) WriteStream(ctx context.Context, onStderr StreamFunc, stdin []byte, hasStdin bool, extraEnv []string, args ...string) (Result, error) {
	if r == nil {
		return Result{}, errors.New("jj: nil ExecRunner")
	}
	if strings.TrimSpace(r.Bin) == "" {
		return Result{}, errors.New("jj binary path is empty")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if r.ReadOnlyAtOp || hasAtOpFlag(args) {
		return Result{}, &CLIError{
			Kind:     ErrReadOnlyAtOp,
			Args:     copyStrings(args),
			ExitCode: -1,
			Stderr:   "write operations are disabled in read-only --at-op mode",
		}
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	fullArgs := r.buildArgs(false, args)
	cmdStr := formatCommand(r.Bin, fullArgs)
	cmd := exec.Command(r.Bin, fullArgs...)
	prepareCmd(cmd)
	if strings.TrimSpace(r.Repo) != "" {
		if info, statErr := os.Stat(r.Repo); statErr == nil && info.IsDir() {
			cmd.Dir = r.Repo
		}
	}
	if len(r.ExtraEnv) > 0 || len(extraEnv) > 0 {
		env := os.Environ()
		if len(r.ExtraEnv) > 0 {
			env = mergeEnv(env, r.ExtraEnv)
		}
		if len(extraEnv) > 0 {
			env = mergeEnv(env, extraEnv)
		}
		cmd.Env = env
	}
	if hasStdin {
		cmd.Stdin = bytes.NewReader(stdin)
	}

	var stdoutBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf

	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return Result{Command: cmdStr}, fmt.Errorf("stderr pipe: %w", err)
	}

	startTime := time.Now()
	if err := cmd.Start(); err != nil {
		dur := time.Since(startTime)
		r.record(startTime, fullArgs, dur, -1, err.Error())
		return Result{Command: cmdStr, Duration: dur}, fmt.Errorf("start %s: %w", r.Bin, err)
	}

	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()

	ctrl := attachProcess(cmd)
	watchDone := startCancelWatcher(runCtx, ctrl)

	stderrBytes, cbErr := streamStderrChunked(stderrPipe, runCtx, cancelRun, onStderr)

	// Drain pipe before Wait per os/exec StdoutPipe/StderrPipe contract.
	if cbErr != nil || ctx.Err() != nil {
		_, _ = io.Copy(io.Discard, stderrPipe)
	}

	waitErr := cmd.Wait()
	ctrl.markDone()
	<-watchDone

	dur := time.Since(startTime)
	stdoutBytes := stdoutBuf.Bytes()
	res := Result{
		Stdout:   stdoutBytes,
		Stderr:   stderrBytes,
		Command:  cmdStr,
		Duration: dur,
	}

	exitCode := exitCodeFromWait(waitErr)
	r.record(startTime, fullArgs, dur, exitCode, string(stderrBytes))

	if ctxErr := ctx.Err(); ctxErr != nil {
		return res, ctxErr
	}
	if cbErr != nil {
		return res, cbErr
	}
	if waitErr != nil {
		return res, ClassifyError(fullArgs, exitCode, string(stderrBytes))
	}
	return res, nil
}

func streamStderrChunked(
	r io.Reader,
	runCtx context.Context,
	cancelRun context.CancelFunc,
	onStderr StreamFunc,
) ([]byte, error) {
	var (
		stderrBuf bytes.Buffer
		pending   []byte
		lastWasCR bool
		cbErr     error
		buf       = make([]byte, 4096)
	)
	emit := func(chunk []byte) bool {
		if runCtx.Err() != nil || onStderr == nil {
			return runCtx.Err() == nil
		}
		if err := onStderr(bytes.Clone(chunk)); err != nil {
			cbErr = err
			cancelRun()
			return false
		}
		return true
	}

	for {
		n, readErr := r.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			_, _ = stderrBuf.Write(chunk)
		byteLoop:
			for _, b := range chunk {
				switch b {
				case '\r':
					if !emit(pending) {
						break byteLoop
					}
					pending = pending[:0]
					lastWasCR = true
				case '\n':
					if lastWasCR {
						lastWasCR = false
						continue
					}
					if !emit(pending) {
						break byteLoop
					}
					pending = pending[:0]
				default:
					lastWasCR = false
					pending = append(pending, b)
				}
			}
		}
		if cbErr != nil || runCtx.Err() != nil {
			break
		}
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) {
				cbErr = readErr
				cancelRun()
			}
			break
		}
	}
	if cbErr == nil && runCtx.Err() == nil && len(pending) > 0 {
		_ = emit(pending)
	}
	return stderrBuf.Bytes(), cbErr
}

func startCancelWatcher(ctx context.Context, ctrl *procController) <-chan struct{} {
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		select {
		case <-ctx.Done():
			ctrl.terminate()
		case <-ctrl.doneCh:
		}
	}()
	return watchDone
}

func (r *ExecRunner) buildArgs(ignoreWorkingCopy bool, args []string) []string {
	gitBin := strings.TrimSpace(r.GitBin)
	if gitBin == "" {
		gitBin = "git"
	}

	out := make([]string, 0, 17+len(args))
	if ignoreWorkingCopy {
		out = append(out, "--ignore-working-copy")
	}
	out = append(out, "--color=never", "--no-pager")
	if strings.TrimSpace(r.Repo) != "" {
		out = append(out, "-R", r.Repo)
	}
	out = append(out, ConfigKV("ui.log-word-wrap", "false")...)
	out = append(out, ConfigStringArgs("ui.paginate", "never")...)
	out = append(out, ConfigStringArgs("ui.graph.style", "curved")...)
	out = append(out, ConfigStringArgs("fsmonitor.backend", "none")...)
	out = append(out, ConfigStringArgs("ui.diff-formatter", ":git")...)
	out = append(out, ConfigStringArgs("git.executable-path", gitBin)...)
	out = append(out, args...)
	return out
}

func (r *ExecRunner) record(ts time.Time, args []string, dur time.Duration, code int, stderr string) {
	if r.OnRecord == nil {
		return
	}
	r.OnRecord(Invocation{
		Timestamp: ts,
		Args:      copyStrings(args),
		Duration:  dur,
		ExitCode:  code,
		Stderr:    stderr,
	})
}

func exitCodeFromWait(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return -1
}

func hasAtOpFlag(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "--at-op" || a == "--at-operation" ||
			strings.HasPrefix(a, "--at-op=") || strings.HasPrefix(a, "--at-operation=") {
			return true
		}
	}
	return false
}

func trimLineEnding(line []byte) []byte {
	line = bytes.TrimSuffix(line, []byte("\n"))
	return bytes.TrimSuffix(line, []byte("\r"))
}

func copyStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func formatCommand(bin string, args []string) string {
	var b strings.Builder
	b.WriteString(quoteCommandToken(bin))
	for _, a := range args {
		b.WriteByte(' ')
		b.WriteString(quoteCommandToken(a))
	}
	return b.String()
}

func quoteCommandToken(s string) string {
	if s == "" || strings.ContainsAny(s, " \t\n\r\"'\\") {
		return strconv.Quote(s)
	}
	return s
}

func mergeEnv(base, extra []string) []string {
	index := make(map[string]int, len(base)+len(extra))
	out := make([]string, 0, len(base)+len(extra))

	add := func(entry string) {
		k, _, ok := strings.Cut(entry, "=")
		if !ok || k == "" {
			return
		}
		normKey := k
		if runtime.GOOS == "windows" {
			normKey = strings.ToUpper(k)
		}
		if pos, exists := index[normKey]; exists {
			out[pos] = entry
			return
		}
		index[normKey] = len(out)
		out = append(out, entry)
	}

	for _, e := range base {
		add(e)
	}
	for _, e := range extra {
		add(e)
	}
	return out
}
