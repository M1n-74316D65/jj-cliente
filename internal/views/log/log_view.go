// Package logview renders the virtualized streaming commit log with revset bar,
// curved graph lane painter, badges, focus-safe keyboard navigation, and context menu.
package logview

import (
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/graph"
	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/icons"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/keymap"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
	"github.com/M1n-74316D65/jj-cliente/internal/views/bookmarks"
)

var (
	presetChipStyle = s.Of(
		s.Height(20),
		s.Padding(0, 6),
		s.Radius(theme.RadiusSM),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(theme.CanvasBG),
		s.BorderWidth(1),
		s.BorderColor(theme.HairlineBorder),
		s.TextColor(theme.TextMuted),
		s.Hover(s.Background(theme.SurfaceHoverBG), s.TextColor(theme.TextPrimary)),
		s.Pressed(s.Background(theme.SurfacePressedBG)),
		theme.FocusRing,
	)

	presetChipActiveStyle = s.Of(
		s.Background(theme.RowSelectedBG),
		s.BorderColor(theme.RowSelectedBorder),
		s.TextColor(theme.AccentLink),
	)

	filterBtnStyle = s.Of(
		s.Height(26),
		s.Padding(0, theme.Space2),
		s.Radius(theme.RadiusMD),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Shrink(0),
		s.Background(theme.CanvasBG),
		s.BorderWidth(1),
		s.BorderColor(theme.StrongBorder),
		s.TextColor(theme.TextPrimary),
		s.Hover(s.Background(theme.SurfaceHoverBG)),
		s.Pressed(s.Background(theme.SurfacePressedBG)),
		theme.FocusRing,
	)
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

	OnApplyRevset        func(revset string)
	OnLoadMore           func(lastVisible int)
	OnActivateRow        func(item LogItem)
	OnCopyText           func(text string)
	OnCompareWithWC      func(commitID string)
	OnShowAncestors      func(commitID string)
	OnNewChild           func(commitID string)
	OnNewMerge           func(commitIDs []string)
	OnNewAfter           func(commitID string)
	OnNewBefore          func(commitID string)
	OnEdit               func(row jj.LogRow)
	OnAbandon            func(rows []jj.LogRow, confirm bool)
	OnDuplicate          func(commitIDs []string)
	OnRevert             func(commitIDs []string)
	OnRestoreFromParent  func(row jj.LogRow)
	OnParallelize        func(commitIDs []string)
	OnSimplifyParents    func(commitIDs []string)
	OnSquashIntoParent   func(row jj.LogRow)
	OnSplit              func(row jj.LogRow)
	OnSquashInteractive  func(row jj.LogRow)
	OnRestoreInteractive func(row jj.LogRow)
	OnDiffEdit           func(row jj.LogRow)
	OnOpenRebase         func(commitIDs []string)
	OnResolveDivergence  func(changeID, commitID string)
	OnResolveConflicts   func(row jj.LogRow)

	HoverTargetCommit *ui.Signal[string]
	HoverZone         *ui.Signal[DropZone]
	HoverCommand      *ui.Signal[string]
	OnDropRevisions   func(sourceIDs []string, targetCommitID string, zone DropZone, action DropAction)
	OnDropBookmark    func(bookmarkName, targetCommitID string)
	Presets           *ui.Signal[[]string]
	Keymap            *keymap.Map
	OnFocusDescribe   func()
	OnFocusBookmarks  func()
	OnNextConflict    func()
	OnPrevConflict    func()
	ReadOnly          func() bool
	BeginnerHints     *ui.Signal[bool]
}

func presetTooltipKey(preset string) string {
	switch strings.TrimSpace(preset) {
	case "default":
		return "hint_preset_default"
	case "all()":
		return "hint_preset_all"
	case "mine()":
		return "hint_preset_mine"
	case "bookmarks()":
		return "hint_preset_bookmarks"
	case "conflicts()":
		return "hint_preset_conflicts"
	case "ancestors(@)", "::@":
		return "hint_preset_ancestors"
	case "trunk()..@":
		return "hint_preset_trunkToWC"
	default:
		return ""
	}
}

