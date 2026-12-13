// Package guide renders an interactive "Coming from Git? Quick jj Guide"
// modal dialog with core mental-model comparisons, a live-searchable Git → jj
// command cheat sheet, everyday workflow recipes, and a beginner-hints toggle.
package guide

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/icons"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
)

// CheatRow describes one Git-to-jj mapping in the searchable cheat sheet.
type CheatRow struct {
	GitKey   string
	JJKey    string
	UIKey    string
	Keywords string
}

// CheatSheetRows returns the built-in Git → jj cheat sheet entries in learning order.
func CheatSheetRows() []CheatRow {
	return []CheatRow{
		{GitKey: "guide_cs_status_git", JJKey: "guide_cs_status_jj", UIKey: "guide_cs_status_ui", Keywords: "status add stage staging index working copy snapshot"},
		{GitKey: "guide_cs_commit_git", JJKey: "guide_cs_commit_jj", UIKey: "guide_cs_commit_ui", Keywords: "commit save message finalize"},
		{GitKey: "guide_cs_amend_git", JJKey: "guide_cs_amend_jj", UIKey: "guide_cs_amend_ui", Keywords: "amend describe message reword edit"},
		{GitKey: "guide_cs_new_git", JJKey: "guide_cs_new_jj", UIKey: "guide_cs_new_ui", Keywords: "checkout -b switch -c branch new change"},
		{GitKey: "guide_cs_checkout_git", JJKey: "guide_cs_checkout_jj", UIKey: "guide_cs_checkout_ui", Keywords: "checkout switch edit head"},
		{GitKey: "guide_cs_branch_git", JJKey: "guide_cs_branch_jj", UIKey: "guide_cs_branch_ui", Keywords: "branch bookmark tag ref pr"},
		{GitKey: "guide_cs_stash_git", JJKey: "guide_cs_stash_jj", UIKey: "guide_cs_stash_ui", Keywords: "stash wip pause switch task"},
		{GitKey: "guide_cs_rebase_git", JJKey: "guide_cs_rebase_jj", UIKey: "guide_cs_rebase_ui", Keywords: "rebase move replay drag"},
		{GitKey: "guide_cs_reset_git", JJKey: "guide_cs_reset_jj", UIKey: "guide_cs_reset_ui", Keywords: "reset hard discard revert abandon restore delete"},
		{GitKey: "guide_cs_cherry_git", JJKey: "guide_cs_cherry_jj", UIKey: "guide_cs_cherry_ui", Keywords: "cherry-pick cherrypick copy duplicate"},
		{GitKey: "guide_cs_pull_git", JJKey: "guide_cs_pull_jj", UIKey: "guide_cs_pull_ui", Keywords: "pull fetch sync remote origin update"},
		{GitKey: "guide_cs_push_git", JJKey: "guide_cs_push_jj", UIKey: "guide_cs_push_ui", Keywords: "push publish remote origin pr"},
		{GitKey: "guide_cs_reflog_git", JJKey: "guide_cs_reflog_jj", UIKey: "guide_cs_reflog_ui", Keywords: "reflog undo redo op log history recover restore"},
		{GitKey: "guide_cs_blame_git", JJKey: "guide_cs_blame_jj", UIKey: "guide_cs_blame_ui", Keywords: "blame annotate author line history"},
		{GitKey: "guide_cs_diff_git", JJKey: "guide_cs_diff_jj", UIKey: "guide_cs_diff_ui", Keywords: "diff compare range"},
	}
}

// State holds reactive state for the interactive Git → jj Quick Guide dialog.
type State struct {
	Open          *ui.Signal[bool]
	Tab           *ui.Signal[int] // 0=Concepts, 1=Cheat Sheet, 2=Workflows
	Query         *ui.Signal[string]
	BeginnerHints *ui.Signal[bool]
	OnToggleHints func(enabled bool)
}

