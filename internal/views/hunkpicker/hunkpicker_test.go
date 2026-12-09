package hunkpicker_test

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/M1n-74316D65/jj-cliente/internal/views/hunkpicker"
)

func TestHunkPicker_TextHunksCRLFUncheckAndNonTextPreservation(t *testing.T) {
	leftDir := t.TempDir()
	rightDir := t.TempDir()

	// 1. Two-hunk CRLF file (hunk 0 near line 2, hunk 1 near line 13).
	leftCRLF := strings.Join([]string{
		"header",
		"old-hunk-0",
		"mid-01",
		"mid-02",
		"mid-03",
		"mid-04",
		"mid-05",
		"mid-06",
		"mid-07",
		"mid-08",
		"mid-09",
		"mid-10",
		"old-hunk-1",
		"footer",
	}, "\r\n") + "\r\n"
	rightCRLF := strings.Replace(leftCRLF, "old-hunk-0", "new-hunk-0", 1)
	rightCRLF = strings.Replace(rightCRLF, "old-hunk-1", "new-hunk-1", 1)
	if err := os.WriteFile(filepath.Join(leftDir, "crlf.txt"), []byte(leftCRLF), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rightDir, "crlf.txt"), []byte(rightCRLF), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Added file -> will be unchecked (removed from rightDir).
	if err := os.WriteFile(filepath.Join(rightDir, "added.txt"), []byte("only right\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 3. Modified file -> will be unchecked (restored to leftDir content).
	if err := os.WriteFile(filepath.Join(leftDir, "mod_uncheck.txt"), []byte("left version\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rightDir, "mod_uncheck.txt"), []byte("right version\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 4. Removed file -> will be unchecked (restored from leftDir to rightDir).
	if err := os.WriteFile(filepath.Join(leftDir, "removed.txt"), []byte("restore me\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 5. Binary file -> kept untouched.
	binRight := []byte{0x00, 0x01, 0xfe, 0xff, 'B', 'I', 'N'}
	if err := os.WriteFile(filepath.Join(leftDir, "bin.dat"), []byte{0x00, 0x02}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rightDir, "bin.dat"), binRight, 0o644); err != nil {
		t.Fatal(err)
	}

	// 6. Executable script (+x) & Symlink (non-Windows / if permitted).
	if runtime.GOOS != "windows" {
		if err := os.WriteFile(filepath.Join(leftDir, "run.sh"), []byte("#!/bin/sh\necho old\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(rightDir, "run.sh"), []byte("#!/bin/sh\necho new\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("old_target", filepath.Join(leftDir, "sym.link")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("new_target", filepath.Join(rightDir, "sym.link")); err != nil {
			t.Fatal(err)
		}
	}

	// 7. Right-only JJ-INSTRUCTIONS helper written by jj must be excluded.
	if err := os.WriteFile(filepath.Join(rightDir, "JJ-INSTRUCTIONS"), []byte("jj instructions\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	st := hunkpicker.NewState()
	applied := false
	st.OnApply = func() error {
		applied = true
		return nil
	}
	if err := st.Load("Diff Edit", "Pick hunks to keep", leftDir, rightDir); err != nil {
		t.Fatalf("Load: %v", err)
	}
	for _, f := range st.Files.Peek() {
		if f.Path == "JJ-INSTRUCTIONS" {
			t.Fatalf("unexpected JJ-INSTRUCTIONS entry in hunkpicker files")
		}
	}

	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			hunkpicker.View(st)
		})
	}, 1100, 760)
	t.Cleanup(tt.Close)
	tt.Frame()

	findEntry := func(p string) *hunkpicker.FileEntry {
		for _, f := range st.Files.Peek() {
			if f.Path == p {
				return f
			}
		}
		t.Fatalf("missing entry %q", p)
		return nil
	}

	crlfEntry := findEntry("crlf.txt")
	if crlfEntry.Check.Peek() != ui.CheckOn {
		t.Fatalf("expected CheckOn initially, got %v", crlfEntry.Check.Peek())
	}
	// Trigger hunk actions visibility cleanly in DiffView by calling RevertHunk on hunk 0.
	if hunks := crlfEntry.Diff.Hunks(); len(hunks) != 2 {
		t.Fatalf("expected 2 hunks in crlf.txt, got %d (%+v)", len(hunks), hunks)
	}
	hunkpicker.RevertHunk(crlfEntry, 0)
	if crlfEntry.Check.Peek() != ui.CheckMixed {
		t.Fatalf("expected CheckMixed after reverting 1 of 2 hunks, got %v", crlfEntry.Check.Peek())
	}
	tt.Frame()

	// Verify RenderHunkActions contains Revert and NEVER Keep on the rendered diff.
	if tt.HasExactText("Keep") {
		t.Fatalf("Hunk Picker must not show Keep action; texts=%v", tt.Texts())
	}

	// Uncheck added.txt, mod_uncheck.txt, removed.txt via UI checkbox clicks!
	for _, p := range []string{"added.txt", "mod_uncheck.txt", "removed.txt"} {
		if err := tt.Click("Include " + p); err != nil {
			t.Fatalf("click Include %s: %v", p, err)
		}
		if findEntry(p).Check.Peek() != ui.CheckOff {
			t.Fatalf("expected %s CheckOff after clicking checkbox", p)
		}
	}

	if runtime.GOOS != "windows" {
		if sym := findEntry("sym.link"); sym.Kind != hunkpicker.FileKindSymlink || sym.RightLink != "new_target" {
			t.Fatalf("unexpected symlink entry: %+v", sym)
		}
		if err := tt.Click("sym.link"); err != nil {
			t.Fatalf("select sym.link: %v", err)
		}
		tt.Frame()
		if !tt.HasText("Symbolic Link") {
			t.Fatalf("expected symlink metadata card, texts=%v", tt.Texts())
		}
	}

	if bin := findEntry("bin.dat"); bin.Kind != hunkpicker.FileKindBinary {
		t.Fatalf("expected Binary kind for bin.dat, got %v", bin.Kind)
	}
	if err := tt.Click("bin.dat"); err != nil {
		t.Fatalf("select bin.dat: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Binary / Non-UTF-8 File") {
		t.Fatalf("expected binary metadata card, texts=%v", tt.Texts())
	}

	// Click Apply button through UI.
	if err := tt.Click("Apply"); err != nil {
		t.Fatalf("click Apply: %v", err)
	}
	if !applied || st.Open.Peek() {
		t.Fatalf("expected OnApply called and modal closed (applied=%v open=%v)", applied, st.Open.Peek())
	}

	// Verify crlf.txt: hunk 0 reverted, hunk 1 kept, AND strict CRLF line endings preserved!
	gotCRLF, err := os.ReadFile(filepath.Join(rightDir, "crlf.txt"))
	if err != nil {
		t.Fatalf("read crlf.txt: %v", err)
	}
	wantCRLF := strings.Replace(leftCRLF, "old-hunk-1", "new-hunk-1", 1)
	if !bytes.Equal(gotCRLF, []byte(wantCRLF)) {
		t.Fatalf("crlf.txt mismatch after partial revert:\ngot:  %q\nwant: %q", gotCRLF, wantCRLF)
	}

	// Verify added.txt was removed.
	if _, err := os.Stat(filepath.Join(rightDir, "added.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected unchecked added.txt to be removed, stat err=%v", err)
	}
	// Verify mod_uncheck.txt reverted to left.
	if gotMod, err := os.ReadFile(filepath.Join(rightDir, "mod_uncheck.txt")); err != nil || string(gotMod) != "left version\n" {
		t.Fatalf("expected mod_uncheck.txt reverted to left version, got %q err=%v", gotMod, err)
	}
	// Verify removed.txt restored from left.
	if gotRem, err := os.ReadFile(filepath.Join(rightDir, "removed.txt")); err != nil || string(gotRem) != "restore me\n" {
		t.Fatalf("expected removed.txt restored to left version, got %q err=%v", gotRem, err)
	}
	// Verify bin.dat stayed untouched.
	if gotBin, err := os.ReadFile(filepath.Join(rightDir, "bin.dat")); err != nil || !bytes.Equal(gotBin, binRight) {
		t.Fatalf("expected bin.dat untouched, got %v err=%v", gotBin, err)
	}
	// Verify symlink and +x preserved on Unix.
	if runtime.GOOS != "windows" {
		info, err := os.Lstat(filepath.Join(rightDir, "sym.link"))
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("expected sym.link to remain symlink, err=%v mode=%v", err, info)
		}
		target, err := os.Readlink(filepath.Join(rightDir, "sym.link"))
		if err != nil || target != "new_target" {
			t.Fatalf("expected sym.link -> new_target, got %q err=%v", target, err)
		}
		shInfo, err := os.Lstat(filepath.Join(rightDir, "run.sh"))
		if err != nil || shInfo.Mode().Perm()&0o111 == 0 {
			t.Fatalf("expected run.sh +x bit preserved, mode=%v err=%v", shInfo, err)
		}
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked UI elements in hunk picker: %v", u)
	}
}

func TestHunkPicker_CancelLeavesRightDirUntouched(t *testing.T) {
	leftDir := t.TempDir()
	rightDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(leftDir, "a.txt"), []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rightDir, "a.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	st := hunkpicker.NewState()
	cancelled := false
	st.OnCancel = func() { cancelled = true }
	if err := st.Load("Split", "Pick changes", leftDir, rightDir); err != nil {
		t.Fatal(err)
	}

	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			hunkpicker.View(st)
		})
	}, 1024, 700)
	t.Cleanup(tt.Close)
	tt.Frame()

	// Uncheck a.txt in memory, then click Cancel -> rightDir must NOT be modified.
	if err := tt.Click("Include a.txt"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	if !cancelled || st.Open.Peek() {
		t.Fatalf("expected OnCancel fired and modal closed (cancelled=%v open=%v)", cancelled, st.Open.Peek())
	}
	got, err := os.ReadFile(filepath.Join(rightDir, "a.txt"))
	if err != nil || string(got) != "new\n" {
		t.Fatalf("expected rightDir/a.txt untouched on Cancel, got %q err=%v", got, err)
	}

	// Verify RevertAllHunks -> RestoreFile transitions Clean <-> Off.
	entries, err := hunkpicker.LoadDirs(leftDir, rightDir, editor.DiffUnified)
	if err != nil || len(entries) != 1 {
		t.Fatalf("LoadDirs: %v len=%d", err, len(entries))
	}
	hunkpicker.RevertAllHunks(entries[0])
	if entries[0].Check.Peek() != ui.CheckOff {
		t.Fatalf("expected CheckOff after RevertAllHunks, got %v", entries[0].Check.Peek())
	}
	hunkpicker.RestoreFile(entries[0])
	if entries[0].Check.Peek() != ui.CheckOn {
		t.Fatalf("expected CheckOn after RestoreFile, got %v", entries[0].Check.Peek())
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked UI elements: %v", u)
	}
}

func TestHunkPicker_ThreeDirReadOnlyRightWritesToOutput(t *testing.T) {
	leftDir := t.TempDir()
	rightDir := t.TempDir()
	outputDir := t.TempDir()

	leftContent := "h0-old\nc1\nc2\nc3\nc4\nc5\nc6\nh1-old\n"
	rightContent := "h0-new\nc1\nc2\nc3\nc4\nc5\nc6\nh1-new\n"
	if err := os.WriteFile(filepath.Join(leftDir, "keep.txt"), []byte(leftContent), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rightDir, "keep.txt"), []byte(rightContent), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outputDir, "keep.txt"), []byte(rightContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(leftDir, "drop.txt"), []byte("l\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rightDir, "drop.txt"), []byte("r\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outputDir, "drop.txt"), []byte("r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(rightDir, 0o555)
		t.Cleanup(func() { _ = os.Chmod(rightDir, 0o755) })
	}

	st := hunkpicker.NewState()
	if err := st.LoadWithOutput("Diff Edit", "3-dir", leftDir, rightDir, outputDir); err != nil {
		t.Fatalf("LoadWithOutput: %v", err)
	}
	for _, f := range st.Files.Peek() {
		switch f.Path {
		case "keep.txt":
			hunkpicker.RevertHunk(f, 0)
		case "drop.txt":
			hunkpicker.ToggleFileCheck(f)
		}
	}
	if err := st.ApplyToRightDir(); err != nil {
		t.Fatalf("ApplyToRightDir (to outputDir): %v", err)
	}

	gotKeep, err := os.ReadFile(filepath.Join(outputDir, "keep.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(gotKeep) != "h0-old\nc1\nc2\nc3\nc4\nc5\nc6\nh1-new\n" {
		t.Fatalf("outputDir/keep.txt = %q", gotKeep)
	}
	gotDrop, err := os.ReadFile(filepath.Join(outputDir, "drop.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(gotDrop) != "l\n" {
		t.Fatalf("outputDir/drop.txt = %q, want %q", gotDrop, "l\n")
	}
	// Verify read-only rightDir remained strictly unmodified.
	origRightKeep, err := os.ReadFile(filepath.Join(rightDir, "keep.txt"))
	if err != nil || string(origRightKeep) != rightContent {
		t.Fatalf("rightDir/keep.txt unexpectedly modified: %q err=%v", origRightKeep, err)
	}
}

func TestHunkPicker_RevertSelectedLinesPreservesCRLFAndUpdatesTriState(t *testing.T) {
	leftDir := t.TempDir()
	rightDir := t.TempDir()

	leftCRLF := "top\r\no1\r\no2\r\no3\r\nbottom\r\n"
	rightCRLF := "top\r\nn1\r\nn2\r\nn3\r\nbottom\r\n"
	if err := os.WriteFile(filepath.Join(leftDir, "sub.txt"), []byte(leftCRLF), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rightDir, "sub.txt"), []byte(rightCRLF), 0o644); err != nil {
		t.Fatal(err)
	}

	st := hunkpicker.NewState()
	applied := false
	st.OnApply = func() error {
		applied = true
		return nil
	}
	if err := st.Load("Diff Edit", "sub-hunk line range", leftDir, rightDir); err != nil {
		t.Fatalf("Load: %v", err)
	}

	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(1000), s.Height(700)).Children(func() {
			hunkpicker.View(st)
		})
	}, 1020, 740)
	defer tt.Close()
	tt.Frame()

	files := st.Files.Peek()
	if len(files) != 1 || files[0].Diff == nil {
		t.Fatalf("unexpected files loaded: %+v", files)
	}
	entry := files[0]
	entry.Diff.SetSelectedLines(editor.DiffLineRange{
		Side:  editor.DiffNew,
		Start: 2,
		End:   2,
	}, true)
	tt.Frame()

	if err := tt.Click("Revert selected lines"); err != nil {
		t.Fatalf("click Revert selected lines: %v", err)
	}
	tt.Frame()

	if entry.Check.Peek() != ui.CheckMixed {
		t.Fatalf("expected CheckMixed after sub-hunk revert, got %v", entry.Check.Peek())
	}

	if err := tt.Click("Apply"); err != nil {
		t.Fatalf("click Apply: %v", err)
	}
	if !applied || st.Open.Peek() {
		t.Fatalf("expected Apply to succeed and close modal (applied=%v open=%v)", applied, st.Open.Peek())
	}

	got, err := os.ReadFile(filepath.Join(rightDir, "sub.txt"))
	if err != nil {
		t.Fatal(err)
	}
	want := "top\r\nn1\r\no2\r\nn3\r\nbottom\r\n"
	if string(got) != want {
		t.Fatalf("sub.txt CRLF mismatch after sub-hunk line revert:\ngot:  %q\nwant: %q", string(got), want)
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked UI elements in hunk picker: %v", u)
	}
}
