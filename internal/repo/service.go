package repo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/M1n-74316D65/jj-cliente/internal/bridge"
	"github.com/M1n-74316D65/jj-cliente/internal/graph"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

const (
	firstBatchRows      = 50
	firstBatchLatency   = 25 * time.Millisecond
	subsequentBatchRows = 200
	subsequentLatency   = 50 * time.Millisecond
)

// ServiceOptions configures a per-repository Service.
type ServiceOptions struct {
	Layout           jj.WorkspaceLayout
	Version          jj.Version
	Runner           jj.Runner
	ToolBinary       string
	AskpassBinary    string
	UserConfigRoot   string
	WatchFunc        WatchFunc
	SnapshotDebounce time.Duration
	OnRepoChanged    func(ChangeKind)
	OnStaleChanged   func(stale bool, msg string)
	OnSnapshotWarn   func(msg string)
	OnWatchWarning   func(msg string)
	OnWarnings       func(warnings []jj.WarningKind, stderr string)
}

// Service coordinates all read/stream/write/watch/cache/command-log state for a
// single open repository window.
type Service struct {
	opts       ServiceOptions
	rawRun     jj.Runner
	execRunner *jj.ExecRunner
	runner     jj.Runner
	cmdLog     *CommandLog
	cache      *LRUCache
	watcher    *Watcher
	writeQ     *writeQueue

	bridgeMu  sync.Mutex
	bridgeSrv *bridge.Server

	stale        atomic.Bool
	autoSnapshot atomic.Bool

	metaMu      sync.RWMutex
	opID        string
	atOp        string
	configMtime int64
	gitHead     string

	ctx    context.Context
	cancel context.CancelFunc

	streamMu  sync.Mutex
	logGen    atomic.Uint64
	logCancel context.CancelFunc

	revGen    atomic.Uint64
	revCancel context.CancelFunc

	cmpGen    atomic.Uint64
	cmpCancel context.CancelFunc

	syncMu sync.Mutex
	closed atomic.Bool
}

// NewService creates an isolated Service for one repository window.
func NewService(opts ServiceOptions) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	cmdLog := NewCommandLog(defaultCommandLogCapacity)

	s := &Service{
		opts:   opts,
		rawRun: opts.Runner,
		cmdLog: cmdLog,
		cache:  NewLRUCache(defaultCacheMaxEntries, defaultCacheMaxBytes),
		ctx:    ctx,
		cancel: cancel,
	}
	s.autoSnapshot.Store(true)

	if opts.Runner != nil {
		if er, ok := opts.Runner.(*jj.ExecRunner); ok {
			origRecord := er.OnRecord
			copyRunner := *er
			copyRunner.OnRecord = func(inv jj.Invocation) {
				if origRecord != nil {
					origRecord(inv)
				}
				isWrite := len(inv.Args) == 0 || inv.Args[0] != "--ignore-working-copy"
				s.cmdLog.Add(CommandEntry{
					Timestamp: inv.Timestamp,
					Command:   formatArgs(er.Bin, inv.Args),
					Args:      inv.Args,
					Duration:  inv.Duration,
					ExitCode:  inv.ExitCode,
					Stderr:    inv.Stderr,
					IsWrite:   isWrite,
				})
			}
			s.execRunner = &copyRunner
			s.runner = &copyRunner
		} else {
			s.runner = &loggingRunner{inner: opts.Runner, log: cmdLog}
		}
	}

	s.writeQ = newWriteQueue(s, opts.SnapshotDebounce)

	s.watcher = NewWatcher(opts.Layout, opts.WatchFunc, WatchCallbacks{
		OnOpHeads: func() {
			s.handleOpHeadsEvent()
		},
		OnColocated: func() {
			s.handleColocatedGitEvent()
		},
		OnWorkspace: func() {
			s.handleWorkspaceEvent()
		},
		OnWarning: func(msg string) {
			if s.opts.OnWatchWarning != nil {
				s.opts.OnWatchWarning(msg)
			}
		},
	})

	return s
}

// Layout returns the resolved workspace layout owned by this Service.
func (s *Service) Layout() jj.WorkspaceLayout {
	return s.opts.Layout
}

// Version returns the verified jj CLI version.
func (s *Service) Version() jj.Version {
	return s.opts.Version
}

