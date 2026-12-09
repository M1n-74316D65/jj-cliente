package views_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/fakejj"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
)

type fakeWorkflowSnap struct {
	commits   []jj.CommitNode
	descs     map[string]string
	bookmarks []jj.BookmarkRef
}

type fakeWorkflowRepo struct {
	mu      sync.Mutex
	commits []jj.CommitNode // top-to-bottom order
	descs   map[string]string
	bms     []jj.BookmarkRef
	history []fakeWorkflowSnap
	redo    []fakeWorkflowSnap
	seq     int
	opSeq   int
}

func newFakeWorkflowRepo() *fakeWorkflowRepo {
	rootID := jj.RootCommitID
	baseID := strings.Repeat("1", 40)
	return &fakeWorkflowRepo{
		commits: []jj.CommitNode{
			{
				CommitID:    baseID,
				CommitShort: jj.Shortest{Prefix: "11", Rest: "111111"},
				ChangeID:    "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
				ChangeShort: jj.Shortest{Prefix: "aa", Rest: "aaaaaa"},
				WC:          true,
				Parents:     []string{rootID},
				Subject:     "initial",
			},
			{
				CommitID:    rootID,
				CommitShort: jj.Shortest{Prefix: "00", Rest: "000000"},
				ChangeID:    "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz",
				ChangeShort: jj.Shortest{Prefix: "zz", Rest: "zzzzzz"},
				Immutable:   true,
				Empty:       true,
				Root:        true,
			},
		},
		descs: map[string]string{baseID: "initial"},
		opSeq: 1,
	}
}

func (r *fakeWorkflowRepo) cloneSnap() fakeWorkflowSnap {
	cs := make([]jj.CommitNode, len(r.commits))
	copy(cs, r.commits)
	for i := range cs {
		cs[i].Parents = slices.Clone(cs[i].Parents)
		cs[i].LocalBookmarks = slices.Clone(cs[i].LocalBookmarks)
	}
	ds := make(map[string]string, len(r.descs))
	for k, v := range r.descs {
		ds[k] = v
	}
	bms := slices.Clone(r.bms)
	return fakeWorkflowSnap{commits: cs, descs: ds, bookmarks: bms}
}

func (r *fakeWorkflowRepo) restore(s fakeWorkflowSnap) {
	r.commits = s.commits
	r.descs = s.descs
	r.bms = s.bookmarks
}

func (r *fakeWorkflowRepo) recordUndoLocked() {
	r.history = append(r.history, r.cloneSnap())
	r.redo = nil
	r.opSeq++
}

func (r *fakeWorkflowRepo) syncBookmarkTagsLocked() {
	for i := range r.commits {
		r.commits[i].LocalBookmarks = nil
		for _, bm := range r.bms {
			if bm.Remote == "" && len(bm.Target) > 0 && bm.Target[0] != nil && *bm.Target[0] == r.commits[i].CommitID {
				r.commits[i].LocalBookmarks = append(r.commits[i].LocalBookmarks, jj.BookmarkRef{Name: bm.Name})
			}
		}
	}
}

