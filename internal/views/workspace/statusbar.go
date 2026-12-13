package workspace

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/icons"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
	"github.com/M1n-74316D65/jj-cliente/internal/views/oplog"
)

var (
	statusItemBtnStyle = s.Of(
		s.Padding(1, 6),
		s.Radius(theme.RadiusSM),
		s.Gap(4),
		s.Align(s.Center),
		s.TextColor(theme.TextMuted),
		s.Hover(s.Background(theme.SurfaceHoverBG), s.TextColor(theme.TextPrimary)),
		s.Pressed(s.Background(theme.SurfacePressedBG)),
		theme.FocusRing,
	)

	statusDotStyle = s.Of(
		s.TextColor(theme.StrongBorder),
		s.FontSize(theme.TextXS),
	)
)

type wcSummary struct {
	found      bool
	changeID   string
	empty      bool
	conflicted bool
}

func summarizeStatusRows(rows []jj.LogRow) (wc wcSummary, conflictCount int) {
	for _, r := range rows {
		if r.Conflict {
			conflictCount++
		}
		if r.WC && !wc.found {
			short := r.ChangeShort.Prefix + r.ChangeShort.Rest
			if short == "" {
				short = r.ChangeID
				if len(short) > 8 {
					short = short[:8]
				}
			}
			wc = wcSummary{
				found:      true,
				changeID:   short,
				empty:      r.Empty,
				conflicted: r.Conflict,
			}
		}
	}
	return wc, conflictCount
}

