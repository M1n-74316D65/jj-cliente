package repo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/egoist/mygo"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

// WatchFunc abstracts mygo.WatchFiles for testing ErrWatchLimit / ENOSPC fallback.
type WatchFunc func(ctx context.Context, path string, opts mygo.FileWatchOptions) (*mygo.FileWatcher, error)

// ChangeKind identifies which underlying filesystem watcher fired.
type ChangeKind uint8

const (
	ChangeOpHeads ChangeKind = iota
	ChangeColocatedGit
	ChangeWorkspace
)

const workspaceWatchMaxEntries = 32768

// WatchCallbacks receives notifications from the three per-repo watchers.
type WatchCallbacks struct {
	OnOpHeads   func()
	OnColocated func()
	OnWorkspace func()
	OnWarning   func(msg string)
}

// Watcher monitors .jj/repo/op_heads/heads, colocated .git/{HEAD,refs,packed-refs},
// and the workspace working tree (pruned by IgnoreMatcher, degrading safely on ErrWatchLimit).
type Watcher struct {
	layout        jj.WorkspaceLayout
	watchFn       WatchFunc
	customWatchFn bool
	callbacks     WatchCallbacks

	mu       sync.Mutex
	started  bool
	closed   bool
	degraded bool
	cancel   context.CancelFunc
	watchers []*mygo.FileWatcher
	wg       sync.WaitGroup
}

// NewWatcher configures a Watcher for layout (call Start to begin watching).
func NewWatcher(layout jj.WorkspaceLayout, watchFn WatchFunc, cb WatchCallbacks) *Watcher {
	custom := watchFn != nil
	if watchFn == nil {
		watchFn = mygo.WatchFiles
	}
	return &Watcher{
		layout:        layout,
		watchFn:       watchFn,
		customWatchFn: custom,
		callbacks:     cb,
	}
}

// WorkspaceDegraded reports whether workspace tree watching hit ErrWatchLimit/ENOSPC
// and degraded to focus-regained refresh.
func (w *Watcher) WorkspaceDegraded() bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	d := w.degraded
	w.mu.Unlock()
	return d
}

// Start begins watching op_heads, optional colocated .git metadata, and the workspace tree.
// Calling Start multiple times is a no-op; ErrWatchLimit on the workspace watch degrades
// gracefully with OnWarning instead of returning a fatal error.
func (w *Watcher) Start(ctx context.Context) error {
	if w == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	w.mu.Lock()
	if w.started || w.closed {
		w.mu.Unlock()
		return nil
	}
	wCtx, cancel := context.WithCancel(ctx)
	w.cancel = cancel
	w.started = true
	w.mu.Unlock()

	resolveRoot := func(p string) string {
		if w.customWatchFn || strings.TrimSpace(p) == "" {
			return p
		}
		if resolved, err := filepath.EvalSymlinks(p); err == nil && resolved != "" {
			return resolved
		}
		return p
	}

	// 1. Watch resolved op_heads/heads (handles secondary workspaces via .jj/repo pointer).
	opHeadsDir := filepath.Join(resolveRoot(w.layout.RepoDir), "op_heads", "heads")
	if info, err := os.Stat(opHeadsDir); err == nil && info.IsDir() {
		fw, watchErr := w.watchFn(wCtx, opHeadsDir, mygo.FileWatchOptions{
			Debounce: 60 * time.Millisecond,
			MaxDelay: 250 * time.Millisecond,
		})
		if watchErr != nil {
			w.emitWarning("op_heads watch unavailable: " + watchErr.Error())
		} else if fw != nil {
			w.trackWatcher(fw)
			w.wg.Add(1)
			go w.pumpEvents(wCtx, fw, ChangeOpHeads, nil, w.callbacks.OnOpHeads)
		}
	}

	// 2. Watch colocated .git/{HEAD,packed-refs,refs} without touching .git/objects.
	if w.layout.Colocated && strings.TrimSpace(w.layout.GitDir) != "" {
		gitDir := resolveRoot(w.layout.GitDir)
		gitMetaFW, metaErr := w.watchFn(wCtx, gitDir, mygo.FileWatchOptions{
			Debounce: 250 * time.Millisecond,
			MaxDelay: 600 * time.Millisecond,
			Ignore: func(relPath string, isDir bool) bool {
				if isDir {
					return true
				}
				return relPath != "HEAD" && relPath != "packed-refs"
			},
		})
		if metaErr != nil {
			w.emitWarning("colocated .git watch unavailable: " + metaErr.Error())
		} else if gitMetaFW != nil {
			w.trackWatcher(gitMetaFW)
			w.wg.Add(1)
			go w.pumpEvents(wCtx, gitMetaFW, ChangeColocatedGit, nil, w.callbacks.OnColocated)
		}

		refsDir := filepath.Join(gitDir, "refs")
		if info, err := os.Stat(refsDir); err == nil && info.IsDir() {
			refsFW, refsErr := w.watchFn(wCtx, refsDir, mygo.FileWatchOptions{
				Recursive: true,
				HintsOnly: true,
				Debounce:  250 * time.Millisecond,
				MaxDelay:  600 * time.Millisecond,
			})
			if refsErr != nil {
				w.emitWarning("colocated .git/refs watch unavailable: " + refsErr.Error())
			} else if refsFW != nil {
				w.trackWatcher(refsFW)
				w.wg.Add(1)
				go w.pumpEvents(wCtx, refsFW, ChangeColocatedGit, nil, w.callbacks.OnColocated)
			}
		}
	}

	// 3. Watch pruned workspace tree (HintsOnly, never Poll+HintsOnly together).
	if strings.TrimSpace(w.layout.WorkspaceRoot) != "" {
		wsRoot := resolveRoot(w.layout.WorkspaceRoot)
		matcher := LoadIgnoreMatcher(wsRoot)
		wsFW, wsErr := w.watchFn(wCtx, wsRoot, mygo.FileWatchOptions{
			Recursive:  true,
			HintsOnly:  true,
			Poll:       false,
			MaxEntries: workspaceWatchMaxEntries,
			Debounce:   250 * time.Millisecond,
			MaxDelay:   1 * time.Second,
			Ignore:     matcher.ShouldIgnore,
		})
		if wsErr != nil {
			w.markDegraded(wsErr)
		} else if wsFW != nil {
			w.trackWatcher(wsFW)
			w.wg.Add(1)
			go w.pumpEvents(wCtx, wsFW, ChangeWorkspace, matcher, w.callbacks.OnWorkspace)
		}
	}

	return nil
}

