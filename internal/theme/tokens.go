package theme

// Design scale constants aligned with DESIGN.md.
const (
	// Spacing scale (4px grid — matches ui.Theme.Spacing).
	Space1 float32 = 4
	Space2 float32 = 8
	Space3 float32 = 12
	Space4 float32 = 16
	Space5 float32 = 20
	Space6 float32 = 24
	Space8 float32 = 32

	// Radius scale.
	RadiusSM float32 = 4  // badges, keycaps, inline chips
	RadiusMD float32 = 6  // buttons, inputs, segmented controls, list rows
	RadiusLG float32 = 8  // cards, popovers, dropdown menus
	RadiusXL float32 = 10 // modal dialogs, start container

	// Typography scale.
	TextXS   float32 = 11 // status bar, badges, keycaps, captions
	TextSM   float32 = 12 // compact metadata, toolbar labels, section headers
	TextBase float32 = 13 // primary body, commit subjects, form labels
	TextMD   float32 = 14 // panel headers, dialog titles
	TextLG   float32 = 18 // settings section titles, start card title
	TextXL   float32 = 22 // start screen wordmark

	// Icon dimensions.
	IconXS float32 = 12 // inline copy/lock/chevron inside compact badges
	IconSM float32 = 14 // toolbar actions, list row leading icons, tab icons
	IconMD float32 = 16 // sidebar navigation, start actions, section icons
	IconLG float32 = 20 // empty states and confirmation dialogs

	// Fixed chrome dimensions.
	TopToolbarHeight    float32 = 40
	SubToolbarHeight    float32 = 32
	StatusBarHeight     float32 = 26
	SettingsSidebarW    float32 = 200
	SettingsMaxContentW float32 = 680
	StartCardMaxW       float32 = 680
	LogRowMinHeight     float32 = 44
)

