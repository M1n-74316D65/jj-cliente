package views_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/views/workspace"
	"github.com/egoist/mygo/ui"
)

type bmFakeRunner struct {
	mu        sync.Mutex
	bookmarks []jj.BookmarkRef
	reads     [][]string
	writes    [][]string
}

func findSubcmd(args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if strings.HasPrefix(a, "-") {
			if a == "--config" || a == "-R" || a == "--repository" || a == "--at-op" || a == "--color" {
				i++
			}
			continue
		}
		return a
	}
	return ""
}

func (r *bmFakeRunner) Read(_ context.Context, args ...string) (jj.Result, error) {
	if len(args) == 0 {
		return jj.Result{}, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reads = append(r.reads, slices.Clone(args))

	switch findSubcmd(args) {
	case "log":
		if slices.Contains(args, "--no-graph") {
			det := jj.CommitDetails{
				CommitID:    "c111111111111111",
				ChangeID:    "qpvuntsm",
				Subject:     "head commit",
				Description: "head commit\n",
				Author:      jj.Signature{Name: "Test", Email: "test@example.com", Timestamp: "2026-01-01T00:00:00Z"},
				Committer:   jj.Signature{Name: "Test", Email: "test@example.com", Timestamp: "2026-01-01T00:00:00Z"},
				ChangeShort: jj.Shortest{Prefix: "qpv", Rest: "untsm"},
				CommitShort: jj.Shortest{Prefix: "c111", Rest: "1111"},
				WC:          true,
			}
			b, _ := json.Marshal(det)
			return jj.Result{Stdout: b}, nil
		}
		node := jj.CommitNode{
			CommitID:    "c111111111111111",
			ChangeID:    "qpvuntsm",
			Subject:     "head commit",
			Author:      jj.Signature{Name: "Test", Email: "test@example.com", Timestamp: "2026-01-01T00:00:00Z"},
			ChangeShort: jj.Shortest{Prefix: "qpv", Rest: "untsm"},
			CommitShort: jj.Shortest{Prefix: "c111", Rest: "1111"},
			WC:          true,
		}
		b, _ := json.Marshal(node)
		return jj.Result{Stdout: append([]byte("@  \x1f"), append(b, '\n')...)}, nil

	case "bookmark":
		var out strings.Builder
		for _, bm := range r.bookmarks {
			b, _ := json.Marshal(bm)
			out.Write(b)
			out.WriteByte('\n')
		}
		return jj.Result{Stdout: []byte(out.String())}, nil

	case "op":
		return jj.Result{Stdout: []byte("op000001\n")}, nil

	default:
		return jj.Result{}, nil
	}
}

func (r *bmFakeRunner) Write(_ context.Context, args ...string) (jj.Result, error) {
	r.mu.Lock()
	r.writes = append(r.writes, slices.Clone(args))
	r.mu.Unlock()
	return jj.Result{Command: "jj " + strings.Join(args, " ")}, nil
}

func (r *bmFakeRunner) Stream(ctx context.Context, fn jj.StreamFunc, args ...string) (jj.Result, error) {
	res, err := r.Read(ctx, args...)
	if err != nil {
		return res, err
	}
	if fn != nil {
		for _, line := range strings.Split(strings.TrimSuffix(string(res.Stdout), "\n"), "\n") {
			if line == "" {
				continue
			}
			if err := fn([]byte(line)); err != nil {
				return res, err
			}
		}
	}
	return res, nil
}

func (r *bmFakeRunner) lastWrite() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.writes) == 0 {
		return nil
	}
	return r.writes[len(r.writes)-1]
}

func (r *bmFakeRunner) writeCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.writes)
}

func strPtr(s string) *string { return &s }

func pumpFramesUntil(t *testing.T, tt *ui.Tester, timeout time.Duration, cond func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		tt.Frame()
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s; texts=%v", desc, tt.Texts())
}

