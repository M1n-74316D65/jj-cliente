package repo

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

const defaultSnapshotDebounce = 250 * time.Millisecond

// WriteOp describes a single mutating jj invocation queued on a repository Service.
type WriteOp struct {
	Label          string
	Args           []string
	Stdin          []byte
	HasStdin       bool
	Env            []string
	OnStderr       func(line string)
	EnableAskpass  bool
	SkipToolConfig bool
	AllowStale     bool
	Undoable       bool
}

// WriteResult reports the completed outcome of a queued WriteOp.
type WriteResult struct {
	Label    string
	Res      jj.Result
	Err      error
	Warnings []jj.WarningKind
	OpBefore string
	OpAfter  string
	Undoable bool
}

type queuedWrite struct {
	op   WriteOp
	ctx  context.Context
	done chan WriteResult
}

type writeQueue struct {
	svc      *Service
	debounce time.Duration

	mu          sync.Mutex
	closed      bool
	queue       []queuedWrite
	snapArmed   bool // workspace change received, waiting for debounce or running
	snapRunning bool
	snapResched bool // another workspace change arrived while snapshot was in flight

	wakeCh chan struct{}
	wg     sync.WaitGroup
}

func newWriteQueue(svc *Service, debounce time.Duration) *writeQueue {
	if debounce <= 0 {
		debounce = defaultSnapshotDebounce
	}
	wq := &writeQueue{
		svc:      svc,
		debounce: debounce,
		wakeCh:   make(chan struct{}, 1),
	}
	wq.wg.Add(1)
	go wq.run()
	return wq
}

func (wq *writeQueue) submit(ctx context.Context, op WriteOp) <-chan WriteResult {
	ch := make(chan WriteResult, 1)
	if wq == nil || wq.svc == nil {
		ch <- WriteResult{Label: op.Label, Err: errors.New("repo: nil Service"), Undoable: op.Undoable}
		close(ch)
		return ch
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		ch <- WriteResult{Label: op.Label, Err: err, Undoable: op.Undoable}
		close(ch)
		return ch
	}

	opCopy := op
	opCopy.Args = append([]string(nil), op.Args...)
	if op.HasStdin {
		opCopy.Stdin = append([]byte(nil), op.Stdin...)
	}
	if len(op.Env) > 0 {
		opCopy.Env = append([]string(nil), op.Env...)
	}

	wq.mu.Lock()
	if wq.closed || wq.svc.closed.Load() {
		wq.mu.Unlock()
		ch <- WriteResult{Label: op.Label, Err: context.Canceled, Undoable: op.Undoable}
		close(ch)
		return ch
	}
	// Implicitly drop pending background snapshot because write commands snapshot too.
	wq.snapArmed = false
	wq.snapResched = false
	wq.queue = append(wq.queue, queuedWrite{op: opCopy, ctx: ctx, done: ch})
	wq.mu.Unlock()

	wq.signalWake()
	return ch
}

func (wq *writeQueue) requestSnapshot() {
	if wq == nil || wq.svc == nil {
		return
	}
	if wq.svc.closed.Load() || wq.svc.IsStale() || wq.svc.ReadOnlyAtOp() {
		return
	}
	wq.mu.Lock()
	if wq.closed {
		wq.mu.Unlock()
		return
	}
	if wq.snapRunning {
		// Maximum 1 in-flight + 1 pending trailing snapshot.
		wq.snapResched = true
		wq.mu.Unlock()
		return
	}
	wq.snapArmed = true
	wq.mu.Unlock()

	wq.signalWake()
}

func (wq *writeQueue) signalWake() {
	select {
	case wq.wakeCh <- struct{}{}:
	default:
	}
}

