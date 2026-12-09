// Package fakejj provides a scripted in-memory implementation of jj.Runner
// for fast, deterministic unit tests without spawning subprocesses or importing MyGo.
package fakejj

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

// ScriptedResult pairs a jj.Result with an optional error for queued responses.
type ScriptedResult struct {
	Result jj.Result
	Err    error
}

// Runner is a thread-safe, in-memory jj.Runner that records every invocation's
// arguments in Calls (and stdin in CallStdins) and returns queued or handler-supplied results.
type Runner struct {
	mu sync.Mutex

	// Calls records the raw argument slice of every Read, Write, WriteStdin, and Stream call in order.
	Calls [][]string
	// CallStdins records the stdin slice passed for each entry in Calls (nil when no stdin was supplied).
	CallStdins [][]byte

	// ReadOnlyAtOp mirrors ExecRunner.ReadOnlyAtOp by rejecting Write calls with ErrReadOnlyAtOp.
	ReadOnlyAtOp bool

	// OnRead handles Read calls when no queued Read result is available.
	OnRead func(ctx context.Context, args ...string) (jj.Result, error)
	// OnWrite handles Write calls when no queued Write result is available.
	OnWrite func(ctx context.Context, args ...string) (jj.Result, error)
	// OnWriteStdin handles WriteStdin calls when no queued WriteStdin result is available.
	OnWriteStdin func(ctx context.Context, stdin []byte, args ...string) (jj.Result, error)
	// OnStream handles Stream calls when no queued Stream result is available.
	OnStream func(ctx context.Context, fn jj.StreamFunc, args ...string) (jj.Result, error)
	// OnWriteStream handles WriteStream calls when no queued WriteStream result is available.
	OnWriteStream func(ctx context.Context, onStderr jj.StreamFunc, stdin []byte, hasStdin bool, extraEnv []string, args ...string) (jj.Result, error)

	readQueue        []ScriptedResult
	writeQueue       []ScriptedResult
	writeStdinQueue  []ScriptedResult
	streamQueue      []ScriptedResult
	writeStreamQueue []ScriptedResult
}

var (
	_ jj.Runner       = (*Runner)(nil)
	_ jj.StdinWriter  = (*Runner)(nil)
	_ jj.StreamWriter = (*Runner)(nil)
)

// IsReadOnlyAtOp reports whether ReadOnlyAtOp is enabled on this fake runner.
func (r *Runner) IsReadOnlyAtOp() bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	ro := r.ReadOnlyAtOp
	r.mu.Unlock()
	return ro
}

// QueueRead enqueues a scripted response for the next Read call.
func (r *Runner) QueueRead(res jj.Result, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.readQueue = append(r.readQueue, ScriptedResult{Result: res, Err: err})
}

// QueueWrite enqueues a scripted response for the next Write call.
func (r *Runner) QueueWrite(res jj.Result, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.writeQueue = append(r.writeQueue, ScriptedResult{Result: res, Err: err})
}

// QueueWriteStdin enqueues a scripted response for the next WriteStdin call.
func (r *Runner) QueueWriteStdin(res jj.Result, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.writeStdinQueue = append(r.writeStdinQueue, ScriptedResult{Result: res, Err: err})
}

// QueueStream enqueues a scripted response for the next Stream call.
// Result.Stdout is split on LF/CRLF into lines delivered incrementally to StreamFunc.
func (r *Runner) QueueStream(res jj.Result, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.streamQueue = append(r.streamQueue, ScriptedResult{Result: res, Err: err})
}

// RecordedCalls returns a thread-safe deep copy of Calls.
func (r *Runner) RecordedCalls() [][]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([][]string, len(r.Calls))
	for i, c := range r.Calls {
		out[i] = copyArgs(c)
	}
	return out
}