func isReadOnly(st *State) bool {
	return st != nil && st.ReadOnly != nil && st.ReadOnly()
}

// AccessibleRowLabel builds a screen-reader label describing change/commit ID,
// flags, author, bookmarks, workspace tags, and subject.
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
	if cs != "" {
		parts = append(parts, i18n.TPeek("log_rowChange")+" "+cs)
	}
	if r.Author.Name != "" {
		parts = append(parts, r.Author.Name)
	}
	if r.WC {
		parts = append(parts, "@")
	}
	for _, w := range r.WorkingCopies {
		parts = append(parts, w+"@")
	}
	if len(r.LocalBookmarks) > 0 {
		var bms []string
		for _, b := range r.LocalBookmarks {
			name := b.Name
			if b.Conflict {
				name += "??"
			}
			bms = append(bms, name)
		}
		parts = append(parts, i18n.TPeek("log_rowBookmarks")+" "+strings.Join(bms, " "))
	}
	if r.IsOriginConflict() {
		parts = append(parts, i18n.TPeek("log_badgeConflict"))
	} else if r.IsInheritedConflict() {
		parts = append(parts, strings.ReplaceAll(i18n.TPeek("log_badgeInheritedConflict"), " ", "-"))
	}
	if r.Divergent {
		parts = append(parts, i18n.TPeek("log_badgeDivergent"))
	}
	if r.Immutable {
		parts = append(parts, i18n.TPeek("log_badgeImmutable"))
	}
	if r.IsRoot() {
		parts = append(parts, i18n.TPeek("log_badgeRoot"))
	}
	if r.Empty {
		parts = append(parts, strings.Trim(i18n.TPeek("log_emptyPrefix"), "()"))
	}
	subj := r.Subject
	if subj == "" {
		subj = i18n.TPeek("common_noDescription")
	}
	parts = append(parts, subj)
	return strings.Join(parts, " ")
}

