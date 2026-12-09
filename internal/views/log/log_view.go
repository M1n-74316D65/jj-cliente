// Package logview renders the virtualized streaming commit log with revset bar,
// curved graph lane painter, badges, focus-safe keyboard navigation, and context menu.
package logview

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/graph"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
)

// Presets lists quick-select revset chips displayed above the log list.
var Presets = []string{
	"default",
	"::@",
	"mine()",
	"conflicts()",
	"bookmarks()",
	"trunk()..@",
	"all()",
}

// LogItem pairs a CommitNode log row with its precomputed graph layout and display toggles.
type LogItem struct {
	Row           jj.LogRow
	Graph         graph.RowLayout
	MaxLanes      int
	ShowGitRemote bool
	ShowRawGraph  bool
}

// Key returns the row's unique commit ID (never change_id, so divergent copies render independently).
func (i LogItem) Key() string {
	return i.Row.CommitID
}

// BuildItems combines rows and their parsed graph layout into list items.
func BuildItems(rows []jj.LogRow, lay graph.Layout, showGitRemote, showRawGraph bool) []LogItem {
	items := make([]LogItem, len(rows))
	for idx, row := range rows {
		var rl graph.RowLayout
		if idx < len(lay.Rows) {
			rl = lay.Rows[idx]
		}
		items[idx] = LogItem{
			Row:           row,
			Graph:         rl,
			MaxLanes:      lay.MaxLanes,
			ShowGitRemote: showGitRemote,
			ShowRawGraph:  showRawGraph,
		}
	}
	return items
}

// State holds reactive state and callbacks for the Log View pane.
type State struct {
	Items            *ui.Signal[[]LogItem]
	SelectedCommitID *ui.Signal[string]
	SelectedSet      *ui.Set[string]
	RevsetDraft      *ui.Signal[string]
	ActiveRevset     *ui.Signal[string]
	RevsetError      *ui.Signal[string]
	Loading          *ui.Signal[bool]

	RevsetInputEl ui.Element
	ListEl        ui.Element

	OnApplyRevset       func(revset string)
	OnLoadMore          func(lastVisible int)
	OnActivateRow       func(item LogItem)
	OnCopyText          func(text string)
	OnCompareWithWC     func(commitID string)
	OnShowAncestors     func(commitID string)
	OnNewChild          func(commitID string)
	OnNewMerge          func(commitIDs []string)
	OnNewAfter          func(commitID string)
	OnNewBefore         func(commitID string)
	OnEdit              func(row jj.LogRow)
	OnAbandon           func(rows []jj.LogRow, confirm bool)
	OnDuplicate         func(commitIDs []string)
	OnRevert            func(commitIDs []string)
	OnRestoreFromParent func(row jj.LogRow)
	OnParallelize       func(commitIDs []string)
	OnSimplifyParents   func(commitIDs []string)
	OnSquashIntoParent  func(row jj.LogRow)
	OnOpenRebase        func(commitIDs []string)
	OnResolveDivergence func(changeID, commitID string)
}

// AccessibleRowLabel builds a screen-reader label describing change/commit ID,
// flags, bookmarks, workspace tags, and subject.
func AccessibleRowLabel(it LogItem) string {
	r := it.Row
	var parts []string
	cs := r.ChangeShort.Prefix + r.ChangeShort.Rest
	if cs == "" {
		cs = r.ChangeID
	}
	if r.Divergent && r.ChangeOffset != nil {
		cs = fmt.Sprintf("%s/%d", cs, *r.ChangeOffset)
	}
	parts = append(parts, cs)
	if r.WC {
		parts = append(parts, "@")
	}
	for _, w := range r.WorkingCopies {
		parts = append(parts, w+"@")
	}
	for _, b := range r.LocalBookmarks {
		name := b.Name
		if b.Conflict {
			name += "??"
		}
		parts = append(parts, name)
	}
	if r.IsOriginConflict() {
		parts = append(parts, "conflict")
	} else if r.IsInheritedConflict() {
		parts = append(parts, "inherited-conflict")
	}
	if r.Immutable {
		parts = append(parts, "immutable")
	}
	if r.IsRoot() {
		parts = append(parts, "root")
	}
	if r.Empty {
		parts = append(parts, "empty")
	}
	subj := r.Subject
	if subj == "" {
		subj = "(no description set)"
	}
	parts = append(parts, subj)
	return strings.Join(parts, " ")
}

