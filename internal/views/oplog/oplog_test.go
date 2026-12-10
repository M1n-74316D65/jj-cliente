package oplog_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/views/oplog"
)

func TestOpLog_FormatAndDrawerCallbacks(t *testing.T) {
	ref := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)
	if got := oplog.FormatRelativeTime("2026-12-09T14:59:40Z", "", ref); got != "just now" {
		t.Fatalf("FormatRelativeTime 20s = %q, want just now", got)
	}
	if got := oplog.FormatRelativeTime("2026-12-09T14:45:00Z", "", ref); got != "15m ago" {
		t.Fatalf("FormatRelativeTime 15m = %q, want 15m ago", got)
	}
	if got := oplog.FormatRelativeTime("2026-12-09T12:00:00Z", "", ref); got != "3h ago" {
		t.Fatalf("FormatRelativeTime 3h = %q, want 3h ago", got)
	}
	if got := oplog.FormatRelativeTime("2026-12-07T15:00:00Z", "", ref); got != "2d ago" {
		t.Fatalf("FormatRelativeTime 2d = %q, want 2d ago", got)
	}

	st := oplog.NewState()
	st.NowFunc = func() time.Time { return ref }
	op3 := jj.OpEntry{
		ID:            "333333333333abcdef",
		Description:   "describe commit third",
		Username:      "alice",
		Hostname:      "devbox",
		WorkspaceName: "default",
		IsSnapshot:    false,
	}
	op3.Time.End = "2026-12-09T14:55:00Z"

	op2 := jj.OpEntry{
		ID:            "222222222222abcdef",
		Description:   "snapshot working copy",
		Username:      "alice",
		Hostname:      "devbox",
		WorkspaceName: "default",
		IsSnapshot:    true,
	}
	op2.Time.End = "2026-12-09T13:00:00Z"

	op1 := jj.OpEntry{
		ID:            "111111111111abcdef",
		Description:   "new empty commit",
		Username:      "alice",
		Hostname:      "devbox",
		WorkspaceName: "default",
		IsSnapshot:    false,
	}
	op1.Time.End = "2026-12-08T15:00:00Z"

	st.Ops.Set([]jj.OpEntry{op3, op2, op1})
	st.SelectedOpID.Set(op3.ID)
	st.ActiveAtOpID.Set(op1.ID)
	st.DetailText.Set("Changed commits:\n+ aaa bbb third")

	var (
		selected     string
		compared     [2]string
		comparePatch bool
		restoredID   string
		revertedID   string
		toggledPatch *bool
		exited       bool
		refreshed    bool
		closed       bool
	)
	st.OnSelectOp = func(op jj.OpEntry) {
		selected = op.ID
		st.SelectedOpID.Set(op.ID)
	}
	st.OnCompareDiff = func(fromOp, toOp string, patch bool) {
		compared = [2]string{fromOp, toOp}
		comparePatch = patch
		st.CompareFromOpID.Set(fromOp)
		st.DetailMode.Set(oplog.DetailModeDiff)
	}
	st.OnClearCompare = func() {
		st.CompareFromOpID.Set("")
		st.DetailMode.Set(oplog.DetailModeShow)
	}
	st.OnTogglePatch = func(p bool) {
		v := p
		toggledPatch = &v
		st.ShowPatch.Set(p)
	}
	st.OnRequestRestore = func(op jj.OpEntry) { restoredID = op.ID }
	st.OnRequestRevert = func(op jj.OpEntry) { revertedID = op.ID }
	st.OnExitAtOp = func() { exited = true }
	st.OnRefresh = func() { refreshed = true }
	st.OnClose = func() { closed = true }

	tt := ui.NewTester(func() { oplog.Drawer(st) }, 1180, 420)
	t.Cleanup(tt.Close)

	if !tt.HasText("Operation Log (3)") || !tt.HasText("snapshot") || !tt.HasText("alice@devbox") || !tt.HasText("5m ago") {
		t.Fatalf("missing expected op log entries in texts: %v", tt.Texts())
	}

	if err := tt.Click("Compare op 111111111111"); err != nil {
		t.Fatalf("Click Compare op 111111111111: %v", err)
	}
	if compared != ([2]string{op1.ID, op3.ID}) || comparePatch {
		t.Fatalf("compared = %v patch=%v, want [%s %s] false", compared, comparePatch, op1.ID, op3.ID)
	}
	if err := tt.Click("Clear Op Diff"); err != nil {
		t.Fatalf("Click Clear Op Diff: %v", err)
	}
	if st.DetailMode.Peek() != oplog.DetailModeShow {
		t.Fatalf("DetailMode after clear = %q, want show", st.DetailMode.Peek())
	}

	if err := tt.Click("Show Patch (-p)"); err != nil {
		t.Fatalf("Click Show Patch (-p): %v", err)
	}
	if toggledPatch == nil || !*toggledPatch {
		t.Fatal("expected OnTogglePatch(true)")
	}
	if err := tt.Click("Hide Patch (-p)"); err != nil {
		t.Fatalf("Click Hide Patch (-p): %v", err)
	}
	if toggledPatch == nil || *toggledPatch {
		t.Fatal("expected OnTogglePatch(false)")
	}

	if err := tt.Click("Inspect op 222222222222"); err != nil {
		t.Fatalf("Click Inspect op 222222222222: %v", err)
	}
	if selected != op2.ID {
		t.Fatalf("selected = %q, want %q", selected, op2.ID)
	}

	if err := tt.Click("Restore to this op…"); err != nil {
		t.Fatalf("Click Restore: %v", err)
	}
	if restoredID != op2.ID {
		t.Fatalf("restoredID = %q, want %q", restoredID, op2.ID)
	}

	if err := tt.Click("Revert this op…"); err != nil {
		t.Fatalf("Click Revert: %v", err)
	}
	if revertedID != op2.ID {
		t.Fatalf("revertedID = %q, want %q", revertedID, op2.ID)
	}

	if err := tt.Click("Exit Preview"); err != nil {
		t.Fatalf("Click Exit Preview: %v", err)
	}
	if !exited {
		t.Fatal("expected OnExitAtOp")
	}

	if err := tt.Click("Refresh Ops"); err != nil {
		t.Fatalf("Click Refresh Ops: %v", err)
	}
	if !refreshed {
		t.Fatal("expected OnRefresh")
	}

	if err := tt.Click("Close Op Log"); err != nil {
		t.Fatalf("Click Close Op Log: %v", err)
	}
	if !closed {
		t.Fatal("expected OnClose")
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked elements in oplog drawer: %v", u)
	}
}

