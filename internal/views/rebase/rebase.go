// Package rebase renders the modal dialog for `jj rebase`, supporting
// -r/-s/-b source modes, -o/-A/-B destination modes, --skip-emptied, candidate
// chips, newest-first ordering guidance, and live affected-revision counts.
package rebase

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
)

// DestKind constants map DestKindIdx segments to jj destination flags.
const (
	DestOnto   = 0
	DestAfter  = 1
	DestBefore = 2
)

// Candidate represents a quick-pick destination revision shown as a chip.
type Candidate struct {
	CommitID string
	ShortID  string
	Subject  string
}

// State holds reactive state and callbacks for the Rebase modal dialog.
type State struct {
	Open           *ui.Signal[bool]
	Sources        *ui.Signal[[]string]
	ModeIdx        *ui.Signal[int]
	DestKindIdx    *ui.Signal[int]
	DestRev        *ui.Signal[string]
	SkipEmptied    *ui.Signal[bool]
	PreviewCount   *ui.Signal[int]
	PreviewLoading *ui.Signal[bool]
	PreviewErr     *ui.Signal[string]
	Candidates     *ui.Signal[[]Candidate]

	OnRequestPreview func(mode jj.RebaseMode, sources []string)
	OnConfirm        func(mode jj.RebaseMode, sources []string, destKind int, destRev string, skipEmptied bool)
}

// NewState initializes reactive signals for the Rebase dialog.
func NewState() *State {
	return &State{
		Open:           ui.NewSignal(false),
		Sources:        ui.NewSignalFunc([]string(nil), nil),
		ModeIdx:        ui.NewSignal(0),
		DestKindIdx:    ui.NewSignal(DestOnto),
		DestRev:        ui.NewSignal(""),
		SkipEmptied:    ui.NewSignal(false),
		PreviewCount:   ui.NewSignal(0),
		PreviewLoading: ui.NewSignal(false),
		PreviewErr:     ui.NewSignal(""),
		Candidates:     ui.NewSignalFunc([]Candidate(nil), nil),
	}
}

// ModeFromIdx maps the ModeIdx segment index to a jj.RebaseMode flag.
func ModeFromIdx(idx int) jj.RebaseMode {
	switch idx {
	case 1:
		return jj.RebaseSource
	case 2:
		return jj.RebaseBranch
	default:
		return jj.RebaseRevision
	}
}

// ResetForOpen initializes the rebase modal for sources and candidate destinations.
func (st *State) ResetForOpen(sources []string, candidates []Candidate, defaultDest string) {
	if st == nil {
		return
	}
	cp := append([]string(nil), sources...)
	st.Sources.Set(cp)
	st.ModeIdx.Set(0)
	st.DestKindIdx.Set(DestOnto)
	st.DestRev.Set(defaultDest)
	st.SkipEmptied.Set(false)
	st.PreviewCount.Set(len(cp))
	st.PreviewLoading.Set(false)
	st.PreviewErr.Set("")
	st.Candidates.Set(append([]Candidate(nil), candidates...))
	st.Open.Set(true)
}

func (st *State) confirm() {
	if st == nil {
		return
	}
	dest := strings.TrimSpace(st.DestRev.Peek())
	sources := st.Sources.Peek()
	if dest == "" || len(sources) == 0 {
		return
	}
	mode := ModeFromIdx(st.ModeIdx.Peek())
	destKind := st.DestKindIdx.Peek()
	skipEmptied := st.SkipEmptied.Peek()
	st.Open.Set(false)
	if st.OnConfirm != nil {
		st.OnConfirm(mode, sources, destKind, dest, skipEmptied)
	}
}

