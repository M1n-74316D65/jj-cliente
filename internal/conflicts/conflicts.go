// Package conflicts implements pure-Go parsing and lossless rendering of
// Jujutsu conflict markers across diff, snapshot, and git styles with
// dynamic marker lengths (>= 7 characters) and 2+ sides.
//
// This package must never import github.com/egoist/mygo.
package conflicts

import (
	"bytes"
	"strings"
)

// Style identifies the Jujutsu conflict marker format of a hunk.
type Style int

const (
	// StyleDiff is Jujutsu's default diff-style conflict (%%%%%%%/\\\\\\\/+++++++).
	StyleDiff Style = iota
	// StyleSnapshot is Jujutsu's snapshot conflict style (+++++++/-------).
	StyleSnapshot
	// StyleGit is Git's conflict marker style (<<<<<<< / ||||||| / ======= / >>>>>>>).
	StyleGit
)

// String returns a human-readable conflict style name.
func (s Style) String() string {
	switch s {
	case StyleDiff:
		return "diff"
	case StyleSnapshot:
		return "snapshot"
	case StyleGit:
		return "git"
	default:
		return "unknown"
	}
}

// Side represents one positive side (e.g. a branch/commit) in a conflict hunk.
type Side struct {
	Label     string
	BaseLabel string
	Lines     []string
	DiffLines []string
	IsDiff    bool
}

// Hunk represents one parsed conflict block bounded by <<<<<<< and >>>>>>>.
type Hunk struct {
	Style       Style
	MarkerLen   int
	StartLine   int // 0-based inclusive line index in original file
	EndLine     int // 0-based exclusive line index in original file
	Header      string
	Footer      string
	Base        []string
	Bases       [][]string
	Sides       []Side
	Raw         []byte
	TrailingEOL string
}

// Segment is either a plain text span (Hunk == nil) or a conflict *Hunk.
type Segment struct {
	Text string
	Hunk *Hunk
}

// File is a parsed document consisting of interleaved plain segments and
// conflict hunks, preserving original line endings and EOF newlines.
type File struct {
	Segments []Segment
	EOL      string
}

// HasConflicts reports whether f contains at least one parsed conflict hunk.
func (f File) HasConflicts() bool {
	return f.HunkCount() > 0
}

// HunkCount returns the number of parsed conflict hunks in f.
func (f File) HunkCount() int {
	n := 0
	for _, seg := range f.Segments {
		if seg.Hunk != nil {
			n++
		}
	}
	return n
}

// Render reassembles the file. Hunks whose 0-based conflict index is absent
// from resolutions are emitted using their exact original Raw bytes, making
// Render(nil) byte-for-byte identical to the parsed input. Resolved hunks
// emit strings.Join(lines, f.EOL) + h.TrailingEOL (or nothing if len(lines) == 0).
func (f File) Render(resolutions map[int][]string) []byte {
	eol := f.EOL
	if eol == "" {
		eol = "\n"
	}
	var out bytes.Buffer
	hunkIdx := 0
	for _, seg := range f.Segments {
		if seg.Hunk == nil {
			out.WriteString(seg.Text)
			continue
		}
		h := seg.Hunk
		if resolutions != nil {
			if lines, ok := resolutions[hunkIdx]; ok {
				if len(lines) > 0 {
					out.WriteString(strings.Join(lines, eol))
					out.WriteString(h.TrailingEOL)
				}
				hunkIdx++
				continue
			}
		}
		out.Write(h.Raw)
		hunkIdx++
	}
	return out.Bytes()
}

type lineRec struct {
	content string
	eol     string
	start   int
	end     int
}

func splitLineRecords(b []byte) ([]lineRec, string) {
	if len(b) == 0 {
		return nil, "\n"
	}
	var lines []lineRec
	dominantEOL := ""
	pos := 0
	for pos < len(b) {
		nl := bytes.IndexByte(b[pos:], '\n')
		if nl < 0 {
			lines = append(lines, lineRec{
				content: string(b[pos:]),
				eol:     "",
				start:   pos,
				end:     len(b),
			})
			break
		}
		lineEnd := pos + nl + 1
		contentEnd := pos + nl
		eol := "\n"
		if contentEnd > pos && b[contentEnd-1] == '\r' {
			contentEnd--
			eol = "\r\n"
		}
		if dominantEOL == "" {
			dominantEOL = eol
		}
		lines = append(lines, lineRec{
			content: string(b[pos:contentEnd]),
			eol:     eol,
			start:   pos,
			end:     lineEnd,
		})
		pos = lineEnd
	}
	if dominantEOL == "" {
		dominantEOL = "\n"
	}
	return lines, dominantEOL
}

