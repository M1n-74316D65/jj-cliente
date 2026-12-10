// Package oplog renders the collapsible Operation Log drawer with relative
// timestamps, snapshot dimming, --at-op time-travel selection, `op show`/`op diff`,
// and guarded `op restore` / `op revert` actions.
package oplog

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
)

const (
	// DetailModeShow renders `jj op show` output for SelectedOpID.
	DetailModeShow = "show"
	// DetailModeDiff renders `jj op diff --from CompareFromOpID --to SelectedOpID`.
	DetailModeDiff = "diff"
)

// State holds reactive signals and callbacks for the Operation Log drawer.
type State struct {
	Ops             *ui.Signal[[]jj.OpEntry]
	Loading         *ui.Signal[bool]
	ErrMsg          *ui.Signal[string]
	SelectedOpID    *ui.Signal[string]
	ActiveAtOpID    *ui.Signal[string]
	CompareFromOpID *ui.Signal[string]
	DetailMode      *ui.Signal[string]
	DetailText      *ui.Signal[string]
	DetailLoading   *ui.Signal[bool]
	DetailErr       *ui.Signal[string]
	ShowPatch       *ui.Signal[bool]

	NowFunc func() time.Time

	OnSelectOp       func(jj.OpEntry)
	OnExitAtOp       func()
	OnCompareDiff    func(fromOp, toOp string, patch bool)
	OnClearCompare   func()
	OnTogglePatch    func(patch bool)
	OnRequestRestore func(jj.OpEntry)
	OnRequestRevert  func(jj.OpEntry)
	OnRefresh        func()
	OnClose          func()
}

// NewState initializes reactive signals for the Operation Log drawer.
func NewState() *State {
	return &State{
		Ops:             ui.NewSignalFunc([]jj.OpEntry(nil), nil),
		Loading:         ui.NewSignal(false),
		ErrMsg:          ui.NewSignal(""),
		SelectedOpID:    ui.NewSignal(""),
		ActiveAtOpID:    ui.NewSignal(""),
		CompareFromOpID: ui.NewSignal(""),
		DetailMode:      ui.NewSignal(DetailModeShow),
		DetailText:      ui.NewSignal(""),
		DetailLoading:   ui.NewSignal(false),
		DetailErr:       ui.NewSignal(""),
		ShowPatch:       ui.NewSignal(false),
		NowFunc:         time.Now,
	}
}

func (st *State) now() time.Time {
	if st != nil && st.NowFunc != nil {
		return st.NowFunc()
	}
	return time.Now()
}

// SelectedEntry returns the currently selected OpEntry, if present in Ops.
func (st *State) SelectedEntry() (jj.OpEntry, bool) {
	if st == nil {
		return jj.OpEntry{}, false
	}
	selID := st.SelectedOpID.Peek()
	if selID == "" {
		return jj.OpEntry{}, false
	}
	for _, op := range st.Ops.Peek() {
		if op.ID == selID {
			return op, true
		}
	}
	return jj.OpEntry{}, false
}

// ShortOpID formats an operation hash to a compact 12-character display prefix.
func ShortOpID(id string) string {
	id = strings.TrimSpace(id)
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// FormatRelativeTime formats an operation RFC3339 timestamp relative to ref.
func FormatRelativeTime(endTS, startTS string, ref time.Time) string {
	raw := strings.TrimSpace(endTS)
	if raw == "" {
		raw = strings.TrimSpace(startTS)
	}
	if raw == "" {
		return ""
	}
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		parsed, err = time.Parse(time.RFC3339, raw)
		if err != nil {
			return raw
		}
	}
	d := ref.Sub(parsed)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d/time.Hour))
	default:
		return fmt.Sprintf("%dd ago", int(d/(24*time.Hour)))
	}
}

