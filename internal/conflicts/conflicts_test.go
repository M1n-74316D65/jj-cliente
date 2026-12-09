package conflicts

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func loadGolden(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read testdata/%s: %v", name, err)
	}
	// Normalize CRLF if checked out on Windows with autocrlf.
	return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
}

func TestParseAndRender_GoldenFixtures(t *testing.T) {
	tests := []struct {
		name          string
		wantStyle     Style
		wantMarkerLen int
		wantStart     int
		wantEnd       int
		wantBase      []string
		wantSides     []Side
		wantTakeA     string
		wantTakeB     string
		wantTakeBoth  string
	}{
		{
			name:          "diff_2way.txt",
			wantStyle:     StyleDiff,
			wantMarkerLen: 7,
			wantStart:     1,
			wantEnd:       9,
			wantBase:      []string{"base2"},
			wantSides: []Side{
				{
					Label:     `stntzvxv be46d002 "A"`,
					BaseLabel: `plyzrqul 96a1a1c7 "base"`,
					Lines:     []string{"sideA"},
					DiffLines: []string{"-base2", "+sideA"},
					IsDiff:    true,
				},
				{
					Label:  `uurymopl 28c9d5a3 "B"`,
					Lines:  []string{"sideB"},
					IsDiff: false,
				},
			},
			wantTakeA:    "base1\nsideA\nbase3\n",
			wantTakeB:    "base1\nsideB\nbase3\n",
			wantTakeBoth: "base1\nsideA\nsideB\nbase3\n",
		},
		{
			name:          "diff_3way.txt",
			wantStyle:     StyleDiff,
			wantMarkerLen: 7,
			wantStart:     1,
			wantEnd:       13,
			wantBase:      []string{"base2"},
			wantSides: []Side{
				{
					Label:     `stntzvxv be46d002 "A"`,
					BaseLabel: `plyzrqul 96a1a1c7 "base"`,
					Lines:     []string{"sideA"},
					DiffLines: []string{"-base2", "+sideA"},
					IsDiff:    true,
				},
				{
					Label:     `uurymopl 28c9d5a3 "B"`,
					BaseLabel: `plyzrqul 96a1a1c7 "base"`,
					Lines:     []string{"sideB"},
					DiffLines: []string{"-base2", "+sideB"},
					IsDiff:    true,
				},
				{
					Label:  `tvpkmkov 0d8fa6b6 "C"`,
					Lines:  []string{"sideC"},
					IsDiff: false,
				},
			},
			wantTakeA:    "base1\nsideA\nbase3\n",
			wantTakeB:    "base1\nsideB\nbase3\n",
			wantTakeBoth: "base1\nsideA\nsideB\nbase3\n",
		},
		{
			name:          "snapshot_2way.txt",
			wantStyle:     StyleSnapshot,
			wantMarkerLen: 7,
			wantStart:     1,
			wantEnd:       9,
			wantBase:      []string{"base2"},
			wantSides: []Side{
				{Label: `stntzvxv be46d002 "A"`, Lines: []string{"sideA"}},
				{Label: `uurymopl 28c9d5a3 "B"`, Lines: []string{"sideB"}},
			},
			wantTakeA:    "base1\nsideA\nbase3\n",
			wantTakeB:    "base1\nsideB\nbase3\n",
			wantTakeBoth: "base1\nsideA\nsideB\nbase3\n",
		},
		{
			name:          "snapshot_3way.txt",
			wantStyle:     StyleSnapshot,
			wantMarkerLen: 7,
			wantStart:     1,
			wantEnd:       13,
			wantBase:      []string{"base2"},
			wantSides: []Side{
				{Label: `stntzvxv be46d002 "A"`, Lines: []string{"sideA"}},
				{Label: `uurymopl 28c9d5a3 "B"`, Lines: []string{"sideB"}},
				{Label: `tvpkmkov 0d8fa6b6 "C"`, Lines: []string{"sideC"}},
			},
			wantTakeA:    "base1\nsideA\nbase3\n",
			wantTakeB:    "base1\nsideB\nbase3\n",
			wantTakeBoth: "base1\nsideA\nsideB\nbase3\n",
		},
		{
			name:          "git_diff3.txt",
			wantStyle:     StyleGit,
			wantMarkerLen: 7,
			wantStart:     1,
			wantEnd:       8,
			wantBase:      []string{"base2"},
			wantSides: []Side{
				{Label: `stntzvxv be46d002 "A"`, Lines: []string{"sideA"}},
				{Label: `uurymopl 28c9d5a3 "B"`, Lines: []string{"sideB"}},
			},
			wantTakeA:    "base1\nsideA\nbase3\n",
			wantTakeB:    "base1\nsideB\nbase3\n",
			wantTakeBoth: "base1\nsideA\nsideB\nbase3\n",
		},
		{
			name:          "git_2way.txt",
			wantStyle:     StyleGit,
			wantMarkerLen: 7,
			wantStart:     1,
			wantEnd:       6,
			wantBase:      nil,
			wantSides: []Side{
				{Label: "HEAD", Lines: []string{"sideA"}},
				{Label: "branch-B", Lines: []string{"sideB"}},
			},
			wantTakeA:    "base1\nsideA\nbase3\n",
			wantTakeB:    "base1\nsideB\nbase3\n",
			wantTakeBoth: "base1\nsideA\nsideB\nbase3\n",
		},
		{
			name:          "dynamic_len11.txt",
			wantStyle:     StyleDiff,
			wantMarkerLen: 11,
			wantStart:     0,
			wantEnd:       8,
			wantBase:      []string{"<<<<<<< literal"},
			wantSides: []Side{
				{
					Label:     `nmolxrty 4f38cacb "gA"`,
					BaseLabel: `zyxnypmm 51b8dc02 "gbase"`,
					Lines:     []string{"<<<<<<< literal A"},
					DiffLines: []string{"-<<<<<<< literal", "+<<<<<<< literal A"},
					IsDiff:    true,
				},
				{
					Label: `ykpoomko 96449517 "gB"`,
					Lines: []string{"<<<<<<< literal B"},
				},
			},
			wantTakeA:    "<<<<<<< literal A\n",
			wantTakeB:    "<<<<<<< literal B\n",
			wantTakeBoth: "<<<<<<< literal A\n<<<<<<< literal B\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			raw := loadGolden(t, tc.name)
			f, err := Parse(raw)
			if err != nil {
				t.Fatalf("Parse failed: %v", err)
			}
			if !f.HasConflicts() || f.HunkCount() != 1 {
				t.Fatalf("expected 1 hunk, got HunkCount=%d", f.HunkCount())
			}
			if got := f.Render(nil); !bytes.Equal(got, raw) {
				t.Fatalf("Render(nil) not lossless:\ngot:  %q\nwant: %q", got, raw)
			}

			var h *Hunk
			for _, seg := range f.Segments {
				if seg.Hunk != nil {
					h = seg.Hunk
					break
				}
			}
			if h.Style != tc.wantStyle || h.Style.String() == "unknown" {
				t.Fatalf("style=%v (%s), want %v", h.Style, h.Style.String(), tc.wantStyle)
			}
			if h.MarkerLen != tc.wantMarkerLen {
				t.Fatalf("MarkerLen=%d, want %d", h.MarkerLen, tc.wantMarkerLen)
			}
			if h.StartLine != tc.wantStart || h.EndLine != tc.wantEnd {
				t.Fatalf("line span [%d,%d), want [%d,%d)", h.StartLine, h.EndLine, tc.wantStart, tc.wantEnd)
			}
			if !slices.Equal(h.Base, tc.wantBase) {
				t.Fatalf("Base=%v, want %v", h.Base, tc.wantBase)
			}
			if len(h.Sides) != len(tc.wantSides) {
				t.Fatalf("len(Sides)=%d, want %d", len(h.Sides), len(tc.wantSides))
			}
			for i, gotSide := range h.Sides {
				wantSide := tc.wantSides[i]
				if gotSide.Label != wantSide.Label ||
					gotSide.BaseLabel != wantSide.BaseLabel ||
					gotSide.IsDiff != wantSide.IsDiff ||
					!slices.Equal(gotSide.Lines, wantSide.Lines) ||
					!slices.Equal(gotSide.DiffLines, wantSide.DiffLines) {
					t.Fatalf("side[%d]=%+v, want %+v", i, gotSide, wantSide)
				}
			}

			if got := string(f.Render(map[int][]string{0: h.Sides[0].Lines})); got != tc.wantTakeA {
				t.Fatalf("Take A mismatch: got %q want %q", got, tc.wantTakeA)
			}
			if got := string(f.Render(map[int][]string{0: h.Sides[1].Lines})); got != tc.wantTakeB {
				t.Fatalf("Take B mismatch: got %q want %q", got, tc.wantTakeB)
			}
			both := append(append([]string(nil), h.Sides[0].Lines...), h.Sides[1].Lines...)
			if got := string(f.Render(map[int][]string{0: both})); got != tc.wantTakeBoth {
				t.Fatalf("Take Both mismatch: got %q want %q", got, tc.wantTakeBoth)
			}
			if tc.wantBase != nil {
				wantBaseOut := strings.Replace(tc.wantTakeA, strings.Join(h.Sides[0].Lines, "\n"), strings.Join(tc.wantBase, "\n"), 1)
				if got := string(f.Render(map[int][]string{0: h.Base})); got != wantBaseOut {
					t.Fatalf("Take Base mismatch: got %q want %q", got, wantBaseOut)
				}
			}
		})
	}
}

