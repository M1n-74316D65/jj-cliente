// Package evolog renders the commit evolution history tab showing each
// historical version of a change alongside its inter-diff against the previous
// version.
package evolog

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
)

// State holds reactive state and callbacks for the Evolog tab.
type State struct {
	CommitID     *ui.Signal[string]
	Entries      *ui.Signal[[]jj.EvologEntry]
	SelectedIdx  *ui.Signal[int]
	SelectedFile *ui.Signal[int]
	Version      *ui.Signal[int]
	Layout       *ui.Signal[editor.DiffLayout]
	Loading      *ui.Signal[bool]
	ErrMsg       *ui.Signal[string]

	OnCopyCommitID func(commitID string)
}

// NewState initializes reactive signals for the Evolog tab.
func NewState(layout *ui.Signal[editor.DiffLayout]) *State {
	if layout == nil {
		layout = ui.NewSignal(editor.DiffUnified)
	}
	return &State{
		CommitID:     ui.NewSignal(""),
		Entries:      ui.NewSignalFunc([]jj.EvologEntry(nil), nil),
		SelectedIdx:  ui.NewSignal(0),
		SelectedFile: ui.NewSignal(0),
		Version:      ui.NewSignal(0),
		Layout:       layout,
		Loading:      ui.NewSignal(false),
		ErrMsg:       ui.NewSignal(""),
	}
}

// SetResult populates loaded EvologEntry records, preferring the newest version
// that has a non-empty inter-diff or defaulting to version 0.
func (st *State) SetResult(commitID string, entries []jj.EvologEntry, err error) {
	if st == nil {
		return
	}
	st.Loading.Set(false)
	st.CommitID.Set(commitID)
	if err != nil {
		st.ErrMsg.Set(err.Error())
		st.Entries.Set(nil)
		st.SelectedIdx.Set(0)
		st.SelectedFile.Set(0)
		st.Version.Update(func(v int) int { return v + 1 })
		return
	}
	st.ErrMsg.Set("")
	st.Entries.Set(entries)
	st.SelectedIdx.Set(0)
	st.SelectedFile.Set(0)
	st.Version.Update(func(v int) int { return v + 1 })
}

type evoMountKey struct {
	Version int
	Idx     int
	FileIdx int
	Layout  editor.DiffLayout
	Locale  string
}

