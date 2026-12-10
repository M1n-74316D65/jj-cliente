// Package divergence renders the triage modal for divergent changes, listing
// copies sharing a change_id, showing interdiff patches, and exposing Converge,
// Abandon Copy, and Keep Both actions.
package divergence

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
)

// State manages reactive modal state for resolving a divergent change_id.
type State struct {
	Open             *ui.Signal[bool]
	ChangeID         *ui.Signal[string]
	Copies           *ui.Signal[[]jj.CommitDetails]
	SelectedCommitID *ui.Signal[string]
	CompareCommitID  *ui.Signal[string]
	InterdiffFiles   *ui.Signal[[]repo.FileDiff]
	SelectedFile     *ui.Signal[string]
	DiffVersion      *ui.Signal[int]
	Loading          *ui.Signal[bool]
	LoadingDiff      *ui.Signal[bool]
	ErrMsg           *ui.Signal[string]

	OnSelectPair  func(fromRev, toRev string)
	OnConverge    func(changeID string)
	OnAbandonCopy func(commitID string)
}

// NewState creates initialized divergence triage modal signals.
func NewState() *State {
	return &State{
		Open:             ui.NewSignal(false),
		ChangeID:         ui.NewSignal(""),
		Copies:           ui.NewSignalFunc([]jj.CommitDetails(nil), nil),
		SelectedCommitID: ui.NewSignal(""),
		CompareCommitID:  ui.NewSignal(""),
		InterdiffFiles:   ui.NewSignalFunc([]repo.FileDiff(nil), nil),
		SelectedFile:     ui.NewSignal(""),
		DiffVersion:      ui.NewSignal(0),
		Loading:          ui.NewSignal(false),
		LoadingDiff:      ui.NewSignal(false),
		ErrMsg:           ui.NewSignal(""),
	}
}

// ResetForOpen initializes signals to load copies for changeID/preferredCommitID.
func (st *State) ResetForOpen(changeID, preferredCommitID string) {
	if st == nil {
		return
	}
	st.ChangeID.Set(changeID)
	st.Copies.Set(nil)
	st.SelectedCommitID.Set(preferredCommitID)
	st.CompareCommitID.Set("")
	st.InterdiffFiles.Set(nil)
	st.SelectedFile.Set("")
	st.DiffVersion.Update(func(v int) int { return v + 1 })
	st.ErrMsg.Set("")
	st.Loading.Set(true)
	st.LoadingDiff.Set(false)
	st.Open.Set(true)
}

// SetCopies populates the loaded copies, picks initial primary/compare copies,
// and triggers OnSelectPair when at least two copies exist.
func (st *State) SetCopies(copies []jj.CommitDetails, err error) {
	if st == nil {
		return
	}
	st.Loading.Set(false)
	if err != nil {
		st.ErrMsg.Set(err.Error())
		st.Copies.Set(nil)
		return
	}
	st.ErrMsg.Set("")
	st.Copies.Set(copies)

	sel := st.SelectedCommitID.Peek()
	selFound := false
	for _, c := range copies {
		if c.CommitID == sel && sel != "" {
			selFound = true
			break
		}
	}
	if !selFound && len(copies) > 0 {
		sel = copies[0].CommitID
		st.SelectedCommitID.Set(sel)
	}

	cmp := st.CompareCommitID.Peek()
	cmpValid := false
	for _, c := range copies {
		if c.CommitID == cmp && cmp != "" && cmp != sel {
			cmpValid = true
			break
		}
	}
	if !cmpValid {
		cmp = ""
		for _, c := range copies {
			if c.CommitID != sel {
				cmp = c.CommitID
				break
			}
		}
		st.CompareCommitID.Set(cmp)
	}

	if sel != "" && cmp != "" && st.OnSelectPair != nil {
		st.LoadingDiff.Set(true)
		st.OnSelectPair(cmp, sel)
	}
}

// SetInterdiff populates the loaded interdiff patches.
func (st *State) SetInterdiff(files []repo.FileDiff, err error) {
	if st == nil {
		return
	}
	st.LoadingDiff.Set(false)
	if err != nil {
		st.ErrMsg.Set(err.Error())
		st.InterdiffFiles.Set(nil)
		st.SelectedFile.Set("")
		st.DiffVersion.Update(func(v int) int { return v + 1 })
		return
	}
	st.InterdiffFiles.Set(files)
	if len(files) > 0 {
		cur := st.SelectedFile.Peek()
		keep := false
		for _, f := range files {
			if f.DisplayPath() == cur {
				keep = true
				break
			}
		}
		if !keep {
			st.SelectedFile.Set(files[0].DisplayPath())
		}
	} else {
		st.SelectedFile.Set("")
	}
	st.DiffVersion.Update(func(v int) int { return v + 1 })
}