// CommandLog returns the per-repo command log ring buffer.
func (s *Service) CommandLog() *CommandLog {
	return s.cmdLog
}

// RegisterSecret registers a sensitive value so CommandLog and Redact scrub it.
func (s *Service) RegisterSecret(secret string) {
	if s == nil || s.cmdLog == nil {
		return
	}
	s.cmdLog.RegisterSecret(secret)
}

// Redact scrubs registered secrets and URL-embedded credentials from text.
func (s *Service) Redact(text string) string {
	if s == nil || s.cmdLog == nil {
		return redactURLCreds(text)
	}
	return s.cmdLog.Redact(text)
}

// Cache returns the per-repo LRU cache.
func (s *Service) Cache() *LRUCache {
	return s.cache
}

// IsStale reports whether jj has reported a stale working copy error.
func (s *Service) IsStale() bool {
	return s.stale.Load()
}

// SetAtOp enters (non-empty opID) or exits ("") read-only --at-op preview mode.
func (s *Service) SetAtOp(opID string) {
	trimmed := strings.TrimSpace(opID)
	s.metaMu.Lock()
	s.atOp = trimmed
	if s.execRunner != nil {
		s.execRunner.ReadOnlyAtOp = trimmed != ""
	}
	s.metaMu.Unlock()
}

// AtOp returns the active --at-op preview operation ID, or "" if viewing head.
func (s *Service) AtOp() string {
	s.metaMu.RLock()
	op := s.atOp
	s.metaMu.RUnlock()
	return op
}

// CurrentOpID returns the last known repository operation ID.
func (s *Service) CurrentOpID() string {
	s.metaMu.RLock()
	op := s.opID
	s.metaMu.RUnlock()
	return op
}

// ReadOnlyAtOp reports whether mutations are locked due to --at-op preview or runner config.
func (s *Service) ReadOnlyAtOp() bool {
	if s == nil {
		return false
	}
	if s.AtOp() != "" {
		return true
	}
	s.metaMu.RLock()
	execRO := s.execRunner != nil && s.execRunner.ReadOnlyAtOp
	s.metaMu.RUnlock()
	if execRO {
		return true
	}
	if ro, ok := s.rawRun.(interface{ IsReadOnlyAtOp() bool }); ok && ro.IsReadOnlyAtOp() {
		return true
	}
	return false
}

// WorkspaceWatchDegraded reports whether the workspace watcher fell back to
// focus-regained refreshes due to ErrWatchLimit/ENOSPC.
func (s *Service) WorkspaceWatchDegraded() bool {
	return s.watcher.WorkspaceDegraded()
}

// StartWatching starts op_heads, colocated .git, and workspace file watchers.
func (s *Service) StartWatching() error {
	if s.closed.Load() {
		return nil
	}
	return s.watcher.Start(s.ctx)
}

// Close cancels in-flight commands and stops all repository file watchers and queues.
func (s *Service) Close() {
	if s.closed.Swap(true) {
		return
	}
	s.streamMu.Lock()
	for _, c := range []context.CancelFunc{s.logCancel, s.revCancel, s.cmpCancel} {
		if c != nil {
			c()
		}
	}
	s.logCancel, s.revCancel, s.cmpCancel = nil, nil, nil
	s.streamMu.Unlock()

	s.cancel()
	s.closeBridge()
	s.writeQ.close()
	s.watcher.Close()
}