// View renders the revset preset strip, revset filter input, error banner,
// and virtualized revision list.
func View(st *State) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		// Revset bar.
		ui.Column().Style(
			s.Width(s.Fill),
			s.Padding(8),
			s.Gap(6),
			s.Background(s.Palette.Surface),
			s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Row().Style(s.Gap(4), s.Wrap(true), s.Align(s.Center)).Children(func() {
				for _, preset := range Presets {
					p := preset
					ui.Button(p).Style(
						s.Padding(2, 8),
						s.FontSize(11),
						s.When(func() bool { return st.ActiveRevset.Get() == p },
							s.Background(s.Palette.Accent),
							s.TextColor(s.Palette.AccentText),
						),
					).OnClick(func() {
						st.RevsetDraft.Set(p)
						if st.OnApplyRevset != nil {
							st.OnApplyRevset(p)
						}
					})
				}
			})

			ui.Row().Style(s.Gap(6), s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				ui.TextInput(st.RevsetDraft).
					Placeholder(`Revset (default, ::@, mine(), description(substring:"..."))`).
					OnSubmit(func() {
						if st.OnApplyRevset != nil {
							st.OnApplyRevset(st.RevsetDraft.Peek())
						}
					}).
					OnTextKey(func(k ui.TextKey) bool {
						if k.Key == ui.KeyEscape && k.Mods == 0 && st.ListEl.Valid() {
							st.ListEl.Focus()
							return true
						}
						return false
					}).
					Style(s.Grow(1), s.Width(s.Fill)).
					Ref(&st.RevsetInputEl)

				ui.Button("Filter").OnClick(func() {
					if st.OnApplyRevset != nil {
						st.OnApplyRevset(st.RevsetDraft.Peek())
					}
				})
			})
		})

		// Inline revset error banner preserving prior valid rows.
		ui.Show(func() bool { return st.RevsetError.Get() != "" }, func() {
			ui.Column().Style(
				s.Width(s.Fill),
				s.Padding(8, 10),
				s.Gap(2),
				s.Background(theme.DangerBannerBG),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(theme.DangerBannerBorder),
			).Children(func() {
				ui.Text(st.RevsetError).Style(s.TextColor(s.Palette.Danger), s.FontSize(12))
				ui.Text(`Tip: description() uses glob matching; use description(substring:"text") for substrings.`).
					Style(theme.MutedSmall)
			})
		})

		// Empty state (not shown while loading or showing prior valid rows).
		ui.Show(func() bool {
			return len(st.Items.Get()) == 0 && !st.Loading.Get() && st.RevsetError.Get() == ""
		}, func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(24), s.Align(s.Center), s.Gap(4)).Children(func() {
				ui.Text("No matching revisions").Style(theme.Muted)
			})
		})

		// Virtualized revision list (always mounted when rows exist; hidden if empty & idle).
		listEl := ui.List(st.Items, LogItem.Key, func(it LogItem, r ui.ListRow) {
			renderRow(st, it, r)
		}).
			RowHeight(54).
			Select(st.SelectedCommitID).
			SelectMany(st.SelectedSet).
			NearEnd(50).
			EndReached(func(last int) {
				if st.OnLoadMore != nil {
					st.OnLoadMore(last)
				}
			}).
			OnActivate(func(it LogItem) {
				if st.OnActivateRow != nil {
					st.OnActivateRow(it)
				}
			}).
			RowLabel(AccessibleRowLabel).
			Label("Revisions").
			Style(s.Grow(1), s.Width(s.Fill))

		listEl.OnKey(func(e ui.KeyEvent) bool {
			if ui.Current().FocusTakesText() {
				return false
			}
			if e.Key == ui.KeyR && e.Mods == ui.Shift {
				if it, ok := selectedItem(st); ok && st.OnOpenRebase != nil {
					sel := selectedRows(st, it.Row)
					if !anyRoot(sel) && !anyImmutable(sel) {
						st.OnOpenRebase(rowCommitIDs(sel))
						return true
					}
				}
				return false
			}
			if e.Mods != 0 {
				return false
			}
			switch e.Key {
			case ui.KeyJ:
				moveSelection(st, +1)
				return true
			case ui.KeyK:
				moveSelection(st, -1)
				return true
			case ui.KeySlash:
				if st.RevsetInputEl.Valid() {
					st.RevsetInputEl.Focus()
					return true
				}
			case ui.KeyG:
				jumpToWorkingCopy(st)
				return true
			case ui.KeyN:
				if it, ok := selectedItem(st); ok && st.OnNewChild != nil {
					st.OnNewChild(it.Key())
					return true
				}
			case ui.KeyE:
				if it, ok := selectedItem(st); ok && !it.Row.IsRoot() && st.OnEdit != nil {
					st.OnEdit(it.Row)
					return true
				}
			case ui.KeyA:
				if it, ok := selectedItem(st); ok && st.OnAbandon != nil {
					sel := selectedRows(st, it.Row)
					if !anyRoot(sel) && !anyImmutable(sel) {
						st.OnAbandon(sel, true)
						return true
					}
				}
			case ui.KeyD:
				if it, ok := selectedItem(st); ok && st.OnDuplicate != nil {
					sel := selectedRows(st, it.Row)
					if !anyRoot(sel) {
						st.OnDuplicate(rowCommitIDs(sel))
						return true
					}
				}
			case ui.KeyS:
				if it, ok := selectedItem(st); ok && !it.Row.IsRoot() && !it.Row.Immutable && len(it.Row.Parents) > 0 && st.OnSquashIntoParent != nil {
					st.OnSquashIntoParent(it.Row)
					return true
				}
			}
			return false
		}).Ref(&st.ListEl)
	})
}