func (w *Watcher) trackWatcher(fw *mygo.FileWatcher) {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		_ = fw.Close()
		return
	}
	w.watchers = append(w.watchers, fw)
	w.mu.Unlock()
}

// ShouldNotifyWorkspaceEvent reports whether ev should notify the workspace
// watcher after applying matcher ignore rules.
func ShouldNotifyWorkspaceEvent(matcher *IgnoreMatcher, ev mygo.FileEvent) bool {
	if matcher == nil {
		return true
	}
	if !matcher.ShouldIgnore(ev.Path, ev.IsDir) {
		return true
	}
	if ev.OldPath != "" && !matcher.ShouldIgnore(ev.OldPath, ev.IsDir) {
		return true
	}
	return false
}

func (w *Watcher) pumpEvents(ctx context.Context, fw *mygo.FileWatcher, kind ChangeKind, matcher *IgnoreMatcher, onEvent func()) {
	defer w.wg.Done()
	for {
		events, err := fw.Next(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if kind == ChangeWorkspace && isWatchLimitError(err) {
				w.markDegraded(err)
			}
			return
		}
		if len(events) == 0 || onEvent == nil {
			continue
		}
		if kind == ChangeWorkspace && matcher != nil {
			relevant := false
			for _, ev := range events {
				if ShouldNotifyWorkspaceEvent(matcher, ev) {
					relevant = true
					break
				}
			}
			if !relevant {
				continue
			}
		}
		onEvent()
	}
}

func (w *Watcher) markDegraded(err error) {
	w.mu.Lock()
	already := w.degraded
	w.degraded = true
	w.mu.Unlock()
	if !already {
		msg := "Workspace file watcher limit reached; automatic snapshots will refresh when window regains focus."
		if !isWatchLimitError(err) && err != nil {
			msg = "Workspace file watcher paused (" + err.Error() + "); snapshots will refresh when window regains focus."
		}
		w.emitWarning(msg)
	}
}

func (w *Watcher) emitWarning(msg string) {
	if w.callbacks.OnWarning != nil && msg != "" {
		w.callbacks.OnWarning(msg)
	}
}

func isWatchLimitError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, mygo.ErrWatchLimit) || errors.Is(err, syscall.ENOSPC) {
		return true
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "watch entry limit") || strings.Contains(lower, "no space left on device")
}

// Close stops all active file watchers and waits for pump goroutines to exit.
func (w *Watcher) Close() {
	if w == nil {
		return
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		w.wg.Wait()
		return
	}
	w.closed = true
	cancel := w.cancel
	fws := w.watchers
	w.watchers = nil
	w.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	for _, fw := range fws {
		_ = fw.Close()
	}
	w.wg.Wait()
}
