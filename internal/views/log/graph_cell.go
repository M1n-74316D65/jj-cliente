package logview

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/graph"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
)

const (
	laneStridePx float32 = 16
	lanePadX     float32 = 10
)

// CellWidth returns the fixed graph gutter width in DIPs for maxLanes.
func CellWidth(maxLanes int) float32 {
	if maxLanes < 1 {
		maxLanes = 1
	}
	return lanePadX*2 + float32(maxLanes-1)*laneStridePx + 12
}

// GraphCell renders one row's structured lanes, curved transitions, and node glyph
// using ui.Painter and ui.Path. When showRaw is true, Jujutsu's raw Unicode graph
// text is rendered next to the painted gutter for inspection.
func GraphCell(rl graph.RowLayout, maxLanes int, showRaw bool) {
	if maxLanes < 1 && rl.Lanes == 0 && len(rl.TopLanes) == 0 && len(rl.Steps) == 0 && rl.RawGraph == "" {
		return
	}

	w := CellWidth(maxLanes)
	ui.Row().Style(s.Height(s.Fill), s.Align(s.Stretch), s.Gap(4), s.NoShrink(true)).Children(func() {
		ui.Box().Style(s.Width(w), s.Height(s.Fill), s.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
			paintGraphRow(p, r, rl)
		})
		if showRaw && rl.RawGraph != "" {
			ui.Text(rl.RawGraph).Style(theme.MonoSmall, theme.Muted, s.NoShrink(true), s.AlignSelf(s.Center))
		}
	})
}

func paintGraphRow(p *ui.Painter, r ui.Rect, rl graph.RowLayout) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	t := p.Theme()
	laneX := func(lane int) float32 {
		return r.X + lanePadX + float32(lane)*laneStridePx
	}

	nodeY := r.Y + r.H*0.42
	if nodeY < r.Y+10 {
		nodeY = r.Y + r.H*0.5
	}

	// 1. Incoming vertical segments from top of cell down to nodeY.
	for _, lane := range rl.TopLanes {
		x := laneX(lane)
		col := t.Resolve(theme.LaneColor(lane))
		path := (&ui.Path{}).Cap(ui.RoundCap)
		path.MoveTo(x, r.Y).LineTo(x, nodeY)
		p.StrokePath(path, 2, col)
	}

	// 2. Outgoing transition steps from nodeY down to bottom of cell.
	nSteps := len(rl.Steps)
	if nSteps > 0 {
		totalH := (r.Y + r.H) - nodeY
		bandH := totalH / float32(nSteps)
		for stepIdx, step := range rl.Steps {
			y0 := nodeY + float32(stepIdx)*bandH
			y1 := nodeY + float32(stepIdx+1)*bandH
			if stepIdx == nSteps-1 {
				y1 = r.Y + r.H
			}
			for _, edge := range step {
				x0 := laneX(edge.FromLane)
				x1 := laneX(edge.ToLane)
				colorLane := edge.FromLane
				if edge.FromLane != edge.ToLane && edge.ToLane > edge.FromLane {
					colorLane = edge.ToLane
				}
				col := t.Resolve(theme.LaneColor(colorLane))

				path := (&ui.Path{}).Cap(ui.RoundCap)
				switch edge.Kind {
				case graph.EdgeElided:
					path.Dash(0, 3, 3)
					path.MoveTo(x0, y0).LineTo(x1, y1)
				case graph.EdgeElidedStub:
					stubY := y0 + (y1-y0)*0.65
					path.Dash(0, 3, 3)
					path.MoveTo(x0, y0).LineTo(x0, stubY)
				default:
					if edge.FromLane == edge.ToLane {
						path.MoveTo(x0, y0).LineTo(x1, y1)
					} else {
						midY := (y0 + y1) * 0.5
						path.MoveTo(x0, y0).CubeTo(x0, midY, x1, midY, x1, y1)
					}
				}
				p.StrokePath(path, 2, col)
			}
		}
	}

	// 3. Draw node glyph above rails.
	cx := laneX(rl.NodeLane)
	cy := nodeY
	baseCol := t.Resolve(theme.LaneColor(rl.NodeLane))
	bgCol := t.Resolve(s.Palette.Background)

	switch rl.NodeKind {
	case graph.NodeWorkingCopy:
		accent := t.Resolve(s.Palette.Accent)
		outer := (&ui.Path{}).Circle(cx, cy, 5.5)
		p.FillPath(outer, bgCol)
		p.StrokePath(outer, 2.2, accent)
		inner := (&ui.Path{}).Circle(cx, cy, 2.5)
		p.FillPath(inner, accent)
	case graph.NodeRoot, graph.NodeImmutable:
		d := float32(4.5)
		diamond := (&ui.Path{}).MoveTo(cx, cy-d).LineTo(cx+d, cy).LineTo(cx, cy+d).LineTo(cx-d, cy).Close()
		if rl.NodeKind == graph.NodeRoot {
			p.FillPath(diamond, baseCol)
		} else {
			p.FillPath(diamond, bgCol)
			p.StrokePath(diamond, 2, baseCol)
		}
	case graph.NodeConflictOrigin:
		danger := t.Resolve(s.Palette.Danger)
		cPath := (&ui.Path{}).Circle(cx, cy, 5)
		p.FillPath(cPath, danger)
		xPath := (&ui.Path{}).Cap(ui.RoundCap)
		xPath.MoveTo(cx-2.3, cy-2.3).LineTo(cx+2.3, cy+2.3)
		xPath.MoveTo(cx+2.3, cy-2.3).LineTo(cx-2.3, cy+2.3)
		p.StrokePath(xPath, 1.5, bgCol)
	case graph.NodeConflictInherited:
		warn := t.Resolve(s.Palette.Warning)
		cPath := (&ui.Path{}).Circle(cx, cy, 4.8)
		p.FillPath(cPath, bgCol)
		p.StrokePath(cPath, 2, warn)
	case graph.NodeHidden:
		muted := t.Resolve(s.Palette.TextMuted)
		cPath := (&ui.Path{}).Circle(cx, cy, 4)
		p.FillPath(cPath, muted)
	default:
		cPath := (&ui.Path{}).Circle(cx, cy, 4.2)
		p.FillPath(cPath, bgCol)
		p.StrokePath(cPath, 2, baseCol)
	}
}

// AccessibleGraphSummary summarizes graph lane and node state for RowLabel.
func AccessibleGraphSummary(rl graph.RowLayout) string {
	return fmt.Sprintf("lane %d", rl.NodeLane)
}
