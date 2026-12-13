// Package details renders the selected revision header, cryptographic signature
// status, conflict attribution, and full commit description.
package details

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/icons"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
	"github.com/M1n-74316D65/jj-cliente/internal/views/describe"
)

var (
	idChipStyle = s.Of(
		s.Height(22),
		s.Padding(0, 7),
		s.Gap(5),
		s.Align(s.Center),
		s.Radius(theme.RadiusSM),
		s.Background(theme.CanvasBG),
		s.BorderWidth(1),
		s.BorderColor(theme.HairlineBorder),
		s.Hover(s.Background(theme.SurfaceHoverBG), s.BorderColor(theme.StrongBorder)),
		s.Pressed(s.Background(theme.SurfacePressedBG)),
		theme.FocusRing,
	)

	parentChipStyle = s.Of(
		s.Height(20),
		s.Padding(0, 6),
		s.Align(s.Center),
		s.Radius(theme.RadiusSM),
		s.Background(theme.CanvasBG),
		s.BorderWidth(1),
		s.BorderColor(theme.HairlineBorder),
		s.TextColor(theme.TextPrimary),
		s.Hover(s.Background(theme.SurfaceHoverBG), s.BorderColor(theme.StrongBorder)),
		s.Pressed(s.Background(theme.SurfacePressedBG)),
		theme.FocusRing,
	)
)

