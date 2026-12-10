// Package mergeeditor provides the conflict resolution dialog using MyGo's
// retained code editor with per-side background highlights, interactive per-hunk
// action blocks (Take A / Take B / Take C... / Take both / Base / Edit),
// conflict navigation shortcuts, CRLF preservation, and save gating.
package mergeeditor

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/M1n-74316D65/jj-cliente/internal/conflicts"
	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
)

var (
	colorMarkerBG = s.RGBA(120, 128, 148, 0.16)
	colorMarkerTX = s.RGBA(140, 148, 170, 0.22)
	colorBaseBG   = s.RGBA(234, 179, 8, 0.12)
	sideColors    = []s.Color{
		s.RGBA(59, 130, 246, 0.14), // Side A (blue)
		s.RGBA(34, 197, 94, 0.14),  // Side B (green)
		s.RGBA(168, 85, 247, 0.14), // Side C (purple)
		s.RGBA(249, 115, 22, 0.14), // Side D (orange)
		s.RGBA(20, 184, 166, 0.14), // Side E (teal)
		s.RGBA(236, 72, 153, 0.14), // Side F (pink)
	}
)

// State holds reactive state and buffer state for the Merge Editor modal.
type State struct {
	Open            *ui.Signal[bool]
	Title           *ui.Signal[string]
	Subtitle        *ui.Signal[string]
	FileLabel       *ui.Signal[string]
	ErrorMsg        *ui.Signal[string]
	AllowUnresolved *ui.Signal[bool]
	HunkCount       *ui.Signal[int]
	ActiveHunk      *ui.Signal[int]
	Version         *ui.Signal[int]

	Editor      *editor.State
	OutputPath  string
	BasePath    string
	LeftPath    string
	RightPath   string
	OriginalEOL string
	Parsed      conflicts.File
	Hunks       []*conflicts.Hunk

	OnSave   func() error
	OnCancel func()

	resolved    bool
	lastVersion uint64
}

// NewState creates an initialized closed Merge Editor State.
func NewState() *State {
	return &State{
		Open:            ui.NewSignal(false),
		Title:           ui.NewSignal(i18n.TPeek("mergeeditor_title")),
		Subtitle:        ui.NewSignal(""),
		FileLabel:       ui.NewSignal(""),
		ErrorMsg:        ui.NewSignal(""),
		AllowUnresolved: ui.NewSignal(false),
		HunkCount:       ui.NewSignal(0),
		ActiveHunk:      ui.NewSignal(0),
		Version:         ui.NewSignal(0),
	}
}

// LoadMerge loads a 4-path `jj resolve --tool jj-cliente` invocation into the
// Merge Editor. If outputPath is empty on disk while side files exist, snapshot
// conflict markers are synthesized cleanly.
func (st *State) LoadMerge(title, subtitle, basePath, leftPath, rightPath, outputPath string) error {
	if st == nil {
		return fmt.Errorf("mergeeditor: nil state")
	}
	raw, err := os.ReadFile(outputPath)
	if err != nil {
		return fmt.Errorf("read merge output %s: %w", outputPath, err)
	}
	if len(raw) == 0 {
		raw = synthesizeFallbackMarkers(basePath, leftPath, rightPath)
	}
	return st.loadContent(title, subtitle, basePath, leftPath, rightPath, outputPath, raw)
}

// LoadConflictFile loads a single conflicted file path (e.g. `jj resolve --tool :editor`)
// into the Merge Editor.
func (st *State) LoadConflictFile(title, subtitle, filePath string) error {
	if st == nil {
		return fmt.Errorf("mergeeditor: nil state")
	}
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return fmt.Errorf("read conflict file %s: %w", filePath, err)
	}
	return st.loadContent(title, subtitle, "", "", "", filePath, raw)
}