// Drawer renders the bottom Operation Log drawer.
func Drawer(st *State) {
	if st == nil {
		return
	}

	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(270),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1, 0, 0, 0),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		// Header toolbar.
		ui.Row().Style(theme.ToolbarStyle, s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(func() string {
					return fmt.Sprintf("Operation Log (%d)", len(st.Ops.Get()))
				}).Style(theme.SectionHdr)
				ui.Show(st.Loading.Get, func() {
					ui.Text("Loading…").Style(theme.MutedSmall)
				})
				ui.Show(func() bool { return st.ActiveAtOpID.Get() != "" }, func() {
					ui.Text(func() string {
						return "--at-op=" + ShortOpID(st.ActiveAtOpID.Get())
					}).Style(theme.Pill(theme.WarnBannerBG, theme.WarnBannerBorder), theme.MonoSmall)
				})
			})

			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Show(func() bool { return st.ActiveAtOpID.Get() != "" }, func() {
					ui.Button("Exit Preview").Style(s.Padding(2, 8), s.FontSize(11)).OnClick(func() {
						if st.OnExitAtOp != nil {
							st.OnExitAtOp()
						}
					})
				})
				ui.Button("Refresh Ops").Style(s.Padding(2, 8), s.FontSize(11)).OnClick(func() {
					if st.OnRefresh != nil {
						st.OnRefresh()
					}
				})
				ui.Button("Close Op Log").Style(s.Padding(2, 8), s.FontSize(11)).OnClick(func() {
					if st.OnClose != nil {
						st.OnClose()
					}
				})
			})
		})

		ui.Show(func() bool { return st.ErrMsg.Get() != "" }, func() {
			ui.Text(st.ErrMsg).Style(s.TextColor(s.Palette.Danger), s.FontSize(12), s.Padding(4, 10))
		})

		// Body: operation list on left, op show/diff + restore/revert on right.
		ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			// Left column: operation entries.
			ui.Column().Style(
				s.Width(480),
				s.Height(s.Fill),
				s.Overflow(s.Scroll),
				s.BorderWidth(0, 1, 0, 0),
				s.BorderColor(s.Palette.Border),
				s.Padding(6, 18, 6, 8),
				s.Gap(4),
			).Children(func() {
				ui.Dynamic(func() {
					ops := st.Ops.Get()
					selID := st.SelectedOpID.Get()
					atOpID := st.ActiveAtOpID.Get()
					if len(ops) == 0 {
						if !st.Loading.Get() {
							ui.Text("No operations recorded.").Style(theme.MutedSmall)
						}
						return
					}
					now := st.now()
					for _, entry := range ops {
						op := entry
						shortID := ShortOpID(op.ID)
						selected := op.ID == selID
						activeAtOp := op.ID == atOpID

						bg := s.Palette.Background
						borderCol := s.Palette.Border
						if selected {
							bg = s.RGBA(59, 130, 246, 0.12)
							borderCol = s.Palette.Accent
						} else if activeAtOp {
							bg = theme.WarnBannerBG
							borderCol = theme.WarnBannerBorder
						} else if op.IsSnapshot {
							bg = s.Palette.Surface
						}

						desc := strings.TrimSpace(op.Description)
						if desc == "" {
							desc = "(operation)"
						}
						rel := FormatRelativeTime(op.Time.End, op.Time.Start, now)
						actor := strings.TrimSpace(op.Username)
						if host := strings.TrimSpace(op.Hostname); host != "" {
							if actor != "" {
								actor += "@" + host
							} else {
								actor = host
							}
						}

						ui.Row().Style(
							s.Width(s.Fill),
							s.NoShrink(true),
							s.Align(s.Center),
							s.Gap(6),
							s.Padding(4, 6),
							s.Background(bg),
							s.BorderWidth(1),
							s.BorderColor(borderCol),
							s.Radius(5),
						).Children(func() {
							ui.Column().
								Label("Inspect op "+shortID).
								Style(s.Grow(1), s.Width(s.Fill), s.MinWidth(0), s.Overflow(s.Clip), s.Gap(1)).
								OnClick(func() {
									if st.OnSelectOp != nil {
										st.OnSelectOp(op)
									}
								}).
								Children(func() {
									ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Overflow(s.Clip), s.Gap(6), s.Align(s.Center)).Children(func() {
										idStyle := theme.MonoSmall
										if op.IsSnapshot {
											ui.Text(shortID).Style(idStyle, theme.Muted)
										} else {
											ui.Text(shortID).Style(idStyle, s.FontWeight(s.Semibold))
										}
										if op.IsSnapshot {
											ui.Text("snapshot").Style(theme.Pill(theme.BadgeImmutableBG, theme.BadgeImmutableText))
										}
										if op.WorkspaceName != "" {
											ui.Text(op.WorkspaceName).Style(theme.Pill(theme.BadgeWorkspaceBG, theme.BadgeWorkspaceText))
										}
										if rel != "" {
											ui.Text(rel).Style(theme.MutedSmall)
										}
										if actor != "" {
											ui.Text(actor).Style(theme.MutedSmall, s.Grow(1), s.Width(s.Fill), s.MinWidth(0), s.Ellipsis("…"))
										}
									})
									descEl := ui.Text(desc).Style(s.FontSize(12), s.MinWidth(0), s.Ellipsis("…"))
									if op.IsSnapshot {
										descEl.Style(theme.MutedSmall)
									}
								})

							ui.Button("Compare").
								Label("Compare op "+shortID).
								Style(s.Padding(2, 6), s.FontSize(11), s.NoShrink(true)).
								Disabled(selID == "" || selID == op.ID).
								OnClick(func() {
									if st.OnCompareDiff != nil && selID != "" && selID != op.ID {
										st.OnCompareDiff(op.ID, selID, st.ShowPatch.Peek())
									}
								})
						})
					}
				})
			})

			// Right column: op show/diff output and restore/revert triggers.
			ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.Padding(6, 10), s.Gap(6)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(6)).Children(func() {
					ui.Text(func() string {
						selID := st.SelectedOpID.Get()
						if selID == "" {
							return "Select an operation to inspect at that point in history"
						}
						if st.DetailMode.Get() == DetailModeDiff {
							return fmt.Sprintf("Op Diff: %s → %s", ShortOpID(st.CompareFromOpID.Get()), ShortOpID(selID))
						}
						return fmt.Sprintf("Op Show: %s", ShortOpID(selID))
					}).Style(theme.SectionHdr)

					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Show(func() bool { return st.DetailMode.Get() == DetailModeDiff }, func() {
							ui.Button("Clear Op Diff").Style(s.Padding(2, 8), s.FontSize(11)).OnClick(func() {
								if st.OnClearCompare != nil {
									st.OnClearCompare()
								}
							})
						})
						ui.Show(func() bool { return !st.ShowPatch.Get() }, func() {
							ui.Button("Show Patch (-p)").Style(s.Padding(2, 8), s.FontSize(11)).
								Disabled(func() bool { return st.SelectedOpID.Get() == "" }).
								OnClick(func() {
									if st.OnTogglePatch != nil {
										st.OnTogglePatch(true)
									}
								})
						})
						ui.Show(st.ShowPatch.Get, func() {
							ui.Button("Hide Patch (-p)").Style(s.Padding(2, 8), s.FontSize(11)).
								Disabled(func() bool { return st.SelectedOpID.Get() == "" }).
								OnClick(func() {
									if st.OnTogglePatch != nil {
										st.OnTogglePatch(false)
									}
								})
						})
						ui.Button("Restore to this op…").
							Style(s.Padding(2, 8), s.FontSize(11)).
							Disabled(func() bool { return st.SelectedOpID.Get() == "" }).
							OnClick(func() {
								if op, ok := st.SelectedEntry(); ok && st.OnRequestRestore != nil {
									st.OnRequestRestore(op)
								}
							})
						ui.Button("Revert this op…").
							Style(s.Padding(2, 8), s.FontSize(11), s.TextColor(s.Palette.Danger)).
							Disabled(func() bool { return st.SelectedOpID.Get() == "" }).
							OnClick(func() {
								if op, ok := st.SelectedEntry(); ok && st.OnRequestRevert != nil {
									st.OnRequestRevert(op)
								}
							})
					})
				})

				ui.Show(func() bool { return st.DetailErr.Get() != "" }, func() {
					ui.Text(st.DetailErr).Style(s.TextColor(s.Palette.Danger), s.FontSize(12))
				})

				ui.Column().Style(
					s.Grow(1),
					s.Width(s.Fill),
					s.Overflow(s.Scroll),
					s.Padding(6, 8),
					s.Background(s.Palette.Background),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
					s.Radius(5),
				).Children(func() {
					ui.Dynamic(func() {
						if st.DetailLoading.Get() {
							ui.Text("Loading operation details…").Style(theme.MutedSmall)
							return
						}
						txt := strings.TrimSpace(st.DetailText.Get())
						if txt == "" {
							ui.Text("Select an operation from the list to view changes and preview --at-op.").Style(theme.MutedSmall)
							return
						}
						ui.Text(txt).Style(theme.MonoSmall).Selectable()
					})
				})
			})
		})
	})
}