// StreamLog cancels any prior log stream, bumps the generation counter, and
// streams `jj log` rows + parsed graph layout incrementally via onBatch.
func (s *Service) StreamLog(
	revset string,
	limit int,
	onBatch func(gen uint64, rows []jj.LogRow, layout graph.Layout, final bool, err error),
) uint64 {
	gen := s.logGen.Add(1)
	if s.closed.Load() || s.runner == nil {
		return gen
	}

	s.streamMu.Lock()
	if s.logCancel != nil {
		s.logCancel()
	}
	streamCtx, cancel := context.WithCancel(s.ctx)
	s.logCancel = cancel
	s.streamMu.Unlock()

	args := s.applyAtOp(jj.LogArgs(revset, limit, jj.ListTemplate(s.opts.Version)))
	go func() {
		defer cancel()

		var rows []jj.LogRow
		parser := graph.NewIncrementalParser()
		committedRows := 0
		lastFlush := time.Now()
		flushedCount := 0

		flush := func(final bool, err error) {
			if onBatch == nil || s.logGen.Load() != gen {
				return
			}
			for committedRows < len(rows)-1 {
				parser.CommitRow(rows[committedRows])
				committedRows++
			}
			snapshot := make([]jj.LogRow, len(rows))
			copy(snapshot, rows)
			var pending *jj.LogRow
			if len(snapshot) > 0 {
				last := &snapshot[len(snapshot)-1]
				if len(last.Below) > 0 && !final {
					last.Below = append([]string(nil), last.Below...)
				}
				pending = last
			}
			var layout graph.Layout
			if final {
				if pending != nil && committedRows < len(snapshot) {
					layout = parser.Finish(pending)
					committedRows = len(snapshot)
				} else {
					layout = parser.Finish(nil)
				}
			} else {
				layout = parser.SnapshotWithPending(pending)
			}
			flushedCount = len(snapshot)
			lastFlush = time.Now()
			onBatch(gen, snapshot, layout, final, err)
		}

		res, err := s.runner.Stream(streamCtx, func(rawLine []byte) error {
			if s.logGen.Load() != gen {
				return context.Canceled
			}
			if len(bytes.TrimSpace(rawLine)) == 0 {
				if len(rows) > 0 {
					// Preserve blank spacer lines between disjoint graph components.
					rows[len(rows)-1].Below = append(rows[len(rows)-1].Below, "")
				}
				return nil
			}
			if bytes.IndexByte(rawLine, 0x1f) >= 0 || bytes.HasPrefix(bytes.TrimSpace(rawLine), []byte("{")) {
				for committedRows < len(rows) {
					parser.CommitRow(rows[committedRows])
					committedRows++
				}
				rows = append(rows, jj.LogRow{})
				if parseErr := jj.ParseLogLineInto(rawLine, &rows[len(rows)-1]); parseErr != nil {
					rows = rows[:len(rows)-1]
					return parseErr
				}
			} else if len(rows) > 0 {
				rows[len(rows)-1].Below = append(rows[len(rows)-1].Below, string(rawLine))
			} else {
				return fmt.Errorf("jj: unexpected log line before first commit: %q", string(rawLine))
			}

			pending := len(rows) - flushedCount
			if flushedCount == 0 {
				if pending >= firstBatchRows || (pending > 0 && time.Since(lastFlush) >= firstBatchLatency) {
					flush(false, nil)
				}
			} else if pending >= subsequentBatchRows || (pending > 0 && time.Since(lastFlush) >= subsequentLatency) {
				flush(false, nil)
			}
			return nil
		}, args...)

		if streamCtx.Err() != nil || s.logGen.Load() != gen {
			return
		}
		if err != nil {
			s.inspectWarnings(string(res.Stderr), err)
			flush(true, err)
			return
		}
		s.inspectWarnings(string(res.Stderr), nil)
		// Clear stale state automatically once a read succeeds cleanly if no stale error recurred.
		flush(true, nil)
	}()

	return gen
}

// LoadRevision loads full commit details, file metadata, and pre-flight
// classified diffs for commitID, using LRUCache keyed on repository state.
func (s *Service) LoadRevision(
	commitID string,
	onResult func(gen uint64, bundle RevisionBundle, err error),
) uint64 {
	gen := s.revGen.Add(1)
	if s.closed.Load() || s.runner == nil || strings.TrimSpace(commitID) == "" {
		return gen
	}

	s.streamMu.Lock()
	if s.revCancel != nil {
		s.revCancel()
	}
	revCtx, cancel := context.WithCancel(s.ctx)
	s.revCancel = cancel
	s.streamMu.Unlock()

	go func() {
		defer cancel()
		key := s.makeCacheKey("revision", commitID)
		if cached, ok := s.cache.Get(key); ok {
			if b, match := cached.(RevisionBundle); match {
				if onResult != nil && s.revGen.Load() == gen {
					onResult(gen, b, nil)
				}
				return
			}
		}

		bundle, err := loadRevisionUncached(revCtx, s.runner, s.opts.Version, commitID, s.LoadMergeFullDiff)
		if revCtx.Err() != nil || s.revGen.Load() != gen {
			return
		}
		if err == nil {
			s.cache.Set(key, bundle, estimateBundleBytes(bundle))
		}
		if onResult != nil && s.revGen.Load() == gen {
			onResult(gen, bundle, err)
		}
	}()

	return gen
}

