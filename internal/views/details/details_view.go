// Package details renders the selected revision header, cryptographic signature
// status, conflict attribution, and full commit description.
package details

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
	"github.com/M1n-74316D65/jj-cliente/internal/views/describe"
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
		s.Padding(12),
		s.Gap(8),
		s.Background(s.Palette.Surface),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Dynamic(func() {
			_ = i18n.Current()
			errMsg := errSig.Get()
			isLoading := loading.Get()
			bundle := rev.Get()

			if errMsg != "" && bundle == nil {
				ui.Text(i18n.TfPeek("details_loadFailed", map[string]any{"err": errMsg})).Style(s.TextColor(s.Palette.Danger), s.FontSize(12))
				return
			}
			if bundle == nil {
				if isLoading {
					ui.Text(i18n.TPeek("details_loading")).Style(theme.Muted)
				} else {
					ui.Text(i18n.TPeek("details_selectHint")).Style(theme.Muted)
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

			// Header row: IDs + Copy actions + status badges.
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true), s.Width(s.Fill)).Children(func() {
				ui.Text(i18n.TPeek("log_rowChange")+" "+shortChange).Style(theme.Mono, s.FontWeight(s.Bold))
				ui.Button(i18n.TPeek("details_copyChangeID")).Style(s.Padding(2, 8), s.FontSize(11)).OnClick(func() {
					if onCopy != nil {
						onCopy(d.ChangeID)
					}
				})
				ui.Text("Commit "+shortCommit).Style(theme.MonoSmall, theme.Muted)
				ui.Button(i18n.TPeek("details_copyCommitID")).Style(s.Padding(2, 8), s.FontSize(11)).OnClick(func() {
					if onCopy != nil {
						onCopy(d.CommitID)
					}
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
					s.Width(s.Fill),
					s.Padding(6, 10),
					s.Background(theme.DangerBannerBG),
					s.BorderWidth(1),
					s.BorderColor(theme.DangerBannerBorder),
					s.Radius(6),
				).Children(func() {
					ui.Text(i18n.TPeek("details_originConflict")).
						Style(s.TextColor(theme.DangerBannerText), s.FontSize(12))
				})
			} else if d.IsInheritedConflict() {
				ui.Row().Role(ui.RoleAlert).Style(
					s.Width(s.Fill),
					s.Padding(6, 10),
					s.Background(theme.WarnBannerBG),
					s.BorderWidth(1),
					s.BorderColor(theme.WarnBannerBorder),
					s.Radius(6),
				).Children(func() {
					ui.Text(i18n.TPeek("details_inheritedConflict")).
						Style(s.TextColor(theme.WarnBannerText), s.FontSize(12))
				})
			}

			// Parents & Author/Committer metadata.
			ui.Row().Style(s.Gap(12), s.Wrap(true), s.Align(s.Center)).Children(func() {
				if d.Author.Name != "" || d.Author.Email != "" {
					ui.Text(fmt.Sprintf("Author: %s <%s> (%s)", d.Author.Name, d.Author.Email, d.Author.Timestamp)).
						Style(theme.MutedSmall)
				}
				if d.Committer.Timestamp != "" && d.Committer.Timestamp != d.Author.Timestamp {
					ui.Text(fmt.Sprintf("Committer: %s <%s> (%s)", d.Committer.Name, d.Committer.Email, d.Committer.Timestamp)).
						Style(theme.MutedSmall)
				}
			})

			if len(d.Parents) > 0 {
				ui.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
					ui.Text(i18n.TPeek("details_parents")).Style(theme.MutedSmall)
					for _, pid := range d.Parents {
						parentID := pid
						short := parentID
						if len(short) > 8 {
							short = short[:8]
						}
						ui.Button(short).Style(theme.MonoSmall, s.Padding(1, 6)).OnClick(func() {
							if onSelectCommit != nil {
								onSelectCommit(parentID)
							}
						})
					}
				})
			}

			if descState != nil {
				return
			}

			desc := strings.TrimRight(d.Description, "\r\n")
			if desc == "" {
				desc = i18n.TPeek("common_noDescription")
			}
			ui.Text(desc).Style(
				s.FontSize(13),
				s.Padding(6, 8),
				s.Background(s.Palette.Background),
				s.BorderWidth(1),
				s.BorderColor(s.Palette.Border),
				s.Radius(6),
				s.MaxHeight(140),
				s.Overflow(s.Scroll),
			).Selectable()
		})

		if descState != nil {
			describe.View(descState)
		}
	})
}
