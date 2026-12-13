// Package bookmarks renders the Bookmarks sidebar tab displaying local and
// remote bookmarks, ahead/tracking badges, CRUD actions, draggable bookmark
// handles, and a multi-target conflict resolution picker (`name??`).
package bookmarks

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/icons"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
)

// DragPayload carries a local bookmark name when dragged onto a commit row to
// move the bookmark (`jj bookmark move -t <commitID> -- <name>`).
type DragPayload struct {
	Name string
}

// State holds reactive bookmark list state and user action callbacks.
type State struct {
	Bookmarks        *ui.Signal[[]jj.BookmarkRef]
	SelectedCommitID *ui.Signal[string]
	ShowGitRemote    *ui.Signal[bool]
	Loading          *ui.Signal[bool]
	ErrMsg           *ui.Signal[string]
	BeginnerHints    *ui.Signal[bool]

	NewName    *ui.Signal[string]
	RenameOpen *ui.Signal[bool]
	RenameOld  *ui.Signal[string]
	RenameNew  *ui.Signal[string]

	OnCreate       func(name, rev string)
	OnSet          func(name, rev string)
	OnMove         func(name, toRev string)
	OnRename       func(oldName, newName string)
	OnDelete       func(name string)
	OnForget       func(name string)
	OnTrack        func(target string)
	OnUntrack      func(target string)
	OnSelectCommit func(commitID string)
	ReadOnly       func() bool
}

// NewState initializes reactive signals for the Bookmarks panel.
func NewState(selectedCommitID *ui.Signal[string], showGitRemote *ui.Signal[bool]) *State {
	if selectedCommitID == nil {
		selectedCommitID = ui.NewSignal("")
	}
	if showGitRemote == nil {
		showGitRemote = ui.NewSignal(false)
	}
	return &State{
		Bookmarks:        ui.NewSignalFunc([]jj.BookmarkRef(nil), nil),
		SelectedCommitID: selectedCommitID,
		ShowGitRemote:    showGitRemote,
		Loading:          ui.NewSignal(false),
		ErrMsg:           ui.NewSignal(""),
		NewName:          ui.NewSignal(""),
		RenameOpen:       ui.NewSignal(false),
		RenameOld:        ui.NewSignal(""),
		RenameNew:        ui.NewSignal(""),
	}
}

// SetBookmarks updates the loaded bookmark list and clears Loading.
func (st *State) SetBookmarks(bms []jj.BookmarkRef, err error) {
	if st == nil {
		return
	}
	st.Loading.Set(false)
	if err != nil {
		st.ErrMsg.Set(err.Error())
		return
	}
	st.ErrMsg.Set("")
	st.Bookmarks.Set(bms)
}

func (st *State) isReadOnly() bool {
	return st != nil && st.ReadOnly != nil && st.ReadOnly()
}

func (st *State) createFromInput() {
	if st == nil || st.OnCreate == nil || st.isReadOnly() {
		return
	}
	name := strings.TrimSpace(st.NewName.Peek())
	if name == "" {
		return
	}
	rev := st.SelectedCommitID.Peek()
	if rev == "" {
		rev = "@"
	}
	st.NewName.Set("")
	st.OnCreate(name, rev)
}

func (st *State) targetRev() string {
	rev := st.SelectedCommitID.Peek()
	if rev == "" {
		return "@"
	}
	return rev
}