func renderRow(st *State, it LogItem, r ui.ListRow) {
	row := it.Row
	isRoot := row.IsRoot()

	r.Element().ContextMenu(func(m *ui.Menu) {
		sel := selectedRows(st, row)
		ids := rowCommitIDs(sel)
		multi := len(sel) >= 2
		hasRoot := anyRoot(sel)
		hasImm := anyImmutable(sel)
		hasParent := len(row.Parents) > 0

		m.Item("Copy Change ID").OnClick(func() {
			if st.OnCopyText != nil {
				st.OnCopyText(row.ChangeID)
			}
		})
		m.Item("Copy Commit ID").OnClick(func() {
			if st.OnCopyText != nil {
				st.OnCopyText(row.CommitID)
			}
		})
		m.Item("Compare with @").Disabled(row.WC).OnClick(func() {
			if st.OnCompareWithWC != nil {
				st.OnCompareWithWC(row.CommitID)
			}
		})
		m.Item("Show Ancestors").OnClick(func() {
			if st.OnShowAncestors != nil {
				st.OnShowAncestors(row.CommitID)
			}
		})
		m.Separator()
		m.Item("New child").Disabled(st.OnNewChild == nil).OnClick(func() {
			if st.OnNewChild != nil {
				st.OnNewChild(row.CommitID)
			}
		})
		m.Item("New merge").Disabled(!multi || st.OnNewMerge == nil).OnClick(func() {
			if st.OnNewMerge != nil {
				st.OnNewMerge(ids)
			}
		})
		m.Item("New after").Disabled(isRoot || st.OnNewAfter == nil).OnClick(func() {
			if st.OnNewAfter != nil {
				st.OnNewAfter(row.CommitID)
			}
		})
		m.Item("New before").Disabled(isRoot || st.OnNewBefore == nil).OnClick(func() {
			if st.OnNewBefore != nil {
				st.OnNewBefore(row.CommitID)
			}
		})
		m.Separator()
		m.Item("Edit").Disabled(isRoot || st.OnEdit == nil).OnClick(func() {
			if st.OnEdit != nil {
				st.OnEdit(row)
			}
		})
		m.Item("Abandon").Danger().Disabled(hasRoot || hasImm || st.OnAbandon == nil).OnClick(func() {
			if st.OnAbandon != nil {
				st.OnAbandon(sel, len(sel) > 1)
			}
		})
		m.Item("Duplicate").Disabled(hasRoot || st.OnDuplicate == nil).OnClick(func() {
			if st.OnDuplicate != nil {
				st.OnDuplicate(ids)
			}
		})
		m.Item("Revert").Disabled(hasRoot || st.OnRevert == nil).OnClick(func() {
			if st.OnRevert != nil {
				st.OnRevert(ids)
			}
		})
		m.Item("Restore from parent…").Disabled(isRoot || row.Immutable || !hasParent || st.OnRestoreFromParent == nil).OnClick(func() {
			if st.OnRestoreFromParent != nil {
				st.OnRestoreFromParent(row)
			}
		})
		m.Item("Parallelize").Disabled(!multi || hasRoot || hasImm || st.OnParallelize == nil).OnClick(func() {
			if st.OnParallelize != nil {
				st.OnParallelize(ids)
			}
		})
		m.Item("Simplify parents").Disabled(hasRoot || hasImm || st.OnSimplifyParents == nil).OnClick(func() {
			if st.OnSimplifyParents != nil {
				st.OnSimplifyParents(ids)
			}
		})
		m.Item("Squash into parent").Disabled(isRoot || row.Immutable || !hasParent || st.OnSquashIntoParent == nil).OnClick(func() {
			if st.OnSquashIntoParent != nil {
				st.OnSquashIntoParent(row)
			}
		})
		m.Item("Rebase…").Disabled(hasRoot || hasImm || st.OnOpenRebase == nil).OnClick(func() {
			if st.OnOpenRebase != nil {
				st.OnOpenRebase(ids)
			}
		})
		m.Item("Resolve divergence…").Disabled(!row.Divergent || st.OnResolveDivergence == nil).OnClick(func() {
			if st.OnResolveDivergence != nil {
				st.OnResolveDivergence(row.ChangeID, row.CommitID)
			}
		})
	})

	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(0, 8),
		s.Gap(8),
		s.Align(s.Center),
	).Children(func() {
		GraphCell(it.Graph, it.MaxLanes, it.ShowRawGraph)

		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Gap(3)).Children(func() {
			// Line 1: IDs + bookmarks + workspace + conflict/state badges.
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(false)).Children(func() {
				changePrefix := row.ChangeShort.Prefix
				changeRest := row.ChangeShort.Rest
				if changePrefix == "" && len(row.ChangeID) >= 8 {
					changePrefix = row.ChangeID[:8]
				} else if changePrefix == "" {
					changePrefix = row.ChangeID
				}
				if row.Divergent && row.ChangeOffset != nil {
					changeRest += fmt.Sprintf("/%d", *row.ChangeOffset)
				}

				ui.Row().Style(s.Gap(0), s.NoShrink(true)).Children(func() {
					ui.Text(changePrefix).Style(theme.MonoSmall, s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent))
					if changeRest != "" {
						ui.Text(changeRest).Style(theme.MonoSmall, theme.Muted)
					}
				})

				commitTxt := row.CommitShort.Prefix + row.CommitShort.Rest
				if commitTxt == "" && len(row.CommitID) >= 8 {
					commitTxt = row.CommitID[:8]
				}
				ui.Text(commitTxt).Style(theme.MonoSmall, theme.Muted, s.NoShrink(true))

				if row.WC && len(row.WorkingCopies) == 0 {
					ui.Text("@").Style(theme.Pill(theme.BadgeWorkspaceBG, theme.BadgeWorkspaceText), s.NoShrink(true))
				}
				for _, wsName := range row.WorkingCopies {
					ui.Text(wsName+"@").Style(theme.Pill(theme.BadgeWorkspaceBG, theme.BadgeWorkspaceText), s.NoShrink(true))
				}

				for _, bm := range row.LocalBookmarks {
					label := bm.Name
					bg, fg := theme.BadgeLocalBMBG, theme.BadgeLocalBMText
					if bm.Conflict {
						label += "??"
						bg, fg = theme.BadgeConflictBG, theme.BadgeConflictText
					}
					ui.Text(label).Style(theme.Pill(bg, fg), s.NoShrink(true))
				}

				for _, rbm := range row.RemoteBookmarks {
					if rbm.Remote == "git" && !it.ShowGitRemote {
						continue
					}
					label := rbm.Name + "@" + rbm.Remote
					if rbm.AheadCount != nil && *rbm.AheadCount > 0 {
						label += fmt.Sprintf(" ↑%d", *rbm.AheadCount)
					}
					bg, fg := theme.BadgeRemoteBMBG, theme.BadgeRemoteBMText
					if rbm.Conflict {
						label += "??"
						bg, fg = theme.BadgeConflictBG, theme.BadgeConflictText
					}
					ui.Text(label).Style(theme.Pill(bg, fg), s.NoShrink(true))
				}

				for _, tag := range row.Tags {
					ui.Text(tag.Name).Style(theme.Pill(theme.BadgeTagBG, theme.BadgeTagText), s.NoShrink(true))
				}

				if row.IsOriginConflict() {
					ui.Text("conflict").Style(theme.Pill(theme.BadgeConflictBG, theme.BadgeConflictText), s.NoShrink(true))
				} else if row.IsInheritedConflict() {
					ui.Text("inherited conflict").Style(theme.Pill(theme.BadgeInheritedBG, theme.BadgeInheritedText), s.NoShrink(true))
				}

				if row.Divergent {
					divEl := ui.Text("divergent").Style(theme.Pill(theme.BadgeDivergentBG, theme.BadgeDivergentText), s.NoShrink(true))
					if st.OnResolveDivergence != nil {
						divEl.OnClick(func() {
							st.OnResolveDivergence(row.ChangeID, row.CommitID)
						})
					}
				}
				if isRoot {
					ui.Text("root").Style(theme.Pill(theme.BadgeImmutableBG, theme.BadgeImmutableText), s.NoShrink(true))
				} else if row.Immutable {
					ui.Text("immutable").Style(theme.Pill(theme.BadgeImmutableBG, theme.BadgeImmutableText), s.NoShrink(true))
				}
				if row.Hidden {
					ui.Text("hidden").Style(theme.Pill(theme.BadgeImmutableBG, theme.BadgeImmutableText), s.NoShrink(true))
				}
			})

			// Line 2: subject + empty marker + author.
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
				subj := row.Subject
				if subj == "" {
					subj = "(no description set)"
				}
				if row.Empty {
					subj = "(empty) " + subj
				}
				subjStyle := s.Of(s.FontSize(13), s.Grow(1), s.Width(s.Fill), s.Ellipsis("…"))
				if row.Subject == "" || row.Empty {
					subjStyle = s.Of(subjStyle, theme.Muted)
				}
				ui.Text(subj).Style(subjStyle)

				if row.Author.Name != "" {
					ui.Text(row.Author.Name).Style(theme.MutedSmall, s.NoShrink(true))
				}
			})
		})
	})
}