func (st *State) loadContent(title, subtitle, basePath, leftPath, rightPath, outputPath string, raw []byte) error {
	if bytes.IndexByte(raw, 0) >= 0 || !utf8.Valid(raw) {
		return fmt.Errorf("cannot open binary or non-UTF-8 conflict file %q in text merge editor", filepath.Base(outputPath))
	}

	eol := "\n"
	if bytes.Contains(raw, []byte("\r\n")) {
		eol = "\r\n"
	}

	buf := editor.NewBuffer(string(raw))
	buf.SetLineEnding(eol)
	ed := &editor.State{
		Buffer: buf,
		Label:  filepath.Base(outputPath),
	}

	st.resolved = false
	st.lastVersion = 0
	st.Editor = ed
	st.BasePath = basePath
	st.LeftPath = leftPath
	st.RightPath = rightPath
	st.OutputPath = outputPath
	st.OriginalEOL = eol

	st.Title.Set(title)
	st.Subtitle.Set(subtitle)
	st.FileLabel.Set(outputPath)
	st.ErrorMsg.Set("")
	st.AllowUnresolved.Set(false)
	st.ActiveHunk.Set(0)

	st.syncConflicts(true)
	if len(st.Hunks) > 0 {
		ed.GoTo(editor.Pos{Line: st.Hunks[0].StartLine, Col: 0})
	}
	st.Version.Set(st.Version.Peek() + 1)
	st.Open.Set(true)
	return nil
}

func synthesizeFallbackMarkers(basePath, leftPath, rightPath string) []byte {
	readOpt := func(p string) []byte {
		if strings.TrimSpace(p) == "" {
			return nil
		}
		b, _ := os.ReadFile(p)
		return b
	}
	baseB := readOpt(basePath)
	leftB := readOpt(leftPath)
	rightB := readOpt(rightPath)
	if len(baseB) == 0 && len(leftB) == 0 && len(rightB) == 0 {
		return nil
	}
	eol := "\n"
	if bytes.Contains(leftB, []byte("\r\n")) || bytes.Contains(rightB, []byte("\r\n")) || bytes.Contains(baseB, []byte("\r\n")) {
		eol = "\r\n"
	}
	norm := func(b []byte) string {
		s := strings.ReplaceAll(string(b), "\r\n", "\n")
		s = strings.TrimSuffix(s, "\n")
		if s != "" && eol == "\r\n" {
			s = strings.ReplaceAll(s, "\n", "\r\n")
		}
		return s
	}
	var out strings.Builder
	out.WriteString("<<<<<<< conflict 1 of 1" + eol)
	out.WriteString("+++++++ left" + eol)
	if l := norm(leftB); l != "" {
		out.WriteString(l + eol)
	}
	if len(baseB) > 0 {
		out.WriteString("------- base" + eol)
		if b := norm(baseB); b != "" {
			out.WriteString(b + eol)
		}
	}
	out.WriteString("+++++++ right" + eol)
	if r := norm(rightB); r != "" {
		out.WriteString(r + eol)
	}
	out.WriteString(">>>>>>> conflict 1 of 1 ends" + eol)
	return []byte(out.String())
}

// SyncConflicts re-parses st.Editor.Buffer when its text version has changed
// and refreshes LineBackgrounds, TextBackgrounds, SetBlocks, and HunkCount.
func (st *State) SyncConflicts() {
	st.syncConflicts(false)
}

func (st *State) syncConflicts(force bool) {
	if st == nil || st.Editor == nil || st.Editor.Buffer == nil {
		return
	}
	curVer := st.Editor.Buffer.Version()
	if !force && curVer == st.lastVersion {
		return
	}
	st.lastVersion = curVer

	var rawBuf bytes.Buffer
	_, _ = st.Editor.Buffer.WriteTo(&rawBuf)
	raw := rawBuf.Bytes()

	parsed, _ := conflicts.Parse(raw)
	st.Parsed = parsed

	var hunks []*conflicts.Hunk
	for _, seg := range parsed.Segments {
		if seg.Hunk != nil {
			hunks = append(hunks, seg.Hunk)
		}
	}
	st.Hunks = hunks
	st.HunkCount.Set(len(hunks))

	if len(hunks) == 0 {
		st.ActiveHunk.Set(0)
	} else if st.ActiveHunk.Peek() >= len(hunks) {
		st.ActiveHunk.Set(len(hunks) - 1)
	}

	text := st.Editor.Buffer.String()
	lineBGs, textBGs := computeDecorations(text, hunks)
	st.Editor.LineBackgrounds = lineBGs
	st.Editor.TextBackgrounds = textBGs
	st.Editor.SetBlocks(nil)
	st.Editor.SetBlocks(st.buildHunkBlocks(hunks))
	st.Editor.Refresh()
}