// View renders the Bookmarks creation bar, local bookmarks (with conflict
// resolution options), remote bookmarks, and the rename dialog.
func View(st *State) {
	if st == nil {
		return
	}

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		// Create bookmark bar targeting selected revision or @.
		ui.DynamicOn(i18n.Locale.Get, func(string) {
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(theme.Space2),
				s.Gap(theme.Space2),
				s.Align(s.Center),
				s.Background(theme.SurfaceBG),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(theme.HairlineBorder),
			).Children(func() {
				icons.XS(icons.GitBranch).Style(s.TextColor(theme.TextMuted), s.Shrink(0))
				ui.TextInput(st.NewName).
					Placeholder(i18n.TPeek("bookmarks_placeholder")).
					OnSubmit(st.createFromInput).
					Label("New bookmark name").
					Style(s.Grow(1), s.Width(s.Fill))

				ui.Button(i18n.TPeek("bookmarks_create")).Style(
					s.Padding(theme.Space1, theme.Space3),
					s.FontSize(theme.TextSM),
					s.FontWeight(s.Medium),
					s.Background(theme.Accent),
					s.TextColor(s.Palette.AccentText),
					s.Radius(theme.RadiusMD),
				).Disabled(st.isReadOnly).OnClick(st.createFromInput)
			})
		})

		ui.Show(func() bool { return st.BeginnerHints != nil && st.BeginnerHints.Get() }, func() {
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(theme.Space2, theme.Space3),
				s.Gap(6),
				s.Align(s.Center),
				s.Background(theme.ChromeBG),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(theme.HairlineBorder),
			).Children(func() {
				icons.XS(icons.HelpCircle).Style(s.TextColor(theme.AccentLink), s.Shrink(0))
				ui.Text(func() string { return i18n.T("hint_bookmarksGit") }).Style(theme.MutedSmall, s.Grow(1))
			})
		})

		ui.Show(func() bool { return st.ErrMsg.Get() != "" }, func() {
			ui.Text(st.ErrMsg).Style(
				s.TextColor(s.Palette.Danger),
				s.FontSize(12),
				s.Padding(6, 10),
			)
		})

		ui.Dynamic(func() {
			_ = i18n.Current()
			bms := st.Bookmarks.Get()
			showGit := st.ShowGitRemote.Get()
			loading := st.Loading.Get()
			_ = st.isReadOnly()

			var locals, remotes []jj.BookmarkRef
			for _, bm := range bms {
				if bm.Remote == "" {
					locals = append(locals, bm)
				} else if bm.Remote != "git" || showGit {
					remotes = append(remotes, bm)
				}
			}

			ui.Column().Style(
				s.Grow(1),
				s.Width(s.Fill),
				s.Padding(8),
				s.Gap(10),
				s.Overflow(s.Scroll),
			).Children(func() {
				if len(locals) == 0 && len(remotes) == 0 {
					msg := i18n.TPeek("bookmarks_empty")
					if loading {
						msg = i18n.TPeek("bookmarks_loading")
					}
					ui.Column().Style(s.Width(s.Fill), s.Padding(theme.Space6, theme.Space4), s.Align(s.Center), s.Gap(theme.Space2)).Children(func() {
						icons.LG(icons.GitBranch).Style(s.TextColor(theme.TextMuted))
						ui.Text(msg).Style(theme.Muted)
					})
					return
				}

				ui.Text(i18n.TfPeek("bookmarks_localCount", map[string]any{"count": len(locals)})).Style(theme.SectionHdr)
				for _, bmRef := range locals {
					bm := bmRef
					renderLocalBookmark(st, bm)
				}

				if len(remotes) > 0 {
					ui.Text(i18n.TfPeek("bookmarks_remoteCount", map[string]any{"count": len(remotes)})).Style(theme.SectionHdr, s.Padding(6, 0, 0, 0))
					for _, bmRef := range remotes {
						bm := bmRef
						renderRemoteBookmark(st, bm)
					}
				}
			})
		})
	})

	ui.Dialog(st.RenameOpen, func(panel ui.Element) {
		panel.Style(
			s.Width(380),
			s.Padding(16),
			s.Gap(10),
			s.Background(s.Palette.Surface),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.BorderStrong),
			s.Radius(10),
		)
		ui.DynamicOn(i18n.Locale.Get, func(string) {
			ui.Text(func() string {
				return i18n.TPeek("bookmarks_rename") + " " + st.RenameOld.Get()
			}).Style(s.FontSize(14), s.FontWeight(s.Bold))

			ui.TextInput(st.RenameNew).
				Placeholder(i18n.TPeek("bookmarks_renamePlaceholder")).
				OnSubmit(func() {
					if st.isReadOnly() {
						return
					}
					oldName := st.RenameOld.Peek()
					newName := strings.TrimSpace(st.RenameNew.Peek())
					if oldName != "" && newName != "" && st.OnRename != nil {
						st.RenameOpen.Set(false)
						st.OnRename(oldName, newName)
					}
				}).
				Label("Rename bookmark input").
				Style(s.Width(s.Fill))

			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				ui.Button(i18n.TPeek("common_cancel")).Style(s.Padding(3, 10)).OnClick(func() {
					st.RenameOpen.Set(false)
				})
				ui.Button(i18n.TPeek("bookmarks_saveRename")).Style(
					s.Padding(3, 10),
					s.Background(s.Palette.Accent),
					s.TextColor(s.Palette.AccentText),
					s.Radius(5),
				).Disabled(st.isReadOnly).OnClick(func() {
					if st.isReadOnly() {
						return
					}
					oldName := st.RenameOld.Peek()
					newName := strings.TrimSpace(st.RenameNew.Peek())
					if oldName != "" && newName != "" && st.OnRename != nil {
						st.RenameOpen.Set(false)
						st.OnRename(oldName, newName)
					}
				})
			})
		})
	})
}

