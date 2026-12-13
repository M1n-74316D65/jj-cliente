// Package theme defines jj-cliente's adaptive light/dark colors, graph lane
// palette, semantic badge colors, and shared layout style primitives.
package theme

import (
	"strings"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
)

type syncMutex = sync.Mutex

// ColorPair stores explicit light/dark hex colors so WCAG contrast ratios can
// be verified in unit tests independently of live OS appearance.
type ColorPair struct {
	Light string
	Dark  string
}

// Adaptive converts a ColorPair to a MyGo LightDark color.
func (p ColorPair) Adaptive() s.Color {
	return s.LightDark(s.Hex(p.Light), s.Hex(p.Dark))
}

// LaneColorPairs defines an 8-color adaptive cycle for commit graph lanes and rails.
var LaneColorPairs = []ColorPair{
	{Light: "#2563eb", Dark: "#60a5fa"}, // Blue
	{Light: "#059669", Dark: "#34d399"}, // Emerald
	{Light: "#b45309", Dark: "#fbbf24"}, // Amber (deepened light for >= 3:1 vs white)
	{Light: "#7c3aed", Dark: "#a78bfa"}, // Violet
	{Light: "#db2777", Dark: "#f472b6"}, // Pink
	{Light: "#0891b2", Dark: "#22d3ee"}, // Cyan
	{Light: "#dc2626", Dark: "#f87171"}, // Red
	{Light: "#4f46e5", Dark: "#818cf8"}, // Indigo
}

// LaneColors provides an 8-color cycle for commit graph lanes and rails.
var LaneColors = func() []s.Color {
	out := make([]s.Color, len(LaneColorPairs))
	for i, p := range LaneColorPairs {
		out[i] = p.Adaptive()
	}
	return out
}()

// LaneColor returns a deterministic adaptive color for graph lane index.
func LaneColor(lane int) s.Color {
	if lane < 0 {
		lane = 0
	}
	return LaneColors[lane%len(LaneColors)]
}

// NormalizeMode normalizes user-facing theme preferences to "system", "light", or "dark".
func NormalizeMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "light":
		return "light"
	case "dark":
		return "dark"
	default:
		return "system"
	}
}

// ThemeSourceFor returns the MyGo ThemeSource corresponding to mode.
func ThemeSourceFor(mode string) mygo.ThemeSource {
	switch NormalizeMode(mode) {
	case "light":
		return mygo.ThemeLight
	case "dark":
		return mygo.ThemeDark
	default:
		return mygo.ThemeSystem
	}
}

var (
	applyMu       = &syncMutex{}
	activeMode    = "system"
	onApplySource func(mygo.ThemeSource)
)

// ApplySource applies mode ("system", "light", or "dark") safely. When the
// MyGo application loop is ready it updates mygo.Theme.SetSource; in headless
// tests before App.Run it records the normalized mode without blocking on the
// main event loop.
func ApplySource(mode string) {
	norm := NormalizeMode(mode)
	src := ThemeSourceFor(norm)
	applyMu.Lock()
	activeMode = norm
	hook := onApplySource
	applyMu.Unlock()
	if hook != nil {
		hook(src)
	}
	if mygo.App.IsReady() {
		mygo.Theme.SetSource(src)
	}
}

// ApplyStartup forces mygo.Theme.SetSource before App.Run from the OS main
// goroutine (do not invoke off the main thread in headless tests).
func ApplyStartup(mode string) {
	norm := NormalizeMode(mode)
	src := ThemeSourceFor(norm)
	applyMu.Lock()
	activeMode = norm
	hook := onApplySource
	applyMu.Unlock()
	if hook != nil {
		hook(src)
	}
	mygo.Theme.SetSource(src)
}

// ActiveMode returns the most recently applied normalized theme mode.
func ActiveMode() string {
	applyMu.Lock()
	m := activeMode
	applyMu.Unlock()
	return m
}