// NewState constructs a Guide dialog state optionally sharing beginnerHints.
func NewState(beginnerHints *ui.Signal[bool], onToggleHints func(enabled bool)) *State {
	if beginnerHints == nil {
		beginnerHints = ui.NewSignal(true)
	}
	return &State{
		Open:          ui.NewSignal(false),
		Tab:           ui.NewSignal(0),
		Query:         ui.NewSignal(""),
		BeginnerHints: beginnerHints,
		OnToggleHints: onToggleHints,
	}
}

// Show opens the guide dialog on tab (0=Concepts, 1=Cheat Sheet, 2=Workflows).
func (st *State) Show(tab int) {
	if st == nil {
		return
	}
	if tab < 0 || tab > 2 {
		tab = 0
	}
	st.Tab.Set(tab)
	st.Open.Set(true)
}

// Close closes the guide dialog.
func (st *State) Close() {
	if st == nil {
		return
	}
	st.Open.Set(false)
}

// FilterRows returns cheat sheet rows matching query across Git command, jj
// equivalent, UI instructions, and English search keywords.
func FilterRows(query string) []CheatRow {
	rows := CheatSheetRows()
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return rows
	}
	tokens := strings.Fields(q)
	out := make([]CheatRow, 0, len(rows))
	for _, r := range rows {
		haystack := strings.ToLower(strings.Join([]string{
			i18n.TPeek(r.GitKey),
			i18n.TPeek(r.JJKey),
			i18n.TPeek(r.UIKey),
			r.Keywords,
		}, " "))
		matched := true
		for _, tok := range tokens {
			if !strings.Contains(haystack, tok) {
				matched = false
				break
			}
		}
		if matched {
			out = append(out, r)
		}
	}
	return out
}