// View renders the revset preset strip, revset filter input, error banner,
// and virtualized revision list.
func View(st *State) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		// Revset bar: filter input first, compact single-row preset pills below.
		ui.DynamicOn(i18n.Locale.Get, func(string) {
			ui.Column().Style(
				s.Width(s.Fill),
				s.Padding(theme.Space2, theme.Space2),
				s.Gap(5),
				s.Background(theme.SurfaceBG),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(theme.HairlineBorder),
			).Children(func() {
				ui.Row().Style(s.Gap(5), s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					icons.XS(icons.Filter).Style(s.TextColor(theme.TextMuted), s.Shrink(0))
					ui.TextInput(st.RevsetDraft).
						Placeholder(i18n.TPeek("log_revsetPlaceholder")).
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
						Style(s.Grow(1), s.Width(s.Fill), theme.MonoSmall).
						Ref(&st.RevsetInputEl)

					ui.ButtonBase().
						Label(i18n.TPeek("log_filter")).
						Style(filterBtnStyle).
						OnClick(func() {
							if st.OnApplyRevset != nil {
								st.OnApplyRevset(st.RevsetDraft.Peek())
							}
						}).
						Children(func() {
							ui.Text(i18n.TPeek("log_filter")).Style(
								s.FontSize(theme.TextSM),
								s.FontWeight(s.Medium),
								s.NoWrap(true),
							)
						})
				})

				ui.Dynamic(func() {
					presets := Presets
					if st.Presets != nil {
						presets = st.Presets.Get()
					}
					ui.Row().Style(s.Gap(3), s.Wrap(true), s.Align(s.Center)).Children(func() {
						for _, preset := range presets {
							p := preset
							btn := ui.ButtonBase().
								Label(p).
								Style(
									presetChipStyle,
									s.When(func() bool { return st.ActiveRevset.Get() == p }, presetChipActiveStyle),
								)
							if tipKey := presetTooltipKey(p); tipKey != "" {
								btn.Tooltip(i18n.TPeek(tipKey))
							}
							btn.
								OnClick(func() {
									st.RevsetDraft.Set(p)
									if st.OnApplyRevset != nil {
										st.OnApplyRevset(p)
									}
								}).
								Children(func() {
									ui.Text(p).Style(
										theme.MonoXS,
										s.NoWrap(true),
										s.When(func() bool { return st.ActiveRevset.Get() == p }, s.FontWeight(s.Semibold)),
									)
								})
						}
					})
				})
			})
		})

		// Inline revset error banner preserving prior valid rows.
		ui.Show(func() bool { return st.RevsetError.Get() != "" }, func() {
			ui.Column().Role(ui.RoleAlert).Style(
				s.Width(s.Fill),
				s.Padding(theme.Space2, theme.Space3),
				s.Gap(2),
				s.Background(theme.DangerBannerBG),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(theme.DangerBannerBorder),
			).Children(func() {
				ui.Row().Style(s.Gap(theme.Space2), s.Align(s.Center)).Children(func() {
					icons.XS(icons.AlertTriangle).Style(s.TextColor(theme.DangerBannerText), s.Shrink(0))
					ui.Text(st.RevsetError).Style(s.TextColor(theme.DangerBannerText), s.FontSize(theme.TextSM), s.FontWeight(s.Medium))
				})
				ui.Text(func() string { return i18n.T("log_revsetTip") }).
					Style(theme.MutedSmall)
			})
		})

		// Empty state (not shown while loading or showing prior valid rows).
		ui.Show(func() bool {
			return len(st.Items.Get()) == 0 && !st.Loading.Get() && st.RevsetError.Get() == ""
		}, func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(theme.Space8, theme.Space4), s.Align(s.Center), s.Gap(theme.Space2)).Children(func() {
				icons.LG(icons.Search).Style(s.TextColor(theme.TextMuted))
				ui.Text(func() string { return i18n.T("log_noMatching") }).Style(theme.Muted)
				ui.Show(func() bool { return st.ActiveRevset.Get() != "default" && st.OnApplyRevset != nil }, func() {
					ui.ButtonBase().
						Label("default").
						Style(filterBtnStyle).
						OnClick(func() {
							st.RevsetDraft.Set("default")
							st.OnApplyRevset("default")
						}).
						Children(func() {
							ui.Text("default").Style(theme.MonoXS, s.FontWeight(s.Medium))
						})
				})
			})
		})

		// Virtualized revision list (always mounted when rows exist; hidden if empty & idle).
		listEl := ui.List(st.Items, LogItem.Key, func(it LogItem, r ui.ListRow) {
			renderRow(st, it, r)
		}).
			RowHeight(54).
			Select(st.SelectedCommitID).
			SelectMany(st.SelectedSet).
			DragRows(func(indices []int) any {
				return dragPayloadForIndices(st, indices)
			}).
			DragLabel(func(indices []int) string {
				if p, ok := dragPayloadForIndices(st, indices).(DragPayload); ok {
					return p.Label
				}
				return ""
			}).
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
			km := st.Keymap
			if km == nil {
				km = keymap.DefaultMap()
			}
			ro := isReadOnly(st)

			switch {
			case km.MatchSingle(keymap.ActionLogRebase, e):
				if ro {
					return true
				}
				if it, ok := selectedItem(st); ok && st.OnOpenRebase != nil {
					sel := selectedRows(st, it.Row)
					if !anyRoot(sel) && !anyImmutable(sel) {
						st.OnOpenRebase(rowCommitIDs(sel))
						return true
					}
				}
			case km.MatchSingle(keymap.ActionLogSplit, e):
				if ro {
					return true
				}
				if it, ok := selectedItem(st); ok && !it.Row.IsRoot() && !it.Row.Immutable && st.OnSplit != nil {
					st.OnSplit(it.Row)
					return true
				}
			case km.MatchSingle(keymap.ActionLogDown, e):
				moveSelection(st, +1)
				return true
			case km.MatchSingle(keymap.ActionLogUp, e):
				moveSelection(st, -1)
				return true
			case km.MatchSingle(keymap.ActionLogFocusRevset, e):
				if st.RevsetInputEl.Valid() {
					st.RevsetInputEl.Focus()
					return true
				}
			case km.MatchSingle(keymap.ActionLogJumpWC, e):
				jumpToWorkingCopy(st)
				return true
			case km.MatchSingle(keymap.ActionLogNew, e):
				if ro {
					return true
				}
				if it, ok := selectedItem(st); ok && st.OnNewChild != nil {
					st.OnNewChild(it.Key())
					return true
				}
			case km.MatchSingle(keymap.ActionLogEdit, e):
				if ro {
					return true
				}
				if it, ok := selectedItem(st); ok && !it.Row.IsRoot() && st.OnEdit != nil {
					st.OnEdit(it.Row)
					return true
				}
			case km.MatchSingle(keymap.ActionLogAbandon, e):
				if ro {
					return true
				}
				if it, ok := selectedItem(st); ok && st.OnAbandon != nil {
					sel := selectedRows(st, it.Row)
					if !anyRoot(sel) && !anyImmutable(sel) {
						st.OnAbandon(sel, true)
						return true
					}
				}
			case km.MatchSingle(keymap.ActionLogDuplicate, e):
				if ro {
					return true
				}
				if it, ok := selectedItem(st); ok && st.OnDuplicate != nil {
					sel := selectedRows(st, it.Row)
					if !anyRoot(sel) {
						st.OnDuplicate(rowCommitIDs(sel))
						return true
					}
				}
			case km.MatchSingle(keymap.ActionLogSquash, e):
				if ro {
					return true
				}
				if it, ok := selectedItem(st); ok && !it.Row.IsRoot() && !it.Row.Immutable && len(it.Row.Parents) > 0 && st.OnSquashIntoParent != nil {
					st.OnSquashIntoParent(it.Row)
					return true
				}
			case km.MatchSingle(keymap.ActionLogDescribe, e):
				if ro {
					return true
				}
				if st.OnFocusDescribe != nil {
					st.OnFocusDescribe()
					return true
				}
			case km.MatchSingle(keymap.ActionLogBookmark, e):
				if st.OnFocusBookmarks != nil {
					st.OnFocusBookmarks()
					return true
				}
			case km.MatchSingle(keymap.ActionLogNextConflict, e):
				if st.OnNextConflict != nil {
					st.OnNextConflict()
					return true
				}
			case km.MatchSingle(keymap.ActionLogPrevConflict, e):
				if st.OnPrevConflict != nil {
					st.OnPrevConflict()
					return true
				}
			case km.MatchSingle(keymap.ActionLogResolve, e):
				if ro {
					return true
				}
				if it, ok := selectedItem(st); ok && !it.Row.IsRoot() && !it.Row.Immutable && it.Row.Conflict && st.OnResolveConflicts != nil {
					st.OnResolveConflicts(it.Row)
					return true
				}
			}
			return false
		}).Ref(&st.ListEl)
	})

	ui.Show(func() bool {
		return st.HoverCommand != nil && st.HoverCommand.Get() != ""
	}, func() {
		ui.Overlay(func() {
			ui.Row().Style(
				s.Position(s.Absolute),
				s.Bottom(12),
				s.Right(12),
				s.Padding(6, 12),
				s.Radius(6),
				s.Background(s.Palette.Surface),
				s.BorderWidth(1),
				s.BorderColor(s.Palette.Accent),
			).Children(func() {
				ui.Text(st.HoverCommand).Style(theme.MonoSmall, s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent))
			})
		})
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
		ro := isReadOnly(st)

		m.Item(i18n.TPeek("log_ctxCopyChangeID")).OnClick(func() {
			if st.OnCopyText != nil {
				st.OnCopyText(row.ChangeID)
			}
		})
		m.Item(i18n.TPeek("log_ctxCopyCommitID")).OnClick(func() {
			if st.OnCopyText != nil {
				st.OnCopyText(row.CommitID)
			}
		})
		m.Item(i18n.TPeek("log_ctxCompareWC")).Disabled(row.WC).OnClick(func() {
			if st.OnCompareWithWC != nil {
				st.OnCompareWithWC(row.CommitID)
			}
		})
		m.Item(i18n.TPeek("log_ctxShowAncestors")).OnClick(func() {
			if st.OnShowAncestors != nil {
				st.OnShowAncestors(row.CommitID)
			}
		})
		m.Separator()
		m.Item(i18n.TPeek("log_ctxNewChild")).Disabled(ro || st.OnNewChild == nil).OnClick(func() {
			if st.OnNewChild != nil {
				st.OnNewChild(row.CommitID)
			}
		})
		m.Item(i18n.TPeek("log_ctxNewMerge")).Disabled(ro || !multi || st.OnNewMerge == nil).OnClick(func() {
			if st.OnNewMerge != nil {
				st.OnNewMerge(ids)
			}
		})
		m.Item(i18n.TPeek("log_ctxNewAfter")).Disabled(ro || isRoot || st.OnNewAfter == nil).OnClick(func() {
			if st.OnNewAfter != nil {
				st.OnNewAfter(row.CommitID)
			}
		})
		m.Item(i18n.TPeek("log_ctxNewBefore")).Disabled(ro || isRoot || st.OnNewBefore == nil).OnClick(func() {
			if st.OnNewBefore != nil {
				st.OnNewBefore(row.CommitID)
			}
		})
		m.Separator()
		m.Item(i18n.TPeek("log_ctxEdit")).Disabled(ro || isRoot || st.OnEdit == nil).OnClick(func() {
			if st.OnEdit != nil {
				st.OnEdit(row)
			}
		})
		m.Item(i18n.TPeek("log_ctxAbandon")).Danger().Disabled(ro || hasRoot || hasImm || st.OnAbandon == nil).OnClick(func() {
			if st.OnAbandon != nil {
				st.OnAbandon(sel, len(sel) > 1)
			}
		})
		m.Item(i18n.TPeek("log_ctxDuplicate")).Disabled(ro || hasRoot || st.OnDuplicate == nil).OnClick(func() {
			if st.OnDuplicate != nil {
				st.OnDuplicate(ids)
			}
		})
		m.Item(i18n.TPeek("log_ctxRevert")).Disabled(ro || hasRoot || st.OnRevert == nil).OnClick(func() {
			if st.OnRevert != nil {
				st.OnRevert(ids)
			}
		})
		m.Item(i18n.TPeek("log_ctxRestoreParent")).Disabled(ro || isRoot || row.Immutable || !hasParent || st.OnRestoreFromParent == nil).OnClick(func() {
			if st.OnRestoreFromParent != nil {
				st.OnRestoreFromParent(row)
			}
		})
		m.Item(i18n.TPeek("log_ctxParallelize")).Disabled(ro || !multi || hasRoot || hasImm || st.OnParallelize == nil).OnClick(func() {
			if st.OnParallelize != nil {
				st.OnParallelize(ids)
			}
		})
		m.Item(i18n.TPeek("log_ctxSimplifyParents")).Disabled(ro || hasRoot || hasImm || st.OnSimplifyParents == nil).OnClick(func() {
			if st.OnSimplifyParents != nil {
				st.OnSimplifyParents(ids)
			}
		})
		m.Item(i18n.TPeek("log_ctxSquashParent")).Disabled(ro || isRoot || row.Immutable || !hasParent || st.OnSquashIntoParent == nil).OnClick(func() {
			if st.OnSquashIntoParent != nil {
				st.OnSquashIntoParent(row)
			}
		})
		m.Item(i18n.TPeek("log_ctxSplit")).Disabled(ro || isRoot || row.Immutable || st.OnSplit == nil).OnClick(func() {
			if st.OnSplit != nil {
				st.OnSplit(row)
			}
		})
		m.Item(i18n.TPeek("log_ctxSquashInteractive")).Disabled(ro || isRoot || row.Immutable || !hasParent || st.OnSquashInteractive == nil).OnClick(func() {
			if st.OnSquashInteractive != nil {
				st.OnSquashInteractive(row)
			}
		})
		m.Item(i18n.TPeek("log_ctxRestoreInteractive")).Disabled(ro || isRoot || row.Immutable || !hasParent || st.OnRestoreInteractive == nil).OnClick(func() {
			if st.OnRestoreInteractive != nil {
				st.OnRestoreInteractive(row)
			}
		})
		m.Item(i18n.TPeek("log_ctxDiffEdit")).Disabled(ro || isRoot || row.Immutable || st.OnDiffEdit == nil).OnClick(func() {
			if st.OnDiffEdit != nil {
				st.OnDiffEdit(row)
			}
		})
		m.Item(i18n.TPeek("log_ctxRebase")).Disabled(ro || hasRoot || hasImm || st.OnOpenRebase == nil).OnClick(func() {
			if st.OnOpenRebase != nil {
				st.OnOpenRebase(ids)
			}
		})
		m.Item(i18n.TPeek("log_ctxResolveDivergence")).Disabled(ro || !row.Divergent || st.OnResolveDivergence == nil).OnClick(func() {
			if st.OnResolveDivergence != nil {
				st.OnResolveDivergence(row.ChangeID, row.CommitID)
			}
		})
		m.Item(i18n.TPeek("log_ctxResolveConflicts")).Disabled(ro || !row.Conflict || isRoot || row.Immutable || st.OnResolveConflicts == nil).OnClick(func() {
			if st.OnResolveConflicts != nil {
				st.OnResolveConflicts(row)
			}
		})
	})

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
	dragID := changePrefix + changeRest
	if dragID == "" {
		dragID = shortCommit(row.CommitID)
	}

	targetCommitID := row.CommitID
	isImmutable := row.Immutable

	var rowEl ui.Element
	rowEl = ui.Row().Group().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(0, theme.Space2, 0, theme.Space1),
		s.Gap(theme.Space1),
		s.Align(s.Center),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(theme.HairlineBorder),
		theme.RowHover,
		s.When(func() bool { return row.WC && !r.Selected() }, theme.WorkingCopyRow),
		s.When(r.Selected, s.Background(theme.RowSelectedBG)),
		s.When(func() bool {
			return st.HoverTargetCommit != nil && st.HoverZone != nil &&
				st.HoverTargetCommit.Get() == targetCommitID && st.HoverZone.Get() == ZoneBefore
		}, s.BorderWidth(2, 0, 0, 0), s.BorderColor(theme.Accent), s.Background(theme.RowSelectedBG)),
		s.When(func() bool {
			return st.HoverTargetCommit != nil && st.HoverZone != nil &&
				st.HoverTargetCommit.Get() == targetCommitID && st.HoverZone.Get() == ZoneOnto
		}, s.BorderWidth(1), s.BorderColor(theme.Accent), s.Background(theme.RowSelectedBG)),
		s.When(func() bool {
			return st.HoverTargetCommit != nil && st.HoverZone != nil &&
				st.HoverTargetCommit.Get() == targetCommitID && st.HoverZone.Get() == ZoneAfter
		}, s.BorderWidth(0, 0, 2, 0), s.BorderColor(theme.Accent), s.Background(theme.RowSelectedBG)),
	)

	rowEl.Children(func() {
		// Fixed-width 14px leading slot keeps GraphCell rails aligned pixel-for-pixel
		// across mutable, immutable, and root rows; handle reveals subtly on hover.
		if !isRoot && !isImmutable {
			ui.Row().
				Label(i18n.TfPeek("log_dragPrefix", map[string]any{"id": dragID})).
				Style(
					s.Width(14),
					s.Height(24),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.NoShrink(true),
					s.TextColor(theme.TextMuted),
					theme.RevealOnGroupHover,
				).
				Children(func() {
					icons.XS(icons.GripVertical)
				})
		} else {
			ui.Box().Style(s.Width(14), s.NoShrink(true))
		}

		GraphCell(it.Graph, it.MaxLanes, it.ShowRawGraph)

		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinWidth(0), s.Gap(3)).Children(func() {
			// Line 1: IDs + bookmarks + workspace + conflict/state badges.
			ui.Row().Style(s.Gap(5), s.Align(s.Center), s.Wrap(false), s.Overflow(s.Clip)).Children(func() {
				ui.Row().Style(s.Gap(0), s.NoShrink(true)).Children(func() {
					ui.Text(changePrefix).Style(theme.MonoTabular, s.FontSize(theme.TextSM), s.FontWeight(s.Bold), s.TextColor(theme.ChangeIDPrefix))
					if changeRest != "" {
						ui.Text(changeRest).Style(theme.MonoTabular, s.FontSize(theme.TextSM), theme.Muted)
					}
				})

				commitTxt := row.CommitShort.Prefix + row.CommitShort.Rest
				if commitTxt == "" && len(row.CommitID) >= 8 {
					commitTxt = row.CommitID[:8]
				}
				ui.Text(commitTxt).Style(theme.MonoXS, theme.Muted, s.NoShrink(true))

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
					ui.Text(func() string { return i18n.T("log_badgeConflict") }).Style(theme.Pill(theme.BadgeConflictBG, theme.BadgeConflictText), s.NoShrink(true))
				} else if row.IsInheritedConflict() {
					ui.Text(func() string { return i18n.T("log_badgeInheritedConflict") }).Style(theme.Pill(theme.BadgeInheritedBG, theme.BadgeInheritedText), s.NoShrink(true))
				}

				if row.Divergent {
					divEl := ui.Text(func() string { return i18n.T("log_badgeDivergent") }).Style(theme.Pill(theme.BadgeDivergentBG, theme.BadgeDivergentText), s.NoShrink(true))
					if st.OnResolveDivergence != nil {
						divEl.OnClick(func() {
							st.OnResolveDivergence(row.ChangeID, row.CommitID)
						})
					}
				}
				if isRoot {
					ui.Text(func() string { return i18n.T("log_badgeRoot") }).Style(theme.Pill(theme.BadgeImmutableBG, theme.BadgeImmutableText), s.NoShrink(true))
				} else if isImmutable {
					ui.Text(func() string { return i18n.T("log_badgeImmutable") }).Style(theme.Pill(theme.BadgeImmutableBG, theme.BadgeImmutableText), s.NoShrink(true))
				}
				if row.Hidden {
					ui.Text(func() string { return i18n.T("log_badgeHidden") }).Style(theme.Pill(theme.BadgeImmutableBG, theme.BadgeImmutableText), s.NoShrink(true))
				}
			})

			// Line 2: subject + empty marker + right-aligned author & compact age.
			ui.Row().Style(s.Gap(theme.Space2), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
				rawSubj := row.Subject
				isEmpty := row.Empty
				subjStyle := s.Of(
					s.FontSize(theme.TextMD),
					s.Grow(1),
					s.Width(s.Fill),
					s.MinWidth(0),
					s.MaxLines(1),
					s.Overflow(s.Clip),
					s.Ellipsis("…"),
				)
				if rawSubj == "" || isEmpty {
					subjStyle = s.Of(subjStyle, theme.Muted)
				} else if row.WC {
					subjStyle = s.Of(subjStyle, s.FontWeight(s.Medium), s.TextColor(theme.TextPrimary))
				} else {
					subjStyle = s.Of(subjStyle, s.TextColor(theme.TextPrimary))
				}
				ui.Text(func() string {
					subj := rawSubj
					if subj == "" {
						subj = i18n.T("common_noDescription")
					}
					if isEmpty {
						return i18n.T("log_emptyPrefix") + " " + subj
					}
					return subj
				}).Style(subjStyle)

				if row.Author.Name != "" || row.Author.Timestamp != "" {
					relAge := theme.FormatRelativeTime(row.Author.Timestamp, time.Now())
					ui.Row().Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
						if row.Author.Name != "" {
							ui.Text(row.Author.Name).Style(theme.MutedSmall, s.NoWrap(true))
						}
						if relAge != "" {
							ageEl := ui.Text(relAge).Style(theme.Caption, theme.Tabular, s.NoWrap(true))
							if full := theme.FormatReadableTime(row.Author.Timestamp); full != "" {
								ageEl.Tooltip(full)
							}
						}
					})
				}
			})
		})
	})

	rowEl.OnDragOver(func(v DragPayload, over bool) {
		if !over {
			clearHoverFor(st, targetCommitID)
		}
	}).OnDragMove(func(v DragPayload, at ui.Point) {
		if isReadOnly(st) || len(v.CommitIDs) == 0 || slices.Contains(v.CommitIDs, targetCommitID) {
			clearHoverFor(st, targetCommitID)
			return
		}
		mods := ui.Current().Modifiers()
		action := DropActionFromMods(mods)
		b := rowEl.Bounds()
		zone := ComputeDropZone(at.Y-b.Y, b.H)
		if action == DropSquash && (isRoot || isImmutable) {
			setHover(st, targetCommitID, zone, i18n.TPeek("log_cannotSquashImmutable"))
			return
		}
		setHover(st, targetCommitID, zone, FormatDropCommand(v, targetCommitID, dragID, zone, action))
	}).OnDrop(func(v DragPayload, at ui.Point) {
		clearHover(st)
		if isReadOnly(st) || len(v.CommitIDs) == 0 || slices.Contains(v.CommitIDs, targetCommitID) {
			return
		}
		mods := ui.Current().Modifiers()
		action := DropActionFromMods(mods)
		if action == DropSquash && (isRoot || isImmutable) {
			return
		}
		b := rowEl.Bounds()
		zone := ComputeDropZone(at.Y-b.Y, b.H)
		if st.OnDropRevisions != nil {
			st.OnDropRevisions(slices.Clone(v.CommitIDs), targetCommitID, zone, action)
		}
	}).OnDragOver(func(v bookmarks.DragPayload, over bool) {
		if !isReadOnly(st) && over && !isRoot && v.Name != "" {
			setHover(st, targetCommitID, ZoneOnto, fmt.Sprintf("jj bookmark move -t %s -- %s", dragID, v.Name))
			return
		}
		if !over {
			clearHoverFor(st, targetCommitID)
		}
	}).OnDrop(func(v bookmarks.DragPayload, _ ui.Point) {
		clearHover(st)
		if isReadOnly(st) {
			return
		}
		if !isRoot && v.Name != "" && st.OnDropBookmark != nil {
			st.OnDropBookmark(v.Name, targetCommitID)
		}
	})
}

