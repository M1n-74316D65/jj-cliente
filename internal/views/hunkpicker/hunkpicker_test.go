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

	st := hunkpicker.NewState()
	applied := false
	st.OnApply = func() error {
		applied = true
		return nil
	}
	if err := st.Load("Diff Edit", "Pick hunks to keep", leftDir, rightDir); err != nil {
		t.Fatalf("Load: %v", err)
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