func (wq *writeQueue) close() {
	if wq == nil {
		return
	}
	wq.mu.Lock()
	if wq.closed {
		wq.mu.Unlock()
		wq.wg.Wait()
		return
	}
	wq.closed = true
	pending := wq.queue
	wq.queue = nil
	wq.snapArmed = false
	wq.snapResched = false
	wq.mu.Unlock()

	for _, item := range pending {
		item.done <- WriteResult{
			Label:    item.op.Label,
			Err:      context.Canceled,
			Undoable: item.op.Undoable,
		}
		close(item.done)
	}

	wq.signalWake()
	wq.wg.Wait()
}

func (wq *writeQueue) run() {
	defer wq.wg.Done()

	var timer *time.Timer
	var timerC <-chan time.Time
	stopTimer := func() {
		if timer != nil {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer = nil
			timerC = nil
		}
	}
	defer stopTimer()

	for {
		// 1. Drain any pending FIFO write ops immediately (prioritized over background snapshots).
		if item, ok := wq.popWrite(); ok {
			stopTimer()
			res := wq.svc.executeWriteOp(item.ctx, item.op)
			item.done <- res
			close(item.done)
			continue
		}

		// 2. Arm debounce timer if a workspace snapshot is pending.
		wq.mu.Lock()
		closed := wq.closed || wq.svc.ctx.Err() != nil
		armed := wq.snapArmed
		if !armed {
			stopTimer()
		} else if timer == nil {
			timer = time.NewTimer(wq.debounce)
			timerC = timer.C
		} else {
			// Reset active debounce window on new workspace activity burst.
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(wq.debounce)
		}
		wq.mu.Unlock()

		if closed {
			return
		}

		select {
		case <-wq.svc.ctx.Done():
			return
		case <-wq.wakeCh:
			continue
		case <-timerC:
			timer = nil
			timerC = nil
			wq.runCoalescedSnapshot()
		}
	}
}

func (wq *writeQueue) popWrite() (queuedWrite, bool) {
	wq.mu.Lock()
	defer wq.mu.Unlock()
	if len(wq.queue) == 0 {
		return queuedWrite{}, false
	}
	item := wq.queue[0]
	wq.queue[0] = queuedWrite{}
	wq.queue = wq.queue[1:]
	if len(wq.queue) == 0 {
		wq.queue = nil
	}
	return item, true
}

func (wq *writeQueue) runCoalescedSnapshot() {
	wq.mu.Lock()
	if wq.closed || len(wq.queue) > 0 || !wq.snapArmed {
		wq.snapArmed = false
		wq.mu.Unlock()
		return
	}
	wq.snapArmed = false
	wq.snapRunning = true
	wq.mu.Unlock()

	err := wq.svc.SnapshotIfClean(wq.svc.ctx)

	wq.mu.Lock()
	wq.snapRunning = false
	resched := wq.snapResched && !wq.closed && len(wq.queue) == 0
	wq.snapResched = false
	if resched {
		wq.snapArmed = true
	}
	wq.mu.Unlock()

	if err == nil && !wq.svc.IsStale() && !wq.svc.ReadOnlyAtOp() && wq.svc.opts.OnRepoChanged != nil {
		wq.svc.opts.OnRepoChanged(ChangeWorkspace)
	}
	if resched {
		wq.signalWake()
	}
}

// Submit queues op for FIFO execution on the repository write queue and returns
// a single-buffered channel receiving its WriteResult.
func (s *Service) Submit(ctx context.Context, op WriteOp) <-chan WriteResult {
	if s == nil || s.writeQ == nil {
		ch := make(chan WriteResult, 1)
		ch <- WriteResult{Label: op.Label, Err: errors.New("repo: nil Service"), Undoable: op.Undoable}
		close(ch)
		return ch
	}
	return s.writeQ.submit(ctx, op)
}

