// Package cmdlog renders the collapsible Command Log drawer displaying every
// verbatim jj invocation, duration, exit code, and captured stderr output.
package cmdlog

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/icons"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
)

// Drawer renders the bottom collapsible Command Log drawer.
func Drawer(
	entries *ui.Signal[[]repo.CommandEntry],
	onCopy func(string),
	onClear func(),
	onClose func(),
) {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(210),
		s.Background(theme.CanvasBG),
		s.BorderWidth(1, 0, 0, 0),
		s.BorderColor(theme.HairlineBorder),
	).Children(func() {
		ui.Row().Style(theme.ChromeSubBar, s.Width(s.Fill), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Row().Style(s.Gap(theme.Space2), s.Align(s.Center)).Children(func() {
				icons.SM(icons.Terminal).Style(s.TextColor(theme.TextMuted), s.Shrink(0))
				ui.Text(func() string {
					return i18n.Tf("workspace_commandLogCount", map[string]any{"count": len(entries.Get())})
				}).Style(theme.SectionHdr, theme.Tabular)
			})

			ui.Row().Style(s.Gap(theme.Space2), s.Align(s.Center)).Children(func() {
				ui.Button(func() string { return i18n.T("cmdlog_clear") }).
					Style(s.Height(22), s.Padding(0, theme.Space2), s.FontSize(theme.TextXS), s.Radius(theme.RadiusSM)).
					OnClick(func() {
						if onClear != nil {
							onClear()
						}
					})
				ui.Button(func() string { return i18n.T("cmdlog_close") }).
					Style(s.Height(22), s.Padding(0, theme.Space2), s.FontSize(theme.TextXS), s.Radius(theme.RadiusSM)).
					OnClick(func() {
						if onClose != nil {
							onClose()
						}
					})
			})
		})

		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Overflow(s.Scroll), s.Padding(theme.Space2, theme.Space3), s.Gap(theme.Space1)).Children(func() {
			ui.Dynamic(func() {
				list := entries.Get()
				_ = i18n.Current()
				if len(list) == 0 {
					ui.Row().Style(s.Width(s.Fill), s.Padding(theme.Space4), s.Gap(theme.Space2), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						icons.SM(icons.Terminal).Style(s.TextColor(theme.TextMuted))
						ui.Text(i18n.TPeek("cmdlog_empty")).Style(theme.MutedSmall)
					})
					return
				}
				// Show newest entries first for immediate debugging ergonomics.
				for i := len(list) - 1; i >= 0; i-- {
					ent := list[i]
					ui.Column().Style(
						s.Width(s.Fill),
						s.Padding(theme.Space1+1, theme.Space2),
						s.Gap(2),
						s.Background(theme.SurfaceBG),
						s.BorderWidth(1),
						s.BorderColor(theme.HairlineBorder),
						s.Radius(theme.RadiusSM),
					).Children(func() {
						ui.Row().Style(s.Gap(theme.Space2), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
							badgeBG, badgeFG := theme.BadgeLocalBMBG, theme.BadgeLocalBMText
							if ent.ExitCode != 0 {
								badgeBG, badgeFG = theme.BadgeConflictBG, theme.BadgeConflictText
							}
							ui.Text(fmt.Sprintf("exit %d", ent.ExitCode)).Style(theme.Pill(badgeBG, badgeFG), theme.Tabular, s.NoShrink(true))
							ui.Text(ent.Timestamp.Format("15:04:05")).Style(theme.MonoXS, s.TextColor(theme.TextMuted), s.NoShrink(true))
							ui.Text(ent.Duration.Round(1e5).String()).Style(theme.MonoXS, s.TextColor(theme.TextMuted), s.NoShrink(true))
							// CLI command string always stays literal English argv.
							ui.Text(ent.Command).Style(theme.MonoSmall, s.TextColor(theme.TextPrimary), s.Grow(1), s.Width(s.Fill), s.Ellipsis("…"))
							ui.Button(i18n.TPeek("common_copy")).Style(s.Height(22), s.Padding(0, theme.Space2), s.FontSize(theme.TextXS), s.Radius(theme.RadiusSM)).OnClick(func() {
								if onCopy != nil {
									onCopy(ent.Command)
								}
							})
						})
						if strings.TrimSpace(ent.Stderr) != "" {
							ui.Text(strings.TrimSpace(ent.Stderr)).Style(theme.MonoXS, s.TextColor(theme.WarnBannerText))
						}
					})
				}
			})
		})
	})
}