func TestWorkspace_BookmarksTabAndConflictResolution(t *testing.T) {
	wsDir := t.TempDir()
	jjRepoDir := filepath.Join(wsDir, ".jj", "repo")
	if err := os.MkdirAll(filepath.Join(jjRepoDir, "op_store"), 0o755); err != nil {
		t.Fatal(err)
	}

	h1 := "aaaa111122223333"
	h2 := "bbbb444455556666"
	mainHash := "c111111111111111"
	remoteHash := "cccc777788889999"
	trackedHash := "dddd000011112222"
	gitHash := "eeee333344445555"

	runner := &bmFakeRunner{
		bookmarks: []jj.BookmarkRef{
			{Name: "main", Target: []*string{&mainHash}, Present: true},
			{Name: "topic", Target: []*string{nil, &h1, &h2}, Conflict: true, Present: true},
			{Name: "feature", Remote: "origin", Target: []*string{&remoteHash}, Present: true, Tracked: false},
			{Name: "tracked-br", Remote: "origin", Target: []*string{&trackedHash}, Present: true, Tracked: true},
			{Name: "hidden-git", Remote: "git", Target: []*string{&gitHash}, Present: true, Tracked: false},
		},
	}

	prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
	svc := repo.NewService(repo.ServiceOptions{
		Layout: jj.WorkspaceLayout{
			WorkspaceRoot: wsDir,
			RepoDir:       jjRepoDir,
		},
		Version: jj.Version{Major: 0, Minor: 48, Patch: 0, Raw: "jj 0.48.0"},
		Runner:  runner,
	})
	m := workspace.NewModel(svc, prefs, nil)
	t.Cleanup(func() {
		m.Close()
		svc.Close()
	})

	tt := ui.NewTester(m.View, 1280, 900)
	t.Cleanup(tt.Close)

	m.Refresh()
	pumpFramesUntil(t, tt, 3*time.Second, func() bool {
		return len(m.RawRows.Peek()) == 1 && m.SelectedCommitID.Peek() == mainHash
	}, "initial log load")

	if err := tt.Click("Bookmarks"); err != nil {
		t.Fatalf("Click Bookmarks tab: %v", err)
	}
	pumpFramesUntil(t, tt, 3*time.Second, func() bool {
		return tt.HasText("main") && tt.HasText("feature@origin")
	}, "bookmarks render")

	// Conflicted bookmark renders conflict marker and @git remote is hidden when ShowGitRemote=false.
	if !tt.HasText("topic") {
		t.Fatalf("expected conflicted topic bookmark to render, texts=%v", tt.Texts())
	}
	if tt.HasText("hidden-git@git") {
		t.Fatalf("expected @git remote bookmark to be hidden when ShowGitRemote=false")
	}

	// Verify conflicted topic?? exposes 3 resolution buttons ("Delete conflicted topic" + 2 "Resolve topic to ...").
	if _, ok := tt.Find("Delete conflicted topic"); !ok {
		t.Fatalf("expected 'Delete conflicted topic' button for nil conflict side, access=%v", tt.AccessAll())
	}
	moveToH1 := "Resolve topic to aaaa1111"
	moveToH2 := "Resolve topic to bbbb4444"
	if _, ok := tt.Find(moveToH1); !ok {
		t.Fatalf("expected %q button, access=%v", moveToH1, tt.AccessAll())
	}
	if _, ok := tt.Find(moveToH2); !ok {
		t.Fatalf("expected %q button, access=%v", moveToH2, tt.AccessAll())
	}

	// Click "Delete conflicted topic" -> bookmark delete -- topic
	prevWrites := runner.writeCount()
	if err := tt.Click("Delete conflicted topic"); err != nil {
		t.Fatalf("Click Delete conflicted topic: %v", err)
	}
	pumpFramesUntil(t, tt, 2*time.Second, func() bool {
		return runner.writeCount() > prevWrites
	}, "conflict delete write")
	if got, want := runner.lastWrite(), []string{"bookmark", "delete", "--", "topic"}; !slices.Equal(got, want) {
		t.Fatalf("conflict delete args = %v, want %v", got, want)
	}

	// Click "Resolve topic to aaaa1111" -> bookmark set -r <h1> -- topic
	prevWrites = runner.writeCount()
	if err := tt.Click(moveToH1); err != nil {
		t.Fatalf("Click %s: %v", moveToH1, err)
	}
	pumpFramesUntil(t, tt, 2*time.Second, func() bool {
		return runner.writeCount() > prevWrites
	}, "conflict set write")
	if got, want := runner.lastWrite(), []string{"bookmark", "set", "-r", h1, "--", "topic"}; !slices.Equal(got, want) {
		t.Fatalf("conflict resolve set args = %v, want %v", got, want)
	}

	// Create bookmark via input + Create Bookmark button
	if err := tt.Focus("New bookmark name"); err != nil {
		t.Fatalf("Focus New bookmark name: %v", err)
	}
	tt.Type("fresh-bm")
	tt.Frame()
	prevWrites = runner.writeCount()
	if err := tt.Click("Create Bookmark"); err != nil {
		t.Fatalf("Click Create Bookmark: %v", err)
	}
	pumpFramesUntil(t, tt, 2*time.Second, func() bool {
		return runner.writeCount() > prevWrites
	}, "bookmark create write")
	if got, want := runner.lastWrite(), []string{"bookmark", "create", "-r", mainHash, "--", "fresh-bm"}; !slices.Equal(got, want) {
		t.Fatalf("bookmark create args = %v, want %v", got, want)
	}

	// Set main
	prevWrites = runner.writeCount()
	if err := tt.Click("Set main"); err != nil {
		t.Fatalf("Click Set main: %v", err)
	}
	pumpFramesUntil(t, tt, 2*time.Second, func() bool {
		return runner.writeCount() > prevWrites
	}, "bookmark set write")
	if got, want := runner.lastWrite(), []string{"bookmark", "set", "-r", mainHash, "--", "main"}; !slices.Equal(got, want) {
		t.Fatalf("bookmark set args = %v, want %v", got, want)
	}

	// Move main -> opens confirmation dialog -> click Confirm Move
	prevWrites = runner.writeCount()
	if err := tt.Click("Move main"); err != nil {
		t.Fatalf("Click Move main: %v", err)
	}
	pumpFramesUntil(t, tt, 2*time.Second, func() bool {
		_, ok := tt.Find("Confirm Move")
		return ok
	}, "Move confirmation dialog")
	if err := tt.Click("Confirm Move"); err != nil {
		t.Fatalf("Click Confirm Move: %v", err)
	}
	pumpFramesUntil(t, tt, 2*time.Second, func() bool {
		return runner.writeCount() > prevWrites
	}, "bookmark move write")
	if got, want := runner.lastWrite(), []string{"bookmark", "move", "-t", mainHash, "--", "main"}; !slices.Equal(got, want) {
		t.Fatalf("bookmark move args = %v, want %v", got, want)
	}

	// Rename main -> opens rename modal -> edit input -> Save Rename
	if err := tt.Click("Rename main"); err != nil {
		t.Fatalf("Click Rename main: %v", err)
	}
	pumpFramesUntil(t, tt, 2*time.Second, func() bool {
		_, ok := tt.Find("Save Rename")
		return ok
	}, "Rename modal")
	m.BookmarksState.RenameNew.Set("main-v2")
	tt.Frame()
	prevWrites = runner.writeCount()
	if err := tt.Click("Save Rename"); err != nil {
		t.Fatalf("Click Save Rename: %v", err)
	}
	pumpFramesUntil(t, tt, 2*time.Second, func() bool {
		return runner.writeCount() > prevWrites
	}, "bookmark rename write")
	if got, want := runner.lastWrite(), []string{"bookmark", "rename", "--", "main", "main-v2"}; !slices.Equal(got, want) {
		t.Fatalf("bookmark rename args = %v, want %v", got, want)
	}

	// Delete main
	prevWrites = runner.writeCount()
	if err := tt.Click("Delete main"); err != nil {
		t.Fatalf("Click Delete main: %v", err)
	}
	pumpFramesUntil(t, tt, 2*time.Second, func() bool {
		return runner.writeCount() > prevWrites
	}, "bookmark delete write")
	if got, want := runner.lastWrite(), []string{"bookmark", "delete", "--", "main"}; !slices.Equal(got, want) {
		t.Fatalf("bookmark delete args = %v, want %v", got, want)
	}

	// Forget main
	prevWrites = runner.writeCount()
	if err := tt.Click("Forget main"); err != nil {
		t.Fatalf("Click Forget main: %v", err)
	}
	pumpFramesUntil(t, tt, 2*time.Second, func() bool {
		return runner.writeCount() > prevWrites
	}, "bookmark forget write")
	if got, want := runner.lastWrite(), []string{"bookmark", "forget", "--", "main"}; !slices.Equal(got, want) {
		t.Fatalf("bookmark forget args = %v, want %v", got, want)
	}

	// Track remote bookmark
	prevWrites = runner.writeCount()
	if err := tt.Click("Track feature@origin"); err != nil {
		t.Fatalf("Click Track feature@origin: %v", err)
	}
	pumpFramesUntil(t, tt, 2*time.Second, func() bool {
		return runner.writeCount() > prevWrites
	}, "bookmark track write")
	if got, want := runner.lastWrite(), []string{"bookmark", "track", "--", "feature@origin"}; !slices.Equal(got, want) {
		t.Fatalf("bookmark track args = %v, want %v", got, want)
	}

	// Untrack remote bookmark
	prevWrites = runner.writeCount()
	if err := tt.Click("Untrack tracked-br@origin"); err != nil {
		t.Fatalf("Click Untrack tracked-br@origin: %v", err)
	}
	pumpFramesUntil(t, tt, 2*time.Second, func() bool {
		return runner.writeCount() > prevWrites
	}, "bookmark untrack write")
	if got, want := runner.lastWrite(), []string{"bookmark", "untrack", "--", "tracked-br@origin"}; !slices.Equal(got, want) {
		t.Fatalf("bookmark untrack args = %v, want %v", got, want)
	}

	// Toggling ShowGitRemote reveals @git remote bookmarks.
	m.ToggleGitRemote()
	pumpFramesUntil(t, tt, 2*time.Second, func() bool {
		return tt.HasText("hidden-git@git")
	}, "@git remote visible after toggle")

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %s", fmt.Sprintf("%v", u))
	}
}