// CompareRevisions loads diff entries between fromRev and toRev with caching
// and generation-counter cancellation.
func (s *Service) CompareRevisions(
	fromRev, toRev string,
	onResult func(gen uint64, files []FileDiff, err error),
) uint64 {
	gen := s.cmpGen.Add(1)
	if s.closed.Load() || s.runner == nil || strings.TrimSpace(fromRev) == "" || strings.TrimSpace(toRev) == "" {
		return gen
	}

	s.streamMu.Lock()
	if s.cmpCancel != nil {
		s.cmpCancel()
	}
	cmpCtx, cancel := context.WithCancel(s.ctx)
	s.cmpCancel = cancel
	s.streamMu.Unlock()

	go func() {
		defer cancel()
		key := s.makeCacheKey("compare", fromRev+".."+toRev)
		if cached, ok := s.cache.Get(key); ok {
			if files, match := cached.([]FileDiff); match {
				if onResult != nil && s.cmpGen.Load() == gen {
					onResult(gen, files, nil)
				}
				return
			}
		}

		files, err := compareRevisionsUncached(cmpCtx, s.runner, fromRev, toRev)
		if cmpCtx.Err() != nil || s.cmpGen.Load() != gen {
			return
		}
		if err == nil {
			s.cache.Set(key, files, estimateFileDiffsBytes(files))
		}
		if onResult != nil && s.cmpGen.Load() == gen {
			onResult(gen, files, err)
		}
	}()

	return gen
}

// RefreshMetadata reads the current op ID, repo config mtime, and colocated Git
// HEAD so cache keys immediately reflect external changes.
func (s *Service) RefreshMetadata(ctx context.Context) (changed bool, opID string) {
	if s.closed.Load() || s.runner == nil {
		return false, ""
	}
	res, err := s.runner.Read(ctx, jj.CurrentOpIDArgs()...)
	if err == nil {
		opID = strings.TrimSpace(string(res.Stdout))
	}
	cfgMtime := s.readRepoConfigMtime()
	gitHead := s.readGitHead()

	s.metaMu.Lock()
	if (opID != "" && opID != s.opID) || cfgMtime != s.configMtime || gitHead != s.gitHead {
		changed = true
	}
	if opID != "" {
		s.opID = opID
	}
	s.configMtime = cfgMtime
	s.gitHead = gitHead
	s.metaMu.Unlock()

	return changed, opID
}

// SnapshotIfClean runs `jj util snapshot` unless ErrStaleWorkingCopy or ReadOnlyAtOp
// is active, surfacing any >1 MiB snapshot refusal warnings emitted on stderr.
func (s *Service) SnapshotIfClean(ctx context.Context) error {
	if s.closed.Load() || s.runner == nil || s.IsStale() || s.ReadOnlyAtOp() {
		return nil
	}
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	if s.closed.Load() || s.IsStale() || s.ReadOnlyAtOp() {
		return nil
	}
	res, err := s.runner.Write(ctx, jj.SnapshotArgs()...)
	s.inspectWarnings(string(res.Stderr), err)
	if err != nil {
		return err
	}
	_, _ = s.RefreshMetadata(ctx)
	return nil
}

// ClearStale clears the stale flag after user intervention (e.g. workspace update-stale).
func (s *Service) ClearStale() {
	if s.stale.Swap(false) && s.opts.OnStaleChanged != nil {
		s.opts.OnStaleChanged(false, "")
	}
}

func (s *Service) handleOpHeadsEvent() {
	changed, _ := s.RefreshMetadata(s.ctx)
	if !changed {
		// Even if Read wasn't scripted or op_heads raced, notify listeners so UI can reload.
		changed = true
	}
	if changed && s.opts.OnRepoChanged != nil {
		s.opts.OnRepoChanged(ChangeOpHeads)
	}
}