func shortHash(id string) string {
	id = strings.TrimSpace(id)
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func patchDisplayName(p editor.FilePatch) string {
	if p.NewName != "" {
		return p.NewName
	}
	return p.OldName
}

// View renders the Evolog version list and inter-diff viewer.
func View(st *State) {
	if st == nil {
		return
	}

	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Row().Style(theme.ToolbarStyle, s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				entries := st.Entries.Get()
				if cid := st.CommitID.Get(); cid != "" {
					return i18n.Tf("evolog_headerCid", map[string]any{"id": shortHash(cid), "count": len(entries)})
				}
				return i18n.Tf("evolog_header", map[string]any{"count": len(entries)})
			}).Style(theme.SectionHdr)

			ui.Show(st.Loading.Get, func() {
				ui.Text(func() string { return i18n.T("evolog_loading") }).Style(theme.MutedSmall)
			})
		})

		ui.Show(func() bool { return st.ErrMsg.Get() != "" }, func() {
			ui.Text(st.ErrMsg).Style(s.TextColor(s.Palette.Danger), s.FontSize(12), s.Padding(6, 10))
		})

		// Top/scrollable list of evolution versions.
		ui.Column().Style(
			s.Width(s.Fill),
			s.MaxHeight(175),
			s.Overflow(s.Scroll),
			s.Padding(6, 8),
			s.Gap(4),
			s.Background(s.Palette.Background),
			s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Dynamic(func() {
				_ = i18n.Current()
				entries := st.Entries.Get()
				selIdx := st.SelectedIdx.Get()
				if len(entries) == 0 {
					if !st.Loading.Get() && st.ErrMsg.Get() == "" {
						ui.Text(i18n.TPeek("evolog_empty")).Style(theme.MutedSmall)
					}
					return
				}

				for i, e := range entries {
					idx := i
					entry := e
					shortC := shortHash(entry.Commit.CommitID)
					selected := idx == selIdx

					bg := s.Palette.Surface
					borderCol := s.Palette.Border
					if selected {
						bg = s.RGBA(59, 130, 246, 0.12)
						borderCol = s.Palette.Accent
					}

					opDesc := i18n.TPeek("evolog_importedOp")
					isSnap := false
					ts := entry.Commit.Committer.Timestamp
					if ts == "" {
						ts = entry.Commit.Author.Timestamp
					}
					if entry.Operation != nil {
						if d := strings.TrimSpace(entry.Operation.Description); d != "" {
							opDesc = d
						} else {
							opDesc = i18n.TPeek("oplog_opPlaceholder")
						}
						isSnap = entry.Operation.IsSnapshot
						if entry.Operation.Time.End != "" {
							ts = entry.Operation.Time.End
						}
					}

					subj := entry.Commit.FirstLineSubject()
					if subj == "" {
						subj = i18n.TPeek("evolog_noDescShort")
					}
					hasInterDiff := strings.TrimSpace(entry.InterDiff) != ""

					ui.Column().
						Label("Evolog version "+shortC).
						Style(
							s.Width(s.Fill),
							s.NoShrink(true),
							s.Padding(4, 7),
							s.Gap(2),
							s.Background(bg),
							s.BorderWidth(1),
							s.BorderColor(borderCol),
							s.Radius(5),
						).
						OnClick(func() {
							st.SelectedIdx.Set(idx)
							st.SelectedFile.Set(0)
						}).
						Children(func() {
							ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
								ui.Text(shortC).Style(theme.MonoSmall, s.FontWeight(s.Semibold))
								if hasInterDiff {
									ui.Text(i18n.TPeek("evolog_interDiffBadge")).Style(theme.Pill(theme.BadgeLocalBMBG, theme.BadgeLocalBMText))
								}
								if isSnap {
									ui.Text(i18n.TPeek("evolog_snapshotBadge")).Style(theme.Pill(theme.BadgeImmutableBG, theme.BadgeImmutableText))
								}
								if entry.Operation == nil {
									ui.Text(i18n.TPeek("evolog_importedBadge")).Style(theme.Pill(theme.BadgeTagBG, theme.BadgeTagText))
								}
								if len(entry.Predecessors) > 1 {
									ui.Text(i18n.TfPeek("evolog_predecessors", map[string]any{"count": len(entry.Predecessors)})).Style(theme.MutedSmall)
								}
								ui.Text(opDesc).Style(theme.MutedSmall, s.Grow(1), s.Width(s.Fill), s.Ellipsis("…"))
								if ts != "" {
									ui.Text(ts).Style(theme.MutedSmall, s.NoShrink(true))
								}
							})
							ui.Text(subj).Style(s.FontSize(12), s.Ellipsis("…"))
						})
				}
			})
		})

		// Selected evolution entry inter-diff body.
		ui.DynamicOn(func() evoMountKey {
			return evoMountKey{
				Version: st.Version.Get(),
				Idx:     st.SelectedIdx.Get(),
				FileIdx: st.SelectedFile.Get(),
				Layout:  st.Layout.Get(),
				Locale:  i18n.Current(),
			}
		}, func(k evoMountKey) {
			entries := st.Entries.Peek()
			if len(entries) == 0 || k.Idx < 0 || k.Idx >= len(entries) {
				ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Padding(12)).Children(func() {
					ui.Text(i18n.TPeek("evolog_noSelection")).Style(theme.Muted)
				})
				return
			}
			entry := entries[k.Idx]

			ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Row().Style(
					s.Width(s.Fill),
					s.Padding(6, 10),
					s.Gap(8),
					s.Align(s.Center),
					s.Justify(s.SpaceBetween),
					s.Background(s.Palette.Surface),
					s.BorderWidth(0, 0, 1, 0),
					s.BorderColor(s.Palette.Border),
				).Children(func() {
					ui.Text(i18n.TfPeek("evolog_versionHdr", map[string]any{"id": shortHash(entry.Commit.CommitID)})).Style(theme.MonoSmall, s.FontWeight(s.Semibold))
					ui.Button(i18n.TPeek("evolog_copyCommitID")).Style(s.Padding(2, 8), s.FontSize(11)).OnClick(func() {
						if st.OnCopyCommitID != nil {
							st.OnCopyCommitID(entry.Commit.CommitID)
						}
					})
				})

				rawDiff := strings.TrimRight(entry.InterDiff, "\r\n")
				if strings.TrimSpace(rawDiff) == "" {
					ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Padding(14)).Children(func() {
						ui.Text(i18n.TPeek("evolog_noInterDiff")).Style(theme.MutedSmall)
					})
					return
				}

				patches, err := editor.ParsePatch(entry.InterDiff)
				if err != nil || len(patches) == 0 {
					ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Overflow(s.Scroll), s.Padding(10)).Children(func() {
						ui.Text(rawDiff).Style(theme.MonoSmall).Selectable()
					})
					return
				}

				if len(patches) > 1 {
					ui.Row().Style(s.Width(s.Fill), s.Padding(4, 8), s.Gap(6), s.Wrap(true), s.Background(s.Palette.Background), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
						for pi, fp := range patches {
							pIdx := pi
							name := patchDisplayName(fp)
							if pIdx == k.FileIdx {
								ui.Button(name).Style(s.Padding(2, 8), s.FontSize(11), theme.MonoSmall, s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText)).OnClick(func() {
									st.SelectedFile.Set(pIdx)
								})
							} else {
								ui.Button(name).Style(s.Padding(2, 8), s.FontSize(11), theme.MonoSmall).OnClick(func() {
									st.SelectedFile.Set(pIdx)
								})
							}
						}
					})
				}

				fileIdx := k.FileIdx
				if fileIdx < 0 || fileIdx >= len(patches) {
					fileIdx = 0
				}
				d := &editor.DiffState{Layout: k.Layout}
				d.SetPatch(patches[fileIdx])
				editor.DiffView(d).Style(s.Grow(1), s.Width(s.Fill))
			})
		})
	})
}
