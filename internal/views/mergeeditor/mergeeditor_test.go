package mergeeditor_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/views/mergeeditor"
)

func TestMergeEditor_TwoSidedDiffCRLFAndNavigation(t *testing.T) {
	dir := t.TempDir()
	outPath := filepath.Join(dir, "out.txt")

	crlfContent := strings.Join([]string{
		"header",
		"<<<<<<< conflict 1 of 2",
		"%%%%%%% diff from: bbbb base",
		`\\\\\\\        to: aaaa left`,
		"-base1",
		"+left1",
		"+++++++ cccc right",
		"right1",
		">>>>>>> conflict 1 of 2 ends",
		"middle",
		"<<<<<<< conflict 2 of 2",
		"%%%%%%% diff from: bbbb base",
		`\\\\\\\        to: aaaa left`,
		"-base2",
		"+left2",
		"+++++++ cccc right",
		"right2",
		">>>>>>> conflict 2 of 2 ends",
		"footer",
	}, "\r\n") + "\r\n"

	if err := os.WriteFile(outPath, []byte(crlfContent), 0o644); err != nil {
		t.Fatal(err)
	}

	st := mergeeditor.NewState()
	saved := false
	st.OnSave = func() error {
		saved = true
		return nil
	}
	if err := st.LoadMerge("Resolve Conflict", "2-way diff merge", "", "", "", outPath); err != nil {
		t.Fatalf("LoadMerge: %v", err)
	}

	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(1000), s.Height(740)).Children(func() {
			mergeeditor.View(st)
		})
	}, 1040, 780)
	defer tt.Close()
	tt.Frame()
	tt.Frame()

	if st.HunkCount.Peek() != 2 {
		t.Fatalf("HunkCount = %d, want 2", st.HunkCount.Peek())
	}
	if len(st.Editor.LineBackgrounds) == 0 || len(st.Editor.TextBackgrounds) == 0 {
		t.Fatalf("expected non-empty LineBackgrounds (%d) and TextBackgrounds (%d)",
			len(st.Editor.LineBackgrounds), len(st.Editor.TextBackgrounds))
	}
	if len(st.Editor.Blocks()) != 2 {
		t.Fatalf("expected 2 interactive hunk blocks, got %d", len(st.Editor.Blocks()))
	}
	if !tt.HasText("1 of 2 unresolved") {
		t.Fatalf("expected unresolved badge '1 of 2 unresolved', texts=%v", tt.Texts())
	}

	// Save must stay gated while unresolved hunks remain and override is unchecked.
	_ = tt.Click("Save")
	tt.Frame()
	if saved || !st.Open.Peek() {
		t.Fatalf("Save should be disabled while unresolved conflicts remain (saved=%v open=%v)", saved, st.Open.Peek())
	}

	// Navigate Next conflict -> hunk 1, Prev conflict -> hunk 0.
	hunk0Line := st.Hunks[0].StartLine
	hunk1Line := st.Hunks[1].StartLine
	if err := tt.Click("Next conflict"); err != nil {
		t.Fatalf("click Next conflict: %v", err)
	}
	tt.Frame()
	if got := st.Editor.CursorPos().Line; got != hunk1Line {
		t.Fatalf("after Next conflict cursor line = %d, want %d", got, hunk1Line)
	}
	if err := tt.Click("Prev conflict"); err != nil {
		t.Fatalf("click Prev conflict: %v", err)
	}
	tt.Frame()
	if got := st.Editor.CursorPos().Line; got != hunk0Line {
		t.Fatalf("after Prev conflict cursor line = %d, want %d", got, hunk0Line)
	}

	// Resolve hunk 0 with Side A so only hunk 1 remains, then click "Take both" via UI.
	st.ResolveSide(0, 0)
	tt.Frame()
	tt.Frame()
	if st.HunkCount.Peek() != 1 {
		t.Fatalf("after resolving hunk 0, HunkCount = %d, want 1", st.HunkCount.Peek())
	}

	// Resolve remaining hunk via "Take both" block button.
	if err := tt.Click("Take both"); err != nil {
		t.Fatalf("click Take both: %v", err)
	}
	tt.Frame()
	if st.HunkCount.Peek() != 0 {
		t.Fatalf("after Take both HunkCount = %d, want 0", st.HunkCount.Peek())
	}
	if !tt.HasText("All conflicts resolved") {
		t.Fatalf("expected 'All conflicts resolved' status, texts=%v", tt.Texts())
	}

	if err := tt.Click("Save"); err != nil {
		t.Fatalf("click Save after resolving all hunks: %v", err)
	}
	if !saved || st.Open.Peek() {
		t.Fatalf("expected Save to succeed and close (saved=%v open=%v)", saved, st.Open.Peek())
	}

	gotBytes, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	want := "header\r\nleft1\r\nmiddle\r\nleft2\r\nright2\r\nfooter\r\n"
	if string(gotBytes) != want {
		t.Fatalf("resolved CRLF file mismatch:\ngot:  %q\nwant: %q", string(gotBytes), want)
	}

	// Verify Base resolution + untracked clean check.
	baseOut := filepath.Join(dir, "base_out.txt")
	if err := os.WriteFile(baseOut, []byte(crlfContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := st.LoadMerge("Base Check", "", "", "", "", baseOut); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Base"); err != nil {
		t.Fatalf("click Base: %v", err)
	}
	tt.Frame()
	if !strings.HasPrefix(st.Editor.Buffer.String(), "header\nbase1\n") {
		t.Fatalf("expected Base resolution 'base1', got %q", st.Editor.Buffer.String())
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked UI elements in mergeeditor: %v", u)
	}
}

