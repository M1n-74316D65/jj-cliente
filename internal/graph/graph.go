// Package graph parses Jujutsu's \x1f-delimited 2D curved graph output into
// structured per-row lanes and edge segments without importing any UI toolkit.
package graph

import (
	"math/bits"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

// NodeKind classifies a commit node rendered on a graph row.
type NodeKind uint8

const (
	NodeNormal NodeKind = iota
	NodeWorkingCopy
	NodeImmutable
	NodeRoot
	NodeConflictOrigin
	NodeConflictInherited
	NodeHidden
)

// EdgeKind classifies an edge segment between two rows or sub-steps.
type EdgeKind uint8

const (
	EdgeSolid EdgeKind = iota
	EdgeElided
	EdgeElidedStub
)

// Edge connects a lane at the top of a step to a lane at the bottom of that step.
type Edge struct {
	FromLane int
	ToLane   int
	Kind     EdgeKind
}

// RowLayout describes the node and edges belonging to a single jj log row.
type RowLayout struct {
	NodeLane int
	NodeKind NodeKind
	Lanes    int
	TopLanes []int
	Steps    [][]Edge
	RawGraph string
	RawBelow []string
}

// Layout holds parsed graph rows and the maximum lane count across the log.
type Layout struct {
	Rows     []RowLayout
	MaxLanes int
}

const elidedSuffixText = "(elided revisions)"

// IncrementalParser computes RowLayout topology row-by-row during log streaming
// so batch flushes do not re-parse previously completed rows.
type IncrementalParser struct {
	committed []RowLayout
	prevOut   []int
	maxLanes  int
}

// NewIncrementalParser returns an initialized IncrementalParser.
func NewIncrementalParser() *IncrementalParser {
	return &IncrementalParser{}
}

// CommitRow finalizes row and appends its layout to the committed rows.
func (p *IncrementalParser) CommitRow(row jj.LogRow) {
	rl, nextOut := parseRow(len(p.committed), row, p.prevOut)
	p.committed = append(p.committed, rl)
	p.prevOut = nextOut
	if rl.Lanes > p.maxLanes {
		p.maxLanes = rl.Lanes
	}
}

// SnapshotWithPending returns a Layout containing all committed rows plus an
// uncommitted trailing row if pending is non-nil.
func (p *IncrementalParser) SnapshotWithPending(pending *jj.LogRow) Layout {
	n := len(p.committed)
	if pending != nil {
		n++
	}
	rows := make([]RowLayout, n)
	copy(rows, p.committed)
	maxLanes := p.maxLanes
	if pending != nil {
		rl, _ := parseRow(len(p.committed), *pending, p.prevOut)
		rows[len(p.committed)] = rl
		if rl.Lanes > maxLanes {
			maxLanes = rl.Lanes
		}
	}
	return Layout{
		Rows:     rows,
		MaxLanes: maxLanes,
	}
}

// Finish commits an optional final pending row and returns the complete Layout.
func (p *IncrementalParser) Finish(pending *jj.LogRow) Layout {
	if pending != nil {
		p.CommitRow(*pending)
	}
	return Layout{
		Rows:     p.committed,
		MaxLanes: p.maxLanes,
	}
}

// Parse converts parsed jj log rows into structured lane/edge topology.
// It strictly preserves Jujutsu's rendered elisions (~) and merge/fork rails
// rather than recomputing topology from direct parents alone.
func Parse(rows []jj.LogRow) Layout {
	out := Layout{
		Rows: make([]RowLayout, len(rows)),
	}
	if len(rows) == 0 {
		return out
	}

	var prevOutgoing []int
	for i, row := range rows {
		rl, nextOut := parseRow(i, row, prevOutgoing)
		if rl.Lanes > out.MaxLanes {
			out.MaxLanes = rl.Lanes
		}
		out.Rows[i] = rl
		prevOutgoing = nextOut
	}
	return out
}

func parseRow(idx int, row jj.LogRow, prevOutgoing []int) (RowLayout, []int) {
	rl := RowLayout{
		NodeLane: 0,
		NodeKind: classifyNode(row.CommitNode),
		RawGraph: row.Graph,
	}
	if len(row.Below) > 0 {
		rl.RawBelow = append([]string(nil), row.Below...)
	}

	if idx > 0 && len(prevOutgoing) > 0 {
		rl.TopLanes = prevOutgoing
	}

	if strings.TrimSpace(row.Graph) == "" {
		return rl, nil
	}

	var rowActiveBuf [64]int
	nodeLane, rowActive, maxLaneOnCommit := parseCommitPrefix(row.Graph, rowActiveBuf[:0])
	rl.NodeLane = nodeLane

	var curBuf [64]int
	curActive := mergeSortedUniqueInto(curBuf[:0], rl.TopLanes, rowActive)
	if maxLaneOnCommit+1 > rl.Lanes {
		rl.Lanes = maxLaneOnCommit + 1
	}

	var nextOutgoing []int
	if len(row.Below) == 0 {
		// Implicit vertical continuation into the next commit row unless root() terminates its lane.
		if len(curActive) > 0 {
			isRoot := row.IsRoot()
			step := make([]Edge, 0, len(curActive))
			sameAsTop := len(curActive) == len(rl.TopLanes)
			for i, lane := range curActive {
				if isRoot && lane == rl.NodeLane {
					sameAsTop = false
					continue
				}
				step = append(step, Edge{FromLane: lane, ToLane: lane, Kind: EdgeSolid})
				if sameAsTop && rl.TopLanes[i] != lane {
					sameAsTop = false
				}
			}
			if len(step) > 0 {
				rl.Steps = [][]Edge{step}
				if sameAsTop && len(step) == len(rl.TopLanes) {
					nextOutgoing = rl.TopLanes
				} else {
					nextOutgoing = make([]int, len(step))
					for i, e := range step {
						nextOutgoing[i] = e.ToLane
					}
				}
			}
		}
	} else {
		var stepMaxLane int
		rl.Steps, nextOutgoing, stepMaxLane = parseBelowSteps(row.Below, curActive)
		if stepMaxLane+1 > rl.Lanes {
			rl.Lanes = stepMaxLane + 1
		}
	}

	if len(rl.TopLanes) > 0 {
		if last := rl.TopLanes[len(rl.TopLanes)-1]; last+1 > rl.Lanes {
			rl.Lanes = last + 1
		}
	}
	if len(nextOutgoing) > 0 {
		if last := nextOutgoing[len(nextOutgoing)-1]; last+1 > rl.Lanes {
			rl.Lanes = last + 1
		}
	}

	return rl, nextOutgoing
}

func classifyNode(n jj.CommitNode) NodeKind {
	switch {
	case n.IsRoot():
		return NodeRoot
	case n.WC:
		return NodeWorkingCopy
	case n.IsOriginConflict():
		return NodeConflictOrigin
	case n.IsInheritedConflict():
		return NodeConflictInherited
	case n.Hidden:
		return NodeHidden
	case n.Immutable:
		return NodeImmutable
	default:
		return NodeNormal
	}
}

func decodeRunes(s string, stack *[64]rune) []rune {
	if len(s) <= len(stack) || utf8.RuneCountInString(s) <= len(stack) {
		i := 0
		for _, r := range s {
			stack[i] = r
			i++
		}
		return stack[:i]
	}
	return []rune(s)
}

func parseCommitPrefix(prefix string, dst []int) (nodeLane int, active []int, maxLane int) {
	var runeStack [64]rune
	runes := decodeRunes(prefix, &runeStack)
	foundNode := false
	active = dst[:0]
	for col := 0; col < len(runes); col += 2 {
		lane := col / 2
		r := runes[col]
		if r == ' ' {
			continue
		}
		if lane > maxLane {
			maxLane = lane
		}
		switch r {
		case '@', '○', '◆', '×', '●':
			if !foundNode {
				nodeLane = lane
				foundNode = true
			}
			active = append(active, lane)
		case '│', '~':
			active = append(active, lane)
		}
	}
	return nodeLane, active, maxLane
}

func parseBelowSteps(below []string, active []int) (steps [][]Edge, outgoing []int, maxLane int) {
	var bufA [64]int
	var bufB [64]int
	curActive := append(bufA[:0], active...)
	steps = make([][]Edge, 0, len(below))
	var runeStack [64]rune

	for stepIdx, rawLine := range below {
		cleaned, hasElidedNote := stripElidedNote(rawLine)
		if strings.TrimSpace(cleaned) == "" {
			// Disconnected root separator line ("" between separate components).
			curActive = curActive[:0]
			continue
		}

		runes := decodeRunes(cleaned, &runeStack)
		var nextDst []int
		if stepIdx%2 == 0 {
			nextDst = bufB[:0]
		} else {
			nextDst = bufA[:0]
		}
		stepEdges, nextActive, lineMax := parseConnectorLine(runes, hasElidedNote, curActive, nextDst)
		if lineMax > maxLane {
			maxLane = lineMax
		}
		if len(stepEdges) > 0 {
			steps = append(steps, stepEdges)
		}
		curActive = nextActive
	}
	if len(curActive) > 0 {
		outgoing = append([]int(nil), curActive...)
	}
	return steps, outgoing, maxLane
}

func stripElidedNote(line string) (string, bool) {
	if idx := strings.Index(line, elidedSuffixText); idx >= 0 {
		prefix := line[:idx]
		return strings.TrimRight(prefix, " "), true
	}
	return line, false
}

type laneSet struct {
	mask uint64
	big  []int
}

func (s *laneSet) add(l int) {
	if uint(l) < 64 {
		s.mask |= uint64(1) << uint(l)
		return
	}
	if !slices.Contains(s.big, l) {
		s.big = append(s.big, l)
	}
}

func (s *laneSet) has(l int) bool {
	if uint(l) < 64 {
		return (s.mask & (uint64(1) << uint(l))) != 0
	}
	return slices.Contains(s.big, l)
}

func (s *laneSet) sortedInto(dst []int) []int {
	if s.mask == 0 && len(s.big) == 0 {
		return nil
	}
	out := dst[:0]
	m := s.mask
	for m != 0 {
		tz := bits.TrailingZeros64(m)
		out = append(out, tz)
		m &= m - 1
	}
	if len(s.big) > 0 {
		slices.Sort(s.big)
		out = append(out, s.big...)
	}
	return out
}

func parseConnectorLine(runes []rune, hasElidedNote bool, prevActive []int, nextDst []int) (edges []Edge, nextActive []int, maxLane int) {
	var prevSet laneSet
	for _, l := range prevActive {
		prevSet.add(l)
	}

	var nextSet laneSet
	var edgeBuf [16]Edge
	edges = edgeBuf[:0]
	emit := func(from, to int, kind EdgeKind) {
		edges = append(edges, Edge{FromLane: from, ToLane: to, Kind: kind})
		if from > maxLane {
			maxLane = from
		}
		if to > maxLane {
			maxLane = to
		}
		if kind != EdgeElidedStub {
			nextSet.add(to)
		}
	}

	// Pass 1: pure vertical ('│') and elided ('~') glyphs at even lane columns.
	for col := 0; col < len(runes); col += 2 {
		lane := col / 2
		r := runes[col]
		switch r {
		case '│':
			emit(lane, lane, EdgeSolid)
		case '~':
			if hasElidedNote {
				emit(lane, lane, EdgeElided)
			} else {
				emit(lane, lane, EdgeElidedStub)
			}
		}
	}

	// Pass 2: trace connected horizontal components across columns.
	var upBuf [16]int
	var downBuf [16]int
	for col := 0; col < len(runes); col += 2 {
		if !startsHorizontalComponent(runes, col) {
			continue
		}

		upLanes := upBuf[:0]
		downLanes := downBuf[:0]
		endCol := col
		for c := col; c < len(runes); c++ {
			endCol = c
			r := runes[c]
			if c%2 == 0 && r != '─' && r != ' ' {
				lane := c / 2
				// An overpass '│' flanked by '─' was already emitted vertically in Pass 1
				// and intentionally does not join upLanes/downLanes of the horizontal rail.
				if !isOverpassPipe(runes, c) {
					if connectsUp(r) {
						upLanes = append(upLanes, lane)
					}
					if connectsDown(r) {
						downLanes = append(downLanes, lane)
					}
					if prevSet.has(lane) && !connectsUp(r) && connectsDown(r) {
						emit(lane, lane, EdgeSolid)
					}
				}
			}
			if !continuesHorizontalRight(runes, c) {
				break
			}
		}

		upLanes = dedupeSortedIntsInPlace(upLanes)
		downLanes = dedupeSortedIntsInPlace(downLanes)
		for _, u := range upLanes {
			for _, d := range downLanes {
				emit(u, d, EdgeSolid)
			}
		}

		if endCol%2 != 0 {
			endCol--
		}
		col = endCol
	}

	// Deduplicate and sort edges deterministically, returning a tightly sized slice.
	edges = dedupeSortedEdgesInPlace(edges)
	var outEdges []Edge
	if len(edges) > 0 {
		outEdges = make([]Edge, len(edges))
		copy(outEdges, edges)
	}
	nextActive = nextSet.sortedInto(nextDst)
	return outEdges, nextActive, maxLane
}

func startsHorizontalComponent(runes []rune, col int) bool {
	if col+2 >= len(runes) {
		return false
	}
	r := runes[col]
	if r == '│' || r == '─' || r == ' ' {
		return false
	}
	return canGoRight(r) && canContinueHorizontally(runes, col+1)
}

func continuesHorizontalRight(runes []rune, col int) bool {
	if col+1 >= len(runes) {
		return false
	}
	r := runes[col]
	if r == '─' || isOverpassPipe(runes, col) {
		return canContinueHorizontally(runes, col+1)
	}
	if !canGoRight(r) {
		return false
	}
	return canContinueHorizontally(runes, col+1)
}

func canContinueHorizontally(runes []rune, col int) bool {
	if col >= len(runes) {
		return false
	}
	r := runes[col]
	if r == '─' || isOverpassPipe(runes, col) {
		return true
	}
	return canGoLeft(r)
}

func isOverpassPipe(runes []rune, col int) bool {
	if col <= 0 || col+1 >= len(runes) || runes[col] != '│' {
		return false
	}
	left := runes[col-1]
	right := runes[col+1]
	return (left == '─' || canGoRight(left)) && (right == '─' || canGoLeft(right))
}

func canGoRight(r rune) bool {
	switch r {
	case '─', '├', '┬', '┴', '┼', '╭', '╰', '┌', '└':
		return true
	default:
		return false
	}
}

func canGoLeft(r rune) bool {
	switch r {
	case '─', '┤', '┬', '┴', '┼', '╮', '╯', '┐', '┘':
		return true
	default:
		return false
	}
}

func connectsUp(r rune) bool {
	switch r {
	case '├', '┤', '┴', '┼', '╰', '╯', '└', '┘':
		return true
	default:
		return false
	}
}

func connectsDown(r rune) bool {
	switch r {
	case '├', '┤', '┬', '┼', '╭', '╮', '┌', '┐':
		return true
	default:
		return false
	}
}

func mergeSortedUniqueInto(dst, a, b []int) []int {
	out := dst[:0]
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		va, vb := a[i], b[j]
		if va < vb {
			out = append(out, va)
			i++
		} else if vb < va {
			out = append(out, vb)
			j++
		} else {
			out = append(out, va)
			i++
			j++
		}
	}
	out = append(out, a[i:]...)
	out = append(out, b[j:]...)
	return out
}

func dedupeSortedIntsInPlace(in []int) []int {
	if len(in) == 0 {
		return nil
	}
	if len(in) == 1 {
		return in
	}
	slices.Sort(in)
	k := 1
	for i := 1; i < len(in); i++ {
		if in[i] != in[k-1] {
			in[k] = in[i]
			k++
		}
	}
	return in[:k]
}

func dedupeSortedEdgesInPlace(in []Edge) []Edge {
	if len(in) == 0 {
		return nil
	}
	if len(in) == 1 {
		return in
	}
	slices.SortFunc(in, func(a, b Edge) int {
		if a.FromLane != b.FromLane {
			if a.FromLane < b.FromLane {
				return -1
			}
			return 1
		}
		if a.ToLane != b.ToLane {
			if a.ToLane < b.ToLane {
				return -1
			}
			return 1
		}
		if a.Kind != b.Kind {
			if a.Kind < b.Kind {
				return -1
			}
			return 1
		}
		return 0
	})
	k := 1
	for i := 1; i < len(in); i++ {
		if in[i] != in[k-1] {
			in[k] = in[i]
			k++
		}
	}
	return in[:k]
}
