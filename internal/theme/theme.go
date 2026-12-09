// Package theme defines jj-cliente's adaptive light/dark colors, graph lane
// palette, semantic badge colors, and shared layout style primitives.
package theme

import (
	s "github.com/egoist/mygo/style"
)

// LaneColors provides an 8-color cycle for commit graph lanes and rails.
var LaneColors = []s.Color{
	s.LightDark(s.Hex("#2563eb"), s.Hex("#60a5fa")), // Blue
	s.LightDark(s.Hex("#059669"), s.Hex("#34d399")), // Emerald
	s.LightDark(s.Hex("#d97706"), s.Hex("#fbbf24")), // Amber
	s.LightDark(s.Hex("#7c3aed"), s.Hex("#a78bfa")), // Violet
	s.LightDark(s.Hex("#db2777"), s.Hex("#f472b6")), // Pink
	s.LightDark(s.Hex("#0891b2"), s.Hex("#22d3ee")), // Cyan
	s.LightDark(s.Hex("#dc2626"), s.Hex("#f87171")), // Red
	s.LightDark(s.Hex("#4f46e5"), s.Hex("#818cf8")), // Indigo
}

// LaneColor returns a deterministic adaptive color for graph lane index.
func LaneColor(lane int) s.Color {
	if lane < 0 {
		lane = 0
	}
	return LaneColors[lane%len(LaneColors)]
}

var (
	// Common typography and surface styles.
	Mono       = s.Font("monospace")
	MonoSmall  = s.Of(s.Font("monospace"), s.FontSize(12))
	Muted      = s.TextColor(s.Palette.TextMuted)
	MutedSmall = s.Of(s.TextColor(s.Palette.TextMuted), s.FontSize(12))
	SectionHdr = s.Of(s.FontWeight(s.Semibold), s.FontSize(12), s.TextColor(s.Palette.TextMuted))

	ToolbarStyle = s.Of(
		s.Padding(6, 10),
		s.Gap(8),
		s.Align(s.Center),
		s.Background(s.Palette.Surface),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
	)

	CardStyle = s.Of(
		s.Padding(12),
		s.Gap(8),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Radius(8),
	)

	// Semantic badge / pill colors.
	BadgeLocalBMText   = s.LightDark(s.Hex("#0f766e"), s.Hex("#5eead4"))
	BadgeLocalBMBG     = s.LightDark(s.Hex("#ccfbf1"), s.Hex("#134e4a"))
	BadgeRemoteBMText  = s.LightDark(s.Hex("#1d4ed8"), s.Hex("#93c5fd"))
	BadgeRemoteBMBG    = s.LightDark(s.Hex("#dbeafe"), s.Hex("#1e3a8a"))
	BadgeTagText       = s.LightDark(s.Hex("#6d28d9"), s.Hex("#c4b5fd"))
	BadgeTagBG         = s.LightDark(s.Hex("#ede9fe"), s.Hex("#4c1d95"))
	BadgeWorkspaceText = s.LightDark(s.Hex("#0369a1"), s.Hex("#7dd3fc"))
	BadgeWorkspaceBG   = s.LightDark(s.Hex("#e0f2fe"), s.Hex("#0c4a6e"))
	BadgeConflictBG    = s.LightDark(s.Hex("#fee2e2"), s.Hex("#7f1d1d"))
	BadgeConflictText  = s.LightDark(s.Hex("#b91c1c"), s.Hex("#fca5a5"))
	BadgeInheritedBG   = s.LightDark(s.Hex("#fef3c7"), s.Hex("#78350f"))
	BadgeInheritedText = s.LightDark(s.Hex("#b45309"), s.Hex("#fcd34d"))
	BadgeImmutableBG   = s.LightDark(s.Hex("#f3f4f6"), s.Hex("#27272a"))
	BadgeImmutableText = s.LightDark(s.Hex("#4b5563"), s.Hex("#a1a1aa"))
	BadgeDivergentBG   = s.LightDark(s.Hex("#fae8ff"), s.Hex("#701a75"))
	BadgeDivergentText = s.LightDark(s.Hex("#a21caf"), s.Hex("#f0abfc"))

	WarnBannerBG       = s.LightDark(s.Hex("#fffbeb"), s.Hex("#451a03"))
	WarnBannerBorder   = s.LightDark(s.Hex("#f59e0b"), s.Hex("#b45309"))
	DangerBannerBG     = s.LightDark(s.Hex("#fef2f2"), s.Hex("#450a0a"))
	DangerBannerBorder = s.LightDark(s.Hex("#ef4444"), s.Hex("#b91c1c"))
	InfoBannerBG       = s.LightDark(s.Hex("#eff6ff"), s.Hex("#172554"))
	InfoBannerBorder   = s.LightDark(s.Hex("#3b82f6"), s.Hex("#1d4ed8"))
)

// Pill returns compact pill styling using bg and fg colors.
func Pill(bg, fg s.Color) s.Attr {
	return s.Of(
		s.Background(bg),
		s.TextColor(fg),
		s.FontSize(11),
		s.FontWeight(s.Medium),
		s.Padding(2, 6),
		s.Radius(4),
	)
}
