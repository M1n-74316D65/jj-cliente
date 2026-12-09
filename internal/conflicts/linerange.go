package conflicts

import "strings"

// LineSide identifies which side of a diff a line selection refers to.
type LineSide int

const (
	// LineSideOld selects lines by 0-based line index in oldText.
	LineSideOld LineSide = iota
	// LineSideNew selects lines by 0-based line index in newText.
	LineSideNew
)

// LineRange identifies an inclusive 0-based range [Start, End] of lines on Side.
type LineRange struct {
	Side  LineSide
	Start int
	End   int
}

type diffHunk struct {
	o0, o1 int
	n0, n1 int
}

// RevertLineRange produces a copy of newText with only the diff lines overlapping
// sel reverted back to oldText while preserving original line endings (CRLF/LF)
// and trailing newline presence. Invalid, empty, or non-overlapping selections
// return newText unchanged.
func RevertLineRange(oldText, newText string, sel LineRange) string {
	if sel.Start < 0 || sel.End < sel.Start || oldText == newText {
		return newText
	}

	oldRecs, _ := splitLineRecords([]byte(oldText))
	newRecs, _ := splitLineRecords([]byte(newText))

	switch sel.Side {
	case LineSideOld:
		if len(oldRecs) == 0 || sel.Start >= len(oldRecs) {
			return newText
		}
		if sel.End >= len(oldRecs) {
			sel.End = len(oldRecs) - 1
		}
	case LineSideNew:
		if len(newRecs) == 0 || sel.Start >= len(newRecs) {
			return newText
		}
		if sel.End >= len(newRecs) {
			sel.End = len(newRecs) - 1
		}
	default:
		return newText
	}

	domEOL, newHasEOL := detectExplicitEOL(newText)
	if !newHasEOL {
		if oldEOL, ok := detectExplicitEOL(oldText); ok {
			domEOL = oldEOL
		}
	}

	hunks := computeLineHunks(oldRecs, newRecs)
	if len(hunks) == 0 {
		return newText
	}

	out := make([]lineRec, 0, len(newRecs))
	changed := false
	prevNew := 0

	appendOld := func(from, to int) {
		for i := from; i < to; i++ {
			rec := oldRecs[i]
			if newHasEOL && rec.eol != "" {
				rec.eol = domEOL
			}
			out = append(out, rec)
		}
	}

	for _, h := range hunks {
		out = append(out, newRecs[prevNew:h.n0]...)
		prevNew = h.n1

		if !hunkOverlapsSelection(h, sel) {
			out = append(out, newRecs[h.n0:h.n1]...)
			continue
		}

		changed = true
		oLen := h.o1 - h.o0
		nLen := h.n1 - h.n0

		if sel.Side == LineSideNew {
			if nLen == 0 {
				// Pure deletion strictly spanned by selected New lines: restore all deleted old lines.
				appendOld(h.o0, h.o1)
				continue
			}
			lo := max(h.n0, sel.Start)
			hi := min(h.n1, sel.End+1)
			if oLen == 0 {
				// Pure addition: drop [lo, hi).
				out = append(out, newRecs[h.n0:lo]...)
				out = append(out, newRecs[hi:h.n1]...)
				continue
			}
			if lo == h.n0 && hi == h.n1 {
				appendOld(h.o0, h.o1)
				continue
			}
			oldLo := h.o0 + ((lo - h.n0) * oLen / nLen)
			oldHi := h.o0 + (((hi-h.n0)*oLen + nLen - 1) / nLen)
			if oldLo < h.o0 {
				oldLo = h.o0
			}
			if oldHi > h.o1 {
				oldHi = h.o1
			}
			if oldHi <= oldLo && oldLo < h.o1 {
				oldHi = oldLo + 1
			}
			out = append(out, newRecs[h.n0:lo]...)
			appendOld(oldLo, oldHi)
			out = append(out, newRecs[hi:h.n1]...)
			continue
		}

		// sel.Side == LineSideOld
		if oLen == 0 {
			// Pure addition strictly spanned by selected Old lines: drop the addition.
			continue
		}
		lo := max(h.o0, sel.Start)
		hi := min(h.o1, sel.End+1)
		if nLen == 0 {
			// Pure deletion: restore only the selected subset of deleted old lines.
			appendOld(lo, hi)
			continue
		}
		if lo == h.o0 && hi == h.o1 {
			appendOld(h.o0, h.o1)
			continue
		}
		newLo := h.n0 + ((lo - h.o0) * nLen / oLen)
		newHi := h.n0 + (((hi-h.o0)*nLen + oLen - 1) / oLen)
		if newLo < h.n0 {
			newLo = h.n0
		}
		if newHi > h.n1 {
			newHi = h.n1
		}
		if newHi <= newLo && newLo < h.n1 {
			newHi = newLo + 1
		}
		out = append(out, newRecs[h.n0:newLo]...)
		appendOld(lo, hi)
		out = append(out, newRecs[newHi:h.n1]...)
	}

	if !changed {
		return newText
	}
	out = append(out, newRecs[prevNew:]...)
	return joinLineRecords(out, domEOL)
}