func (r *fakeWorkflowRepo) makeRunner() *fakejj.Runner {
	return &fakejj.Runner{
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			if len(args) >= 2 && args[0] == "op" && args[1] == "log" {
				return jj.Result{Stdout: []byte(fmt.Sprintf("op%d", r.opSeq))}, nil
			}
			if len(args) >= 2 && args[0] == "bookmark" && args[1] == "list" {
				var lines []string
				for _, bm := range r.bms {
					var target []string
					for _, tp := range bm.Target {
						if tp == nil {
							target = append(target, "null")
						} else {
							target = append(target, fmt.Sprintf("%q", *tp))
						}
					}
					lines = append(lines, fmt.Sprintf(`{"name":%q,"remote":%q,"target":[%s],"present":true,"conflict":%v,"synced":true}`,
						bm.Name, bm.Remote, strings.Join(target, ","), bm.Conflict))
				}
				return jj.Result{Stdout: []byte(strings.Join(lines, "\n"))}, nil
			}
			tpl := argAfter(args, "-T")
			if strings.Contains(tpl, `\"description\":`) {
				rev := argAfter(args, "-r")
				if strings.HasPrefix(rev, "change_id(") {
					chg := strings.TrimSuffix(strings.TrimPrefix(rev, "change_id("), ")")
					var out []string
					for _, c := range r.commits {
						if c.ChangeID == chg {
							out = append(out, encodeDetailsLine(nodeToDetails(c, r.descs[c.CommitID])))
						}
					}
					return jj.Result{Stdout: []byte(strings.Join(out, "\n"))}, nil
				}
				for _, c := range r.commits {
					if c.CommitID == rev {
						return jj.Result{Stdout: []byte(encodeDetailsLine(nodeToDetails(c, r.descs[c.CommitID])))}, nil
					}
				}
				return jj.Result{}, nil
			}
			return jj.Result{}, nil
		},
		OnStream: func(_ context.Context, fn jj.StreamFunc, _ ...string) (jj.Result, error) {
			r.mu.Lock()
			cs := r.cloneSnap().commits
			r.mu.Unlock()
			for i, c := range cs {
				glyph := "○ "
				if c.WC {
					glyph = "@ "
				} else if c.Root {
					glyph = "◆ "
				}
				if err := fn([]byte(encodeLogLine(glyph, c))); err != nil {
					return jj.Result{}, err
				}
				_ = i
			}
			return jj.Result{}, nil
		},
		OnWriteStdin: func(_ context.Context, stdin []byte, args ...string) (jj.Result, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			if len(args) > 0 && args[0] == "describe" {
				r.recordUndoLocked()
				rev := argAfter(args, "-r")
				text := string(stdin)
				r.descs[rev] = text
				subj := strings.SplitN(strings.TrimSpace(text), "\n", 2)[0]
				for i := range r.commits {
					if r.commits[i].CommitID == rev {
						r.commits[i].Subject = subj
					}
				}
				return jj.Result{}, nil
			}
			return jj.Result{}, nil
		},
		OnWrite: func(_ context.Context, args ...string) (jj.Result, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			if len(args) == 0 {
				return jj.Result{}, nil
			}
			switch args[0] {
			case "new":
				r.recordUndoLocked()
				parent := argAfter(args, "-r")
				if parent == "" {
					parent = r.commits[0].CommitID
				}
				r.seq++
				d := fmt.Sprintf("%x", 1+r.seq)
				if len(d) > 1 {
					d = d[len(d)-1:]
				}
				cid := strings.Repeat(d, 40)
				chChar := string(rune('b' + r.seq))
				chg := strings.Repeat(chChar, 32)
				for i := range r.commits {
					r.commits[i].WC = false
				}
				newNode := jj.CommitNode{
					CommitID:    cid,
					CommitShort: jj.Shortest{Prefix: strings.Repeat(d, 2), Rest: strings.Repeat(d, 6)},
					ChangeID:    chg,
					ChangeShort: jj.Shortest{Prefix: strings.Repeat(chChar, 2), Rest: strings.Repeat(chChar, 6)},
					WC:          true,
					Empty:       true,
					Parents:     []string{parent},
					Subject:     fmt.Sprintf("node-%d", r.seq),
				}
				r.descs[cid] = newNode.Subject
				r.commits = append([]jj.CommitNode{newNode}, r.commits...)
			case "rebase":
				r.recordUndoLocked()
				src := argAfter(args, "-r")
				onto := argAfter(args, "-o")
				for i := range r.commits {
					if r.commits[i].CommitID == src {
						r.commits[i].Parents = []string{onto}
					}
				}
			case "squash":
				r.recordUndoLocked()
				from := argAfter(args, "-f")
				into := argAfter(args, "-t")
				idx := -1
				for i, c := range r.commits {
					if c.CommitID == from {
						idx = i
						break
					}
				}
				if idx >= 0 {
					wasWC := r.commits[idx].WC
					r.commits = slices.Delete(r.commits, idx, idx+1)
					if wasWC {
						for i := range r.commits {
							if r.commits[i].CommitID == into {
								r.commits[i].WC = true
							}
						}
					}
				}
			case "bookmark":
				if len(args) >= 2 && args[1] == "create" {
					r.recordUndoLocked()
					rev := argAfter(args, "-r")
					name := args[len(args)-1]
					r.bms = append(r.bms, jj.BookmarkRef{
						Name:    name,
						Target:  []*string{&rev},
						Present: true,
					})
					r.syncBookmarkTagsLocked()
				} else if len(args) >= 2 && args[1] == "move" {
					r.recordUndoLocked()
					toRev := argAfter(args, "-t")
					name := args[len(args)-1]
					for i := range r.bms {
						if r.bms[i].Name == name {
							cp := toRev
							r.bms[i].Target = []*string{&cp}
						}
					}
					r.syncBookmarkTagsLocked()
				}
			case "converge":
				r.recordUndoLocked()
				keptFirst := false
				var filtered []jj.CommitNode
				for _, c := range r.commits {
					if c.Divergent {
						if !keptFirst {
							keptFirst = true
							c.Divergent = false
							c.ChangeOffset = nil
							filtered = append(filtered, c)
						}
						continue
					}
					filtered = append(filtered, c)
				}
				r.commits = filtered
			case "undo":
				if len(r.history) > 0 {
					r.redo = append(r.redo, r.cloneSnap())
					prev := r.history[len(r.history)-1]
					r.history = r.history[:len(r.history)-1]
					r.restore(prev)
					r.opSeq++
				}
			case "redo":
				if len(r.redo) > 0 {
					r.history = append(r.history, r.cloneSnap())
					next := r.redo[len(r.redo)-1]
					r.redo = r.redo[:len(r.redo)-1]
					r.restore(next)
					r.opSeq++
				}
			}
			return jj.Result{}, nil
		},
	}
}

