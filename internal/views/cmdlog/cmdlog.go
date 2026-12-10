// Package cmdlog renders the collapsible Command Log drawer displaying every
// verbatim jj invocation, duration, exit code, and captured stderr output.
package cmdlog

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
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
		s.Background(s.Palette.Surface),
		s.BorderWidth(1, 0, 0, 0),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Row().Style(theme.ToolbarStyle, s.Width(s.Fill), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(func() string {
				return i18n.Tf("workspace_commandLogCount", map[string]any{"count": len(entries.Get())})
			}).Style(theme.SectionHdr)

			ui.Row().Style(s.Gap(6)).Children(func() {
				ui.Button(func() string { return i18n.T("cmdlog_clear") }).Style(s.Padding(2, 8), s.FontSize(11)).OnClick(func() {
					if onClear != nil {
						onClear()
					}
				})
				ui.Button(func() string { return i18n.T("cmdlog_close") }).Style(s.Padding(2, 8), s.FontSize(11)).OnClick(func() {
					if onClose != nil {
						onClose()
					}
				})
			})
		})

		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Overflow(s.Scroll), s.Padding(6, 10), s.Gap(4)).Children(func() {
			ui.Dynamic(func() {
				list := entries.Get()
				_ = i18n.Current()
				if len(list) == 0 {
					ui.Text(i18n.TPeek("cmdlog_empty")).Style(theme.MutedSmall)
					return
				}
				// Show newest entries first for immediate debugging ergonomics.
				for i := len(list) - 1; i >= 0; i-- {
					ent := list[i]
					ui.Column().Style(
						s.Width(s.Fill),
						s.Padding(6, 8),
						s.Gap(2),
						s.Background(s.Palette.Background),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
						s.Radius(4),
					).Children(func() {
						ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
							badgeBG, badgeFG := theme.BadgeLocalBMBG, theme.BadgeLocalBMText
							if ent.ExitCode != 0 {
								badgeBG, badgeFG = theme.BadgeConflictBG, theme.BadgeConflictText
							}
							ui.Text(fmt.Sprintf("exit %d", ent.ExitCode)).Style(theme.Pill(badgeBG, badgeFG), s.NoShrink(true))
							ui.Text(ent.Timestamp.Format("15:04:05")).Style(theme.MonoSmall, theme.Muted, s.NoShrink(true))
							ui.Text(ent.Duration.Round(1e5).String()).Style(theme.MonoSmall, theme.Muted, s.NoShrink(true))
							// CLI command string always stays literal English argv.
							ui.Text(ent.Command).Style(theme.MonoSmall, s.Grow(1), s.Width(s.Fill), s.Ellipsis("…"))
							ui.Button(i18n.TPeek("common_copy")).Style(s.Padding(1, 6), s.FontSize(11)).OnClick(func() {
								if onCopy != nil {
									onCopy(ent.Command)
								}
							})
						})
						if strings.TrimSpace(ent.Stderr) != "" {
							ui.Text(strings.TrimSpace(ent.Stderr)).Style(theme.MonoSmall, s.TextColor(s.Palette.Warning))
						}
					})
				}
			})
		})
	})
}