// View mounts the interactive Git → jj Quick Guide dialog.
func View(st *State) {
	if st == nil {
		return
	}

	if st.OnToggleHints != nil {
		ui.Watch(st.BeginnerHints.Get, func(val, prev bool) {
			if val != prev {
				st.OnToggleHints(val)
			}
		})
	}

	ui.Dialog(st.Open, func(panel ui.Element) {
		panel.Style(
			s.Width(720),
			s.MaxWidth(s.Percent(94)),
			s.MaxHeight(600),
			s.Padding(0),
			s.Background(theme.CanvasBG),
			s.BorderWidth(1),
			s.BorderColor(theme.StrongBorder),
			s.Radius(theme.RadiusXL),
			s.Overflow(s.Clip),
		)

		ui.DynamicOn(i18n.Locale.Get, func(string) {
			ui.Column().Style(s.Width(s.Fill), s.MaxHeight(600)).Children(func() {
				// Modal header.
				ui.Row().Style(
					s.Width(s.Fill),
					s.Padding(theme.Space4, theme.Space5),
					s.Justify(s.SpaceBetween),
					s.Align(s.Center),
					s.Gap(theme.Space3),
					s.Background(theme.SurfaceBG),
					s.BorderWidth(0, 0, 1, 0),
					s.BorderColor(theme.HairlineBorder),
				).Children(func() {
					ui.Row().Style(s.Gap(theme.Space3), s.Align(s.Center), s.Grow(1), s.MinWidth(0)).Children(func() {
						ui.Row().Style(
							s.Width(32),
							s.Height(32),
							s.Radius(theme.RadiusMD),
							s.Align(s.Center),
							s.Justify(s.Center),
							s.Background(theme.RowSelectedBG),
							s.BorderWidth(1),
							s.BorderColor(theme.RowSelectedBorder),
							s.TextColor(theme.AccentLink),
							s.Shrink(0),
						).Children(func() {
							icons.MD(icons.BookOpen)
						})
						ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
							ui.Text(i18n.TPeek("guide_title")).Role(ui.RoleHeading).Style(theme.HeadingMD, s.TextColor(theme.TextPrimary))
							ui.Text(i18n.TPeek("guide_subtitle")).Style(theme.MutedSmall)
						})
					})
					ui.ButtonBase().
						Label(i18n.TPeek("common_close")).
						Tooltip(i18n.TPeek("common_close")).
						Style(
							s.Width(28),
							s.Height(28),
							s.Radius(theme.RadiusMD),
							s.Align(s.Center),
							s.Justify(s.Center),
							s.TextColor(theme.TextMuted),
							s.Hover(s.Background(theme.SurfaceHoverBG), s.TextColor(theme.TextPrimary)),
							theme.FocusRing,
						).
						OnClick(st.Close).
						Children(func() {
							icons.SM(icons.Close)
						})
				})

				// Segmented navigation bar.
				ui.Row().Style(
					s.Width(s.Fill),
					s.Padding(theme.Space3, theme.Space5),
					s.Align(s.Center),
					s.BorderWidth(0, 0, 1, 0),
					s.BorderColor(theme.HairlineBorder),
				).Children(func() {
					ui.Segmented(
						st.Tab,
						i18n.TPeek("guide_tabConcepts"),
						i18n.TPeek("guide_tabCheatSheet"),
						i18n.TPeek("guide_tabWorkflows"),
					).Label(i18n.TPeek("guide_title")).Style(theme.ContentFit)
				})

				// Scrollable tab content.
				ui.Column().Style(
					s.Grow(1),
					s.Width(s.Fill),
					s.Overflow(s.Scroll),
					s.Padding(theme.Space4, theme.Space5),
					s.Gap(theme.Space3),
				).Children(func() {
					ui.Show(func() bool { return st.Tab.Get() == 0 }, func() {
						renderConcepts()
					})
					ui.Show(func() bool { return st.Tab.Get() == 1 }, func() {
						renderCheatSheet(st)
					})
					ui.Show(func() bool { return st.Tab.Get() == 2 }, func() {
						renderWorkflows()
					})
				})

				// Footer: inline hints preference toggle + Close button.
				ui.Row().Style(
					s.Width(s.Fill),
					s.Padding(theme.Space3, theme.Space5),
					s.Justify(s.SpaceBetween),
					s.Align(s.Center),
					s.Gap(theme.Space3),
					s.Background(theme.SurfaceBG),
					s.BorderWidth(1, 0, 0, 0),
					s.BorderColor(theme.HairlineBorder),
				).Children(func() {
					ui.Switch(st.BeginnerHints, i18n.TPeek("guide_hintsSwitch")).Style(theme.FocusRing)
					ui.Button(i18n.TPeek("common_close")).
						Style(s.Height(28), s.Padding(0, theme.Space3), s.Radius(theme.RadiusMD)).
						OnClick(st.Close)
				})
			})
		})
	})
}

func renderConcepts() {
	concepts := []struct {
		titleKey string
		bodyKey  string
	}{
		{"guide_concept1Title", "guide_concept1Body"},
		{"guide_concept2Title", "guide_concept2Body"},
		{"guide_concept3Title", "guide_concept3Body"},
		{"guide_concept4Title", "guide_concept4Body"},
		{"guide_concept5Title", "guide_concept5Body"},
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Space3)).Children(func() {
		for _, c := range concepts {
			title := i18n.TPeek(c.titleKey)
			body := i18n.TPeek(c.bodyKey)
			ui.Column().Style(
				s.Width(s.Fill),
				s.Padding(theme.Space3, theme.Space4),
				s.Gap(theme.Space1),
				s.Background(theme.SurfaceBG),
				s.BorderWidth(1),
				s.BorderColor(theme.HairlineBorder),
				s.Radius(theme.RadiusMD),
			).Children(func() {
				ui.Text(title).Style(s.FontSize(theme.TextMD), s.FontWeight(s.Semibold), s.TextColor(theme.TextPrimary))
				ui.Text(body).Style(s.FontSize(theme.TextSM), s.TextColor(theme.TextMuted))
			})
		}
	})
}