func TestMergeEditor_ThreeSidedManualEditAllowUnresolvedAndCancel(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "three.txt")

	raw := strings.Join([]string{
		"start",
		"<<<<<<< conflict 1 of 1",
		"+++++++ sideA",
		"A1",
		"------- base",
		"BASE1",
		"+++++++ sideB",
		"B1",
		"------- base",
		"BASE1",
		"+++++++ sideC",
		"C1",
		">>>>>>> conflict 1 of 1 ends",
		"end",
	}, "\n") + "\n"

	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}

	st := mergeeditor.NewState()
	saved := false
	cancelled := false
	st.OnSave = func() error {
		saved = true
		return nil
	}
	st.OnCancel = func() {
		cancelled = true
	}
	if err := st.LoadConflictFile("3-Way Conflict", "Edit via :editor", path); err != nil {
		t.Fatalf("LoadConflictFile: %v", err)
	}

	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(1000), s.Height(740)).Children(func() {
			mergeeditor.View(st)
		})
	}, 1040, 780)
	defer tt.Close()
	tt.Frame()
	tt.Frame()

	if _, ok := tt.Find("Take C"); !ok {
		t.Fatalf("expected 'Take C' button on 3-sided conflict")
	}
	if _, ok := tt.Find("Take all"); !ok {
		t.Fatalf("expected 'Take all' button on 3-sided conflict")
	}

	// Resolving via "Take C" resolves cleanly.
	if err := tt.Click("Take C"); err != nil {
		t.Fatalf("click Take C: %v", err)
	}
	tt.Frame()
	if st.HunkCount.Peek() != 0 {
		t.Fatalf("expected HunkCount 0 after Take C, got %d", st.HunkCount.Peek())
	}

	// Reload and test Cancel leaves file completely untouched on disk.
	if err := st.LoadConflictFile("3-Way Conflict", "Cancel test", path); err != nil {
		t.Fatal(err)
	}
	st.OnCancel = func() { cancelled = true }
	tt.Frame()

	st.Editor.Buffer.Reset("aborted edit\n")
	tt.Frame()
	if err := tt.Click("Cancel"); err != nil {
		t.Fatalf("click Cancel: %v", err)
	}
	if !cancelled || saved || st.Open.Peek() {
		t.Fatalf("unexpected Cancel state: cancelled=%v saved=%v open=%v", cancelled, saved, st.Open.Peek())
	}
	diskAfterCancel, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(diskAfterCancel, []byte(raw)) {
		t.Fatalf("Cancel altered target file on disk!")
	}

	// Reload and verify manual buffer edit clears markers AND AllowUnresolved toggle works.
	if err := st.LoadConflictFile("3-Way Conflict", "Manual & Override", path); err != nil {
		t.Fatal(err)
	}
	saved = false
	st.OnSave = func() error {
		saved = true
		return nil
	}
	tt.Frame()

	// Check AllowUnresolved lets saving unresolved markers succeed when explicitly enabled.
	if err := tt.Click("Allow saving unresolved markers"); err != nil {
		t.Fatalf("click Allow saving unresolved markers: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatalf("click Save with AllowUnresolved enabled: %v", err)
	}
	if !saved {
		t.Fatalf("expected Save to succeed when AllowUnresolved checked")
	}

	// Reload again and verify manual edit clearing markers sets HunkCount=0 via Editor.Version() watch.
	if err := st.LoadConflictFile("3-Way Conflict", "Manual Clear", path); err != nil {
		t.Fatal(err)
	}
	saved = false
	st.OnSave = func() error {
		saved = true
		return nil
	}
	tt.Frame()
	st.Editor.Buffer.Reset("start\nmanual resolution\nend\n")
	tt.Frame()
	if st.HunkCount.Peek() != 0 {
		t.Fatalf("expected HunkCount=0 after manual marker edit, got %d", st.HunkCount.Peek())
	}
	if err := tt.Click("Save"); err != nil {
		t.Fatalf("click Save after manual marker edit: %v", err)
	}
	if !saved {
		t.Fatalf("expected Save after manual resolution")
	}

	// Fallback synthesis when output file is empty (0 bytes) while base/left/right exist.
	baseP := filepath.Join(dir, "base")
	leftP := filepath.Join(dir, "left")
	rightP := filepath.Join(dir, "right")
	outP := filepath.Join(dir, "empty_out")
	_ = os.WriteFile(baseP, []byte("base line\n"), 0o644)
	_ = os.WriteFile(leftP, []byte("left line\n"), 0o644)
	_ = os.WriteFile(rightP, []byte("right line\n"), 0o644)
	_ = os.WriteFile(outP, nil, 0o644)
	if err := st.LoadMerge("Fallback Synthesis", "", baseP, leftP, rightP, outP); err != nil {
		t.Fatalf("LoadMerge fallback: %v", err)
	}
	if st.HunkCount.Peek() != 1 {
		t.Fatalf("expected 1 synthesized conflict hunk, got %d", st.HunkCount.Peek())
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked UI elements in 3-way mergeeditor test: %v", u)
	}
}