func (s *Service) executeWriteOp(opCtx context.Context, op WriteOp) WriteResult {
	out := WriteResult{
		Label:    op.Label,
		Undoable: op.Undoable,
	}

	if opCtx == nil {
		opCtx = s.ctx
	}
	if err := opCtx.Err(); err != nil {
		out.Err = err
		return out
	}
	if err := s.ctx.Err(); err != nil {
		out.Err = err
		return out
	}

	if s.ReadOnlyAtOp() || hasAtOpFlagInArgs(op.Args) {
		out.Err = &jj.CLIError{
			Kind:     jj.ErrReadOnlyAtOp,
			Args:     append([]string(nil), op.Args...),
			ExitCode: -1,
			Stderr:   "write operations are disabled in read-only --at-op mode",
		}
		return out
	}

	if s.IsStale() && !op.AllowStale {
		out.Err = &jj.CLIError{
			Kind:     jj.ErrStaleWorkingCopy,
			Args:     append([]string(nil), op.Args...),
			ExitCode: -1,
			Stderr:   "Error: The working copy is stale\nHint: Run `jj workspace update-stale` to recover the working copy.",
		}
		return out
	}

	if s.runner == nil {
		out.Err = errors.New("repo: nil runner")
		return out
	}

	runCtx, cancelRun := context.WithCancel(s.ctx)
	stopWatcher := context.AfterFunc(opCtx, cancelRun)
	defer func() {
		stopWatcher()
		cancelRun()
	}()

	s.syncMu.Lock()
	out.OpBefore = s.CurrentOpID()
	var (
		res jj.Result
		err error
	)
	if op.OnStderr != nil {
		if sw, ok := s.runner.(jj.StreamWriter); ok {
			res, err = sw.WriteStream(runCtx, func(line []byte) error {
				op.OnStderr(string(line))
				return nil
			}, op.Stdin, op.HasStdin, op.Env, op.Args...)
		} else {
			res, err = s.execBufferedWrite(runCtx, op)
			if err == nil || len(res.Stderr) > 0 {
				emitBufferedStderr(res.Stderr, op.OnStderr)
			}
		}
	} else {
		res, err = s.execBufferedWrite(runCtx, op)
	}
	s.syncMu.Unlock()

	if opCtx.Err() != nil && err != nil {
		err = opCtx.Err()
	}

	out.Res = res
	out.Err = err
	out.Warnings = jj.ClassifyWarnings(string(res.Stderr))

	s.inspectWarnings(string(res.Stderr), err)
	if len(out.Warnings) > 0 && s.opts.OnWarnings != nil {
		s.opts.OnWarnings(append([]jj.WarningKind(nil), out.Warnings...), strings.TrimSpace(string(res.Stderr)))
	}

	if err == nil {
		if op.AllowStale {
			s.ClearStale()
		}
		_, out.OpAfter = s.RefreshMetadata(s.ctx)
		if s.opts.OnRepoChanged != nil {
			s.opts.OnRepoChanged(ChangeOpHeads)
		}
	}

	return out
}

func hasAtOpFlagInArgs(args []string) bool {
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

func (s *Service) execBufferedWrite(ctx context.Context, op WriteOp) (jj.Result, error) {
	if len(op.Env) > 0 {
		ew, ok := s.runner.(jj.EnvWriter)
		if !ok {
			return jj.Result{}, errors.New("repo: configured runner does not support EnvWriter")
		}
		return ew.WriteEnv(ctx, op.Stdin, op.HasStdin, op.Env, op.Args...)
	}
	if op.HasStdin {
		sw, ok := s.runner.(jj.StdinWriter)
		if !ok {
			return jj.Result{}, errors.New("repo: configured runner does not support StdinWriter")
		}
		return sw.WriteStdin(ctx, op.Stdin, op.Args...)
	}
	return s.runner.Write(ctx, op.Args...)
}

func emitBufferedStderr(raw []byte, fn func(string)) {
	if fn == nil || len(raw) == 0 {
		return
	}
	s := string(raw)
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\r' || s[i] == '\n' {
			fn(s[start:i])
			if s[i] == '\r' && i+1 < len(s) && s[i+1] == '\n' {
				i++
			}
			start = i + 1
		}
	}
	if start < len(s) {
		fn(s[start:])
	}
}