func renderCheatSheet(st *State) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Space3)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(theme.Space2), s.Align(s.Center)).Children(func() {
			icons.SM(icons.Search).Style(s.TextColor(theme.TextMuted), s.Shrink(0))
			ui.TextInput(st.Query).
				Placeholder(i18n.TPeek("guide_searchPlaceholder")).
				Label(i18n.TPeek("guide_tabCheatSheet")).
				Style(s.Grow(1), s.Width(s.Fill), theme.FocusRing)
		})

		ui.Column().Style(
			s.Width(s.Fill),
			s.Background(theme.SurfaceBG),
			s.BorderWidth(1),
			s.BorderColor(theme.HairlineBorder),
			s.Radius(theme.RadiusMD),
			s.Overflow(s.Clip),
		).Children(func() {
			// Column header row.
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(theme.Space2, theme.Space3),
				s.Gap(theme.Space3),
				s.Background(theme.ChromeBG),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(theme.HairlineBorder),
			).Children(func() {
				ui.Text(i18n.TPeek("guide_colGit")).Style(theme.SectionHdr, s.Width(175), s.Shrink(0))
				ui.Text(i18n.TPeek("guide_colJJ")).Style(theme.SectionHdr, s.Width(185), s.Shrink(0))
				ui.Text(i18n.TPeek("guide_colUI")).Style(theme.SectionHdr, s.Grow(1), s.MinWidth(0))
			})

			ui.Dynamic(func() {
				rows := FilterRows(st.Query.Get())
				if len(rows) == 0 {
					ui.Column().Style(s.Width(s.Fill), s.Padding(theme.Space5), s.Align(s.Center)).Children(func() {
						ui.Text(i18n.TPeek("guide_searchEmpty")).Style(theme.MutedSmall)
					})
					return
				}
				for i, row := range rows {
					rowStyle := s.Of(
						s.Width(s.Fill),
						s.Padding(theme.Space2, theme.Space3),
						s.Gap(theme.Space3),
						s.Align(s.Center),
						theme.RowHover,
					)
					if i < len(rows)-1 {
						rowStyle = s.Of(rowStyle, s.BorderWidth(0, 0, 1, 0), s.BorderColor(theme.HairlineBorder))
					}
					ui.Row().Style(rowStyle).Children(func() {
						ui.Text(i18n.TPeek(row.GitKey)).Style(theme.MonoXS, s.TextColor(theme.TextPrimary), s.Width(175), s.Shrink(0))
						ui.Text(i18n.TPeek(row.JJKey)).Style(theme.MonoXS, s.TextColor(theme.AccentLink), s.Width(185), s.Shrink(0))
						ui.Text(i18n.TPeek(row.UIKey)).Style(s.FontSize(theme.TextSM), s.TextColor(theme.TextMuted), s.Grow(1), s.MinWidth(0))
					})
				}
			})
		})
	})
}

func renderWorkflows() {
	workflows := []struct {
		titleKey string
		stepsKey string
	}{
		{"guide_wf1Title", "guide_wf1Steps"},
		{"guide_wf2Title", "guide_wf2Steps"},
		{"guide_wf3Title", "guide_wf3Steps"},
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Space3)).Children(func() {
		for _, wf := range workflows {
			title := i18n.TPeek(wf.titleKey)
			steps := i18n.TPeek(wf.stepsKey)
			ui.Column().Style(
				s.Width(s.Fill),
				s.Padding(theme.Space3, theme.Space4),
				s.Gap(theme.Space2),
				s.Background(theme.SurfaceBG),
				s.BorderWidth(1),
				s.BorderColor(theme.HairlineBorder),
				s.Radius(theme.RadiusMD),
			).Children(func() {
				ui.Text(title).Style(s.FontSize(theme.TextMD), s.FontWeight(s.Semibold), s.TextColor(theme.TextPrimary))
				ui.Text(steps).Style(s.FontSize(theme.TextSM), s.TextColor(theme.TextMuted))
			})
		}
	})
}