// View renders the rebase modal inside ui.Dialog.
func View(st *State) {
	if st == nil {
		return
	}

	ui.Watch(st.ModeIdx.Get, func(idx, _ int) {
		if !st.Open.Peek() || st.OnRequestPreview == nil {
			return
		}
		sources := st.Sources.Peek()
		if len(sources) == 0 {
			return
		}
		st.OnRequestPreview(ModeFromIdx(idx), sources)
	})

	ui.Dialog(st.Open, func(panel ui.Element) {
		panel.Style(
			s.Width(560),
			s.MaxWidth(640),
			s.Padding(16),
			s.Gap(12),
			s.Background(s.Palette.Surface),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.BorderStrong),
			s.Radius(10),
		)

		ui.DynamicOn(i18n.Locale.Get, func(string) {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text(i18n.TPeek("rebase_title")).Style(s.FontSize(16), s.FontWeight(s.Bold))
					ui.Text(func() string {
						return i18n.Tf("rebase_selectedCount", map[string]any{"count": len(st.Sources.Get())})
					}).Style(theme.MutedSmall)
				})
				ui.Button(i18n.TPeek("common_close")).Style(s.Padding(4, 10)).OnClick(func() {
					st.Open.Set(false)
				})
			})

			ui.Text(i18n.TPeek("rebase_orderHint")).
				Style(theme.MutedSmall)

			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				ui.Text(i18n.TPeek("rebase_sourceScope")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
				ui.Segmented(st.ModeIdx, i18n.TPeek("rebase_modeRevision"), i18n.TPeek("rebase_modeSource"), i18n.TPeek("rebase_modeBranch")).
					FillEqually().
					Label("Rebase mode")
			})

			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				ui.Text(i18n.TPeek("rebase_placement")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
				ui.Segmented(st.DestKindIdx, i18n.TPeek("rebase_destOnto"), i18n.TPeek("rebase_destAfter"), i18n.TPeek("rebase_destBefore")).
					FillEqually().
					Label("Destination placement")
			})

			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				ui.Text(i18n.TPeek("rebase_destLabel")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
				ui.TextInput(st.DestRev).
					Placeholder(i18n.TPeek("rebase_destPlaceholder")).
					OnSubmit(st.confirm).
					Label("Rebase destination").
					Style(s.Width(s.Fill))

				ui.Dynamic(func() {
					cands := st.Candidates.Get()
					ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Wrap(true)).Children(func() {
						for _, cand := range cands {
							c := cand
							btnLabel := c.ShortID
							if c.Subject != "" {
								subj := c.Subject
								if len(subj) > 22 {
									subj = subj[:22] + "…"
								}
								btnLabel += " · " + subj
							}
							ui.Button(btnLabel).
								Label("Pick destination "+c.ShortID).
								Style(s.Padding(2, 6), s.FontSize(11), s.Background(s.Palette.Background)).
								OnClick(func() {
									st.DestRev.Set(c.CommitID)
								})
						}
					})
				})
			})

			ui.Checkbox(st.SkipEmptied, i18n.TPeek("rebase_skipEmptied"))

			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(8, 10),
				s.Background(s.Palette.Background),
				s.BorderWidth(1),
				s.BorderColor(s.Palette.Border),
				s.Radius(6),
				s.Align(s.Center),
			).Children(func() {
				ui.Text(func() string {
					if errMsg := st.PreviewErr.Get(); errMsg != "" {
						return i18n.Tf("rebase_previewErr", map[string]any{"err": errMsg})
					}
					if st.PreviewLoading.Get() {
						return i18n.T("rebase_calculating")
					}
					return i18n.Tf("rebase_willMove", map[string]any{"count": st.PreviewCount.Get()})
				}).Style(s.FontSize(12), s.When(func() bool { return st.PreviewErr.Get() != "" }, s.TextColor(s.Palette.Danger)))
			})

			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				ui.Button(i18n.TPeek("common_cancel")).Style(s.Padding(4, 12)).OnClick(func() {
					st.Open.Set(false)
				})
				ui.Button(i18n.TPeek("rebase_confirm")).Style(
					s.Padding(4, 14),
					s.Background(s.Palette.Accent),
					s.TextColor(s.Palette.AccentText),
					s.Radius(5),
				).Disabled(func() bool {
					return strings.TrimSpace(st.DestRev.Get()) == "" || len(st.Sources.Get()) == 0
				}).OnClick(st.confirm)
			})
		})
	})
}
