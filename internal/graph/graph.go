// Package graph parses Jujutsu's \x1f-delimited 2D curved graph output into
// structured per-row lanes and edge segments without importing any UI toolkit.
package graph

import (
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
		rl := RowLayout{
			NodeLane: 0,
			NodeKind: classifyNode(row.CommitNode),
			RawGraph: row.Graph,
			RawBelow: append([]string(nil), row.Below...),
		}

		if strings.TrimSpace(row.Graph) == "" {
			if i > 0 && len(prevOutgoing) > 0 {
				rl.TopLanes = append([]int(nil), prevOutgoing...)
			}
			out.Rows[i] = rl
			prevOutgoing = nil
			continue
		}

		nodeLane, rowActive, maxLaneOnCommit := parseCommitPrefix(row.Graph)
		rl.NodeLane = nodeLane
		if i > 0 && len(prevOutgoing) > 0 {
			rl.TopLanes = append([]int(nil), prevOutgoing...)
		}

		curActive := mergeSortedUnique(rl.TopLanes, rowActive)
		if maxLaneOnCommit+1 > rl.Lanes {
			rl.Lanes = maxLaneOnCommit + 1
		}

		if len(row.Below) == 0 {
			// Implicit vertical continuation into the next commit row unless root() terminates its lane.
			var step []Edge
			nextActive := make([]int, 0, len(curActive))
			for _, lane := range curActive {
				if row.IsRoot() && lane == rl.NodeLane {
					continue
				}
				step = append(step, Edge{FromLane: lane, ToLane: lane, Kind: EdgeSolid})
				nextActive = append(nextActive, lane)
			}
			if len(step) > 0 {
				rl.Steps = [][]Edge{step}
			}
			curActive = nextActive
		} else {
			steps, nextActive, stepMaxLane := parseBelowSteps(row.Below, curActive)
			rl.Steps = steps
			if stepMaxLane+1 > rl.Lanes {
				rl.Lanes = stepMaxLane + 1
			}
			curActive = nextActive
		}

		for _, l := range rl.TopLanes {
			if l+1 > rl.Lanes {
				rl.Lanes = l + 1
			}
		}
		for _, l := range curActive {
			if l+1 > rl.Lanes {
				rl.Lanes = l + 1
			}
		}

		if rl.Lanes > out.MaxLanes {
			out.MaxLanes = rl.Lanes
		}
		out.Rows[i] = rl
		prevOutgoing = curActive
	}

	return out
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

func parseCommitPrefix(prefix string) (nodeLane int, active []int, maxLane int) {
	runes := []rune(prefix)
	foundNode := false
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
	active = dedupeSortedInts(active)
	return nodeLane, active, maxLane
}

func parseBelowSteps(below []string, active []int) (steps [][]Edge, outgoing []int, maxLane int) {
	curActive := append([]int(nil), active...)
	steps = make([][]Edge, 0, len(below))

	for _, rawLine := range below {
		cleaned, hasElidedNote := stripElidedNote(rawLine)
		if strings.TrimSpace(cleaned) == "" {
			// Disconnected root separator line ("" between separate components).
			curActive = nil
			continue
		}

		runes := []rune(cleaned)
		stepEdges, nextActive, lineMax := parseConnectorLine(runes, hasElidedNote, curActive)
		if lineMax > maxLane {
			maxLane = lineMax
		}
		if len(stepEdges) > 0 {
			steps = append(steps, stepEdges)
		}
		curActive = nextActive
	}
	return steps, curActive, maxLane
}

func stripElidedNote(line string) (string, bool) {
	if idx := strings.Index(line, elidedSuffixText); idx >= 0 {
		prefix := line[:idx]
		// Ensure we don't drop runes past the suffix if anything follows, though jj puts it at EOL.
		return strings.TrimRight(prefix, " "), true
	}
	return line, false
}

func parseConnectorLine(runes []rune, hasElidedNote bool, prevActive []int) (edges []Edge, nextActive []int, maxLane int) {
	prevSet := make(map[int]bool, len(prevActive))
	for _, l := range prevActive {
		prevSet[l] = true
	}

	nextSet := make(map[int]bool)
	emit := func(from, to int, kind EdgeKind) {
		edges = append(edges, Edge{FromLane: from, ToLane: to, Kind: kind})
		if from > maxLane {
			maxLane = from
		}
		if to > maxLane {
			maxLane = to
		}
		if kind != EdgeElidedStub {
			nextSet[to] = true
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
	for col := 0; col < len(runes); col += 2 {
		if !startsHorizontalComponent(runes, col) {
			continue
		}

		var upLanes []int
		var downLanes []int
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
					if prevSet[lane] && !connectsUp(r) && connectsDown(r) {
						emit(lane, lane, EdgeSolid)
					}
				}
			}
			if !continuesHorizontalRight(runes, c) {
				break
			}
		}

		upLanes = dedupeSortedInts(upLanes)
		downLanes = dedupeSortedInts(downLanes)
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

	// Deduplicate and sort edges deterministically.
	edges = dedupeSortedEdges(edges)
	for l := range nextSet {
		nextActive = append(nextActive, l)
	}
	slices.Sort(nextActive)
	return edges, nextActive, maxLane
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

func mergeSortedUnique(a, b []int) []int {
	out := make([]int, 0, len(a)+len(b))
	out = append(out, a...)
	out = append(out, b...)
	return dedupeSortedInts(out)
}

func dedupeSortedInts(in []int) []int {
	if len(in) == 0 {
		return nil
	}
	slices.Sort(in)
	out := make([]int, 0, len(in))
	for _, v := range in {
		if len(out) == 0 || out[len(out)-1] != v {
			out = append(out, v)
		}
	}
	return out
}

func dedupeSortedEdges(in []Edge) []Edge {
	if len(in) == 0 {
		return nil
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
	out := make([]Edge, 0, len(in))
	for _, e := range in {
		if len(out) == 0 || out[len(out)-1] != e {
			out = append(out, e)
		}
	}
	return out
}

// RuneCount is a small helper kept package-local if callers want rune width checks;
// export not needed outside graph unless used by callers.
var _ = utf8.RuneCountInString
