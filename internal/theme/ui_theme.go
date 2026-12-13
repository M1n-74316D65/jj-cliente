package theme

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const tooltipDelay = 400 * time.Millisecond

// LightUITheme returns jj-cliente's calibrated Light *ui.Theme derived from
// MyGo's baseline light theme so built-in widgets, popovers, menus, dialogs,
// scrollbars, and focus rings all share the DESIGN.md token system.
func LightUITheme() *ui.Theme {
	t := ui.LightTheme()
	t.Dark = false
	t.Background = s.Hex(CanvasBGPair.Light)
	t.Surface = s.Hex(SurfaceBGPair.Light)
	t.SurfaceHover = s.Hex(SurfaceHoverPair.Light)
	t.SurfacePressed = s.Hex(SurfacePressedPair.Light)
	t.Border = s.Hex(BorderPair.Light)
	t.BorderStrong = s.Hex(BorderStrongPair.Light)
	t.Text = s.Hex(TextPrimaryPair.Light)
	t.TextMuted = s.Hex(TextMutedPair.Light)
	t.Accent = s.Hex(AccentPair.Light)
	t.AccentHover = s.Hex(AccentHoverPair.Light)
	t.AccentPressed = s.Hex(AccentPressedPair.Light)
	t.AccentText = s.Hex(AccentTextPair.Light)
	t.InactiveAccent = s.Hex(InactiveAccentPair.Light)
	t.Danger = s.Hex(DangerPair.Light)
	t.Warning = s.Hex(WarningPair.Light)
	t.Success = s.Hex(SuccessPair.Light)
	t.Selection = s.Hex(RowSelectedBGPair.Light)
	t.Focus = s.Hex(AccentPair.Light)
	t.FocusRingWidth = 2
	t.FocusRingOffset = 1
	t.Scrollbar = s.Hex(ScrollbarPair.Light)
	t.ScrollbarWidth = 6
	t.Inverse = s.Hex(InverseBGPair.Light)
	t.InverseText = s.Hex(InverseTextPair.Light)
	t.Radius = RadiusMD
	t.FontSize = TextBase
	t.Spacing = Space1
	t.TooltipDelay = tooltipDelay
	return t
}

// DarkUITheme returns jj-cliente's calibrated Dark *ui.Theme derived from
// MyGo's baseline dark theme.
func DarkUITheme() *ui.Theme {
	t := ui.DarkTheme()
	t.Dark = true
	t.Background = s.Hex(CanvasBGPair.Dark)
	t.Surface = s.Hex(SurfaceBGPair.Dark)
	t.SurfaceHover = s.Hex(SurfaceHoverPair.Dark)
	t.SurfacePressed = s.Hex(SurfacePressedPair.Dark)
	t.Border = s.Hex(BorderPair.Dark)
	t.BorderStrong = s.Hex(BorderStrongPair.Dark)
	t.Text = s.Hex(TextPrimaryPair.Dark)
	t.TextMuted = s.Hex(TextMutedPair.Dark)
	t.Accent = s.Hex(AccentPair.Dark)
	t.AccentHover = s.Hex(AccentHoverPair.Dark)
	t.AccentPressed = s.Hex(AccentPressedPair.Dark)
	t.AccentText = s.Hex(AccentTextPair.Dark)
	t.InactiveAccent = s.Hex(InactiveAccentPair.Dark)
	t.Danger = s.Hex(DangerPair.Dark)
	t.Warning = s.Hex(WarningPair.Dark)
	t.Success = s.Hex(SuccessPair.Dark)
	t.Selection = s.Hex(RowSelectedBGPair.Dark)
	t.Focus = s.Hex(AccentLinkPair.Dark)
	t.FocusRingWidth = 2
	t.FocusRingOffset = 1
	t.Scrollbar = s.Hex(ScrollbarPair.Dark)
	t.ScrollbarWidth = 6
	t.Inverse = s.Hex(InverseBGPair.Dark)
	t.InverseText = s.Hex(InverseTextPair.Dark)
	t.Radius = RadiusMD
	t.FontSize = TextBase
	t.Spacing = Space1
	t.TooltipDelay = tooltipDelay
	return t
}

// ResolveUITheme selects jj-cliente's Light or Dark theme and adapts it to
// desktop accessibility preferences (HighContrast, TextScale) while keeping
// the calibrated accent color.
func ResolveUITheme(dark bool, prefs ui.Preferences) *ui.Theme {
	base := LightUITheme()
	if dark {
		base = DarkUITheme()
	}
	p := prefs
	p.Accent = s.Color{}
	return base.WithPreferences(p)
}

// Root wraps a window's view body in ui.Themed so every MyGo widget, menu,
// popover, tooltip, and dialog resolves style.Palette against jj-cliente's
// theme and reactively follows system appearance and accessibility changes.
func Root(fn func()) ui.Element {
	return ui.Themed(func() *ui.Theme {
		c := ui.Current()
		return ResolveUITheme(c.Theme().Dark, c.Preferences())
	}).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(fn)
}