func renderLocalBookmark(st *State, bm jj.BookmarkRef) {
	readOnly := st.isReadOnly()
	borderColor := s.Palette.Border
	if bm.Conflict {
		borderColor = s.Palette.Danger
	}
	card := ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(8),
		s.Gap(6),
		s.Background(s.Palette.Background),
		s.BorderWidth(1),
		s.BorderColor(borderColor),
		s.Radius(6),
	)
	if !readOnly {
		card.Drag(DragPayload{Name: bm.Name})
	}

	card.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
				title := bm.Name
				bg, fg := theme.BadgeLocalBMBG, theme.BadgeLocalBMText
				if bm.Conflict {
					title += "??"
					bg, fg = theme.BadgeConflictBG, theme.BadgeConflictText
				}
				ui.Text(title).Style(theme.Pill(bg, fg))

				for _, tgt := range bm.Target {
					if tgt == nil {
						ui.Text(i18n.TPeek("bookmarks_deletedSide")).Style(theme.MutedSmall)
						continue
					}
					hash := *tgt
					hashBtn := ui.Text(shortHash(hash)).Style(theme.MonoSmall, s.TextColor(s.Palette.Accent))
					if st.OnSelectCommit != nil {
						hashBtn.OnClick(func() {
							st.OnSelectCommit(hash)
						})
					}
				}
			})

			ui.Row().Style(s.Gap(4), s.Wrap(true)).Children(func() {
				ui.Button(i18n.TPeek("bookmarks_set")).Label("Set "+bm.Name).Style(s.Padding(1, 6), s.FontSize(11)).Disabled(readOnly).OnClick(func() {
					if !st.isReadOnly() && st.OnSet != nil {
						st.OnSet(bm.Name, st.targetRev())
					}
				})
				ui.Button(i18n.TPeek("bookmarks_move")).Label("Move "+bm.Name).Style(s.Padding(1, 6), s.FontSize(11)).Disabled(readOnly).OnClick(func() {
					if !st.isReadOnly() && st.OnMove != nil {
						st.OnMove(bm.Name, st.targetRev())
					}
				})
				ui.Button(i18n.TPeek("bookmarks_rename")).Label("Rename "+bm.Name).Style(s.Padding(1, 6), s.FontSize(11)).Disabled(readOnly).OnClick(func() {
					if st.isReadOnly() {
						return
					}
					st.RenameOld.Set(bm.Name)
					st.RenameNew.Set(bm.Name)
					st.RenameOpen.Set(true)
				})
				ui.Button(i18n.TPeek("bookmarks_delete")).Label("Delete "+bm.Name).Style(s.Padding(1, 6), s.FontSize(11), s.TextColor(s.Palette.Danger)).Disabled(readOnly).OnClick(func() {
					if !st.isReadOnly() && st.OnDelete != nil {
						st.OnDelete(bm.Name)
					}
				})
				ui.Button(i18n.TPeek("bookmarks_forget")).Label("Forget "+bm.Name).Style(s.Padding(1, 6), s.FontSize(11)).Disabled(readOnly).OnClick(func() {
					if !st.isReadOnly() && st.OnForget != nil {
						st.OnForget(bm.Name)
					}
				})
			})
		})

		if bm.Conflict {
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				ui.Text("Resolve conflict ("+bm.Name+"??):").Style(
					s.FontSize(11),
					s.FontWeight(s.Semibold),
					s.TextColor(s.Palette.Danger),
				)
				ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
					for _, tgt := range bm.Target {
						if tgt == nil {
							ui.Button(i18n.TPeek("bookmarks_deleteBookmark")).Label("Delete conflicted "+bm.Name).Style(
								s.Padding(2, 8),
								s.FontSize(11),
								s.TextColor(s.Palette.Danger),
							).Disabled(readOnly).OnClick(func() {
								if !st.isReadOnly() && st.OnDelete != nil {
									st.OnDelete(bm.Name)
								}
							})
							continue
						}
						targetHash := *tgt
						ui.Button("Move to "+shortHash(targetHash)).Label("Resolve "+bm.Name+" to "+shortHash(targetHash)).Style(
							s.Padding(2, 8),
							s.FontSize(11),
							s.Background(s.Palette.SurfaceHover),
						).Disabled(readOnly).OnClick(func() {
							if !st.isReadOnly() && st.OnSet != nil {
								st.OnSet(bm.Name, targetHash)
							}
						})
					}
				})
			})
		}
	})
}

