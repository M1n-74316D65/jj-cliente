package repo_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"github.com/M1n-74316D65/jj-cliente/internal/fakejj"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
)

func TestIgnoreMatcher_DefaultAndNestedGitIgnore(t *testing.T) {
	tmp := t.TempDir()
	mustWrite := func(rel, content string) {
		p := filepath.Join(tmp, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite(".gitignore", "dist-out/\n*.tmp\n!keep.tmp\n")
	mustWrite(".jjignore", "*.bak\n")
	mustWrite("sub/.gitignore", "gen/\n*.local\n")
	mustWrite("sub/gen/ignored.go", "package x\n")
	mustWrite("node_modules/pkg/index.js", "")

	m := repo.LoadIgnoreMatcher(tmp)
	for _, shouldIgnore := range []struct {
		path  string
		isDir bool
		want  bool
	}{
		{".", true, false},
		{".jj", true, true},
		{".jj/repo/op_heads", true, true},
		{".git", true, true},
		{"node_modules", true, true},
		{"dist-out", true, true},
		{"foo.tmp", false, true},
		{"keep.tmp", false, false},
		{"cache.bak", false, true},
		{"sub/gen", true, true},
		{"sub/secret.local", false, true},
		{"src/main.go", false, false},
	} {
		if got := m.ShouldIgnore(shouldIgnore.path, shouldIgnore.isDir); got != shouldIgnore.want {
			t.Fatalf("ShouldIgnore(%q, %v) = %v, want %v", shouldIgnore.path, shouldIgnore.isDir, got, shouldIgnore.want)
		}
	}
}

func TestWatcher_ErrWatchLimitDegradesGracefully(t *testing.T) {
	tmp := t.TempDir()
	opHeads := filepath.Join(tmp, ".jj", "repo", "op_heads", "heads")
	if err := os.MkdirAll(opHeads, 0o755); err != nil {
		t.Fatal(err)
	}

	var warnCount atomic.Int32
	var gotWarn atomic.Value
	ws := jj.WorkspaceLayout{
		WorkspaceRoot: tmp,
		RepoDir:       filepath.Join(tmp, ".jj", "repo"),
	}

	w := repo.NewWatcher(ws, func(ctx context.Context, path string, opts mygo.FileWatchOptions) (*mygo.FileWatcher, error) {
		if filepath.Clean(path) == filepath.Clean(tmp) {
			return nil, fmt.Errorf("too many files: %w", mygo.ErrWatchLimit)
		}
		return mygo.WatchFiles(ctx, path, opts)
	}, repo.WatchCallbacks{
		OnWarning: func(msg string) {
			warnCount.Add(1)
			gotWarn.Store(msg)
		},
	})
	defer w.Close()

	if err := w.Start(t.Context()); err != nil {
		t.Fatalf("Start unexpectedly returned fatal error on ErrWatchLimit: %v", err)
	}
	if !w.WorkspaceDegraded() {
		t.Fatal("expected WorkspaceDegraded=true after ErrWatchLimit")
	}
	if warnCount.Load() != 1 {
		t.Fatalf("warnCount = %d, want 1", warnCount.Load())
	}
	if s, _ := gotWarn.Load().(string); s == "" {
		t.Fatal("expected non-empty degraded watch warning message")
	}
}

func TestWatcher_RealPrunedTreeIgnoresGitAndNodeModules(t *testing.T) {
	tmp := t.TempDir()
	wsDir := tmp
	jjRepo := filepath.Join(wsDir, ".jj", "repo")
	opHeads := filepath.Join(jjRepo, "op_heads", "heads")
	gitDir := filepath.Join(wsDir, ".git")
	nmDir := filepath.Join(wsDir, "node_modules", "foo")
	srcDir := filepath.Join(wsDir, "src")
	for _, d := range []string{opHeads, filepath.Join(gitDir, "refs", "heads"), nmDir, srcDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	fk := &fakejj.Runner{
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			return jj.Result{Stdout: []byte("op1\n")}, nil
		},
		OnWrite: func(_ context.Context, args ...string) (jj.Result, error) {
			return jj.Result{}, nil
		},
	}

	changedCh := make(chan repo.ChangeKind, 16)
	svc := repo.NewService(repo.ServiceOptions{
		Layout: jj.WorkspaceLayout{
			WorkspaceRoot: wsDir,
			RepoDir:       jjRepo,
			Colocated:     true,
			GitDir:        gitDir,
		},
		Runner:           fk,
		SnapshotDebounce: 10 * time.Millisecond,
		OnRepoChanged: func(k repo.ChangeKind) {
			select {
			case changedCh <- k:
			default:
			}
		},
	})
	defer svc.Close()

	if err := svc.StartWatching(); err != nil {
		t.Fatalf("StartWatching: %v", err)
	}

	// Drain any asynchronous startup events (e.g. macOS FSEvents from fixture setup)
	// until the watcher has settled before verifying ignored writes.
	settleDeadline := time.NewTimer(2 * time.Second)
	defer settleDeadline.Stop()
	quietTimer := time.NewTimer(650 * time.Millisecond)
	defer quietTimer.Stop()
settleLoop:
	for {
		select {
		case <-changedCh:
			if !quietTimer.Stop() {
				select {
				case <-quietTimer.C:
				default:
				}
			}
			quietTimer.Reset(650 * time.Millisecond)
		case <-quietTimer.C:
			break settleLoop
		case <-settleDeadline.C:
			break settleLoop
		}
	}

	// Ignored writes under node_modules must not trigger workspace events.
	if err := os.WriteFile(filepath.Join(nmDir, "noise.js"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case k := <-changedCh:
		if k == repo.ChangeWorkspace {
			t.Fatalf("ignored node_modules write unexpectedly triggered workspace change")
		}
	case <-time.After(450 * time.Millisecond):
	}

	// Unignored write in src/ must trigger ChangeWorkspace.
	if err := os.WriteFile(filepath.Join(srcDir, "app.go"), []byte("package src\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(3 * time.Second)
	for {
		select {
		case k := <-changedCh:
			if k == repo.ChangeWorkspace {
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for unignored workspace change event")
		}
	}
}

func TestIgnoreMatcher_DirOnlyAncestorSlashAndSymlinkRoot(t *testing.T) {
	tmp := t.TempDir()
	realRoot := filepath.Join(tmp, "real-ws")
	if err := os.MkdirAll(realRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realRoot, ".gitignore"), []byte("dist-out/\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	rootLink := filepath.Join(tmp, "link-ws")
	if err := os.Symlink(realRoot, rootLink); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	m := repo.LoadIgnoreMatcher(rootLink)
	cases := []struct {
		path  string
		isDir bool
		want  bool
	}{
		{"dist-out", true, true},
		{"dist-out/bundle.js", false, true},
		{`node_modules\pkg\index.js`, false, true},
		{"/node_modules", true, true},
		{"./.git/HEAD", false, true},
		{"src/main.go", false, false},
		{".", true, false},
	}
	for _, tc := range cases {
		if got := m.ShouldIgnore(tc.path, tc.isDir); got != tc.want {
			t.Fatalf("ShouldIgnore(%q, %v) = %v, want %v", tc.path, tc.isDir, got, tc.want)
		}
	}

	if repo.ShouldNotifyWorkspaceEvent(m, mygo.FileEvent{Op: mygo.FileHint, Path: "node_modules", IsDir: true}) {
		t.Fatal("expected node_modules dir hint to be suppressed")
	}
	if repo.ShouldNotifyWorkspaceEvent(m, mygo.FileEvent{Op: mygo.FileWrite, Path: "dist-out/bundle.js", IsDir: false}) {
		t.Fatal("expected dist-out/bundle.js write to be suppressed")
	}
	if !repo.ShouldNotifyWorkspaceEvent(m, mygo.FileEvent{Op: mygo.FileHint, Path: "src", IsDir: true}) {
		t.Fatal("expected src hint to pass filter")
	}
	if !repo.ShouldNotifyWorkspaceEvent(m, mygo.FileEvent{Op: mygo.FileRename, Path: "node_modules/a", OldPath: "src/a"}) {
		t.Fatal("expected rename out of non-ignored src/a to pass filter")
	}
}