func TestParseAndRender_EdgeCases(t *testing.T) {
	t.Run("empty_and_clean_file", func(t *testing.T) {
		f, err := Parse(nil)
		if err != nil || f.HasConflicts() || len(f.Render(nil)) != 0 {
			t.Fatalf("unexpected empty parse: f=%+v err=%v", f, err)
		}
		plain := []byte("alpha\nbeta\n")
		f2, err := Parse(plain)
		if err != nil || f2.HasConflicts() || !bytes.Equal(f2.Render(nil), plain) {
			t.Fatalf("unexpected clean parse: f=%+v err=%v", f2, err)
		}
	})

	t.Run("crlf_and_missing_final_newline", func(t *testing.T) {
		raw := []byte("head\r\n<<<<<<< A\r\nfoo1\r\nfoo2\r\n=======\r\nbar\r\n>>>>>>> B")
		f, err := Parse(raw)
		if err != nil {
			t.Fatalf("Parse CRLF: %v", err)
		}
		if f.EOL != "\r\n" || f.HunkCount() != 1 {
			t.Fatalf("unexpected EOL=%q HunkCount=%d", f.EOL, f.HunkCount())
		}
		if got := f.Render(nil); !bytes.Equal(got, raw) {
			t.Fatalf("Render(nil) CRLF mismatch: got %q want %q", got, raw)
		}
		resolved := f.Render(map[int][]string{0: {"foo1", "foo2"}})
		want := []byte("head\r\nfoo1\r\nfoo2")
		if !bytes.Equal(resolved, want) {
			t.Fatalf("Render CRLF resolved mismatch: got %q want %q", resolved, want)
		}
		deleted := f.Render(map[int][]string{0: {}})
		if string(deleted) != "head\r\n" {
			t.Fatalf("Render CRLF delete mismatch: got %q", deleted)
		}
	})

	t.Run("stray_unclosed_before_real_hunk_and_multi_hunk", func(t *testing.T) {
		raw := []byte(strings.Join([]string{
			"<<<<<<< stray unclosed header",
			"middle line",
			"<<<<<<< conflict 1 of 2",
			"+++++++ A1",
			"valA1",
			"+++++++ B1",
			"valB1",
			">>>>>>> conflict 1 of 2 ends",
			"between",
			"<<<<<<< HEAD",
			"valA2",
			"=======",
			"valB2",
			">>>>>>> other",
			"tail",
		}, "\n") + "\n")

		f, err := Parse(raw)
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if f.HunkCount() != 2 {
			t.Fatalf("expected 2 real hunks despite stray header, got %d", f.HunkCount())
		}
		if !bytes.Equal(f.Render(nil), raw) {
			t.Fatal("Render(nil) mismatch on stray+multi-hunk")
		}
		// Resolve only hunk 1, keep hunk 0 unresolved, then resolve both.
		partial := f.Render(map[int][]string{1: {"chosenB2"}})
		if !strings.Contains(string(partial), "<<<<<<< conflict 1 of 2") || strings.Contains(string(partial), "<<<<<<< HEAD") {
			t.Fatalf("unexpected partial render:\n%s", partial)
		}
		full := f.Render(map[int][]string{0: {"valA1"}, 1: {}})
		wantFull := "<<<<<<< stray unclosed header\nmiddle line\nvalA1\nbetween\ntail\n"
		if string(full) != wantFull {
			t.Fatalf("full render mismatch:\ngot:  %q\nwant: %q", full, wantFull)
		}
	})

	t.Run("diff_context_lines_and_3sided_choice", func(t *testing.T) {
		raw := []byte(strings.Join([]string{
			"<<<<<<< conflict 1 of 1",
			"%%%%%%% diff from: base",
			"\\\\\\        to: branchA", // note: 6 backslashes must NOT match 7-char marker, causes rewind!
		}, "\n") + "\n")
		fMalformed, err := Parse(raw)
		if err != nil || fMalformed.HasConflicts() || !bytes.Equal(fMalformed.Render(nil), raw) {
			t.Fatalf("6-backslash mismatch should rewind safely: %+v err=%v", fMalformed, err)
		}

		validCtx := []byte(strings.Join([]string{
			"<<<<<<< conflict 1 of 1",
			"%%%%%%% diff from: b",
			`\\\\\\\        to: A`,
			" keep1",
			"",
			"-old2",
			"+new2",
			"+++++++ B",
			"b1",
			">>>>>>> conflict 1 of 1 ends",
		}, "\n") + "\n")
		fCtx, err := Parse(validCtx)
		if err != nil || fCtx.HunkCount() != 1 {
			t.Fatalf("Parse validCtx failed: %+v err=%v", fCtx, err)
		}
		h := fCtx.Segments[0].Hunk
		if !slices.Equal(h.Base, []string{"keep1", "", "old2"}) {
			t.Fatalf("Base=%v, want [keep1 \"\" old2]", h.Base)
		}
		if !slices.Equal(h.Sides[0].Lines, []string{"keep1", "", "new2"}) {
			t.Fatalf("Sides[0]=%v, want [keep1 \"\" new2]", h.Sides[0].Lines)
		}

		raw3 := loadGolden(t, "diff_3way.txt")
		f3, err := Parse(raw3)
		if err != nil || f3.HunkCount() != 1 {
			t.Fatalf("Parse diff_3way: %v", err)
		}
		var h3 *Hunk
		for _, seg := range f3.Segments {
			if seg.Hunk != nil {
				h3 = seg.Hunk
				break
			}
		}
		if got := string(f3.Render(map[int][]string{0: h3.Sides[2].Lines})); got != "base1\nsideC\nbase3\n" {
			t.Fatalf("3-sided resolve C mismatch: %q", got)
		}
	})
}

