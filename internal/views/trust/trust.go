// Package trust renders the repository security gate modal displayed before
// running jj in a workspace with local or repo-scoped overrides.
package trust

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
)

// State holds reactive state and callbacks for the Trust Repository modal.
type State struct {
	Open     *ui.Signal[bool]
	Report   *ui.Signal[jj.TrustReport]
	OnTrust  func(jj.TrustReport)
	OnCancel func()
}

// NewState initializes closed trust modal state.
func NewState(onTrust func(jj.TrustReport), onCancel func()) *State {
	return &State{
		Open:     ui.NewSignal(false),
		Report:   ui.NewSignalFunc(jj.TrustReport{}, nil),
		OnTrust:  onTrust,
		OnCancel: onCancel,
	}
}

// Modal mounts the "Trust repository?" ui.Dialog bound to st.
func Modal(st *State) {
	ui.Dialog(st.Open, func(panel ui.Element) {
		panel.Style(s.Width(560), s.MaxWidth(s.Percent(92)), s.Padding(20), s.Gap(12))

		ui.DynamicOn(i18n.Locale.Get, func(string) {
			ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
				ui.Text(i18n.TPeek("trust_title")).Style(s.FontSize(18), s.FontWeight(s.Bold))
				ui.Text(i18n.TPeek("trust_desc")).
					Style(theme.Muted)

				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(i18n.TPeek("trust_workspaceLabel")).Style(s.FontWeight(s.Semibold), s.FontSize(12))
					ui.Text(func() string {
						return st.Report.Get().CanonicalRoot
					}).Style(theme.MonoSmall)
				})

				ui.Column().Style(
					s.MaxHeight(240),
					s.Overflow(s.Scroll),
					s.Gap(6),
					s.Padding(8),
					s.Background(s.Palette.Background),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
					s.Radius(6),
				).Children(func() {
					ui.Dynamic(func() {
						rep := st.Report.Get()
						if len(rep.Findings) == 0 {
							ui.Text(i18n.TPeek("trust_noOverrides")).Style(theme.MutedSmall)
							return
						}
						for _, f := range rep.Findings {
							ui.Column().Style(s.Gap(2), s.Padding(6), s.Background(s.Palette.Surface), s.Radius(4)).Children(func() {
								ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
									ui.Text(f.Key).Style(theme.MonoSmall, s.FontWeight(s.Bold))
									ui.Text(f.Source).Style(theme.MutedSmall)
								})
								ui.Text(f.Value).Style(theme.MonoSmall, s.TextColor(s.Palette.Warning))
							})
						}
					})
				})

				ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Width(s.Fill), s.PaddingTop(4)).Children(func() {
					ui.Button(i18n.TPeek("common_cancel")).OnClick(func() {
						st.Open.Set(false)
						if st.OnCancel != nil {
							st.OnCancel()
						}
					})
					ui.Button(i18n.TPeek("trust_accept")).Style(
						s.Background(s.Palette.Accent),
						s.TextColor(s.Palette.AccentText),
					).OnClick(func() {
						rep := st.Report.Peek()
						st.Open.Set(false)
						if st.OnTrust != nil {
							st.OnTrust(rep)
						}
					})
				})
			})
		})
	})
}