func parseOpenMarker(content string) (markerLen int, label string, ok bool) {
	n := 0
	for n < len(content) && content[n] == '<' {
		n++
	}
	if n < 7 {
		return 0, "", false
	}
	if len(content) == n {
		return n, "", true
	}
	if content[n] == ' ' {
		return n, strings.TrimSpace(content[n+1:]), true
	}
	return 0, "", false
}

func matchExactMarker(content string, ch byte, wantLen int) (label string, ok bool) {
	if len(content) < wantLen {
		return "", false
	}
	for i := 0; i < wantLen; i++ {
		if content[i] != ch {
			return "", false
		}
	}
	if len(content) == wantLen {
		return "", true
	}
	if content[wantLen] == ' ' {
		return strings.TrimSpace(content[wantLen+1:]), true
	}
	return "", false
}

// Parse extracts diff, snapshot, and git-style conflict hunks from b.
// Unclosed or malformed marker candidates rewind cleanly into plain text so
// Parse always preserves full lossless round-trip fidelity via Render(nil).
func Parse(b []byte) (File, error) {
	lines, eol := splitLineRecords(b)
	f := File{EOL: eol}
	if len(lines) == 0 {
		return f, nil
	}

	var plainBuf strings.Builder
	flushPlain := func() {
		if plainBuf.Len() == 0 {
			return
		}
		f.Segments = append(f.Segments, Segment{Text: plainBuf.String()})
		plainBuf.Reset()
	}

	for i := 0; i < len(lines); {
		n, openLabel, ok := parseOpenMarker(lines[i].content)
		if !ok {
			plainBuf.Write(b[lines[i].start:lines[i].end])
			i++
			continue
		}

		var hunk *Hunk
		var nextIdx int
		if i+1 < len(lines) {
			if isJJStart(lines[i+1].content, n) {
				hunk, nextIdx = parseJJHunk(b, lines, i, n, openLabel)
			} else {
				hunk, nextIdx = parseGitHunk(b, lines, i, n, openLabel)
			}
		}

		if hunk == nil {
			plainBuf.Write(b[lines[i].start:lines[i].end])
			i++
			continue
		}

		flushPlain()
		f.Segments = append(f.Segments, Segment{Hunk: hunk})
		i = nextIdx
	}

	flushPlain()
	return f, nil
}

func isJJStart(content string, n int) bool {
	if _, ok := matchExactMarker(content, '%', n); ok {
		return true
	}
	if _, ok := matchExactMarker(content, '+', n); ok {
		return true
	}
	if _, ok := matchExactMarker(content, '-', n); ok {
		return true
	}
	return false
}