func computeDecorations(text string, hunks []*conflicts.Hunk) ([]editor.LineBackground, []editor.TextBackground) {
	if len(hunks) == 0 || text == "" {
		return nil, nil
	}
	lines := strings.Split(text, "\n")
	lineStarts := make([]int, len(lines))
	off := 0
	for i, l := range lines {
		lineStarts[i] = off
		off += len(l) + 1
	}

	var lineBGs []editor.LineBackground
	var textBGs []editor.TextBackground

	addLineRange := func(first, last int, c s.Color) {
		if first > last || first < 0 || last >= len(lines) {
			return
		}
		lineBGs = append(lineBGs, editor.LineBackground{
			First: first,
			Last:  last,
			Color: c,
		})
	}
	addMarker := func(line int) {
		addLineRange(line, line, colorMarkerBG)
		if line >= 0 && line < len(lines) && len(lines[line]) > 0 {
			start := lineStarts[line]
			textBGs = append(textBGs, editor.TextBackground{
				Start: start,
				End:   start + len(lines[line]),
				Color: colorMarkerTX,
			})
		}
	}

	for _, h := range hunks {
		if h.StartLine < 0 || h.EndLine > len(lines) || h.StartLine >= h.EndLine {
			continue
		}
		n := h.MarkerLen
		if n < 7 {
			n = 7
		}
		addMarker(h.StartLine)
		addMarker(h.EndLine - 1)

		const (
			secNone = iota
			secBase
			secDiff
			secSnap
			secGitBase
			secGitA
			secGitB
		)
		mode := secNone
		sideIdx := -1
		inDiffSep := false

		for li := h.StartLine + 1; li < h.EndLine-1; li++ {
			c := lines[li]
			switch {
			case isRepeatedMarkerLine(c, '%', n):
				addMarker(li)
				sideIdx++
				mode = secDiff
				inDiffSep = false
			case mode == secDiff && !inDiffSep && isRepeatedMarkerLine(c, '\\', n):
				addMarker(li)
				inDiffSep = true
			case isRepeatedMarkerLine(c, '+', n):
				addMarker(li)
				sideIdx++
				mode = secSnap
			case isRepeatedMarkerLine(c, '-', n) && h.Style != conflicts.StyleDiff:
				addMarker(li)
				mode = secBase
			case isRepeatedMarkerLine(c, '|', n) && h.Style == conflicts.StyleGit:
				addMarker(li)
				mode = secGitBase
			case isRepeatedMarkerLine(c, '=', n) && h.Style == conflicts.StyleGit:
				addMarker(li)
				mode = secGitB
				sideIdx = 1
			default:
				switch {
				case h.Style == conflicts.StyleGit && mode == secNone:
					mode = secGitA
					sideIdx = 0
					addLineRange(li, li, colorForSide(0))
				case mode == secGitA:
					addLineRange(li, li, colorForSide(0))
				case mode == secGitB:
					addLineRange(li, li, colorForSide(1))
				case mode == secBase || mode == secGitBase:
					addLineRange(li, li, colorBaseBG)
				case mode == secSnap:
					addLineRange(li, li, colorForSide(sideIdx))
				case mode == secDiff:
					if strings.HasPrefix(c, "-") {
						addLineRange(li, li, colorBaseBG)
					} else if strings.HasPrefix(c, "+") {
						addLineRange(li, li, colorForSide(sideIdx))
					} else {
						addLineRange(li, li, colorMarkerBG)
					}
				}
			}
		}
	}

	return lineBGs, textBGs
}

func isRepeatedMarkerLine(line string, ch byte, n int) bool {
	if len(line) < n {
		return false
	}
	for i := 0; i < n; i++ {
		if line[i] != ch {
			return false
		}
	}
	return len(line) == n || line[n] == ' '
}

func colorForSide(sideIdx int) s.Color {
	if sideIdx < 0 {
		sideIdx = 0
	}
	return sideColors[sideIdx%len(sideColors)]
}

func sideButtonLabel(sideIdx int) string {
	if sideIdx >= 0 && sideIdx < 26 {
		return i18n.TfPeek("mergeeditor_takeSideAlpha", map[string]any{"side": string(rune('A' + sideIdx))})
	}
	return i18n.TfPeek("mergeeditor_takeSideNum", map[string]any{"num": sideIdx + 1})
}