// Layered surface, border, text, accent, selection, keycap, and VCS diff tokens.
// Every Light/Dark pair is verified for WCAG contrast in theme_test.go.
var (
	// Surfaces and borders.
	CanvasBGPair       = ColorPair{Light: "#ffffff", Dark: "#141518"}
	ChromeBGPair       = ColorPair{Light: "#f6f7f9", Dark: "#191b1f"}
	SurfaceBGPair      = ColorPair{Light: "#ffffff", Dark: "#1e2025"}
	SurfaceHoverPair   = ColorPair{Light: "#eef0f4", Dark: "#262930"}
	SurfacePressedPair = ColorPair{Light: "#e4e7ee", Dark: "#2f333c"}
	InsetBGPair        = ColorPair{Light: "#f1f3f6", Dark: "#111215"}
	BorderPair         = ColorPair{Light: "#e1e5eb", Dark: "#2b2e36"}
	BorderStrongPair   = ColorPair{Light: "#c6cdd6", Dark: "#3e4350"}

	// Primary & muted typography.
	TextPrimaryPair = ColorPair{Light: "#0f141e", Dark: "#f4f5f7"}
	TextMutedPair   = ColorPair{Light: "#57606b", Dark: "#9ca3af"}

	// Primary accent (filled controls) and surface accent (links / Change ID prefix).
	AccentPair         = ColorPair{Light: "#2b62ef", Dark: "#3362e6"}
	AccentHoverPair    = ColorPair{Light: "#2251cc", Dark: "#2b56d1"}
	AccentPressedPair  = ColorPair{Light: "#1b42aa", Dark: "#2448b5"}
	AccentTextPair     = ColorPair{Light: "#ffffff", Dark: "#ffffff"}
	AccentLinkPair     = ColorPair{Light: "#2b62ef", Dark: "#7aa2ff"}
	InactiveAccentPair = ColorPair{Light: "#8a94a6", Dark: "#4b5162"}

	// Semantic status accents (for ui.Theme Danger/Warning/Success).
	DangerPair  = ColorPair{Light: "#dc2626", Dark: "#ef4444"}
	WarningPair = ColorPair{Light: "#b45309", Dark: "#f59e0b"}
	SuccessPair = ColorPair{Light: "#15803d", Dark: "#22c55e"}

	// Inverse surfaces (tooltips and toasts).
	InverseBGPair   = ColorPair{Light: "#181b22", Dark: "#f4f5f7"}
	InverseTextPair = ColorPair{Light: "#f9fafb", Dark: "#141518"}

	// Scrollbar thumb tint.
	ScrollbarPair = ColorPair{Light: "#c5ccd6", Dark: "#3c414d"}

	// Interactive row states & working-copy highlight.
	RowSelectedBGPair     = ColorPair{Light: "#ebf1fe", Dark: "#1e2942"}
	RowSelectedBorderPair = ColorPair{Light: "#b8cdfa", Dark: "#364d7a"}
	RowHoverBGPair        = ColorPair{Light: "#f3f5f8", Dark: "#23262d"}
	WorkingCopyBGPair     = ColorPair{Light: "#eff4ff", Dark: "#1b253b"}

	// Keyboard shortcut keycaps.
	KeycapBGPair   = ColorPair{Light: "#f1f3f6", Dark: "#252830"}
	KeycapTextPair = ColorPair{Light: "#47505c", Dark: "#cbd2dc"}

	// Change ID unique prefix vs remaining characters.
	ChangeIDPrefixPair = ColorPair{Light: "#2b62ef", Dark: "#7aa2ff"}
	ChangeIDRestPair   = ColorPair{Light: "#57606b", Dark: "#9ca3af"}

	// Diff file status & +/- line stat badges.
	DiffAddTextPair = ColorPair{Light: "#166534", Dark: "#86efac"}
	DiffAddBGPair   = ColorPair{Light: "#dcfce7", Dark: "#14532d"}
	DiffDelTextPair = ColorPair{Light: "#991b1b", Dark: "#fca5a5"}
	DiffDelBGPair   = ColorPair{Light: "#fee2e2", Dark: "#7f1d1d"}
	DiffModTextPair = ColorPair{Light: "#92400e", Dark: "#fde68a"}
	DiffModBGPair   = ColorPair{Light: "#fef3c7", Dark: "#78350f"}

	// Adaptive s.Color values derived from the ColorPairs above.
	CanvasBG          = CanvasBGPair.Adaptive()
	ChromeBG          = ChromeBGPair.Adaptive()
	SurfaceBG         = SurfaceBGPair.Adaptive()
	SurfaceHoverBG    = SurfaceHoverPair.Adaptive()
	SurfacePressedBG  = SurfacePressedPair.Adaptive()
	InsetBG           = InsetBGPair.Adaptive()
	HairlineBorder    = BorderPair.Adaptive()
	StrongBorder      = BorderStrongPair.Adaptive()
	TextPrimary       = TextPrimaryPair.Adaptive()
	TextMuted         = TextMutedPair.Adaptive()
	Accent            = AccentPair.Adaptive()
	AccentLink        = AccentLinkPair.Adaptive()
	RowSelectedBG     = RowSelectedBGPair.Adaptive()
	RowSelectedBorder = RowSelectedBorderPair.Adaptive()
	RowHoverBG        = RowHoverBGPair.Adaptive()
	WorkingCopyBG     = WorkingCopyBGPair.Adaptive()
	KeycapBG          = KeycapBGPair.Adaptive()
	KeycapText        = KeycapTextPair.Adaptive()
	ChangeIDPrefix    = ChangeIDPrefixPair.Adaptive()
	ChangeIDRest      = ChangeIDRestPair.Adaptive()
	DiffAddText       = DiffAddTextPair.Adaptive()
	DiffAddBG         = DiffAddBGPair.Adaptive()
	DiffDelText       = DiffDelTextPair.Adaptive()
	DiffDelBG         = DiffDelBGPair.Adaptive()
	DiffModText       = DiffModTextPair.Adaptive()
	DiffModBG         = DiffModBGPair.Adaptive()
)

// DiffSemanticPairs lists the diff status badge pairs validated for WCAG AA.
var DiffSemanticPairs = []SemanticBadgePair{
	{Name: "DiffAdd", FG: DiffAddTextPair, BG: DiffAddBGPair},
	{Name: "DiffDel", FG: DiffDelTextPair, BG: DiffDelBGPair},
	{Name: "DiffMod", FG: DiffModTextPair, BG: DiffModBGPair},
	{Name: "Keycap", FG: KeycapTextPair, BG: KeycapBGPair},
	{Name: "Inverse", FG: InverseTextPair, BG: InverseBGPair},
}