// View renders commit details for the currently selected revision.
func View(
	rev *ui.Signal[*repo.RevisionBundle],
	loading *ui.Signal[bool],
	errSig *ui.Signal[string],
	onCopy func(string),
	onSelectCommit func(string),
	descState *describe.State,
	onResolveDivergence ...func(changeID, commitID string),
) {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(10, theme.Space3),
		s.Gap(theme.Space2),
		s.Background(theme.SurfaceBG),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(theme.HairlineBorder),
	).Children(func() {
		ui.Dynamic(func() {
			_ = i18n.Current()
			errMsg := errSig.Get()
			isLoading := loading.Get()
			bundle := rev.Get()

			if errMsg != "" && bundle == nil {
				ui.Row().Role(ui.RoleAlert).Style(
					theme.CompactBanner(theme.DangerBannerBG, theme.DangerBannerBorder, theme.DangerBannerText),
					s.Radius(theme.RadiusMD),
					s.BorderWidth(1),
				).Children(func() {
					icons.XS(icons.AlertTriangle).Style(s.TextColor(theme.DangerBannerText), s.Shrink(0))
					ui.Text(i18n.TfPeek("details_loadFailed", map[string]any{"err": errMsg})).
						Style(s.TextColor(theme.DangerBannerText), s.FontSize(theme.TextSM))
				})
				return
			}
			if bundle == nil {
				if isLoading {
					ui.Row().Style(s.Gap(theme.Space2), s.Align(s.Center), s.Padding(theme.Space1, 0)).Children(func() {
						ui.Spinner().Style(s.FontSize(theme.TextXS), s.TextColor(theme.TextMuted))
						ui.Text(i18n.TPeek("details_loading")).Style(theme.MutedSmall)
					})
				} else {
					ui.Row().Style(s.Gap(theme.Space2), s.Align(s.Center), s.Padding(theme.Space1, 0)).Children(func() {
						icons.SM(icons.GitCommit).Style(s.TextColor(theme.TextMuted))
						ui.Text(i18n.TPeek("details_selectHint")).Style(theme.MutedSmall)
					})
				}
				return
			}

			d := bundle.Details
			shortChange := d.ChangeShort.Prefix + d.ChangeShort.Rest
			if shortChange == "" {
				shortChange = d.ChangeID
			}
			if d.Divergent && d.ChangeOffset != nil {
				shortChange = fmt.Sprintf("%s/%d", shortChange, *d.ChangeOffset)
			}
			shortCommit := d.CommitShort.Prefix + d.CommitShort.Rest
			if shortCommit == "" {
				shortCommit = d.CommitID
			}

			// Header row: inline click-to-copy Change ID & Commit ID chips + semantic badges.
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true), s.Width(s.Fill)).Children(func() {
				copyChangeLabel := i18n.TPeek("details_copyChangeID")
				ui.ButtonBase().
					Label(copyChangeLabel).
					Tooltip(copyChangeLabel + " · " + d.ChangeID).
					Style(idChipStyle).
					OnClick(func() {
						if onCopy != nil {
							onCopy(d.ChangeID)
						}
					}).
					Children(func() {
						ui.Text(i18n.TPeek("log_rowChange")+" "+shortChange).Style(
							theme.MonoTabular,
							s.FontWeight(s.Semibold),
							s.TextColor(theme.TextPrimary),
						)
						icons.XS(icons.Copy).Style(s.TextColor(theme.TextMuted))
					})

				copyCommitLabel := i18n.TPeek("details_copyCommitID")
				ui.ButtonBase().
					Label(copyCommitLabel).
					Tooltip(copyCommitLabel + " · " + d.CommitID).
					Style(idChipStyle).
					OnClick(func() {
						if onCopy != nil {
							onCopy(d.CommitID)
						}
					}).
					Children(func() {
						ui.Text("Commit "+shortCommit).Style(
							theme.MonoTabular,
							s.TextColor(theme.TextMuted),
						)
						icons.XS(icons.Copy).Style(s.TextColor(theme.TextMuted))
					})

				if d.Signature != nil {
					sigText := fmt.Sprintf("Signature: %s", d.Signature.Status)
					if d.Signature.Key != "" {
						sigText += " (" + d.Signature.Key + ")"
					}
					sigBG, sigFG := theme.BadgeLocalBMBG, theme.BadgeLocalBMText
					if !strings.EqualFold(d.Signature.Status, "good") {
						sigBG, sigFG = theme.BadgeInheritedBG, theme.BadgeInheritedText
					}
					ui.Text(sigText).Style(theme.Pill(sigBG, sigFG))
				}

				if d.IsRoot() {
					ui.Text("root (immutable)").Style(theme.Pill(theme.BadgeImmutableBG, theme.BadgeImmutableText))
				} else if d.Immutable {
					ui.Text(i18n.TPeek("log_badgeImmutable")).Style(theme.Pill(theme.BadgeImmutableBG, theme.BadgeImmutableText))
				}
				if d.Divergent {
					divEl := ui.Text(i18n.TPeek("log_badgeDivergent")).Style(theme.Pill(theme.BadgeDivergentBG, theme.BadgeDivergentText))
					if len(onResolveDivergence) > 0 && onResolveDivergence[0] != nil {
						cb := onResolveDivergence[0]
						divEl.OnClick(func() {
							cb(d.ChangeID, d.CommitID)
						})
					}
				}
			})

			// Origin vs inherited conflict attribution banner.
			if d.IsOriginConflict() {
				ui.Row().Role(ui.RoleAlert).Style(
					theme.CompactBanner(theme.DangerBannerBG, theme.DangerBannerBorder, theme.DangerBannerText),
					s.Radius(theme.RadiusMD),
					s.BorderWidth(1),
				).Children(func() {
					icons.XS(icons.AlertTriangle).Style(s.TextColor(theme.DangerBannerText), s.Shrink(0))
					ui.Text(i18n.TPeek("details_originConflict")).
						Style(s.TextColor(theme.DangerBannerText), s.FontSize(theme.TextSM))
				})
			} else if d.IsInheritedConflict() {
				ui.Row().Role(ui.RoleAlert).Style(
					theme.CompactBanner(theme.WarnBannerBG, theme.WarnBannerBorder, theme.WarnBannerText),
					s.Radius(theme.RadiusMD),
					s.BorderWidth(1),
				).Children(func() {
					icons.XS(icons.AlertTriangle).Style(s.TextColor(theme.WarnBannerText), s.Shrink(0))
					ui.Text(i18n.TPeek("details_inheritedConflict")).
						Style(s.TextColor(theme.WarnBannerText), s.FontSize(theme.TextSM))
				})
			}

			// Compact metadata row: author, human-readable timestamp, committer (if different), and clickable parent chips.
			ui.Row().Style(s.Gap(theme.Space3), s.Wrap(true), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
				if d.Author.Name != "" || d.Author.Email != "" {
					readableTime := theme.FormatReadableTime(d.Author.Timestamp)
					authorRow := ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
						if d.Author.Name != "" {
							ui.Text(d.Author.Name).Style(s.FontSize(theme.TextXS), s.FontWeight(s.Medium), s.TextColor(theme.TextPrimary))
						}
						if d.Author.Email != "" {
							ui.Text("<" + d.Author.Email + ">").Style(theme.MutedSmall)
						}
						if readableTime != "" {
							ui.Text("·").Style(s.FontSize(theme.TextXS), s.TextColor(theme.TextMuted))
							ui.Text(readableTime).Style(theme.MutedSmall, theme.Tabular)
						}
					})
					if d.Author.Timestamp != "" {
						authorRow.Tooltip(d.Author.Timestamp)
					}
				}
				if d.Committer.Timestamp != "" && d.Committer.Timestamp != d.Author.Timestamp {
					committerTime := theme.FormatReadableTime(d.Committer.Timestamp)
					ui.Text(fmt.Sprintf("Committer: %s <%s> · %s", d.Committer.Name, d.Committer.Email, committerTime)).
						Style(theme.MutedSmall).
						Tooltip(d.Committer.Timestamp)
				}
				if len(d.Parents) > 0 {
					ui.Row().Style(s.Gap(4), s.Wrap(true), s.Align(s.Center)).Children(func() {
						ui.Text(i18n.TPeek("details_parents")).Style(theme.MutedSmall)
						for _, pid := range d.Parents {
							parentID := pid
							short := parentID
							if len(short) > 8 {
								short = short[:8]
							}
							ui.ButtonBase().
								Label(short).
								Tooltip(parentID).
								Style(parentChipStyle).
								OnClick(func() {
									if onSelectCommit != nil {
										onSelectCommit(parentID)
									}
								}).
								Children(func() {
									ui.Text(short).Style(theme.MonoXS)
								})
						}
					})
				}
			})

			if descState != nil {
				return
			}

			desc := strings.TrimRight(d.Description, "\r\n")
			if desc == "" {
				desc = i18n.TPeek("common_noDescription")
			}
			ui.Text(desc).Style(
				s.FontSize(theme.TextMD),
				s.Padding(6, theme.Space2),
				s.Background(theme.CanvasBG),
				s.BorderWidth(1),
				s.BorderColor(theme.HairlineBorder),
				s.Radius(theme.RadiusMD),
				s.MaxHeight(120),
				s.Overflow(s.Scroll),
			).Selectable()
		})

		if descState != nil {
			describe.View(descState)
		}
	})
}