func (st *State) buildHunkBlocks(hunks []*conflicts.Hunk) []editor.Block {
	if len(hunks) == 0 {
		return nil
	}
	total := len(hunks)
	blocks := make([]editor.Block, 0, total)
	for idx, h := range hunks {
		hIdx := idx
		hunk := h
		blocks = append(blocks, editor.Block{
			Line:        hunk.StartLine,
			Above:       true,
			Interactive: true,
			Height:      30,
			Label:       fmt.Sprintf("Conflict %d of %d actions", hIdx+1, total),
			Content: func(e ui.Element, _ editor.Block) {
				e.Children(func() {
					ui.Row().Style(
						s.Width(s.Fill),
						s.Padding(4, 8),
						s.Gap(6),
						s.Wrap(true),
						s.Align(s.Center),
						s.Background(s.Palette.Surface),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.BorderStrong),
						s.Radius(5),
					).Children(func() {
						ui.Text(i18n.TfPeek("mergeeditor_conflictOf", map[string]any{"index": hIdx + 1, "count": total})).
							Style(theme.MutedSmall, s.FontWeight(s.Semibold))

						for si := range hunk.Sides {
							sideIdx := si
							ui.Button(sideButtonLabel(sideIdx)).
								Style(s.Padding(2, 8), s.FontSize(11)).
								OnClick(func() {
									st.ResolveSide(hIdx, sideIdx)
								})
						}

						bothLabel := i18n.TPeek("mergeeditor_takeBoth")
						if len(hunk.Sides) > 2 {
							bothLabel = i18n.TPeek("mergeeditor_takeAll")
						}
						ui.Button(bothLabel).
							Style(s.Padding(2, 8), s.FontSize(11)).
							OnClick(func() {
								st.ResolveAllSides(hIdx)
							})

						if len(hunk.Base) > 0 || len(hunk.Bases) > 0 {
							ui.Button(i18n.TPeek("mergeeditor_base")).
								Style(s.Padding(2, 8), s.FontSize(11)).
								OnClick(func() {
									st.ResolveBase(hIdx)
								})
						}

						ui.Button(i18n.TPeek("mergeeditor_edit")).
							Style(s.Padding(2, 8), s.FontSize(11)).
							OnClick(func() {
								st.FocusHunk(hIdx)
							})
					})
				})
			},
		})
	}
	return blocks
}

// ResolveSide replaces conflict hunk idx with sideIdx's lines.
func (st *State) ResolveSide(hunkIdx, sideIdx int) {
	if st == nil || hunkIdx < 0 || hunkIdx >= len(st.Hunks) {
		return
	}
	h := st.Hunks[hunkIdx]
	if sideIdx < 0 || sideIdx >= len(h.Sides) {
		return
	}
	lines := append([]string(nil), h.Sides[sideIdx].Lines...)
	if lines == nil {
		lines = []string{}
	}
	st.applyHunkResolution(hunkIdx, lines)
}

// ResolveAllSides replaces conflict hunk idx with all sides concatenated in order.
func (st *State) ResolveAllSides(hunkIdx int) {
	if st == nil || hunkIdx < 0 || hunkIdx >= len(st.Hunks) {
		return
	}
	h := st.Hunks[hunkIdx]
	lines := make([]string, 0)
	for _, side := range h.Sides {
		lines = append(lines, side.Lines...)
	}
	st.applyHunkResolution(hunkIdx, lines)
}

// ResolveBase replaces conflict hunk idx with the conflict's base lines.
func (st *State) ResolveBase(hunkIdx int) {
	if st == nil || hunkIdx < 0 || hunkIdx >= len(st.Hunks) {
		return
	}
	h := st.Hunks[hunkIdx]
	lines := append([]string(nil), h.Base...)
	if lines == nil && len(h.Bases) > 0 {
		lines = append([]string(nil), h.Bases[0]...)
	}
	if lines == nil {
		lines = []string{}
	}
	st.applyHunkResolution(hunkIdx, lines)
}