// RecordedCallStdins returns a thread-safe deep copy of CallStdins aligned with RecordedCalls.
func (r *Runner) RecordedCallStdins() [][]byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([][]byte, len(r.CallStdins))
	for i, b := range r.CallStdins {
		out[i] = bytes.Clone(b)
	}
	return out
}

// Read records args and returns the next queued Read result or invokes OnRead.
func (r *Runner) Read(ctx context.Context, args ...string) (jj.Result, error) {
	if r == nil {
		return jj.Result{}, errors.New("fakejj: nil Runner")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	r.mu.Lock()
	r.Calls = append(r.Calls, copyArgs(args))
	r.CallStdins = append(r.CallStdins, nil)
	var scripted *ScriptedResult
	if len(r.readQueue) > 0 {
		s := r.readQueue[0]
		r.readQueue = r.readQueue[1:]
		scripted = &s
	}
	handler := r.OnRead
	r.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return jj.Result{}, err
	}
	if scripted != nil {
		return scripted.Result, scripted.Err
	}
	if handler != nil {
		return handler(ctx, args...)
	}
	return jj.Result{}, fmt.Errorf("fakejj: unscripted Read(%v)", args)
}

// Write records args, enforces ReadOnlyAtOp / --at-op guards, and returns the
// next queued Write result or invokes OnWrite.
func (r *Runner) Write(ctx context.Context, args ...string) (jj.Result, error) {
	if r == nil {
		return jj.Result{}, errors.New("fakejj: nil Runner")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	r.mu.Lock()
	r.Calls = append(r.Calls, copyArgs(args))
	r.CallStdins = append(r.CallStdins, nil)
	readOnly := r.ReadOnlyAtOp
	var scripted *ScriptedResult
	if !readOnly && !hasAtOpFlag(args) && len(r.writeQueue) > 0 {
		s := r.writeQueue[0]
		r.writeQueue = r.writeQueue[1:]
		scripted = &s
	}
	handler := r.OnWrite
	r.mu.Unlock()

	if readOnly || hasAtOpFlag(args) {
		return jj.Result{}, &jj.CLIError{
			Kind:     jj.ErrReadOnlyAtOp,
			Args:     copyArgs(args),
			ExitCode: -1,
			Stderr:   "write operations are disabled in read-only --at-op mode",
		}
	}
	if err := ctx.Err(); err != nil {
		return jj.Result{}, err
	}
	if scripted != nil {
		return scripted.Result, scripted.Err
	}
	if handler != nil {
		return handler(ctx, args...)
	}
	return jj.Result{}, fmt.Errorf("fakejj: unscripted Write(%v)", args)
}

// WriteStdin records args and stdin, enforces ReadOnlyAtOp / --at-op guards, and
// invokes queued/handler responses (falling back to Write handlers if unset).
func (r *Runner) WriteStdin(ctx context.Context, stdin []byte, args ...string) (jj.Result, error) {
	if r == nil {
		return jj.Result{}, errors.New("fakejj: nil Runner")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	stdinCopy := bytes.Clone(stdin)
	if stdinCopy == nil {
		stdinCopy = []byte{}
	}

	r.mu.Lock()
	r.Calls = append(r.Calls, copyArgs(args))
	r.CallStdins = append(r.CallStdins, stdinCopy)
	readOnly := r.ReadOnlyAtOp
	var scripted *ScriptedResult
	if !readOnly && !hasAtOpFlag(args) {
		if len(r.writeStdinQueue) > 0 {
			s := r.writeStdinQueue[0]
			r.writeStdinQueue = r.writeStdinQueue[1:]
			scripted = &s
		} else if len(r.writeQueue) > 0 && r.OnWriteStdin == nil {
			s := r.writeQueue[0]
			r.writeQueue = r.writeQueue[1:]
			scripted = &s
		}
	}
	stdinHandler := r.OnWriteStdin
	writeHandler := r.OnWrite
	r.mu.Unlock()

	if readOnly || hasAtOpFlag(args) {
		return jj.Result{}, &jj.CLIError{
			Kind:     jj.ErrReadOnlyAtOp,
			Args:     copyArgs(args),
			ExitCode: -1,
			Stderr:   "write operations are disabled in read-only --at-op mode",
		}
	}
	if err := ctx.Err(); err != nil {
		return jj.Result{}, err
	}
	if scripted != nil {
		return scripted.Result, scripted.Err
	}
	if stdinHandler != nil {
		return stdinHandler(ctx, bytes.Clone(stdin), args...)
	}
	if writeHandler != nil {
		return writeHandler(ctx, args...)
	}
	return jj.Result{}, fmt.Errorf("fakejj: unscripted WriteStdin(%v)", args)
}

var _ jj.EnvWriter = (*Runner)(nil)

// WriteEnv records the command (via WriteStdin when hasStdin else Write), forwarding
// through the fake runner queues and handlers.
func (r *Runner) WriteEnv(ctx context.Context, stdin []byte, hasStdin bool, extraEnv []string, args ...string) (jj.Result, error) {
	_ = extraEnv
	if hasStdin {
		return r.WriteStdin(ctx, stdin, args...)
	}
	return r.Write(ctx, args...)
}

// QueueWriteStream enqueues a scripted response for the next WriteStream call.
// Result.Stderr is split on \r and \n into chunks delivered incrementally to onStderr.
func (r *Runner) QueueWriteStream(res jj.Result, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.writeStreamQueue = append(r.writeStreamQueue, ScriptedResult{Result: res, Err: err})
}

// WriteStream records args/stdin, enforces ReadOnlyAtOp / --at-op guards, streams
// Result.Stderr split on \r and \n to onStderr, and returns the scripted/handler result.
func (r *Runner) WriteStream(ctx context.Context, onStderr jj.StreamFunc, stdin []byte, hasStdin bool, extraEnv []string, args ...string) (jj.Result, error) {
	_ = extraEnv
	if r == nil {
		return jj.Result{}, errors.New("fakejj: nil Runner")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	var stdinCopy []byte
	if hasStdin {
		stdinCopy = bytes.Clone(stdin)
		if stdinCopy == nil {
			stdinCopy = []byte{}
		}
	}

	r.mu.Lock()
	r.Calls = append(r.Calls, copyArgs(args))
	r.CallStdins = append(r.CallStdins, stdinCopy)
	readOnly := r.ReadOnlyAtOp
	var scripted *ScriptedResult
	if !readOnly && !hasAtOpFlag(args) {
		if len(r.writeStreamQueue) > 0 {
			s := r.writeStreamQueue[0]
			r.writeStreamQueue = r.writeStreamQueue[1:]
			scripted = &s
		} else if hasStdin && len(r.writeStdinQueue) > 0 && r.OnWriteStream == nil {
			s := r.writeStdinQueue[0]
			r.writeStdinQueue = r.writeStdinQueue[1:]
			scripted = &s
		} else if !hasStdin && len(r.writeQueue) > 0 && r.OnWriteStream == nil {
			s := r.writeQueue[0]
			r.writeQueue = r.writeQueue[1:]
			scripted = &s
		}
	}
	streamHandler := r.OnWriteStream
	stdinHandler := r.OnWriteStdin
	writeHandler := r.OnWrite
	r.mu.Unlock()

	if readOnly || hasAtOpFlag(args) {
		return jj.Result{}, &jj.CLIError{
			Kind:     jj.ErrReadOnlyAtOp,
			Args:     copyArgs(args),
			ExitCode: -1,
			Stderr:   "write operations are disabled in read-only --at-op mode",
		}
	}
	if err := ctx.Err(); err != nil {
		return jj.Result{}, err
	}

	emitResultStderr := func(res jj.Result) error {
		if onStderr == nil || len(res.Stderr) == 0 {
			return nil
		}
		for _, line := range splitProgressLines(res.Stderr) {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := onStderr(bytes.Clone(line)); err != nil {
				return err
			}
		}
		return nil
	}

	if scripted != nil {
		if err := emitResultStderr(scripted.Result); err != nil {
			return scripted.Result, err
		}
		if err := ctx.Err(); err != nil {
			return scripted.Result, err
		}
		return scripted.Result, scripted.Err
	}
	if streamHandler != nil {
		return streamHandler(ctx, onStderr, bytes.Clone(stdin), hasStdin, copyArgs(extraEnv), args...)
	}
	if hasStdin && stdinHandler != nil {
		res, err := stdinHandler(ctx, bytes.Clone(stdin), args...)
		if emitErr := emitResultStderr(res); emitErr != nil && err == nil {
			return res, emitErr
		}
		return res, err
	}
	if writeHandler != nil {
		res, err := writeHandler(ctx, args...)
		if emitErr := emitResultStderr(res); emitErr != nil && err == nil {
			return res, emitErr
		}
		return res, err
	}
	return jj.Result{}, fmt.Errorf("fakejj: unscripted WriteStream(%v)", args)
}

func splitProgressLines(data []byte) [][]byte {
	if len(data) == 0 {
		return nil
	}
	var (
		lines     [][]byte
		pending   []byte
		lastWasCR bool
	)
	for _, b := range data {
		switch b {
		case '\r':
			lines = append(lines, append([]byte(nil), pending...))
			pending = pending[:0]
			lastWasCR = true
		case '\n':
			if lastWasCR {
				lastWasCR = false
				continue
			}
			lines = append(lines, append([]byte(nil), pending...))
			pending = pending[:0]
		default:
			lastWasCR = false
			pending = append(pending, b)
		}
	}
	if len(pending) > 0 {
		lines = append(lines, append([]byte(nil), pending...))
	}
	return lines
}

// Stream records args and streams lines from the next queued Stream result or invokes OnStream.
func (r *Runner) Stream(ctx context.Context, fn jj.StreamFunc, args ...string) (jj.Result, error) {
	if r == nil {
		return jj.Result{}, errors.New("fakejj: nil Runner")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	r.mu.Lock()
	r.Calls = append(r.Calls, copyArgs(args))
	r.CallStdins = append(r.CallStdins, nil)
	var scripted *ScriptedResult
	if len(r.streamQueue) > 0 {
		s := r.streamQueue[0]
		r.streamQueue = r.streamQueue[1:]
		scripted = &s
	}
	handler := r.OnStream
	r.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return jj.Result{}, err
	}
	if scripted != nil {
		res := jj.Result{
			Stderr:   scripted.Result.Stderr,
			Command:  scripted.Result.Command,
			Duration: scripted.Result.Duration,
		}
		lines := splitStreamLines(scripted.Result.Stdout)
		for _, line := range lines {
			if err := ctx.Err(); err != nil {
				return res, err
			}
			if fn != nil {
				if err := fn(bytes.Clone(line)); err != nil {
					return res, err
				}
			}
		}
		if err := ctx.Err(); err != nil {
			return res, err
		}
		return res, scripted.Err
	}
	if handler != nil {
		return handler(ctx, fn, args...)
	}
	return jj.Result{}, fmt.Errorf("fakejj: unscripted Stream(%v)", args)
}

func splitStreamLines(data []byte) [][]byte {
	if len(data) == 0 {
		return nil
	}
	lines := bytes.Split(data, []byte("\n"))
	if len(lines) > 0 && len(lines[len(lines)-1]) == 0 {
		lines = lines[:len(lines)-1]
	}
	for i := range lines {
		lines[i] = bytes.TrimSuffix(lines[i], []byte("\r"))
	}
	return lines
}

func copyArgs(args []string) []string {
	if len(args) == 0 {
		return nil
	}
	out := make([]string, len(args))
	copy(out, args)
	return out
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