func TestOpLog_LongHostnameAndScrollbarCompareClickable(t *testing.T) {
	ref := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)
	st := oplog.NewState()
	st.NowFunc = func() time.Time { return ref }

	var ops []jj.OpEntry
	for i := range 10 {
		id := fmt.Sprintf("%02d0000000000abcdef", i+1)
		entry := jj.OpEntry{
			ID:            id,
			Description:   fmt.Sprintf("very long operation description for row %d that should truncate gracefully instead of shrinking compare", i+1),
			Username:      "runner",
			Hostname:      "Mac-1733787725000-very-long-hostname.local",
			WorkspaceName: "default",
		}
		entry.Time.End = "2026-12-09T14:55:00Z"
		ops = append(ops, entry)
	}
	st.Ops.Set(ops)
	st.SelectedOpID.Set(ops[9].ID)

	var comparedFrom string
	st.OnCompareDiff = func(fromOp, _ string, _ bool) {
		comparedFrom = fromOp
	}

	tt := ui.NewTester(func() { oplog.Drawer(st) }, 1180, 420)
	t.Cleanup(tt.Close)

	// Scroll to top and click Compare on an upper entry even with long hostname & active scrollbar.
	listPt := ui.Point{X: 160, Y: 120}
	tt.Scroll(listPt, 0, -2000)
	if err := tt.Click("Compare op " + oplog.ShortOpID(ops[1].ID)); err != nil {
		t.Fatalf("Click Compare on long-hostname row: %v", err)
	}
	if comparedFrom != ops[1].ID {
		t.Fatalf("comparedFrom = %q, want %q", comparedFrom, ops[1].ID)
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked elements in oplog drawer: %v", u)
	}
}