func (m *Model) renderStatusBar() {
	ui.Row().
		Role(ui.RoleStatus).
		Label(func() string { return i18n.T("workspace_statusBarLabel") }).
		Style(theme.ChromeStatusBar, s.Width(s.Fill), s.Justify(s.SpaceBetween)).
		Children(func() {
			// Left cluster: working copy @ jump, revision count + revset, conflict jump.
			ui.Row().Style(s.Gap(theme.Space2), s.Align(s.Center)).Children(func() {
				// Working copy @ indicator (clickable jump-to-@).
				ui.Show(func() bool {
					wc, _ := summarizeStatusRows(m.RawRows.Get())
					return wc.found
				}, func() {
					ui.ButtonBase().
						Label(func() string { return i18n.T("workspace_statusJumpWC") }).
						Tooltip(func() string { return i18n.T("workspace_statusJumpWC") }).
						Style(statusItemBtnStyle).
						OnClick(func() {
							m.JumpToWorkingCopy()
						}).
						Children(func() {
							icons.XS(icons.GitCommit).Style(s.TextColor(theme.AccentLink))
							ui.Text(func() string {
								wc, _ := summarizeStatusRows(m.RawRows.Get())
								return "@ " + wc.changeID
							}).Style(theme.MonoXS, s.FontWeight(s.Semibold), s.TextColor(theme.TextPrimary))
							ui.Show(func() bool {
								wc, _ := summarizeStatusRows(m.RawRows.Get())
								return wc.empty
							}, func() {
								ui.Text(func() string { return "(" + i18n.T("workspace_statusEmptyWC") + ")" }).
									Style(s.FontSize(theme.TextXS), s.TextColor(theme.TextMuted))
							})
						})
					ui.Text("·").Style(statusDotStyle)
				})

				// Loaded revision count + active revset filter.
				ui.Row().Style(s.Gap(theme.Space1), s.Align(s.Center)).Children(func() {
					ui.Text(func() string {
						n := len(m.RawRows.Get())
						if m.HasMore && n >= m.LogLimit.Get() && n > 0 {
							return i18n.Tf("workspace_statusRevisionsMore", map[string]any{"count": n})
						}
						return i18n.Tf("workspace_statusRevisions", map[string]any{"count": n})
					}).Style(theme.Caption, theme.Tabular)
					ui.Text("·").Style(statusDotStyle)
					ui.Text(m.ActiveRevset).Style(theme.MonoXS, s.TextColor(theme.TextMuted), s.MaxWidth(220), s.Ellipsis("…"))
				})

				// Conflict counter chip (clickable jump to next conflicted commit).
				ui.Show(func() bool {
					_, conflicts := summarizeStatusRows(m.RawRows.Get())
					return conflicts > 0
				}, func() {
					ui.ButtonBase().
						Label(func() string { return i18n.T("workspace_statusJumpConflict") }).
						Tooltip(func() string { return i18n.T("workspace_statusJumpConflict") }).
						Style(
							theme.Pill(theme.BadgeConflictBG, theme.BadgeConflictText),
							s.Gap(4),
							s.Align(s.Center),
							theme.FocusRing,
						).
						OnClick(func() {
							m.JumpToConflict(1)
						}).
						Children(func() {
							icons.XS(icons.AlertTriangle)
							ui.Text(func() string {
								_, count := summarizeStatusRows(m.RawRows.Get())
								if count == 1 {
									return i18n.T("workspace_statusConflictSingle")
								}
								return i18n.Tf("workspace_statusConflicts", map[string]any{"count": count})
							}).Style(s.FontSize(theme.TextXS), s.FontWeight(s.Semibold), theme.Tabular)
						})
				})
			})

			// Right cluster: loading activity, watch warning badge, active op / --at-op toggle.
			ui.Row().Style(s.Gap(theme.Space2), s.Align(s.Center)).Children(func() {
				ui.Show(func() bool { return m.LoadingLog.Get() || m.LoadingRev.Get() }, func() {
					ui.Spinner().Style(s.FontSize(theme.TextXS), s.TextColor(theme.TextMuted))
				})

				ui.Show(func() bool { return m.WatchWarning.Get() != "" }, func() {
					ui.Row().Style(
						theme.Pill(theme.WarnBannerBG, theme.WarnBannerText),
						s.Gap(4),
						s.Align(s.Center),
					).Children(func() {
						icons.XS(icons.AlertTriangle)
						ui.Text(func() string { return i18n.T("workspace_statusWatchDegraded") }).
							Style(s.FontSize(theme.TextXS), s.FontWeight(s.Semibold))
					})
				})

				// Time-travel --at-op chip takes precedence over normal head op ID.
				ui.Show(func() bool { return m.AtOpID.Get() != "" }, func() {
					ui.ButtonBase().
						Label(func() string { return i18n.T("workspace_statusOpTooltip") }).
						Tooltip(func() string { return i18n.T("workspace_statusOpTooltip") }).
						Style(
							theme.Pill(theme.WarnBannerBG, theme.WarnBannerText),
							s.Gap(4),
							s.Align(s.Center),
							theme.FocusRing,
						).
						OnClick(func() {
							m.ToggleOpLog()
						}).
						Children(func() {
							icons.XS(icons.History)
							ui.Text(func() string {
								return i18n.Tf("workspace_statusAtOpLabel", map[string]any{"opId": oplog.ShortOpID(m.AtOpID.Get())})
							}).Style(theme.MonoXS, s.FontWeight(s.Semibold))
						})
				})

				ui.Show(func() bool {
					return m.AtOpID.Get() == "" && m.HeadOpID != nil && m.HeadOpID.Get() != ""
				}, func() {
					ui.ButtonBase().
						Label(func() string { return i18n.T("workspace_statusOpTooltip") }).
						Tooltip(func() string { return i18n.T("workspace_statusOpTooltip") }).
						Style(statusItemBtnStyle).
						OnClick(func() {
							m.ToggleOpLog()
						}).
						Children(func() {
							icons.XS(icons.History)
							ui.Text(func() string {
								return i18n.Tf("workspace_statusOpLabel", map[string]any{"opId": oplog.ShortOpID(m.HeadOpID.Get())})
							}).Style(theme.MonoXS)
						})
				})
			})
		})
}