func (s *Service) handleColocatedGitEvent() {
	if s.closed.Load() || s.runner == nil || s.IsStale() || s.ReadOnlyAtOp() {
		return
	}
	s.syncMu.Lock()
	if s.closed.Load() || s.IsStale() || s.ReadOnlyAtOp() {
		s.syncMu.Unlock()
		return
	}
	res, err := s.runner.Write(s.ctx, jj.GitImportArgs()...)
	s.syncMu.Unlock()
	s.inspectWarnings(string(res.Stderr), err)
	if err != nil {
		return
	}
	_, _ = s.RefreshMetadata(s.ctx)
	if s.opts.OnRepoChanged != nil {
		s.opts.OnRepoChanged(ChangeColocatedGit)
	}
}

// SetAutoSnapshot enables or disables debounced auto-snapshots triggered by
// workspace file change events.
func (s *Service) SetAutoSnapshot(enabled bool) {
	if s == nil {
		return
	}
	s.autoSnapshot.Store(enabled)
}

// AutoSnapshot reports whether workspace file changes trigger debounced snapshots.
func (s *Service) AutoSnapshot() bool {
	if s == nil {
		return false
	}
	return s.autoSnapshot.Load()
}

// RequestSnapshot schedules a coalesced, debounced workspace snapshot unless
// ErrStaleWorkingCopy or ReadOnlyAtOp is active.
func (s *Service) RequestSnapshot() {
	if s == nil || s.writeQ == nil {
		return
	}
	s.writeQ.requestSnapshot()
}

func (s *Service) handleWorkspaceEvent() {
	if !s.AutoSnapshot() {
		return
	}
	s.RequestSnapshot()
}

func (s *Service) applyAtOp(args []string) []string {
	op := s.AtOp()
	if op == "" {
		return args
	}
	out := make([]string, 0, len(args)+1)
	out = append(out, "--at-op="+op)
	out = append(out, args...)
	return out
}

func (s *Service) inspectWarnings(stderr string, err error) {
	if err != nil {
		var cliErr *jj.CLIError
		if errors.As(err, &cliErr) && cliErr.Kind == jj.ErrStaleWorkingCopy {
			if !s.stale.Swap(true) && s.opts.OnStaleChanged != nil {
				s.opts.OnStaleChanged(true, strings.TrimSpace(cliErr.Stderr))
			}
			return
		}
	}
	if strings.TrimSpace(stderr) == "" {
		return
	}
	for _, w := range jj.ClassifyWarnings(stderr) {
		switch w {
		case jj.WarnSnapshotRefusedSize:
			if s.opts.OnSnapshotWarn != nil {
				s.opts.OnSnapshotWarn(strings.TrimSpace(stderr))
			}
		case jj.WarnConcurrentOp:
			_, _ = s.RefreshMetadata(s.ctx)
		}
	}
}

func (s *Service) makeCacheKey(kind, query string) CacheKey {
	s.metaMu.RLock()
	k := CacheKey{
		OpID:        s.opID,
		AtOp:        s.atOp,
		ConfigMtime: s.configMtime,
		GitHead:     s.gitHead,
		Kind:        kind,
		Query:       query,
	}
	s.metaMu.RUnlock()
	return k
}

func (s *Service) readRepoConfigMtime() int64 {
	var maxMtime int64
	check := func(p string) {
		if p == "" {
			return
		}
		if info, err := os.Stat(p); err == nil {
			if ns := info.ModTime().UnixNano(); ns > maxMtime {
				maxMtime = ns
			}
		}
	}
	if s.opts.Layout.RepoDir != "" {
		check(filepath.Join(s.opts.Layout.RepoDir, "config.toml"))
	}
	if s.opts.UserConfigRoot != "" {
		check(filepath.Join(s.opts.UserConfigRoot, "config.toml"))
	}
	return maxMtime
}

func (s *Service) readGitHead() string {
	if !s.opts.Layout.Colocated || s.opts.Layout.GitDir == "" {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(s.opts.Layout.GitDir, "HEAD"))
	if err != nil {
		return ""
	}
	head := strings.TrimSpace(string(data))
	if strings.HasPrefix(head, "ref:") {
		refPath := strings.TrimSpace(strings.TrimPrefix(head, "ref:"))
		if refData, refErr := os.ReadFile(filepath.Join(s.opts.Layout.GitDir, filepath.FromSlash(refPath))); refErr == nil {
			return head + ":" + strings.TrimSpace(string(refData))
		}
	}
	return head
}