func (st *State) applyHunkResolution(hunkIdx int, lines []string) {
	if st == nil || st.Editor == nil || st.Editor.Buffer == nil {
		return
	}
	st.syncConflicts(false)
	if hunkIdx < 0 || hunkIdx >= len(st.Hunks) {
		return
	}
	next := st.Parsed.Render(map[int][]string{hunkIdx: lines})
	eol := st.OriginalEOL
	if eol == "" {
		eol = "\n"
	}
	st.Editor.Buffer.Reset(string(next))
	st.Editor.Buffer.SetLineEnding(eol)
	st.syncConflicts(true)
}

// FocusHunk moves the editor caret and viewport to conflict hunk idx.
func (st *State) FocusHunk(hunkIdx int) {
	if st == nil || st.Editor == nil || hunkIdx < 0 || hunkIdx >= len(st.Hunks) {
		return
	}
	st.ActiveHunk.Set(hunkIdx)
	line := st.Hunks[hunkIdx].StartLine
	st.Editor.ScrollTo(line)
	st.Editor.GoTo(editor.Pos{Line: line, Col: 0})
}

// NextConflict jumps to the next conflict hunk after the caret (wrapping around).
func (st *State) NextConflict() {
	if st == nil || st.Editor == nil || len(st.Hunks) == 0 {
		return
	}
	curLine := st.Editor.CursorPos().Line
	for i, h := range st.Hunks {
		if h.StartLine > curLine {
			st.FocusHunk(i)
			return
		}
	}
	st.FocusHunk(0)
}

// PrevConflict jumps to the previous conflict hunk before the caret (wrapping around).
func (st *State) PrevConflict() {
	if st == nil || st.Editor == nil || len(st.Hunks) == 0 {
		return
	}
	curLine := st.Editor.CursorPos().Line
	for i := len(st.Hunks) - 1; i >= 0; i-- {
		if st.Hunks[i].StartLine < curLine {
			st.FocusHunk(i)
			return
		}
	}
	st.FocusHunk(len(st.Hunks) - 1)
}

// Save writes the resolved buffer back to OutputPath (gated on unresolved markers
// unless AllowUnresolved is checked), invokes OnSave, and closes the modal.
func (st *State) Save() {
	if st == nil || st.resolved {
		return
	}
	if st.Editor == nil || st.Editor.Buffer == nil || st.OutputPath == "" {
		st.ErrorMsg.Set(i18n.TPeek("mergeeditor_noBufferErr"))
		return
	}
	st.syncConflicts(false)
	if len(st.Hunks) > 0 && !st.AllowUnresolved.Peek() {
		st.ErrorMsg.Set(i18n.TfPeek("mergeeditor_unresolvedRemain", map[string]any{"count": len(st.Hunks)}))
		return
	}

	var buf bytes.Buffer
	_, _ = st.Editor.Buffer.WriteTo(&buf)
	data := buf.Bytes()
	if st.OriginalEOL == "\r\n" && bytes.Contains(data, []byte("\n")) && !bytes.Contains(data, []byte("\r\n")) {
		data = bytes.ReplaceAll(data, []byte("\n"), []byte("\r\n"))
	}

	if err := os.WriteFile(st.OutputPath, data, 0o644); err != nil {
		st.ErrorMsg.Set(fmt.Sprintf("save resolved file: %v", err))
		return
	}
	st.resolved = true
	cb := st.OnSave
	st.OnSave = nil
	st.OnCancel = nil
	st.Open.Set(false)
	if cb != nil {
		if err := cb(); err != nil {
			st.ErrorMsg.Set(err.Error())
		}
	}
}

// Cancel closes the modal and invokes OnCancel without modifying OutputPath.
func (st *State) Cancel() {
	st.triggerCancel()
}

// Close closes the modal silently and clears callbacks without running OnCancel.
func (st *State) Close() {
	if st == nil {
		return
	}
	st.resolved = true
	st.OnSave = nil
	st.OnCancel = nil
	st.Open.Set(false)
}

func (st *State) triggerCancel() {
	if st == nil || st.resolved {
		return
	}
	st.resolved = true
	cb := st.OnCancel
	st.OnSave = nil
	st.OnCancel = nil
	st.Open.Set(false)
	if cb != nil {
		cb()
	}
}

