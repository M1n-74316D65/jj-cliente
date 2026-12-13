package theme

import s "github.com/egoist/mygo/style"

// Pre-decoded style bundles shared across jj-cliente views.
var (
	// Typography & numeral helpers.
	Tabular     = s.FontFeatures("tnum")
	MonoTabular = s.Of(s.Font("monospace"), s.FontFeatures("tnum"))
	MonoXS      = s.Of(s.Font("monospace"), s.FontSize(TextXS), s.FontFeatures("tnum"))
	HeadingLG   = s.Of(s.FontSize(TextLG), s.FontWeight(s.Semibold))
	HeadingMD   = s.Of(s.FontSize(TextMD), s.FontWeight(s.Semibold))
	Caption     = s.Of(s.FontSize(TextXS), s.TextColor(s.Palette.TextMuted))

	// Workbench chrome bars (40px top bar, 32px sub-toolbar, 26px status strip).
	ChromeTopBar = s.Of(
		s.Height(TopToolbarHeight),
		s.Padding(0, Space3),
		s.Gap(Space2),
		s.Align(s.Center),
		s.Background(ChromeBG),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
	)

	ChromeSubBar = s.Of(
		s.Height(SubToolbarHeight),
		s.Padding(0, Space3),
		s.Gap(Space2),
		s.Align(s.Center),
		s.Background(ChromeBG),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
	)

	ChromeStatusBar = s.Of(
		s.Height(StatusBarHeight),
		s.Padding(0, Space3),
		s.Gap(Space3),
		s.Align(s.Center),
		s.Background(ChromeBG),
		s.BorderWidth(1, 0, 0, 0),
		s.BorderColor(s.Palette.Border),
		s.FontSize(TextXS),
		s.TextColor(s.Palette.TextMuted),
		s.FontFeatures("tnum"),
	)

	SidebarPane = s.Of(
		s.Background(ChromeBG),
		s.BorderWidth(0, 1, 0, 0),
		s.BorderColor(s.Palette.Border),
	)

	// Flat interactive row states (no thick colored side borders).
	RowHover = s.Hover(s.Background(RowHoverBG))

	RowSelected = s.Of(
		s.Background(RowSelectedBG),
		s.Radius(RadiusMD),
	)

	WorkingCopyRow = s.Background(WorkingCopyBG)

	// Hover/focus reveal for secondary row actions inside an Element.Group() parent.
	RevealOnGroupHover = s.Of(
		s.Opacity(0),
		s.GroupHover(s.Opacity(1)),
		s.GroupFocusWithin(s.Opacity(1)),
	)

	// Inline keyboard shortcut badge (e.g. "⌘K", "⌘S").
	KeycapStyle = s.Of(
		s.Font("monospace"),
		s.FontSize(TextXS),
		s.FontFeatures("tnum"),
		s.Padding(1, 5),
		s.Radius(RadiusSM),
		s.Background(KeycapBG),
		s.TextColor(KeycapText),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
	)

	// ContentFit keeps segmented controls and inline triggers sized to their content.
	ContentFit = s.Of(
		s.Width(s.Fit),
		s.AlignSelf(s.Start),
	)
)

// CompactBanner returns a dense single-line notification bar style with a
// subtle 1px bottom hairline (used for --at-op preview, stale WC, and warnings).
func CompactBanner(bg, border, fg s.Color) s.Attr {
	return s.Of(
		s.Width(s.Fill),
		s.MinHeight(SubToolbarHeight),
		s.Padding(Space1, Space3),
		s.Gap(Space2),
		s.Align(s.Center),
		s.Background(bg),
		s.TextColor(fg),
		s.FontSize(TextSM),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(border),
	)
}