type loggingRunner struct {
	inner jj.Runner
	log   *CommandLog
}

var (
	_ jj.Runner      = (*loggingRunner)(nil)
	_ jj.StdinWriter = (*loggingRunner)(nil)
	_ jj.EnvWriter   = (*loggingRunner)(nil)
)

func (l *loggingRunner) Read(ctx context.Context, args ...string) (jj.Result, error) {
	start := time.Now()
	res, err := l.inner.Read(ctx, args...)
	l.record(start, res, err, false, args)
	return res, err
}

func (l *loggingRunner) Write(ctx context.Context, args ...string) (jj.Result, error) {
	start := time.Now()
	res, err := l.inner.Write(ctx, args...)
	l.record(start, res, err, true, args)
	return res, err
}

func (l *loggingRunner) WriteStdin(ctx context.Context, stdin []byte, args ...string) (jj.Result, error) {
	start := time.Now()
	sw, ok := l.inner.(jj.StdinWriter)
	if !ok {
		err := errors.New("repo: inner runner does not implement jj.StdinWriter")
		l.record(start, jj.Result{}, err, true, args)
		return jj.Result{}, err
	}
	res, err := sw.WriteStdin(ctx, stdin, args...)
	l.record(start, res, err, true, args)
	return res, err
}

func (l *loggingRunner) WriteEnv(ctx context.Context, stdin []byte, hasStdin bool, extraEnv []string, args ...string) (jj.Result, error) {
	start := time.Now()
	if ew, ok := l.inner.(jj.EnvWriter); ok {
		res, err := ew.WriteEnv(ctx, stdin, hasStdin, extraEnv, args...)
		l.record(start, res, err, true, args)
		return res, err
	}
	if len(extraEnv) == 0 {
		if hasStdin {
			return l.WriteStdin(ctx, stdin, args...)
		}
		return l.Write(ctx, args...)
	}
	err := errors.New("repo: inner runner does not implement jj.EnvWriter")
	l.record(start, jj.Result{}, err, true, args)
	return jj.Result{}, err
}

func (l *loggingRunner) Stream(ctx context.Context, fn jj.StreamFunc, args ...string) (jj.Result, error) {
	start := time.Now()
	res, err := l.inner.Stream(ctx, fn, args...)
	l.record(start, res, err, false, args)
	return res, err
}

var _ jj.StreamWriter = (*loggingRunner)(nil)

func (l *loggingRunner) WriteStream(ctx context.Context, onStderr jj.StreamFunc, stdin []byte, hasStdin bool, extraEnv []string, args ...string) (jj.Result, error) {
	start := time.Now()
	if sw, ok := l.inner.(jj.StreamWriter); ok {
		res, err := sw.WriteStream(ctx, onStderr, stdin, hasStdin, extraEnv, args...)
		l.record(start, res, err, true, args)
		return res, err
	}
	res, err := l.WriteEnv(ctx, stdin, hasStdin, extraEnv, args...)
	if onStderr != nil && len(res.Stderr) > 0 {
		for _, line := range bytes.Split(res.Stderr, []byte("\n")) {
			_ = onStderr(bytes.TrimSuffix(line, []byte("\r")))
		}
	}
	return res, err
}

func (l *loggingRunner) record(start time.Time, res jj.Result, err error, isWrite bool, args []string) {
	code := 0
	stderr := string(res.Stderr)
	if err != nil {
		code = 1
		var cliErr *jj.CLIError
		if errors.As(err, &cliErr) {
			code = cliErr.ExitCode
			if stderr == "" {
				stderr = cliErr.Stderr
			}
		}
	}
	cmdStr := res.Command
	if cmdStr == "" {
		cmdStr = formatArgs("jj", args)
	}
	dur := res.Duration
	if dur == 0 {
		dur = time.Since(start)
	}
	l.log.Add(CommandEntry{
		Timestamp: start,
		Command:   cmdStr,
		Args:      args,
		Duration:  dur,
		ExitCode:  code,
		Stderr:    stderr,
		IsWrite:   isWrite,
	})
}

func formatArgs(bin string, args []string) string {
	if bin == "" {
		bin = "jj"
	}
	if len(args) == 0 {
		return bin
	}
	return bin + " " + strings.Join(args, " ")
}
