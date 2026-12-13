package workspace

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/icons"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
	"github.com/M1n-74316D65/jj-cliente/internal/views/oplog"
)

var (
	bannerActionBtnStyle = s.Of(
		s.Padding(2, theme.Space2),
		s.FontSize(theme.TextXS),
		s.FontWeight(s.Semibold),
		s.Radius(theme.RadiusSM),
	)

	bannerDismissBtnStyle = s.Of(
		s.Padding(2, theme.Space2),
		s.FontSize(theme.TextXS),
		s.Radius(theme.RadiusSM),
		s.Gap(3),
		s.Align(s.Center),
		s.Hover(s.Background(theme.SurfaceHoverBG)),
		s.Pressed(s.Background(theme.SurfacePressedBG)),
		theme.FocusRing,
	)
)

func bannerDismissButton(fg s.Color, onClick func()) {
	ui.ButtonBase().
		Label(func() string { return i18n.T("common_dismiss") }).
		Style(bannerDismissBtnStyle, s.TextColor(fg)).
		OnClick(onClick).
		Children(func() {
			icons.XS(icons.Close)
			ui.Text(func() string { return i18n.T("common_dismiss") }).Style(s.FontSize(theme.TextXS))
		})
}

func (m *Model) renderBanners() {
	// 1. Read-only --at-op time-travel banner (highest priority).
	ui.Show(func() bool { return m.AtOpID.Get() != "" }, func() {
		ui.Row().Role(ui.RoleAlert).Style(theme.CompactBanner(theme.WarnBannerBG, theme.WarnBannerBorder, theme.WarnBannerText)).Children(func() {
			icons.SM(icons.History).Style(s.TextColor(theme.WarnBannerText))
			ui.Text(func() string {
				return i18n.Tf("workspace_atOpBanner", map[string]any{"opId": oplog.ShortOpID(m.AtOpID.Get())})
			}).Style(
				s.TextColor(theme.WarnBannerText),
				s.FontSize(theme.TextSM),
				s.FontWeight(s.Semibold),
				theme.Tabular,
				s.Grow(1),
				s.Width(s.Fill),
			)
			ui.Button(func() string { return i18n.T("workspace_returnPresent") }).
				Style(bannerActionBtnStyle).
				OnClick(func() {
					m.ExitAtOp()
				})
		})
	})

	// 2. Stale working copy warning banner.
	ui.Show(func() bool { return m.StaleWarning.Get() != "" }, func() {
		ui.Row().Role(ui.RoleAlert).Style(theme.CompactBanner(theme.WarnBannerBG, theme.WarnBannerBorder, theme.WarnBannerText)).Children(func() {
			icons.SM(icons.AlertTriangle).Style(s.TextColor(theme.WarnBannerText))
			ui.Text(func() string { return i18n.T("workspace_staleBanner") }).
				Style(s.TextColor(theme.WarnBannerText), s.FontSize(theme.TextSM), s.FontWeight(s.Semibold))
			ui.Text(m.StaleWarning).Style(theme.MutedSmall, s.Grow(1), s.Width(s.Fill), s.Ellipsis("…"))
			ui.Button(func() string { return i18n.T("workspace_updateStale") }).
				Style(bannerActionBtnStyle).
				Disabled(m.isReadOnlyAtOp).
				OnClick(func() {
					m.UpdateStaleWorkingCopy()
				})
		})
	})

	// 3. Degraded file watcher warning banner.
	ui.Show(func() bool { return m.WatchWarning.Get() != "" }, func() {
		ui.Row().Role(ui.RoleAlert).Style(theme.CompactBanner(theme.WarnBannerBG, theme.WarnBannerBorder, theme.WarnBannerText)).Children(func() {
			icons.SM(icons.AlertTriangle).Style(s.TextColor(theme.WarnBannerText))
			ui.Text(m.WatchWarning).Style(
				s.TextColor(theme.WarnBannerText),
				s.FontSize(theme.TextSM),
				s.Grow(1),
				s.Width(s.Fill),
				s.Ellipsis("…"),
			)
			bannerDismissButton(theme.WarnBannerText, func() {
				m.WatchWarning.Set("")
			})
		})
	})

	// 4. App update availability / progress / relaunch banner.
	ui.Show(func() bool {
		if m.Updater == nil || !m.Updater.Enabled() {
			return false
		}
		return (m.UpdateAvail != nil && m.UpdateAvail.Get() != "") ||
			(m.UpdateReady != nil && m.UpdateReady.Get() != "") ||
			(m.UpdateDownloading != nil && m.UpdateDownloading.Get()) ||
			(m.UpdateErr != nil && m.UpdateErr.Get() != "")
	}, func() {
		isErr := func() bool { return m.UpdateErr != nil && m.UpdateErr.Get() != "" }
		ui.Row().Role(ui.RoleAlert).Style(
			theme.CompactBanner(theme.InfoBannerBG, theme.InfoBannerBorder, theme.InfoBannerText),
			s.When(isErr, s.Background(theme.DangerBannerBG), s.BorderColor(theme.DangerBannerBorder)),
		).Children(func() {
			ui.Show(isErr, func() {
				icons.SM(icons.AlertTriangle).Style(s.TextColor(theme.DangerBannerText))
				ui.Text(func() string { return m.UpdateErr.Get() }).
					Style(s.TextColor(theme.DangerBannerText), s.FontSize(theme.TextSM), s.Grow(1), s.Width(s.Fill))
			})
			ui.Show(func() bool { return m.UpdateReady != nil && m.UpdateReady.Get() != "" }, func() {
				icons.SM(icons.Check).Style(s.TextColor(theme.InfoBannerText))
				ui.Text(func() string {
					return i18n.Tf("updater_ready", map[string]any{"version": m.UpdateReady.Get()})
				}).Style(s.TextColor(theme.InfoBannerText), s.FontSize(theme.TextSM), s.FontWeight(s.Semibold), s.Grow(1), s.Width(s.Fill))
				ui.Button(func() string { return i18n.T("updater_relaunchBtn") }).Style(bannerActionBtnStyle).OnClick(func() {
					m.RelaunchApp()
				})
			})
			ui.Show(func() bool {
				return m.UpdateDownloading != nil && m.UpdateDownloading.Get() && (m.UpdateReady == nil || m.UpdateReady.Get() == "")
			}, func() {
				ui.Spinner().Style(s.FontSize(theme.TextXS), s.TextColor(theme.InfoBannerText))
				ui.Text(func() string {
					ver := ""
					if m.UpdateAvail != nil {
						ver = m.UpdateAvail.Get()
					}
					return i18n.Tf("updater_installing", map[string]any{"version": ver})
				}).Style(s.TextColor(theme.InfoBannerText), s.FontSize(theme.TextSM), s.Grow(1), s.Width(s.Fill))
			})
			ui.Show(func() bool {
				return m.UpdateAvail != nil && m.UpdateAvail.Get() != "" &&
					(m.UpdateDownloading == nil || !m.UpdateDownloading.Get()) &&
					(m.UpdateReady == nil || m.UpdateReady.Get() == "") &&
					(m.UpdateErr == nil || m.UpdateErr.Get() == "")
			}, func() {
				icons.SM(icons.Download).Style(s.TextColor(theme.InfoBannerText))
				ui.Text(func() string {
					return i18n.Tf("updater_bannerAvailable", map[string]any{"version": m.UpdateAvail.Get()})
				}).Style(s.TextColor(theme.InfoBannerText), s.FontSize(theme.TextSM), s.FontWeight(s.Semibold), s.Grow(1), s.Width(s.Fill))
				ui.Button(func() string { return i18n.T("updater_installBtn") }).Style(bannerActionBtnStyle).OnClick(func() {
					m.InstallPendingUpdate()
				})
			})
			bannerDismissButton(theme.InfoBannerText, func() {
				m.DismissUpdateBanner()
			})
		})
	})

	// 5. Large-file snapshot refusal banner.
	ui.Show(func() bool { return m.SnapshotWarning.Get() != "" }, func() {
		ui.Row().Role(ui.RoleAlert).Style(theme.CompactBanner(theme.WarnBannerBG, theme.WarnBannerBorder, theme.WarnBannerText)).Children(func() {
			icons.SM(icons.AlertTriangle).Style(s.TextColor(theme.WarnBannerText))
			ui.Text(m.SnapshotWarning).Style(
				s.TextColor(theme.WarnBannerText),
				s.FontSize(theme.TextSM),
				s.Grow(1),
				s.Width(s.Fill),
				s.Ellipsis("…"),
			)
			bannerDismissButton(theme.WarnBannerText, func() {
				m.SnapshotWarning.Set("")
			})
		})
	})
}
