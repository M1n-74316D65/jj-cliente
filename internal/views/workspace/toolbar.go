package workspace

import (
	"fmt"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/icons"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/keymap"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
)

var (
	toolbarGhostBtnStyle = s.Of(
		s.Height(26),
		s.Padding(0, 7),
		s.Radius(theme.RadiusMD),
		s.Gap(4),
		s.Align(s.Center),
		s.Shrink(0),
		s.TextColor(theme.TextPrimary),
		s.Hover(s.Background(theme.SurfaceHoverBG)),
		s.Pressed(s.Background(theme.SurfacePressedBG)),
		s.Disabled(s.Opacity(0.42)),
		theme.FocusRing,
	)

	toolbarIconBtnStyle = s.Of(
		s.Width(26),
		s.Height(26),
		s.Radius(theme.RadiusMD),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Shrink(0),
		s.TextColor(theme.TextPrimary),
		s.Hover(s.Background(theme.SurfaceHoverBG)),
		s.Pressed(s.Background(theme.SurfacePressedBG)),
		s.Disabled(s.Opacity(0.42)),
		theme.FocusRing,
	)

	toolbarPaletteBtnStyle = s.Of(
		s.Height(26),
		s.Padding(0, 7),
		s.Radius(theme.RadiusMD),
		s.Gap(5),
		s.Align(s.Center),
		s.Shrink(0),
		s.Background(theme.SurfaceBG),
		s.BorderWidth(1),
		s.BorderColor(theme.StrongBorder),
		s.TextColor(theme.TextPrimary),
		s.Hover(s.Background(theme.SurfaceHoverBG)),
		s.Pressed(s.Background(theme.SurfacePressedBG)),
		theme.FocusRing,
	)

	toolbarBtnTextStyle = s.Of(
		s.FontSize(theme.TextSM),
		s.FontWeight(s.Medium),
		s.NoWrap(true),
	)

	toolbarSepStyle = s.Of(
		s.Width(1),
		s.Height(16),
		s.Background(theme.HairlineBorder),
		s.Margin(0, 2),
	)
)

func (m *Model) globalShortcutLabel(actionID string) string {
	if m.KeymapVersion != nil {
		_ = m.KeymapVersion.Get()
	}
	km := m.Keymap
	if km == nil {
		km = keymap.DefaultMap()
	}
	sc := km.Global(actionID)
	if sc.IsZero() {
		return ""
	}
	return sc.String()
}

func (m *Model) tooltipWithShortcut(labelKey, actionID string) func() string {
	return m.tooltipWithGitHint(labelKey, actionID, "")
}

func (m *Model) tooltipWithGitHint(labelKey, actionID, gitHintKey string) func() string {
	return func() string {
		label := i18n.T(labelKey)
		if sc := m.globalShortcutLabel(actionID); sc != "" {
			label = fmt.Sprintf("%s (%s)", label, sc)
		}
		if gitHintKey != "" && m.BeginnerHints != nil && m.BeginnerHints.Get() {
			return fmt.Sprintf("%s — %s", label, i18n.T(gitHintKey))
		}
		return label
	}
}

func toolbarSeparator() {
	ui.Box().Role(ui.RoleSeparator).Style(toolbarSepStyle)
}

func toolbarActionButton(
	icon *ui.SVG,
	label func() string,
	tooltip func() string,
	disabled func() bool,
	active func() bool,
	onClick func(),
) {
	btn := ui.ButtonBase().
		Label(label).
		Style(toolbarGhostBtnStyle)
	if active != nil {
		btn.Style(s.When(active,
			s.Background(theme.RowSelectedBG),
			s.TextColor(theme.AccentLink),
		))
	}
	if disabled != nil {
		btn.Disabled(disabled)
	}
	if tooltip != nil {
		btn.Tooltip(tooltip)
	}
	btn.OnClick(onClick).Children(func() {
		icons.XS(icon)
		ui.Text(label).Style(toolbarBtnTextStyle, theme.Tabular)
	})
}