func FuzzParseRender(f *testing.F) {
	seeds := []string{"diff_2way.txt", "diff_3way.txt", "snapshot_2way.txt", "snapshot_3way.txt", "git_diff3.txt", "git_2way.txt", "dynamic_len11.txt"}
	for _, s := range seeds {
		if b, err := os.ReadFile(filepath.Join("testdata", s)); err == nil {
			f.Add(b)
		}
	}
	f.Add([]byte("head\r\n<<<<<<< A\r\nfoo\r\n=======\r\nbar\r\n>>>>>>> B"))
	f.Add([]byte("<<<<<<< stray\nplain\n<<<<<<< a\nx\n=======\ny\n>>>>>>> b\n"))
	f.Add([]byte{})

	hasOpenOrCloseMarker := func(lines []string) bool {
		for _, ln := range lines {
			if _, _, ok := parseOpenMarker(ln); ok {
				return true
			}
			if _, ok := matchExactMarker(ln, '=', 7); ok {
				return true
			}
			if _, ok := matchExactMarker(ln, '>', 7); ok {
				return true
			}
		}
		return false
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		parsed, err := Parse(data)
		if err != nil {
			t.Fatalf("Parse returned unexpected error: %v", err)
		}
		if got := parsed.Render(nil); !bytes.Equal(got, data) {
			t.Fatalf("Render(nil) not lossless: len(got)=%d len(data)=%d", len(got), len(data))
		}
		if !parsed.HasConflicts() {
			return
		}
		res := make(map[int][]string)
		idx := 0
		sideHasMarkers := false
		plainHasOpeners := false
		for _, seg := range parsed.Segments {
			if seg.Hunk == nil {
				for _, ln := range strings.Split(seg.Text, "\n") {
					ln = strings.TrimSuffix(ln, "\r")
					if _, _, ok := parseOpenMarker(ln); ok {
						plainHasOpeners = true
					}
				}
				continue
			}
			s0 := seg.Hunk.Sides[0].Lines
			if hasOpenOrCloseMarker(s0) {
				sideHasMarkers = true
			}
			res[idx] = s0
			idx++
		}
		resolved := parsed.Render(res)
		parsed2, err := Parse(resolved)
		if err != nil {
			t.Fatalf("Parse(resolved) failed: %v", err)
		}
		if !sideHasMarkers && !plainHasOpeners && parsed2.HunkCount() != 0 {
			t.Fatalf("expected 0 remaining hunks after resolving all hunks with clean sides, got %d", parsed2.HunkCount())
		}
	})
}
