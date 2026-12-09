package views_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/views/bookmarks"
	logview "github.com/M1n-74316D65/jj-cliente/internal/views/log"
	"github.com/M1n-74316D65/jj-cliente/internal/views/workspace"
)

func performDragWithMods(t *testing.T, tt *ui.Tester, mods ui.Modifiers, from, to ui.Point, wantOverlay string) {
	t.Helper()
	tt.HoldModifiers(mods)
	defer tt.HoldModifiers(0)

	tt.PressButton(from, 0, 1)
	tt.MoveTo(ui.Point{X: from.X + 16, Y: from.Y + 4})
	tt.MoveTo(to)

	if wantOverlay != "" && !tt.HasText(wantOverlay) {
		t.Fatalf("expected hover overlay %q mid-drag at %v (mods=%v), texts=%v", wantOverlay, to, mods, tt.Texts())
	}
	tt.ReleaseButton(to, 0)
}

func TestWorkspace_DnDRebaseAndSquashZonesAndModifiers(t *testing.T) {
	wsDir := t.TempDir()
	jjRepoDir := filepath.Join(wsDir, ".jj", "repo")
	if err := os.MkdirAll(filepath.Join(jjRepoDir, "op_store"), 0o755); err != nil {
		t.Fatal(err)
	}

	c1 := "1111111111111111"
	c2 := "2222222222222222"
	c3 := "3333333333333333"

	runner := &rbFakeRunner{
		rows: []jj.CommitNode{
			{
				CommitID:    c1,
				ChangeID:    "aaaaaaaa",
				Subject:     "top work",
				Author:      jj.Signature{Name: "Test", Email: "test@example.com"},
				ChangeShort: jj.Shortest{Prefix: "aaa", Rest: "aaaaa"},
				CommitShort: jj.Shortest{Prefix: "1111", Rest: "1111"},
				WC:          true,
				Parents:     []string{c2},
			},
			{
				CommitID:    c2,
				ChangeID:    "bbbbbbbb",
				Subject:     "middle feature",
				Author:      jj.Signature{Name: "Test", Email: "test@example.com"},
				ChangeShort: jj.Shortest{Prefix: "bbb", Rest: "bbbbb"},
				CommitShort: jj.Shortest{Prefix: "2222", Rest: "2222"},
				Parents:     []string{c3},
			},
			{
				CommitID:    c3,
				ChangeID:    "cccccccc",
				Subject:     "base target",
				Author:      jj.Signature{Name: "Test", Email: "test@example.com"},
				ChangeShort: jj.Shortest{Prefix: "ccc", Rest: "ccccc"},
				CommitShort: jj.Shortest{Prefix: "3333", Rest: "3333"},
			},
		},
	}

	prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
	svc := repo.NewService(repo.ServiceOptions{
		Layout:  jj.WorkspaceLayout{WorkspaceRoot: wsDir, RepoDir: jjRepoDir},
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
		return len(m.RawRows.Peek()) == 3 && m.SelectedCommitID.Peek() == c1
	}, "initial 3-row load")

	dragA, ok := tt.Find("Drag aaaaaaaa")
	if !ok {
		t.Fatalf("Drag aaaaaaaa handle not found, access=%v", tt.AccessAll())
	}
	dragB, ok := tt.Find("Drag bbbbbbbb")
	if !ok {
		t.Fatalf("Drag bbbbbbbb handle not found, access=%v", tt.AccessAll())
	}
	dragC, ok := tt.Find("Drag cccccccc")
	if !ok {
		t.Fatalf("Drag cccccccc handle not found, access=%v", tt.AccessAll())
	}

	fromA := dragA.Center()
	rowBCenterY := dragB.Center().Y
	targetBX := dragB.X + 120

	type zoneCase struct {
		name  string
		yOff  float32
		dFlag string
	}
	zones := []zoneCase{
		{name: "ZoneBefore", yOff: -22, dFlag: "-B"},
		{name: "ZoneOnto", yOff: 0, dFlag: "-o"},
		{name: "ZoneAfter", yOff: 22, dFlag: "-A"},
	}

	// Test 3 zones x 3 modifiers: none (-r), Shift (-s), Alt (squash).
	for _, z := range zones {
		to := ui.Point{X: targetBX, Y: rowBCenterY + z.yOff}

		// 1) No modifier -> rebase -r (immediate single-rev execution)
		prevWrites := runner.writeCount()
		wantOverlay := fmt.Sprintf("jj rebase -r aaaaaaaa %s bbbbbbbb", z.dFlag)
		performDragWithMods(t, tt, 0, fromA, to, wantOverlay)
		pumpFramesUntil(t, tt, 2*time.Second, func() bool {
			return runner.writeCount() > prevWrites
		}, "dnd -r "+z.name)
		if got, want := runner.lastWrite(), []string{"rebase", "-r", c1, z.dFlag, c2}; !slices.Equal(got, want) {
			t.Fatalf("%s mods=0 write = %v, want %v", z.name, got, want)
		}

		// 2) Shift -> rebase -s (immediate single-rev execution)
		prevWrites = runner.writeCount()
		wantOverlay = fmt.Sprintf("jj rebase -s aaaaaaaa %s bbbbbbbb", z.dFlag)
		performDragWithMods(t, tt, ui.Shift, fromA, to, wantOverlay)
		pumpFramesUntil(t, tt, 2*time.Second, func() bool {
			return runner.writeCount() > prevWrites
		}, "dnd -s "+z.name)
		if got, want := runner.lastWrite(), []string{"rebase", "-s", c1, z.dFlag, c2}; !slices.Equal(got, want) {
			t.Fatalf("%s mods=Shift write = %v, want %v", z.name, got, want)
		}

		// 3) Alt -> squash -f -t -u (opens Confirm Squash? dialog)
		prevWrites = runner.writeCount()
		wantOverlay = "jj squash -f aaaaaaaa -t bbbbbbbb -u"
		performDragWithMods(t, tt, ui.Alt, fromA, to, wantOverlay)
		pumpFramesUntil(t, tt, 2*time.Second, func() bool {
			_, found := tt.Find("Confirm Drop")
			return found
		}, "Confirm Squash dialog "+z.name)
		if err := tt.Click("Confirm Drop"); err != nil {
			t.Fatalf("Click Confirm Drop for squash: %v", err)
		}
		pumpFramesUntil(t, tt, 2*time.Second, func() bool {
			return runner.writeCount() > prevWrites
		}, "dnd squash "+z.name)
		if got, want := runner.lastWrite(), []string{"squash", "-f", c1, "-t", c2, "-u"}; !slices.Equal(got, want) {
			t.Fatalf("%s mods=Alt write = %v, want %v", z.name, got, want)
		}
	}

	// Multi-selection drag -> confirms multiple IDs.
	m.SelectedSet.Clear()
	m.SelectedSet.Add(c1)
	m.SelectedSet.Add(c2)
	tt.Frame()

	toC := ui.Point{X: dragC.X + 120, Y: dragC.Center().Y}
	prevWrites := runner.writeCount()
	performDragWithMods(t, tt, 0, fromA, toC, "jj rebase -r 2 revisions -o cccccccc")
	pumpFramesUntil(t, tt, 2*time.Second, func() bool {
		_, found := tt.Find("Confirm Drop")
		return found
	}, "Confirm Rebase multi-selection dialog")
	if err := tt.Click("Confirm Drop"); err != nil {
		t.Fatalf("Click Confirm Drop multi: %v", err)
	}
	pumpFramesUntil(t, tt, 2*time.Second, func() bool {
		return runner.writeCount() > prevWrites
	}, "dnd multi rebase write")
	if got, want := runner.lastWrite(), []string{"rebase", "-r", c1, "-r", c2, "-o", c3}; !slices.Equal(got, want) {
		t.Fatalf("multi drag write = %v, want %v", got, want)
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
}

func TestWorkspace_DnDBookmarkCardOntoLogRow(t *testing.T) {
	wsDir := t.TempDir()
	jjRepoDir := filepath.Join(wsDir, ".jj", "repo")
	if err := os.MkdirAll(filepath.Join(jjRepoDir, "op_store"), 0o755); err != nil {
		t.Fatal(err)
	}

	c1 := "1111111111111111"
	c2 := "2222222222222222"

	runner := &bmAndLogRunner{
		rows: []jj.CommitNode{
			{
				CommitID:    c1,
				ChangeID:    "aaaaaaaa",
				Subject:     "top work",
				Author:      jj.Signature{Name: "Test", Email: "test@example.com"},
				ChangeShort: jj.Shortest{Prefix: "aaa", Rest: "aaaaa"},
				CommitShort: jj.Shortest{Prefix: "1111", Rest: "1111"},
				WC:          true,
				Parents:     []string{c2},
			},
			{
				CommitID:    c2,
				ChangeID:    "bbbbbbbb",
				Subject:     "target commit",
				Author:      jj.Signature{Name: "Test", Email: "test@example.com"},
				ChangeShort: jj.Shortest{Prefix: "bbb", Rest: "bbbbb"},
				CommitShort: jj.Shortest{Prefix: "2222", Rest: "2222"},
			},
		},
		bookmarks: []jj.BookmarkRef{
			{Name: "topic", Target: []*string{&c1}, Present: true},
		},
	}

	prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
	svc := repo.NewService(repo.ServiceOptions{
		Layout:  jj.WorkspaceLayout{WorkspaceRoot: wsDir, RepoDir: jjRepoDir},
		Version: jj.Version{Major: 0, Minor: 48, Patch: 0, Raw: "jj 0.48.0"},
		Runner:  runner,
	})
	m := workspace.NewModel(svc, prefs, nil)
	t.Cleanup(func() {
		m.Close()
		svc.Close()
	})

	movedCh := make(chan [2]string, 1)
	m.LogState.OnDropBookmark = func(name, targetID string) {
		m.ConfirmMoveBookmark(name, targetID)
		movedCh <- [2]string{name, targetID}
	}

	tt := ui.NewTester(func() {
		c := ui.Current()
		m.Post = c.Post
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(360), s.Height(s.Fill)).Children(func() {
				bookmarks.View(m.BookmarksState)
			})
			ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				logview.View(m.LogState)
			})
		})
	}, 1280, 900)
	t.Cleanup(tt.Close)

	m.Refresh()
	m.RefreshBookmarks()
	pumpFramesUntil(t, tt, 3*time.Second, func() bool {
		return tt.HasText("topic") && tt.HasText("target commit")
	}, "bookmark + log side-by-side render")

	bmRect, ok := tt.Find("topic")
	if !ok {
		t.Fatalf("bookmark pill 'topic' not found")
	}
	rowB, ok := tt.Find("target commit")
	if !ok {
		t.Fatalf("log row 'target commit' not found")
	}
	toB := ui.Point{X: rowB.X + 40, Y: rowB.Center().Y}
	performDragWithMods(t, tt, 0, bmRect.Center(), toB, "jj bookmark move -t bbbbbbbb -- topic")

	select {
	case got := <-movedCh:
		if got[0] != "topic" || got[1] != c2 {
			t.Fatalf("bookmark drop = %v, want [topic %s]", got, c2)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for OnDropBookmark callback")
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
}

type bmAndLogRunner struct {
	rbFakeRunner
	bookmarks []jj.BookmarkRef
}

func (r *bmAndLogRunner) Read(ctx context.Context, args ...string) (jj.Result, error) {
	if findSubcmd(args) == "bookmark" {
		bfr := &bmFakeRunner{bookmarks: r.bookmarks}
		return bfr.Read(ctx, args...)
	}
	return r.rbFakeRunner.Read(ctx, args...)
}