func setHover(st *State, commitID string, zone DropZone, cmd string) {
	if st == nil {
		return
	}
	if st.HoverTargetCommit != nil {
		st.HoverTargetCommit.Set(commitID)
	}
	if st.HoverZone != nil {
		st.HoverZone.Set(zone)
	}
	if st.HoverCommand != nil {
		st.HoverCommand.Set(cmd)
	}
}

// ClearHover resets any active drag-over highlight and command preview.
func ClearHover(st *State) {
	clearHover(st)
}

func clearHover(st *State) {
	setHover(st, "", ZoneNone, "")
}

func clearHoverFor(st *State, commitID string) {
	if st == nil || st.HoverTargetCommit == nil || st.HoverTargetCommit.Peek() != commitID {
		return
	}
	clearHover(st)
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

func shortChangeLabel(row jj.LogRow) string {
	prefix := row.ChangeShort.Prefix
	rest := row.ChangeShort.Rest
	if prefix == "" && len(row.ChangeID) >= 8 {
		prefix = row.ChangeID[:8]
	} else if prefix == "" {
		prefix = row.ChangeID
	}
	if row.Divergent && row.ChangeOffset != nil {
		rest += fmt.Sprintf("/%d", *row.ChangeOffset)
	}
	lbl := prefix + rest
	if lbl == "" {
		return shortCommit(row.CommitID)
	}
	return lbl
}

func dragPayloadForIndices(st *State, indices []int) any {
	if st == nil || st.Items == nil || len(indices) == 0 {
		return nil
	}
	items := st.Items.Peek()
	var ids []string
	var firstLabel string
	for _, idx := range indices {
		if idx < 0 || idx >= len(items) {
			continue
		}
		r := items[idx].Row
		if r.CommitID == "" || r.IsRoot() || r.Immutable {
			continue
		}
		if len(ids) == 0 {
			firstLabel = shortChangeLabel(r)
		}
		ids = append(ids, r.CommitID)
	}
	if len(ids) == 0 {
		return nil
	}
	lbl := firstLabel
	if len(ids) > 1 {
		lbl = fmt.Sprintf("%d revisions", len(ids))
	}
	return DragPayload{CommitIDs: ids, Label: lbl}
}