func (r *fakeWorkflowRepo) injectDivergence(commitID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.commits {
		if r.commits[i].CommitID == commitID {
			off0, off1 := 0, 1
			r.commits[i].Divergent = true
			r.commits[i].ChangeOffset = &off0
			copyNode := r.commits[i]
			copyNode.CommitID = strings.Repeat("d", 40)
			copyNode.CommitShort = jj.Shortest{Prefix: "dd", Rest: "dddddd"}
			copyNode.WC = false
			copyNode.ChangeOffset = &off1
			r.descs[copyNode.CommitID] = r.descs[commitID]
			r.commits = append([]jj.CommitNode{copyNode}, r.commits...)
			break
		}
	}
}

func TestWorkspace_M2ScriptedWorkflowAndCommandLog(t *testing.T) {
	wf := newFakeWorkflowRepo()
	runner := wf.makeRunner()

	_, model := newTestWorkspaceService(t, jj.WorkspaceLayout{
		WorkspaceRoot: "/tmp/wf-repo",
	}, runner)

	tt := ui.NewTester(model.View, 1280, 900)
	t.Cleanup(tt.Close)

	waitUI(t, tt, "initial revision loaded", func() bool {
		_, hasDesc := tt.Find("Revision description")
		return tt.HasExactText("initial") &&
			model.SelectedCommitID.Peek() != "" &&
			!model.LoadingLog.Peek() &&
			!model.LoadingRev.Peek() &&
			hasDesc
	})

	writeCount := func(prefix string) int {
		n := 0
		for _, e := range model.CmdEntries.Peek() {
			if e.IsWrite && len(e.Args) > 0 && e.Args[0] == prefix {
				n++
			}
		}
		return n
	}

	// 1. Describe @
	if err := tt.Focus("Revision description"); err != nil {
		t.Fatalf("Focus Revision description: %v", err)
	}
	model.DescribeState.DraftText.Set("feat: M2 headline")
	tt.Frame()
	if err := tt.Click("Describe (⌘S)"); err != nil {
		t.Fatalf("Click Describe: %v", err)
	}
	waitUI(t, tt, "describe recorded", func() bool {
		return writeCount("describe") == 1 && tt.HasExactText("feat: M2 headline")
	})

	// 2. New x3 via key N on Revisions list
	for step := 1; step <= 3; step++ {
		if err := tt.Focus("Revisions"); err != nil {
			t.Fatalf("Focus Revisions (%d): %v", step, err)
		}
		tt.Key(0, ui.KeyN)
		want := step
		waitUI(t, tt, fmt.Sprintf("new #%d", step), func() bool {
			return writeCount("new") == want && !model.LoadingLog.Peek()
		})
	}
	baseID := strings.Repeat("1", 40)
	c1 := strings.Repeat("2", 40)
	c2 := strings.Repeat("3", 40)
	c3 := strings.Repeat("4", 40)

	// 3. Drag-rebase c3 onto c1
	waitUI(t, tt, "drag handles c3 and c1 visible", func() bool {
		_, ok1 := tt.Find("Drag eeeeeeee")
		_, ok2 := tt.Find("Drag cccccccc")
		return ok1 && ok2
	})
	dragC3, ok := tt.Find("Drag eeeeeeee")
	targetC1, ok2 := tt.Find("Drag cccccccc")
	if !ok || !ok2 {
		t.Fatalf("expected drag handles for eeeeeeee and cccccccc; texts=%v", tt.Texts())
	}
	from := dragC3.Center()
	to := ui.Point{X: targetC1.X + 120, Y: targetC1.Center().Y}
	tt.PressButton(from, 0, 1)
	tt.MoveTo(ui.Point{X: from.X + 16, Y: from.Y + 4})
	tt.MoveTo(to)
	tt.ReleaseButton(to, 0)
	waitUI(t, tt, "drag-rebase executed", func() bool {
		return writeCount("rebase") == 1 && !model.LoadingLog.Peek()
	})

	// 4. Alt-drag squash c2 into c1
	waitUI(t, tt, "drag handles c2 and c1 visible", func() bool {
		_, ok1 := tt.Find("Drag dddddddd")
		_, ok2 := tt.Find("Drag cccccccc")
		return ok1 && ok2
	})
	dragC2, ok := tt.Find("Drag dddddddd")
	targetC1, ok2 = tt.Find("Drag cccccccc")
	if !ok || !ok2 {
		t.Fatalf("expected drag handles for dddddddd and cccccccc; texts=%v", tt.Texts())
	}
	tt.HoldModifiers(ui.Alt)
	from = dragC2.Center()
	to = ui.Point{X: targetC1.X + 120, Y: targetC1.Center().Y}
	tt.PressButton(from, 0, 1)
	tt.MoveTo(ui.Point{X: from.X + 16, Y: from.Y + 4})
	tt.MoveTo(to)
	tt.ReleaseButton(to, 0)
	tt.HoldModifiers(0)
	waitUI(t, tt, "squash confirmation open", func() bool {
		return tt.HasExactText("Confirm Drop")
	})
	if err := tt.Click("Confirm Drop"); err != nil {
		t.Fatalf("Click Confirm Drop: %v", err)
	}
	waitUI(t, tt, "squash recorded", func() bool {
		return writeCount("squash") == 1 && !model.LoadingLog.Peek()
	})
	_ = c2

	// 5. Bookmark create at c1, then select baseID and move bookmark
	model.SelectedCommitID.Set(c1)
	tt.Frame()
	if err := tt.Click("Bookmarks"); err != nil {
		t.Fatalf("Click Bookmarks tab: %v", err)
	}
	if err := tt.Focus("New bookmark name"); err != nil {
		t.Fatalf("Focus New bookmark name: %v", err)
	}
	tt.Type("topic")
	if err := tt.Click("Create Bookmark"); err != nil {
		t.Fatalf("Click Create Bookmark: %v", err)
	}
	waitUI(t, tt, "bookmark create recorded", func() bool {
		_, hasMove := tt.Find("Move topic")
		return writeCount("bookmark") == 1 && !model.BookmarksState.Loading.Peek() && hasMove
	})
	model.SelectedCommitID.Set(baseID)
	tt.Frame()
	waitUI(t, tt, "Move topic ready for selected base", func() bool {
		_, hasMove := tt.Find("Move topic")
		return !model.BookmarksState.Loading.Peek() && hasMove
	})
	if err := tt.Click("Move topic"); err != nil {
		t.Fatalf("Click Move topic: %v", err)
	}
	if err := tt.Click("Confirm Move"); err != nil {
		t.Fatalf("Click Confirm Move: %v", err)
	}
	waitUI(t, tt, "bookmark move recorded", func() bool {
		return writeCount("bookmark") == 2 && !model.BookmarksState.Loading.Peek()
	})

	// 6. Switch to Log, inject divergence on c3, open Divergence modal, Converge
	if err := tt.Click("Log"); err != nil {
		t.Fatalf("Click Log tab: %v", err)
	}
	wf.injectDivergence(c3)
	model.Refresh()
	waitUI(t, tt, "divergent badge visible", func() bool {
		return tt.HasExactText("divergent")
	})
	if err := tt.Click("divergent"); err != nil {
		t.Fatalf("Click divergent pill: %v", err)
	}
	waitUI(t, tt, "divergence modal loaded", func() bool {
		return tt.HasExactText("Converge") && !model.DivergenceState.Loading.Peek()
	})
	if err := tt.Click("Converge"); err != nil {
		t.Fatalf("Click Converge: %v", err)
	}
	waitUI(t, tt, "converge completed", func() bool {
		return writeCount("converge") == 1 && !tt.HasExactText("Converge")
	})

	// 7. Undo x2 -> Redo x1
	if err := tt.Click("Undo"); err != nil {
		t.Fatalf("Click Undo 1: %v", err)
	}
	waitUI(t, tt, "undo 1 completed", func() bool {
		return writeCount("undo") == 1 && !model.LoadingLog.Peek() && !model.LoadingRev.Peek()
	})
	if err := tt.Click("Undo"); err != nil {
		t.Fatalf("Click Undo 2: %v", err)
	}
	waitUI(t, tt, "undo 2 completed", func() bool {
		return writeCount("undo") == 2 && !model.LoadingLog.Peek() && !model.LoadingRev.Peek()
	})
	if err := tt.Click("Redo"); err != nil {
		t.Fatalf("Click Redo: %v", err)
	}
	waitUI(t, tt, "redo completed", func() bool {
		return writeCount("redo") == 1 && !model.LoadingLog.Peek() && !model.LoadingRev.Peek()
	})

	// Assert Command Log contains the literal jj write argvs in exact order.
	var writeCmds [][]string
	for _, e := range model.CmdEntries.Peek() {
		if e.IsWrite {
			writeCmds = append(writeCmds, e.Args)
		}
	}
	wantPrefixes := [][]string{
		{"describe", "-r", baseID, "--stdin"},
		{"new"},
		{"new"},
		{"new"},
		{"rebase", "-r", c3, "-o", c1},
		{"squash", "-f", c2, "-t", c1, "-u"},
		{"bookmark", "create", "-r", c1, "--", "topic"},
		{"bookmark", "move", "-t", baseID, "--", "topic"},
		{"converge", "-r", "change_id(eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee)", "--no-interactive"},
		{"undo"},
		{"undo"},
		{"redo"},
	}
	if len(writeCmds) != len(wantPrefixes) {
		t.Fatalf("write command log length = %d, want %d\ngot:  %v\nwant: %v", len(writeCmds), len(wantPrefixes), writeCmds, wantPrefixes)
	}
	for i, want := range wantPrefixes {
		if len(want) == 1 && want[0] == "new" {
			if len(writeCmds[i]) < 1 || writeCmds[i][0] != "new" {
				t.Fatalf("cmd[%d] = %v, want jj new ...", i, writeCmds[i])
			}
			continue
		}
		if !slices.Equal(writeCmds[i], want) {
			t.Fatalf("cmd[%d] = %v, want %v", i, writeCmds[i], want)
		}
	}
	var _ = repo.CommandEntry{}
	assertZeroUntracked(t, tt)
}