func renderRemoteBookmark(st *State, bm jj.BookmarkRef) {
	readOnly := st.isReadOnly()
	symbol := bm.Name + "@" + bm.Remote
	ui.Row().Style(
		s.Width(s.Fill),
		s.Padding(8),
		s.Gap(6),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Background(s.Palette.Background),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Radius(6),
	).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
			label := symbol
			bg, fg := theme.BadgeRemoteBMBG, theme.BadgeRemoteBMText
			if bm.Conflict {
				label += "??"
				bg, fg = theme.BadgeConflictBG, theme.BadgeConflictText
			}
			ui.Text(label).Style(theme.Pill(bg, fg))

			if bm.Tracked {
				ui.Text(i18n.TPeek("bookmarks_tracked")).Style(theme.MutedSmall)
			} else {
				ui.Text(i18n.TPeek("bookmarks_untracked")).Style(theme.MutedSmall)
			}
			if bm.Tracked && bm.AheadCount != nil && *bm.AheadCount > 0 {
				ui.Text(fmt.Sprintf("↑%d", *bm.AheadCount)).Style(theme.MonoSmall, s.TextColor(s.Palette.Warning))
			} else if bm.Synced && bm.Tracked {
				ui.Text(i18n.TPeek("bookmarks_synced")).Style(theme.MutedSmall)
			}
		})

		ui.Row().Style(s.Gap(4)).Children(func() {
			if bm.Tracked {
				ui.Button(i18n.TPeek("bookmarks_untrack")).Label("Untrack "+symbol).Style(s.Padding(1, 6), s.FontSize(11)).Disabled(readOnly).OnClick(func() {
					if !st.isReadOnly() && st.OnUntrack != nil {
						st.OnUntrack(symbol)
					}
				})
			} else {
				ui.Button(i18n.TPeek("bookmarks_track")).Label("Track "+symbol).Style(s.Padding(1, 6), s.FontSize(11)).Disabled(readOnly).OnClick(func() {
					if !st.isReadOnly() && st.OnTrack != nil {
						st.OnTrack(symbol)
					}
				})
			}
		})
	})
}

func shortHash(h string) string {
	if len(h) > 8 {
		return h[:8]
	}
	return h
}