// View renders the interactive Merge Editor modal dialog.
func View(st *State) {
	if st == nil {
		return
	}

	ui.Watch(st.Open.Get, func(open, prev bool) {
		if prev && !open {
			st.triggerCancel()
		}
	})

	ui.Watch(func() uint64 {
		v := uint64(st.Version.Get()) << 32
		if st.Editor == nil {
			return v
		}
		return v ^ st.Editor.Version()
	}, func(cur, prev uint64) {
		if cur != prev && st.Open.Peek() {
			st.syncConflicts(false)
		}
	})

	ui.Shortcut(ui.Cmd, ui.KeyBracketLeft, func() {
		if st.Open.Peek() {
			st.PrevConflict()
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyBracketRight, func() {
		if st.Open.Peek() {
			st.NextConflict()
		}
	})

	ui.Dialog(st.Open, func(panel ui.Element) {
		panel.Style(
			s.Width(960),
			s.MaxWidth(1140),
			s.Height(680),
			s.Padding(16),
			s.Gap(10),
			s.Background(s.Palette.Surface),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.BorderStrong),
			s.Radius(10),
		)

		// Header row: title + navigation + actions.
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
				ui.Text(st.Title.Get).Style(s.FontSize(16), s.FontWeight(s.Bold))
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(st.FileLabel.Get).Style(theme.MonoSmall)
					ui.Show(func() bool { return st.Subtitle.Get() != "" }, func() {
						ui.Text(st.Subtitle.Get).Style(theme.MutedSmall)
					})
				})
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(func() string {
					n := st.HunkCount.Get()
					if n == 0 {
						return i18n.T("mergeeditor_allResolved")
					}
					idx := st.ActiveHunk.Get()
					if idx < 0 || idx >= n {
						idx = 0
					}
					return i18n.Tf("mergeeditor_unresolvedCount", map[string]any{"index": idx + 1, "count": n})
				}).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.Dynamic(func() s.Attr {
					if st.HunkCount.Get() > 0 {
						return s.Of(s.TextColor(s.Palette.Danger))
					}
					return s.Of(s.TextColor(s.Palette.Success))
				}))

				ui.Button(func() string { return i18n.T("mergeeditor_prevConflict") }).
					Style(s.Padding(4, 10), s.FontSize(12)).
					Disabled(func() bool { return st.HunkCount.Get() == 0 }).
					OnClick(func() {
						st.PrevConflict()
					})
				ui.Button(func() string { return i18n.T("mergeeditor_nextConflict") }).
					Style(s.Padding(4, 10), s.FontSize(12)).
					Disabled(func() bool { return st.HunkCount.Get() == 0 }).
					OnClick(func() {
						st.NextConflict()
					})
			})
		})

		ui.Show(func() bool { return st.ErrorMsg.Get() != "" }, func() {
			ui.Text(st.ErrorMsg.Get).Style(s.TextColor(s.Palette.Danger), s.FontSize(12))
		})

		// Code editor body mounted cleanly on Version changes.
		ui.Column().Style(
			s.Width(s.Fill),
			s.Grow(1),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.Border),
			s.Radius(6),
			s.Background(s.Palette.Background),
			s.Padding(4),
		).Children(func() {
			ui.DynamicOn(func() int {
				return st.Version.Get()
			}, func(_ int) {
				if st.Editor == nil {
					ui.Text(func() string { return i18n.T("mergeeditor_noFile") }).Style(theme.Muted)
					return
				}
				editor.View(st.Editor).Style(s.Width(s.Fill), s.Grow(1))
			})
		})

		// Footer row: unresolved override toggle + Cancel / Save buttons.
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.DynamicOn(i18n.Locale.Get, func(string) {
				ui.Checkbox(st.AllowUnresolved, i18n.TPeek("mergeeditor_allowUnresolved"))
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Button(func() string { return i18n.T("common_cancel") }).Style(s.Padding(5, 12)).OnClick(func() {
					st.Cancel()
				})
				ui.Button(func() string { return i18n.T("common_save") }).Style(
					s.Padding(5, 14),
					s.Background(s.Palette.Accent),
					s.TextColor(s.Palette.AccentText),
				).Disabled(func() bool {
					return st.HunkCount.Get() > 0 && !st.AllowUnresolved.Get()
				}).OnClick(func() {
					st.Save()
				})
			})
		})
	})
}