func TestWorkspace_EmptyInitRepoRootImmutable(t *testing.T) {
	wcID := strings.Repeat("a", 40)
	rootID := jj.RootCommitID
	wcNode := jj.CommitNode{
		CommitID:    wcID,
		CommitShort: jj.Shortest{Prefix: "aa", Rest: "aaaaaa"},
		ChangeID:    "qqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqq",
		ChangeShort: jj.Shortest{Prefix: "qq", Rest: "qqqqqq"},
		WC:          true,
		Empty:       true,
		Parents:     []string{rootID},
	}
	rootNode := jj.CommitNode{
		CommitID:    rootID,
		CommitShort: jj.Shortest{Prefix: "00", Rest: "000000"},
		ChangeID:    "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz",
		ChangeShort: jj.Shortest{Prefix: "zz", Rest: "zzzzzz"},
		Immutable:   true,
		Empty:       true,
		Root:        true,
	}
	runner := &fakejj.Runner{
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			if len(args) >= 2 && args[0] == "op" && args[1] == "log" {
				return jj.Result{Stdout: []byte("op1")}, nil
			}
			tpl := argAfter(args, "-T")
			if strings.Contains(tpl, `\"description\":`) {
				if argAfter(args, "-r") == rootID {
					return jj.Result{Stdout: []byte(encodeDetailsLine(nodeToDetails(rootNode, "")))}, nil
				}
				return jj.Result{Stdout: []byte(encodeDetailsLine(nodeToDetails(wcNode, "")))}, nil
			}
			return jj.Result{}, nil
		},
		OnStream: func(_ context.Context, fn jj.StreamFunc, _ ...string) (jj.Result, error) {
			_ = fn([]byte(encodeLogLine("@ ", wcNode)))
			_ = fn([]byte(encodeLogLine("◆ ", rootNode)))
			return jj.Result{}, nil
		},
	}

	_, model := newTestWorkspaceService(t, jj.WorkspaceLayout{WorkspaceRoot: "/tmp/empty-init"}, runner)
	tt := ui.NewTester(model.View, 1100, 700)
	t.Cleanup(tt.Close)

	waitUI(t, tt, "empty init repo rendered", func() bool {
		return tt.HasExactText("root") && tt.HasExactText("@") && tt.HasText("(no description set)")
	})
	if tt.HasExactText("Drag zzzzzzzz") {
		t.Fatalf("immutable root row should not render a drag handle")
	}
	for _, disabledItem := range []string{"Abandon", "Squash into parent", "Rebase…", "Revert", "Restore from parent…"} {
		if err := tt.RightClick("root"); err != nil {
			t.Fatalf("right-click root: %v", err)
		}
		if err := tt.ChooseMenuItem(disabledItem); err == nil {
			t.Fatalf("expected root menu item %q to be disabled", disabledItem)
		}
	}
	assertZeroUntracked(t, tt)
}