func toolbarIconButton(
	icon *ui.SVG,
	label func() string,
	tooltip func() string,
	disabled func() bool,
	onClick func(),
) {
	btn := ui.ButtonBase().
		Label(label).
		Style(toolbarIconBtnStyle)
	if disabled != nil {
		btn.Disabled(disabled)
	}
	if tooltip != nil {
		btn.Tooltip(tooltip)
	}
	btn.OnClick(onClick).Children(func() {
		icons.SM(icon)
	})
}

func (m *Model) renderTopToolbar(layout jj.WorkspaceLayout, repoTitle string) {
	ui.Row().
		Role(ui.RoleToolbar).
		Label(func() string { return i18n.T("workspace_toolbarLabel") }).
		Style(theme.ChromeTopBar, s.Width(s.Fill), s.Justify(s.SpaceBetween)).
		Children(func() {
			// Left cluster: repository identity, mode badges, and subtle activity indicator.
			ui.Row().Style(s.Gap(theme.Space2), s.Align(s.Center), s.Shrink(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
				icons.SM(icons.FolderGit).Style(s.TextColor(theme.TextMuted), s.Shrink(0))
				title := ui.Text(repoTitle).Style(
					s.FontSize(theme.TextMD),
					s.FontWeight(s.Semibold),
					s.TextColor(theme.TextPrimary),
					s.MaxLines(1),
					s.MaxWidth(160),
				)
				if layout.WorkspaceRoot != "" {
					title.Tooltip(layout.WorkspaceRoot)
				}
				if layout.IsSecondary {
					ui.Text(func() string { return i18n.T("workspace_secondaryBadge") }).
						Style(theme.Pill(theme.BadgeWorkspaceBG, theme.BadgeWorkspaceText), s.NoWrap(true), s.Shrink(0))
				}
				if layout.Colocated {
					ui.Text(func() string { return i18n.T("workspace_colocatedBadge") }).
						Style(theme.Pill(theme.BadgeTagBG, theme.BadgeTagText), s.NoWrap(true), s.Shrink(0))
				}
				ui.Show(m.LoadingLog.Get, func() {
					ui.Row().Style(s.Gap(theme.Space1), s.Align(s.Center), s.Shrink(0)).Children(func() {
						ui.Spinner().Style(s.FontSize(theme.TextXS), s.TextColor(theme.TextMuted))
						ui.Text(func() string { return i18n.T("workspace_refreshing") }).Style(theme.MutedSmall, s.NoWrap(true))
					})
				})
			})

			// Right cluster: grouped ghost controls with hairline dividers.
			ui.Row().Style(s.Gap(2), s.Align(s.Center), s.Shrink(0)).Children(func() {
				// Group 1: Remote sync.
				toolbarActionButton(
					icons.Fetch,
					func() string { return i18n.T("workspace_fetch") },
					m.tooltipWithGitHint("workspace_fetch", keymap.ActionGlobalFetch, "hint_toolbarFetch"),
					m.isReadOnlyAtOp,
					nil,
					func() { m.OpenFetch() },
				)
				toolbarActionButton(
					icons.Push,
					func() string { return i18n.T("workspace_push") },
					m.tooltipWithGitHint("workspace_push", keymap.ActionGlobalPush, "hint_toolbarPush"),
					m.isReadOnlyAtOp,
					nil,
					func() { m.OpenPush() },
				)

				toolbarSeparator()

				// Group 2: Universal icon-only history & refresh controls.
				toolbarIconButton(
					icons.Undo,
					func() string { return i18n.T("workspace_undo") },
					m.tooltipWithGitHint("workspace_undo", keymap.ActionGlobalUndo, "hint_toolbarUndo"),
					m.isReadOnlyAtOp,
					func() { m.Undo() },
				)
				toolbarIconButton(
					icons.Redo,
					func() string { return i18n.T("workspace_redo") },
					m.tooltipWithGitHint("workspace_redo", keymap.ActionGlobalRedo, "hint_toolbarRedo"),
					m.isReadOnlyAtOp,
					func() { m.Redo() },
				)
				toolbarIconButton(
					icons.Refresh,
					func() string { return i18n.T("common_refresh") },
					m.tooltipWithShortcut("common_refresh", keymap.ActionGlobalRefresh),
					nil,
					func() { m.Refresh() },
				)

				toolbarSeparator()

				// Group 3: Collapsible drawer toggles.
				toolbarActionButton(
					icons.History,
					func() string {
						if m.OpLogOpen.Get() {
							return i18n.T("workspace_hideOpLog")
						}
						return i18n.T("workspace_opLog")
					},
					m.tooltipWithGitHint("workspace_opLog", keymap.ActionGlobalOpLog, "hint_toolbarOpLog"),
					nil,
					m.OpLogOpen.Get,
					func() { m.ToggleOpLog() },
				)
				// Command Log toggle: terminal icon + compact tabular count pill (saves horizontal chrome on narrow viewports).
				cmdLogBtn := ui.ButtonBase().
					Label(func() string {
						if m.CmdLogOpen.Get() {
							return i18n.T("workspace_hideCmdLog")
						}
						return i18n.Tf("workspace_commandLogCount", map[string]any{"count": len(m.CmdEntries.Get())})
					}).
					Tooltip(m.tooltipWithShortcut("palette_showCmdLog", keymap.ActionGlobalCmdLog)).
					Style(
						toolbarGhostBtnStyle,
						s.When(m.CmdLogOpen.Get,
							s.Background(theme.RowSelectedBG),
							s.TextColor(theme.AccentLink),
						),
					).
					OnClick(func() { m.ToggleCmdLog() })
				cmdLogBtn.Children(func() {
					icons.XS(icons.Terminal)
					ui.Show(func() bool { return len(m.CmdEntries.Get()) > 0 }, func() {
						ui.Text(func() string {
							return strconv.Itoa(len(m.CmdEntries.Get()))
						}).Style(
							theme.MonoXS,
							s.Padding(1, 5),
							s.Radius(theme.RadiusSM),
							s.Background(theme.SurfaceHoverBG),
							s.TextColor(theme.TextMuted),
							s.NoWrap(true),
						)
					})
				})

				toolbarSeparator()

				// Group 4: Command Palette trigger + Open / Settings icon buttons.
				ui.ButtonBase().
					Label(func() string { return i18n.T("workspace_palette") }).
					Tooltip(m.tooltipWithShortcut("workspace_paletteLabel", keymap.ActionGlobalPalette)).
					Style(toolbarPaletteBtnStyle).
					OnClick(func() {
						m.Palette.Open.Set(true)
					}).
					Children(func() {
						icons.XS(icons.Command).Style(s.TextColor(theme.TextMuted))
						ui.Text(func() string { return i18n.T("workspace_palette") }).Style(toolbarBtnTextStyle)
						ui.Show(func() bool { return m.globalShortcutLabel(keymap.ActionGlobalPalette) != "" }, func() {
							ui.Text(func() string { return m.globalShortcutLabel(keymap.ActionGlobalPalette) }).
								Style(theme.KeycapStyle, s.NoWrap(true))
						})
					})

				if m.Guide != nil {
					toolbarIconButton(
						icons.HelpCircle,
						func() string { return i18n.T("guide_button") },
						func() string { return i18n.T("guide_title") },
						nil,
						func() { m.Guide.Show(0) },
					)
				}
				if m.OnOpenRepoDialog != nil {
					toolbarIconButton(
						icons.FolderOpen,
						func() string { return i18n.T("workspace_openEllipsis") },
						m.tooltipWithShortcut("palette_openRepo", keymap.ActionGlobalOpenRepo),
						nil,
						func() { m.OnOpenRepoDialog() },
					)
				}
				if m.OnOpenSettings != nil {
					toolbarIconButton(
						icons.Settings,
						func() string { return i18n.T("workspace_settings") },
						m.tooltipWithShortcut("palette_settings", keymap.ActionGlobalSettings),
						nil,
						func() { m.OnOpenSettings() },
					)
				}
			})
		})
}