func moveSelection(st *State, delta int) {
	items := st.Items.Peek()
	if len(items) == 0 {
		return
	}
	cur := st.SelectedCommitID.Peek()
	idx := -1
	for i, it := range items {
		if it.Key() == cur {
			idx = i
			break
		}
	}
	next := 0
	if idx >= 0 {
		next = idx + delta
	} else if delta < 0 {
		next = len(items) - 1
	}
	if next < 0 {
		next = 0
	}
	if next >= len(items) {
		next = len(items) - 1
	}
	st.SelectedCommitID.Set(items[next].Key())
}

func jumpToWorkingCopy(st *State) {
	items := st.Items.Peek()
	for _, it := range items {
		if it.Row.WC {
			st.SelectedCommitID.Set(it.Key())
			return
		}
	}
}

func selectedItem(st *State) (LogItem, bool) {
	if st == nil || st.Items == nil || st.SelectedCommitID == nil {
		return LogItem{}, false
	}
	cur := st.SelectedCommitID.Peek()
	if cur == "" {
		return LogItem{}, false
	}
	for _, it := range st.Items.Peek() {
		if it.Key() == cur {
			return it, true
		}
	}
	return LogItem{}, false
}

func selectedRows(st *State, fallback jj.LogRow) []jj.LogRow {
	if st != nil && st.SelectedSet != nil && st.Items != nil &&
		fallback.CommitID != "" &&
		st.SelectedSet.PeekHas(fallback.CommitID) &&
		st.SelectedSet.PeekLen() > 1 {
		var rows []jj.LogRow
		for _, it := range st.Items.Peek() {
			if st.SelectedSet.PeekHas(it.Key()) {
				rows = append(rows, it.Row)
			}
		}
		if len(rows) > 0 {
			return rows
		}
	}
	return []jj.LogRow{fallback}
}

func rowCommitIDs(rows []jj.LogRow) []string {
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		if r.CommitID != "" {
			ids = append(ids, r.CommitID)
		}
	}
	return ids
}

func anyRoot(rows []jj.LogRow) bool {
	for _, r := range rows {
		if r.IsRoot() {
			return true
		}
	}
	return false
}

func anyImmutable(rows []jj.LogRow) bool {
	for _, r := range rows {
		if r.Immutable || r.IsRoot() {
			return true
		}
	}
	return false
}
