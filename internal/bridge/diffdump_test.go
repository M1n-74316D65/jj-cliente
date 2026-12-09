package bridge_test

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/bridge"
)

func TestDiffDump_RelativeArgsSymlinksExecBinary(t *testing.T) {
	outsideDir := t.TempDir()
	outsideTarget := filepath.Join(outsideDir, "outside-secret.txt")
	if err := os.WriteFile(outsideTarget, []byte("DO NOT DEREFERENCE"), 0o600); err != nil {
		t.Fatalf("write outsideTarget: %v", err)
	}
	outsideSubDir := filepath.Join(outsideDir, "outside-subdir")
	if err := os.MkdirAll(outsideSubDir, 0o755); err != nil {
		t.Fatalf("mkdir outsideSubDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outsideSubDir, "trap.txt"), []byte("TRAP"), 0o600); err != nil {
		t.Fatalf("write trap: %v", err)
	}

	workDir := t.TempDir()
	leftDir := filepath.Join(workDir, "left")
	rightDir := filepath.Join(workDir, "right")
	if err := os.MkdirAll(filepath.Join(rightDir, "sub"), 0o755); err != nil {
		t.Fatalf("mkdir right/sub: %v", err)
	}
	if err := os.MkdirAll(leftDir, 0o755); err != nil {
		t.Fatalf("mkdir left: %v", err)
	}

	// JJ-INSTRUCTIONS must be omitted from diff-dump output.
	if err := os.WriteFile(filepath.Join(leftDir, "JJ-INSTRUCTIONS"), []byte("ignore left"), 0o644); err != nil {
		t.Fatalf("write left JJ-INSTRUCTIONS: %v", err)
	}
	if err := os.WriteFile(filepath.Join(rightDir, "JJ-INSTRUCTIONS"), []byte("ignore right"), 0o644); err != nil {
		t.Fatalf("write right JJ-INSTRUCTIONS: %v", err)
	}

	// Executable bit change 0644 -> 0755.
	if err := os.WriteFile(filepath.Join(leftDir, "script.sh"), []byte("#!/bin/sh\necho old\n"), 0o644); err != nil {
		t.Fatalf("write left script.sh: %v", err)
	}
	if err := os.WriteFile(filepath.Join(rightDir, "script.sh"), []byte("#!/bin/sh\necho new\n"), 0o755); err != nil {
		t.Fatalf("write right script.sh: %v", err)
	}
	if err := os.Chmod(filepath.Join(leftDir, "script.sh"), 0o644); err != nil {
		t.Fatalf("chmod left script.sh: %v", err)
	}
	if err := os.Chmod(filepath.Join(rightDir, "script.sh"), 0o755); err != nil {
		t.Fatalf("chmod right script.sh: %v", err)
	}

	// Added regular file (nested) and added empty 0-byte file.
	if err := os.WriteFile(filepath.Join(rightDir, "sub", "added.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatalf("write right sub/added.txt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(rightDir, "empty.txt"), nil, 0o644); err != nil {
		t.Fatalf("write right empty.txt: %v", err)
	}

	// Deleted regular file.
	if err := os.WriteFile(filepath.Join(leftDir, "deleted.txt"), []byte("gone\n"), 0o644); err != nil {
		t.Fatalf("write left deleted.txt: %v", err)
	}

	// Binary file with NUL bytes and invalid UTF-8.
	leftBin := []byte{0x00, 0x01, 0xff, 0x7f, 0x1f, 'A', 0x00}
	rightBin := []byte{0x00, 0xff, 0xfe, 0x80, 0x0a, 0x0d, 0x00, 0x42}
	if err := os.WriteFile(filepath.Join(leftDir, "blob.bin"), leftBin, 0o644); err != nil {
		t.Fatalf("write left blob.bin: %v", err)
	}
	if err := os.WriteFile(filepath.Join(rightDir, "blob.bin"), rightBin, 0o644); err != nil {
		t.Fatalf("write right blob.bin: %v", err)
	}

	// Symlinks pointing outside root (including directory symlink & dangling symlink).
	symlinksSupported := true
	if err := os.Symlink(outsideTarget, filepath.Join(leftDir, "ext-link")); err != nil {
		if runtime.GOOS == "windows" {
			symlinksSupported = false
		} else {
			t.Fatalf("symlink left ext-link: %v", err)
		}
	}
	danglingTarget := filepath.FromSlash("/nonexistent/dangling/target")
	if symlinksSupported {
		if err := os.Symlink(outsideSubDir, filepath.Join(rightDir, "ext-link")); err != nil {
			t.Fatalf("symlink right ext-link: %v", err)
		}
		if err := os.Symlink(danglingTarget, filepath.Join(rightDir, "dangling-link")); err != nil {
			t.Fatalf("symlink right dangling-link: %v", err)
		}
	}

	// Run with relative "left", "right" from inside workDir (matching jj diff --tool).
	t.Chdir(workDir)

	var buf bytes.Buffer
	if err := bridge.RunDiffDump("left", "right", &buf); err != nil {
		t.Fatalf("RunDiffDump: %v", err)
	}

	entries, err := bridge.DecodeDiffDump(&buf)
	if err != nil {
		t.Fatalf("DecodeDiffDump: %v", err)
	}

	byPath := make(map[string]bridge.DiffEntry, len(entries))
	for _, e := range entries {
		byPath[e.Path] = e
	}

	if _, exists := byPath["JJ-INSTRUCTIONS"]; exists {
		t.Fatalf("JJ-INSTRUCTIONS must be omitted from DiffDump entries")
	}

	// Binary check.
	binEntry, ok := byPath["blob.bin"]
	if !ok {
		t.Fatalf("missing blob.bin entry")
	}
	if binEntry.IsSymlink {
		t.Fatalf("blob.bin should not be symlink")
	}
	if !bytes.Equal(binEntry.LeftData, leftBin) || !bytes.Equal(binEntry.RightData, rightBin) {
		t.Fatalf("binary mismatch: got (%x, %x), want (%x, %x)", binEntry.LeftData, binEntry.RightData, leftBin, rightBin)
	}

	// Executable bit check.
	scriptEntry, ok := byPath["script.sh"]
	if !ok {
		t.Fatalf("missing script.sh entry")
	}
	if runtime.GOOS != "windows" {
		if scriptEntry.LeftMode.Perm() != 0o644 || scriptEntry.RightMode.Perm() != 0o755 {
			t.Fatalf("script.sh modes = (%04o, %04o), want (0644, 0755)", scriptEntry.LeftMode.Perm(), scriptEntry.RightMode.Perm())
		}
	}

	// Added / empty / deleted check.
	addedEntry, ok := byPath["sub/added.txt"]
	if !ok {
		t.Fatalf("missing sub/added.txt entry")
	}
	if addedEntry.LeftMode != 0 || addedEntry.LeftData != nil || string(addedEntry.RightData) != "hello\n" {
		t.Fatalf("unexpected added entry: %#v", addedEntry)
	}

	emptyEntry, ok := byPath["empty.txt"]
	if !ok {
		t.Fatalf("missing empty.txt entry")
	}
	if emptyEntry.LeftMode != 0 || emptyEntry.LeftData != nil || !emptyEntry.RightMode.IsRegular() || len(emptyEntry.RightData) != 0 || emptyEntry.RightData == nil {
		t.Fatalf("unexpected empty.txt entry: %#v", emptyEntry)
	}

	deletedEntry, ok := byPath["deleted.txt"]
	if !ok {
		t.Fatalf("missing deleted.txt entry")
	}
	if !deletedEntry.LeftMode.IsRegular() || string(deletedEntry.LeftData) != "gone\n" || deletedEntry.RightMode != 0 || deletedEntry.RightData != nil {
		t.Fatalf("unexpected deleted.txt entry: %#v", deletedEntry)
	}

	if symlinksSupported {
		if _, leaked := byPath["ext-link/trap.txt"]; leaked {
			t.Fatalf("symlink to outside directory must NOT be dereferenced/walked")
		}
		extEntry, ok := byPath["ext-link"]
		if !ok {
			t.Fatalf("missing ext-link entry")
		}
		if !extEntry.IsSymlink {
			t.Fatalf("expected ext-link IsSymlink=true")
		}
		if extEntry.LeftMode&os.ModeSymlink == 0 || extEntry.RightMode&os.ModeSymlink == 0 {
			t.Fatalf("expected symlink mode bits on ext-link, got (%v, %v)", extEntry.LeftMode, extEntry.RightMode)
		}
		if extEntry.LeftLink != outsideTarget || extEntry.RightLink != outsideSubDir {
			t.Fatalf("ext-link targets = (%q, %q), want (%q, %q)", extEntry.LeftLink, extEntry.RightLink, outsideTarget, outsideSubDir)
		}
		if extEntry.LeftData != nil || extEntry.RightData != nil {
			t.Fatalf("symlink must not read target data, got (%q, %q)", extEntry.LeftData, extEntry.RightData)
		}

		dangEntry, ok := byPath["dangling-link"]
		if !ok {
			t.Fatalf("missing dangling-link entry")
		}
		if !dangEntry.IsSymlink || dangEntry.LeftMode != 0 || dangEntry.RightMode&os.ModeSymlink == 0 || dangEntry.RightLink != danglingTarget {
			t.Fatalf("unexpected dangling-link entry: %#v", dangEntry)
		}
	}

	// Verify RunTool("diff-dump", []string{"left", "right"}) produces identical decoded entries.
	code, stdout, stderr := runToolSubprocess(t, "", "", "", "diff-dump", []string{"left", "right"})
	if code != 0 {
		t.Fatalf("RunTool diff-dump failed exit=%d stderr=%q", code, stderr)
	}
	toolEntries, err := bridge.DecodeDiffDump(bytes.NewBufferString(stdout))
	if err != nil {
		t.Fatalf("DecodeDiffDump from RunTool stdout: %v", err)
	}
	if !reflect.DeepEqual(toolEntries, entries) {
		t.Fatalf("RunTool diff-dump output mismatch:\ngot:  %#v\nwant: %#v", toolEntries, entries)
	}
}

func TestDiffDump_EmptyAndMalformedStreams(t *testing.T) {
	t.Run("zero_byte_stream_decodes_empty", func(t *testing.T) {
		entries, err := bridge.DecodeDiffDump(bytes.NewReader(nil))
		if err != nil {
			t.Fatalf("DecodeDiffDump(empty) error: %v", err)
		}
		if len(entries) != 0 {
			t.Fatalf("expected 0 entries, got %d", len(entries))
		}
	})

	t.Run("empty_dirs_round_trip", func(t *testing.T) {
		left := filepath.Join(t.TempDir(), "left")
		right := filepath.Join(t.TempDir(), "right")
		if err := os.MkdirAll(left, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(right, 0o755); err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if err := bridge.RunDiffDump(left, right, &buf); err != nil {
			t.Fatalf("RunDiffDump empty dirs: %v", err)
		}
		entries, err := bridge.DecodeDiffDump(&buf)
		if err != nil {
			t.Fatalf("DecodeDiffDump empty dirs: %v", err)
		}
		if len(entries) != 0 {
			t.Fatalf("expected 0 entries, got %d", len(entries))
		}
	})

	t.Run("bad_magic_and_truncation_return_error", func(t *testing.T) {
		if _, err := bridge.DecodeDiffDump(bytes.NewBufferString("BADMAGIC123")); err == nil {
			t.Fatalf("expected error on bad magic")
		}
		if _, err := bridge.DecodeDiffDump(bytes.NewBufferString("JJCD")); err == nil {
			t.Fatalf("expected error on truncated magic")
		}

		// Valid stream truncated before end marker must fail.
		left := filepath.Join(t.TempDir(), "left")
		right := filepath.Join(t.TempDir(), "right")
		if err := os.MkdirAll(left, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(right, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(right, "a.txt"), []byte("hello"), 0o644); err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if err := bridge.RunDiffDump(left, right, &buf); err != nil {
			t.Fatal(err)
		}
		raw := buf.Bytes()
		if _, err := bridge.DecodeDiffDump(bytes.NewReader(raw[:len(raw)-1])); err == nil {
			t.Fatalf("expected error on truncated stream")
		}
	})

	t.Run("missing_dir_returns_error", func(t *testing.T) {
		var buf bytes.Buffer
		if err := bridge.RunDiffDump(filepath.Join(t.TempDir(), "missing"), t.TempDir(), &buf); err == nil {
			t.Fatalf("expected error for missing leftDir")
		}
		if err := bridge.RunDiffDump(t.TempDir(), filepath.Join(t.TempDir(), "missing"), &buf); err == nil {
			t.Fatalf("expected error for missing rightDir")
		}
	})

	t.Run("oversized_length_prefix_fails_without_oom", func(t *testing.T) {
		// Magic + frame entry tag + 0x7fffffff path len on tiny payload.
		payload := []byte("JJCDIFF1\x01\x7f\xff\xff\xffshort")
		if _, err := bridge.DecodeDiffDump(bytes.NewReader(payload)); err == nil {
			t.Fatalf("expected error on oversized length prefix")
		}
	})

	t.Run("symlink_to_regular_transition_and_concurrent_reads", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlink creation requires Developer Mode/privileges on Windows")
		}
		left := filepath.Join(t.TempDir(), "left")
		right := filepath.Join(t.TempDir(), "right")
		if err := os.MkdirAll(left, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(right, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("/some/target", filepath.Join(left, "item")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(right, "item"), []byte("regular-now\x00"), 0o644); err != nil {
			t.Fatal(err)
		}

		errCh := make(chan error, 8)
		for range 8 {
			go func() {
				var b bytes.Buffer
				if err := bridge.RunDiffDump(left, right, &b); err != nil {
					errCh <- err
					return
				}
				entries, err := bridge.DecodeDiffDump(&b)
				if err != nil {
					errCh <- err
					return
				}
				if len(entries) != 1 || !entries[0].IsSymlink || entries[0].LeftLink != "/some/target" || !bytes.Equal(entries[0].RightData, []byte("regular-now\x00")) {
					errCh <- os.ErrInvalid
					return
				}
				errCh <- nil
			}()
		}
		for range 8 {
			if err := <-errCh; err != nil {
				t.Fatalf("concurrent RunDiffDump failed: %v", err)
			}
		}
	})
}