func parseJJHunk(b []byte, lines []lineRec, startIdx, n int, header string) (*Hunk, int) {
	idx := startIdx + 1
	sawDiff := false
	var sides []Side
	var bases [][]string
	var primaryBase []string
	var footer string
	closed := false

	for idx < len(lines) {
		cur := lines[idx].content
		if openLen, _, isOpen := parseOpenMarker(cur); isOpen && openLen >= n {
			return nil, 0
		}
		if lbl, ok := matchExactMarker(cur, '>', n); ok {
			footer = lbl
			closed = true
			idx++
			break
		}

		if pctLbl, ok := matchExactMarker(cur, '%', n); ok {
			sawDiff = true
			fromLabel := strings.TrimSpace(strings.TrimPrefix(pctLbl, "diff from:"))
			toLabel := ""
			idx++
			if idx < len(lines) {
				if bsLbl, isBS := matchExactMarker(lines[idx].content, '\\', n); isBS {
					toLabel = strings.TrimSpace(strings.TrimPrefix(bsLbl, "to:"))
					idx++
				}
			}
			var sideLines []string
			var baseLines []string
			var diffLines []string
			for idx < len(lines) {
				c := lines[idx].content
				if openLen, _, isOpen := parseOpenMarker(c); isOpen && openLen >= n {
					return nil, 0
				}
				if _, isEnd := matchExactMarker(c, '>', n); isEnd || isJJStart(c, n) {
					break
				}
				if c == "" {
					baseLines = append(baseLines, "")
					sideLines = append(sideLines, "")
					diffLines = append(diffLines, c)
				} else {
					switch c[0] {
					case '-':
						baseLines = append(baseLines, c[1:])
						diffLines = append(diffLines, c)
					case '+':
						sideLines = append(sideLines, c[1:])
						diffLines = append(diffLines, c)
					case ' ':
						baseLines = append(baseLines, c[1:])
						sideLines = append(sideLines, c[1:])
						diffLines = append(diffLines, c)
					default:
						return nil, 0
					}
				}
				idx++
			}
			lbl := toLabel
			if lbl == "" {
				lbl = fromLabel
			}
			sides = append(sides, Side{
				Label:     lbl,
				BaseLabel: fromLabel,
				Lines:     sideLines,
				DiffLines: diffLines,
				IsDiff:    true,
			})
			bases = append(bases, baseLines)
			if primaryBase == nil {
				primaryBase = baseLines
			}
			continue
		}

		if plusLbl, ok := matchExactMarker(cur, '+', n); ok {
			idx++
			var sideLines []string
			for idx < len(lines) {
				c := lines[idx].content
				if openLen, _, isOpen := parseOpenMarker(c); isOpen && openLen >= n {
					return nil, 0
				}
				if _, isEnd := matchExactMarker(c, '>', n); isEnd || isJJStart(c, n) {
					break
				}
				sideLines = append(sideLines, c)
				idx++
			}
			sides = append(sides, Side{
				Label:  plusLbl,
				Lines:  sideLines,
				IsDiff: false,
			})
			continue
		}

		if _, ok := matchExactMarker(cur, '-', n); ok {
			idx++
			var baseLines []string
			for idx < len(lines) {
				c := lines[idx].content
				if openLen, _, isOpen := parseOpenMarker(c); isOpen && openLen >= n {
					return nil, 0
				}
				if _, isEnd := matchExactMarker(c, '>', n); isEnd || isJJStart(c, n) {
					break
				}
				baseLines = append(baseLines, c)
				idx++
			}
			bases = append(bases, baseLines)
			if primaryBase == nil {
				primaryBase = baseLines
			}
			continue
		}

		return nil, 0
	}

	if !closed || len(sides) < 2 {
		return nil, 0
	}
	style := StyleSnapshot
	if sawDiff {
		style = StyleDiff
	}
	return &Hunk{
		Style:       style,
		MarkerLen:   n,
		StartLine:   startIdx,
		EndLine:     idx,
		Header:      header,
		Footer:      footer,
		Base:        primaryBase,
		Bases:       bases,
		Sides:       sides,
		Raw:         bytes.Clone(b[lines[startIdx].start:lines[idx-1].end]),
		TrailingEOL: lines[idx-1].eol,
	}, idx
}

func parseGitHunk(b []byte, lines []lineRec, startIdx, n int, sideALabel string) (*Hunk, int) {
	const (
		stateSideA = iota
		stateBase
		stateSideB
	)
	state := stateSideA
	var sideALines []string
	var baseLines []string
	var sideBLines []string
	hasBase := false
	hasEq := false
	closed := false
	sideBLabel := ""

	idx := startIdx + 1
	for idx < len(lines) {
		c := lines[idx].content
		if openLen, _, isOpen := parseOpenMarker(c); isOpen && openLen >= n {
			return nil, 0
		}
		if _, isPipe := matchExactMarker(c, '|', n); isPipe && state == stateSideA && !hasBase {
			hasBase = true
			state = stateBase
			idx++
			continue
		}
		if _, isEq := matchExactMarker(c, '=', n); isEq && (state == stateSideA || state == stateBase) {
			hasEq = true
			state = stateSideB
			idx++
			continue
		}
		if lbl, isEnd := matchExactMarker(c, '>', n); isEnd && state == stateSideB {
			sideBLabel = lbl
			closed = true
			idx++
			break
		}
		switch state {
		case stateSideA:
			sideALines = append(sideALines, c)
		case stateBase:
			baseLines = append(baseLines, c)
		case stateSideB:
			sideBLines = append(sideBLines, c)
		}
		idx++
	}

	if !hasEq || !closed {
		return nil, 0
	}

	var bases [][]string
	var primaryBase []string
	if hasBase {
		primaryBase = baseLines
		bases = [][]string{baseLines}
	}

	return &Hunk{
		Style:     StyleGit,
		MarkerLen: n,
		StartLine: startIdx,
		EndLine:   idx,
		Header:    sideALabel,
		Footer:    sideBLabel,
		Base:      primaryBase,
		Bases:     bases,
		Sides: []Side{
			{Label: sideALabel, Lines: sideALines},
			{Label: sideBLabel, Lines: sideBLines},
		},
		Raw:         bytes.Clone(b[lines[startIdx].start:lines[idx-1].end]),
		TrailingEOL: lines[idx-1].eol,
	}, idx
}