// SemanticBadgePair pairs foreground and background ColorPairs for contrast validation.
type SemanticBadgePair struct {
	Name string
	FG   ColorPair
	BG   ColorPair
}

var (
	// Common typography, focus ring, and surface styles.
	Mono       = s.Font("monospace")
	MonoSmall  = s.Of(s.Font("monospace"), s.FontSize(TextSM), s.FontFeatures("tnum"))
	Muted      = s.TextColor(s.Palette.TextMuted)
	MutedSmall = s.Of(s.TextColor(s.Palette.TextMuted), s.FontSize(TextSM))
	SectionHdr = s.Of(s.FontWeight(s.Semibold), s.FontSize(TextSM), s.TextColor(s.Palette.TextMuted))
	FocusRing  = s.FocusVisible(s.BorderWidth(2), s.BorderColor(s.Palette.Accent))

	ToolbarStyle = s.Of(
		s.Padding(Space1+2, Space3),
		s.Gap(Space2),
		s.Align(s.Center),
		s.Background(ChromeBG),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
	)

	CardStyle = s.Of(
		s.Padding(Space3),
		s.Gap(Space2),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Radius(RadiusLG),
	)

	// Explicit semantic hex pairs audited for WCAG AA >= 4.5:1 contrast.
	BadgeLocalBMTextPair   = ColorPair{Light: "#115e59", Dark: "#5eead4"}
	BadgeLocalBMBGPair     = ColorPair{Light: "#ccfbf1", Dark: "#134e4a"}
	BadgeRemoteBMTextPair  = ColorPair{Light: "#1d4ed8", Dark: "#93c5fd"}
	BadgeRemoteBMBGPair    = ColorPair{Light: "#dbeafe", Dark: "#1e3a8a"}
	BadgeTagTextPair       = ColorPair{Light: "#6d28d9", Dark: "#ddd6fe"}
	BadgeTagBGPair         = ColorPair{Light: "#ede9fe", Dark: "#4c1d95"}
	BadgeWorkspaceTextPair = ColorPair{Light: "#0369a1", Dark: "#7dd3fc"}
	BadgeWorkspaceBGPair   = ColorPair{Light: "#e0f2fe", Dark: "#0c4a6e"}
	BadgeConflictBGPair    = ColorPair{Light: "#fee2e2", Dark: "#7f1d1d"}
	BadgeConflictTextPair  = ColorPair{Light: "#991b1b", Dark: "#fecaca"}
	BadgeInheritedBGPair   = ColorPair{Light: "#fef3c7", Dark: "#78350f"}
	BadgeInheritedTextPair = ColorPair{Light: "#92400e", Dark: "#fde68a"}
	BadgeImmutableBGPair   = ColorPair{Light: "#f3f4f6", Dark: "#27272a"}
	BadgeImmutableTextPair = ColorPair{Light: "#374151", Dark: "#d4d4d8"}
	BadgeDivergentBGPair   = ColorPair{Light: "#fae8ff", Dark: "#701a75"}
	BadgeDivergentTextPair = ColorPair{Light: "#86198f", Dark: "#f5d0fe"}

	WarnBannerBGPair       = ColorPair{Light: "#fffbeb", Dark: "#451a03"}
	WarnBannerBorderPair   = ColorPair{Light: "#b45309", Dark: "#f59e0b"}
	WarnBannerTextPair     = ColorPair{Light: "#92400e", Dark: "#fde68a"}
	DangerBannerBGPair     = ColorPair{Light: "#fef2f2", Dark: "#450a0a"}
	DangerBannerBorderPair = ColorPair{Light: "#dc2626", Dark: "#f87171"}
	DangerBannerTextPair   = ColorPair{Light: "#991b1b", Dark: "#fecaca"}
	InfoBannerBGPair       = ColorPair{Light: "#eff6ff", Dark: "#172554"}
	InfoBannerBorderPair   = ColorPair{Light: "#2563eb", Dark: "#60a5fa"}
	InfoBannerTextPair     = ColorPair{Light: "#1e40af", Dark: "#bfdbfe"}

	// SemanticPairs lists all badge and banner text/background pairs checked in tests.
	SemanticPairs = []SemanticBadgePair{
		{Name: "LocalBM", FG: BadgeLocalBMTextPair, BG: BadgeLocalBMBGPair},
		{Name: "RemoteBM", FG: BadgeRemoteBMTextPair, BG: BadgeRemoteBMBGPair},
		{Name: "Tag", FG: BadgeTagTextPair, BG: BadgeTagBGPair},
		{Name: "Workspace", FG: BadgeWorkspaceTextPair, BG: BadgeWorkspaceBGPair},
		{Name: "Conflict", FG: BadgeConflictTextPair, BG: BadgeConflictBGPair},
		{Name: "InheritedConflict", FG: BadgeInheritedTextPair, BG: BadgeInheritedBGPair},
		{Name: "Immutable", FG: BadgeImmutableTextPair, BG: BadgeImmutableBGPair},
		{Name: "Divergent", FG: BadgeDivergentTextPair, BG: BadgeDivergentBGPair},
		{Name: "WarnBanner", FG: WarnBannerTextPair, BG: WarnBannerBGPair},
		{Name: "DangerBanner", FG: DangerBannerTextPair, BG: DangerBannerBGPair},
		{Name: "InfoBanner", FG: InfoBannerTextPair, BG: InfoBannerBGPair},
	}

	// Semantic badge / pill colors.
	BadgeLocalBMText   = BadgeLocalBMTextPair.Adaptive()
	BadgeLocalBMBG     = BadgeLocalBMBGPair.Adaptive()
	BadgeRemoteBMText  = BadgeRemoteBMTextPair.Adaptive()
	BadgeRemoteBMBG    = BadgeRemoteBMBGPair.Adaptive()
	BadgeTagText       = BadgeTagTextPair.Adaptive()
	BadgeTagBG         = BadgeTagBGPair.Adaptive()
	BadgeWorkspaceText = BadgeWorkspaceTextPair.Adaptive()
	BadgeWorkspaceBG   = BadgeWorkspaceBGPair.Adaptive()
	BadgeConflictBG    = BadgeConflictBGPair.Adaptive()
	BadgeConflictText  = BadgeConflictTextPair.Adaptive()
	BadgeInheritedBG   = BadgeInheritedBGPair.Adaptive()
	BadgeInheritedText = BadgeInheritedTextPair.Adaptive()
	BadgeImmutableBG   = BadgeImmutableBGPair.Adaptive()
	BadgeImmutableText = BadgeImmutableTextPair.Adaptive()
	BadgeDivergentBG   = BadgeDivergentBGPair.Adaptive()
	BadgeDivergentText = BadgeDivergentTextPair.Adaptive()

	WarnBannerBG       = WarnBannerBGPair.Adaptive()
	WarnBannerBorder   = WarnBannerBorderPair.Adaptive()
	WarnBannerText     = WarnBannerTextPair.Adaptive()
	DangerBannerBG     = DangerBannerBGPair.Adaptive()
	DangerBannerBorder = DangerBannerBorderPair.Adaptive()
	DangerBannerText   = DangerBannerTextPair.Adaptive()
	InfoBannerBG       = InfoBannerBGPair.Adaptive()
	InfoBannerBorder   = InfoBannerBorderPair.Adaptive()
	InfoBannerText     = InfoBannerTextPair.Adaptive()
)

// Pill returns compact pill styling using bg and fg colors.
func Pill(bg, fg s.Color) s.Attr {
	return s.Of(
		s.Background(bg),
		s.TextColor(fg),
		s.FontSize(TextXS),
		s.FontWeight(s.Medium),
		s.Padding(2, 6),
		s.Radius(RadiusSM),
	)
}