func detectExplicitEOL(s string) (eol string, hasNewline bool) {
	if strings.Contains(s, "\r\n") {
		return "\r\n", true
	}
	if strings.Contains(s, "\n") {
		return "\n", true
	}
	return "\n", false
}

func hunkOverlapsSelection(h diffHunk, sel LineRange) bool {
	if sel.Side == LineSideNew {
		if h.n1 > h.n0 {
			return sel.Start < h.n1 && sel.End+1 > h.n0
		}
		// Pure deletion on old side between n0-1 and n0: overlapped only when
		// the selection spans across the gap boundary.
		return sel.Start < h.n0 && sel.End >= h.n0
	}
	if h.o1 > h.o0 {
		return sel.Start < h.o1 && sel.End+1 > h.o0
	}
	// Pure addition on new side between o0-1 and o0.
	return sel.Start < h.o0 && sel.End >= h.o0
}

func joinLineRecords(recs []lineRec, domEOL string) string {
	if len(recs) == 0 {
		return ""
	}
	if domEOL == "" {
		domEOL = "\n"
	}
	var b strings.Builder
	for i, r := range recs {
		b.WriteString(r.content)
		if r.eol != "" {
			b.WriteString(r.eol)
		} else if i < len(recs)-1 {
			b.WriteString(domEOL)
		}
	}
	return b.String()
}

func computeLineHunks(oldRecs, newRecs []lineRec) []diffHunk {
	prefix := 0
	for prefix < len(oldRecs) && prefix < len(newRecs) && oldRecs[prefix].content == newRecs[prefix].content {
		prefix++
	}
	suffix := 0
	for len(oldRecs)-suffix > prefix && len(newRecs)-suffix > prefix &&
		oldRecs[len(oldRecs)-1-suffix].content == newRecs[len(newRecs)-1-suffix].content {
		suffix++
	}

	a := oldRecs[prefix : len(oldRecs)-suffix]
	b := newRecs[prefix : len(newRecs)-suffix]
	n, m := len(a), len(b)
	if n == 0 && m == 0 {
		return nil
	}
	if n == 0 || m == 0 {
		return []diffHunk{{o0: prefix, o1: prefix + n, n0: prefix, n1: prefix + m}}
	}

	dLimit := n + m
	if dLimit > 4096 {
		dLimit = 4096
	}
	off := dLimit
	v := make([]int, 2*dLimit+1)
	v[off+1] = 0
	trace := make([][]int, 0, 64)
	foundD := -1

	for d := 0; d <= dLimit; d++ {
		snap := make([]int, len(v))
		copy(snap, v)
		trace = append(trace, snap)

		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[off+k-1] < v[off+k+1]) {
				x = v[off+k+1]
			} else {
				x = v[off+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x].content == b[y].content {
				x++
				y++
			}
			v[off+k] = x
			if x >= n && y >= m {
				foundD = d
				break
			}
		}
		if foundD >= 0 {
			break
		}
	}

	if foundD < 0 {
		return []diffHunk{{o0: prefix, o1: prefix + n, n0: prefix, n1: prefix + m}}
	}

	type editSpan struct {
		o0, o1 int
		n0, n1 int
	}
	revEdits := make([]editSpan, 0, foundD)
	x, y := n, m
	for d := foundD; d > 0; d-- {
		vPrev := trace[d]
		k := x - y
		down := k == -d || (k != d && vPrev[off+k-1] < vPrev[off+k+1])
		prevK := k - 1
		if down {
			prevK = k + 1
		}
		prevX := vPrev[off+prevK]
		prevY := prevX - prevK

		for x > prevX && y > prevY {
			x--
			y--
		}
		revEdits = append(revEdits, editSpan{
			o0: prevX,
			o1: x,
			n0: prevY,
			n1: y,
		})
		x, y = prevX, prevY
	}

	var hunks []diffHunk
	for i := len(revEdits) - 1; i >= 0; i-- {
		e := editSpan{
			o0: prefix + revEdits[i].o0,
			o1: prefix + revEdits[i].o1,
			n0: prefix + revEdits[i].n0,
			n1: prefix + revEdits[i].n1,
		}
		if len(hunks) > 0 {
			last := &hunks[len(hunks)-1]
			if e.o0 <= last.o1 && e.n0 <= last.n1 {
				if e.o1 > last.o1 {
					last.o1 = e.o1
				}
				if e.n1 > last.n1 {
					last.n1 = e.n1
				}
				continue
			}
		}
		hunks = append(hunks, diffHunk{
			o0: e.o0,
			o1: e.o1,
			n0: e.n0,
			n1: e.n1,
		})
	}
	return hunks
}