type interdiffKey struct {
	From    string
	To      string
	File    string
	DiffVer int
	Locale  string
}

// View renders the divergence triage modal inside ui.Dialog.
func View(st *State) {
	if st == nil {
		return
	}
	ui.Dialog(st.Open, func(panel ui.Element) {
		panel.Style(
			s.Width(820),
			s.MaxWidth(920),
			s.Padding(16),
			s.Gap(12),
			s.Background(s.Palette.Surface),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.BorderStrong),
			s.Radius(10),
		)

		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.Text(func() string { return i18n.T("divergence_title") }).Style(s.FontSize(16), s.FontWeight(s.Bold))
				ui.Text(func() string {
					return i18n.Tf("divergence_subtitle", map[string]any{"id": shortChange(st.ChangeID.Get())})
				}).Style(theme.MutedSmall)
			})
			ui.Button(func() string { return i18n.T("common_close") }).Style(s.Padding(4, 10)).OnClick(func() {
				st.Open.Set(false)
			})
		})

		ui.Show(func() bool { return st.ErrMsg.Get() != "" }, func() {
			ui.Text(st.ErrMsg).Style(s.TextColor(s.Palette.Danger), s.FontSize(12))
		})

		ui.Show(st.Loading.Get, func() {
			ui.Text(func() string { return i18n.T("divergence_loading") }).Style(theme.Muted)
		})

		ui.Dynamic(func() {
			_ = i18n.Current()
			copies := st.Copies.Get()
			if len(copies) == 0 {
				return
			}
			selID := st.SelectedCommitID.Get()
			cmpID := st.CompareCommitID.Get()

			ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.MaxHeight(190), s.Overflow(s.Scroll)).Children(func() {
				for _, copyDet := range copies {
					c := copyDet
					isSel := c.CommitID == selID
					isCmp := c.CommitID == cmpID
					offsetStr := ""
					if c.ChangeOffset != nil {
						offsetStr = fmt.Sprintf("/%d", *c.ChangeOffset)
					}
					shortC := c.CommitShort.Prefix + c.CommitShort.Rest
					if shortC == "" && len(c.CommitID) >= 8 {
						shortC = c.CommitID[:8]
					}
					subj := strings.TrimSpace(c.Description)
					if subj == "" {
						subj = i18n.TPeek("common_noDescription")
					} else if nl := strings.IndexByte(subj, '\n'); nl >= 0 {
						subj = subj[:nl]
					}

					bg := s.Palette.Background
					border := s.Palette.Border
					if isSel {
						bg = s.Palette.SurfaceHover
						border = s.Palette.Accent
					}

					ui.Row().Style(
						s.Width(s.Fill),
						s.Padding(8, 10),
						s.Gap(8),
						s.Align(s.Center),
						s.Background(bg),
						s.BorderWidth(1),
						s.BorderColor(border),
						s.Radius(6),
					).Children(func() {
						ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Gap(2)).Children(func() {
							ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
								ui.Text(shortChange(c.ChangeID)+offsetStr).Style(theme.MonoSmall, s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent))
								ui.Text(shortC).Style(theme.MonoSmall, theme.Muted)
								if c.WC {
									ui.Text("@").Style(theme.Pill(theme.BadgeWorkspaceBG, theme.BadgeWorkspaceText))
								}
								if isSel {
									ui.Text(i18n.TPeek("divergence_selectedBadge")).Style(theme.Pill(theme.BadgeLocalBMBG, theme.BadgeLocalBMText))
								}
								if isCmp {
									ui.Text(i18n.TPeek("divergence_compareBaseBadge")).Style(theme.Pill(theme.BadgeRemoteBMBG, theme.BadgeRemoteBMText))
								}
							})
							ui.Text(subj).Style(s.FontSize(13), s.Ellipsis("…"))
							meta := c.Author.Name
							if c.Author.Timestamp != "" {
								if meta != "" {
									meta += " · "
								}
								meta += c.Author.Timestamp
							}
							if meta != "" {
								ui.Text(meta).Style(theme.MutedSmall)
							}
						})

						ui.Row().Style(s.Gap(4)).Children(func() {
							ui.Button(i18n.TPeek("divergence_select")).Style(s.Padding(2, 8), s.FontSize(11)).Disabled(isSel).OnClick(func() {
								oldSel := st.SelectedCommitID.Peek()
								st.SelectedCommitID.Set(c.CommitID)
								nextCmp := st.CompareCommitID.Peek()
								if nextCmp == c.CommitID {
									nextCmp = oldSel
									st.CompareCommitID.Set(nextCmp)
								}
								if nextCmp != "" && st.OnSelectPair != nil {
									st.LoadingDiff.Set(true)
									st.OnSelectPair(nextCmp, c.CommitID)
								}
							})
							ui.Button(i18n.TPeek("divergence_compare")).Style(s.Padding(2, 8), s.FontSize(11)).Disabled(isCmp || isSel).OnClick(func() {
								st.CompareCommitID.Set(c.CommitID)
								targetSel := st.SelectedCommitID.Peek()
								if targetSel != "" && st.OnSelectPair != nil {
									st.LoadingDiff.Set(true)
									st.OnSelectPair(c.CommitID, targetSel)
								}
							})
						})
					})
				}
			})
		})

		// Interdiff file selector and viewer.
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text(func() string {
					from := st.CompareCommitID.Get()
					to := st.SelectedCommitID.Get()
					if from == "" || to == "" {
						return i18n.T("divergence_interdiff")
					}
					return i18n.Tf("divergence_interdiffPair", map[string]any{"from": shortChange(from), "to": shortChange(to)})
				}).Style(theme.SectionHdr)
				ui.Show(st.LoadingDiff.Get, func() {
					ui.Text(func() string { return i18n.T("divergence_loadingDiff") }).Style(theme.MutedSmall)
				})
			})

			ui.Dynamic(func() {
				files := st.InterdiffFiles.Get()
				if len(files) == 0 {
					return
				}
				selFile := st.SelectedFile.Get()
				ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
					for _, fd := range files {
						p := fd.DisplayPath()
						active := p == selFile
						ui.Button(p).Style(
							s.Padding(2, 8),
							s.FontSize(11),
							s.When(active,
								s.Background(s.Palette.Accent),
								s.TextColor(s.Palette.AccentText),
							),
						).OnClick(func() {
							st.SelectedFile.Set(p)
						})
					}
				})
			})

			ui.DynamicOn(func() interdiffKey {
				return interdiffKey{
					From:    st.CompareCommitID.Get(),
					To:      st.SelectedCommitID.Get(),
					File:    st.SelectedFile.Get(),
					DiffVer: st.DiffVersion.Get(),
					Locale:  i18n.Current(),
				}
			}, func(_ interdiffKey) {
				files := st.InterdiffFiles.Peek()
				if len(files) == 0 {
					if !st.Loading.Peek() && !st.LoadingDiff.Peek() {
						ui.Text(i18n.TPeek("divergence_noDiff")).Style(theme.Muted, s.Padding(8))
					}
					return
				}
				target := st.SelectedFile.Peek()
				var chosen *repo.FileDiff
				for i := range files {
					if files[i].DisplayPath() == target {
						chosen = &files[i]
						break
					}
				}
				if chosen == nil {
					chosen = &files[0]
				}
				if chosen.Patch == nil {
					msg := chosen.Reason
					if msg == "" {
						msg = i18n.TfPeek("divergence_noPatch", map[string]any{"path": chosen.DisplayPath()})
					}
					ui.Text(msg).Style(theme.Muted, s.Padding(8))
					return
				}
				ds := &editor.DiffState{
					Layout: editor.DiffUnified,
				}
				ds.SetPatch(*chosen.Patch)
				editor.DiffView(ds).Style(
					s.Width(s.Fill),
					s.Height(220),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
					s.Radius(6),
				)
			})
		})

		// Footer actions.
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Button(func() string { return i18n.T("divergence_abandonCopy") }).Style(
				s.Padding(4, 10),
				s.TextColor(s.Palette.Danger),
			).Disabled(func() bool {
				return st.SelectedCommitID.Get() == ""
			}).OnClick(func() {
				cid := st.SelectedCommitID.Peek()
				if cid != "" && st.OnAbandonCopy != nil {
					st.Open.Set(false)
					st.OnAbandonCopy(cid)
				}
			})

			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Button(func() string { return i18n.T("divergence_keepBoth") }).Style(s.Padding(4, 10)).OnClick(func() {
					st.Open.Set(false)
				})
				ui.Button(func() string { return i18n.T("divergence_converge") }).Style(
					s.Padding(4, 12),
					s.Background(s.Palette.Accent),
					s.TextColor(s.Palette.AccentText),
					s.Radius(6),
				).Disabled(func() bool {
					return st.ChangeID.Get() == "" || st.OnConverge == nil
				}).OnClick(func() {
					chg := st.ChangeID.Peek()
					if chg != "" && st.OnConverge != nil {
						st.Open.Set(false)
						st.OnConverge(chg)
					}
				})
			})
		})
	})
}

func shortChange(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
