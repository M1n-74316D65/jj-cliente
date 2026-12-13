package describe

import (
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/icons"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
)

// DraftEntry tracks an unsaved per-change description draft alongside the
// baseline description it started from so external edits to the same change_id
// can be detected cleanly.
type DraftEntry struct {
	Base    string
	RawBase string
	Text    string
}

// State holds reactive state and per-change_id draft persistence for the
// inline Commit / Describe editor in the Details pane.
type State struct {
	DraftText        *ui.Signal[string]
	ReadOnlyDesc     *ui.Signal[string]
	Dirty            *ui.Signal[bool]
	CanEdit          *ui.Signal[bool]
	CanCommit        *ui.Signal[bool]
	HasSelection     *ui.Signal[bool]
	ExternalConflict *ui.Signal[bool]
	ExternalText     *ui.Signal[string]
	ReadOnlyReason   *ui.Signal[string]
	BeginnerHints    *ui.Signal[bool]

	InputEl ui.Element

	mu             sync.Mutex
	activeChangeID string
	activeCommitID string
	activeBase     string
	activeRawBase  string
	activeIsWC     bool
	activeEditable bool
	drafts         map[string]DraftEntry

	OnDescribe func(commitID, text string)
	OnCommit   func(msg string)
}

// NewState initializes reactive signals and draft storage for inline editing.
func NewState() *State {
	return &State{
		DraftText:        ui.NewSignal(""),
		ReadOnlyDesc:     ui.NewSignal(""),
		Dirty:            ui.NewSignal(false),
		CanEdit:          ui.NewSignal(false),
		CanCommit:        ui.NewSignal(false),
		HasSelection:     ui.NewSignal(false),
		ExternalConflict: ui.NewSignal(false),
		ExternalText:     ui.NewSignal(""),
		ReadOnlyReason:   ui.NewSignal(""),
		drafts:           make(map[string]DraftEntry),
	}
}

func normalizeDesc(desc string) string {
	return strings.TrimSuffix(desc, "\n")
}

func matchesBase(jjDesc, base, rawBase string) bool {
	if rawBase != "" && jjDesc == rawBase {
		return true
	}
	return normalizeDesc(jjDesc) == normalizeDesc(base)
}

// ActiveCommitID returns the commit_id of the currently bound revision.
func (st *State) ActiveCommitID() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.activeCommitID
}

// ActiveChangeID returns the change_id of the currently bound revision.
func (st *State) ActiveChangeID() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.activeChangeID
}

// HasDraft returns true when an unsaved draft is stored for changeID.
func (st *State) HasDraft(changeID string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	_, ok := st.drafts[changeID]
	return ok
}

// BindRevision binds the editor to the given revision bundle. It persists any
// dirty draft from the previously active change_id, checks for external
// changes against a stored draft for the incoming change_id, and updates the
// editor signals on the UI thread.
func (st *State) BindRevision(b *repo.RevisionBundle, readOnlyAtOp bool) {
	if st == nil {
		return
	}

	curDraft := st.DraftText.Peek()

	var (
		hasSel         bool
		canEdit        bool
		canCommit      bool
		readOnlyReason string
		readOnlyDesc   string
		nextDraft      string
		dirty          bool
		extConflict    bool
		extText        string
	)

	st.mu.Lock()

	// Persist or clear draft for the outgoing revision.
	if st.activeChangeID != "" && st.activeEditable {
		if curDraft != st.activeBase {
			base := st.activeBase
			rawBase := st.activeRawBase
			if existing, ok := st.drafts[st.activeChangeID]; ok {
				base = existing.Base
				rawBase = existing.RawBase
			}
			st.drafts[st.activeChangeID] = DraftEntry{
				Base:    base,
				RawBase: rawBase,
				Text:    curDraft,
			}
		} else if b == nil || b.Details.CommitID == "" || b.Details.ChangeID != st.activeChangeID {
			delete(st.drafts, st.activeChangeID)
		}
	}

	if b == nil || b.Details.CommitID == "" {
		st.activeChangeID = ""
		st.activeCommitID = ""
		st.activeBase = ""
		st.activeRawBase = ""
		st.activeIsWC = false
		st.activeEditable = false
		st.mu.Unlock()

		st.HasSelection.Set(false)
		st.CanEdit.Set(false)
		st.CanCommit.Set(false)
		st.ReadOnlyReason.Set("")
		st.ReadOnlyDesc.Set("")
		st.DraftText.Set("")
		st.Dirty.Set(false)
		st.ExternalConflict.Set(false)
		st.ExternalText.Set("")
		return
	}

	d := b.Details
	hasSel = true
	sameChange := d.ChangeID == st.activeChangeID
	prevBase := st.activeBase
	prevRawBase := st.activeRawBase
	normDesc := normalizeDesc(d.Description)

	switch {
	case readOnlyAtOp:
		readOnlyReason = i18n.TPeek("describe_roAtOp")
	case d.IsRoot():
		readOnlyReason = i18n.TPeek("describe_roRoot")
	case d.Immutable:
		readOnlyReason = i18n.TPeek("describe_roImmutable")
	default:
		canEdit = true
	}

	canCommit = canEdit && d.WC

	st.activeChangeID = d.ChangeID
	st.activeCommitID = d.CommitID
	st.activeIsWC = d.WC
	st.activeEditable = canEdit

	if !canEdit {
		st.activeBase = normDesc
		st.activeRawBase = d.Description
		readOnlyDesc = strings.TrimRight(d.Description, "\r\n")
		if readOnlyDesc == "" {
			readOnlyDesc = i18n.TPeek("common_noDescription")
		}
		nextDraft = ""
		dirty = false
		extConflict = false
		extText = ""
	} else if entry, ok := st.drafts[d.ChangeID]; ok {
		switch {
		case matchesBase(d.Description, entry.Base, entry.RawBase):
			// External description unchanged; restore or preserve local draft.
			st.activeBase = entry.Base
			st.activeRawBase = d.Description
			nextDraft = entry.Text
			dirty = nextDraft != entry.Base
		case d.Description == entry.Text || normalizeDesc(d.Description) == normalizeDesc(entry.Text):
			// External description already matches the draft; clear it cleanly.
			delete(st.drafts, d.ChangeID)
			nextDraft = entry.Text
			st.activeBase = nextDraft
			st.activeRawBase = d.Description
			dirty = false
		default:
			// External description changed underneath an unsaved draft.
			st.activeBase = normDesc
			st.activeRawBase = d.Description
			nextDraft = entry.Text
			dirty = true
			extConflict = true
			extText = normDesc
		}
	} else if sameChange && curDraft == prevBase && matchesBase(d.Description, prevBase, prevRawBase) {
		// Same revision refreshed right after a save (including verbatim CRLF).
		nextDraft = curDraft
		st.activeBase = curDraft
		st.activeRawBase = d.Description
		dirty = false
	} else {
		nextDraft = normDesc
		st.activeBase = normDesc
		st.activeRawBase = d.Description
		dirty = false
	}
	st.mu.Unlock()

	st.HasSelection.Set(hasSel)
	st.CanEdit.Set(canEdit)
	st.CanCommit.Set(canCommit)
	st.ReadOnlyReason.Set(readOnlyReason)
	st.ReadOnlyDesc.Set(readOnlyDesc)
	st.DraftText.Set(nextDraft)
	st.Dirty.Set(dirty)
	st.ExternalConflict.Set(extConflict)
	st.ExternalText.Set(extText)
}

// syncFromInput synchronizes reactive draft state whenever DraftText changes.
func (st *State) syncFromInput(text string) {
	if st == nil {
		return
	}
	st.mu.Lock()
	if !st.activeEditable || st.activeChangeID == "" {
		st.mu.Unlock()
		return
	}
	dirty := text != st.activeBase
	if dirty {
		base := st.activeBase
		rawBase := st.activeRawBase
		if existing, ok := st.drafts[st.activeChangeID]; ok {
			base = existing.Base
			rawBase = existing.RawBase
		}
		st.drafts[st.activeChangeID] = DraftEntry{
			Base:    base,
			RawBase: rawBase,
			Text:    text,
		}
	} else {
		delete(st.drafts, st.activeChangeID)
	}
	st.mu.Unlock()

	st.Dirty.Set(dirty)
}

// UseTheirs discards the local draft for the active revision and accepts the
// externally updated description.
func (st *State) UseTheirs() {
	if st == nil {
		return
	}
	theirs := st.ExternalText.Peek()

	st.mu.Lock()
	if st.activeChangeID != "" {
		delete(st.drafts, st.activeChangeID)
		st.activeBase = theirs
	}
	st.mu.Unlock()

	st.DraftText.Set(theirs)
	st.Dirty.Set(false)
	st.ExternalConflict.Set(false)
	st.ExternalText.Set("")
}

// KeepMine dismisses the external-conflict banner and rebases the draft onto
// the latest external description while keeping the user's text.
func (st *State) KeepMine() {
	if st == nil {
		return
	}
	mine := st.DraftText.Peek()

	st.mu.Lock()
	if st.activeChangeID != "" && st.activeEditable {
		st.drafts[st.activeChangeID] = DraftEntry{
			Base:    st.activeBase,
			RawBase: st.activeRawBase,
			Text:    mine,
		}
	}
	dirty := mine != st.activeBase
	st.mu.Unlock()

	st.ExternalConflict.Set(false)
	st.ExternalText.Set("")
	st.Dirty.Set(dirty)
}

// SaveDescribe triggers OnDescribe for the active editable revision with the
// verbatim text currently in DraftText.
func (st *State) SaveDescribe() {
	if st == nil || !st.CanEdit.Peek() || st.OnDescribe == nil {
		return
	}
	text := st.DraftText.Peek()
	st.mu.Lock()
	commitID := st.activeCommitID
	st.mu.Unlock()
	if commitID == "" {
		return
	}
	st.OnDescribe(commitID, text)
}

// Commit triggers OnCommit when the working-copy revision (@) is editable.
func (st *State) Commit() {
	if st == nil || !st.CanCommit.Peek() || st.OnCommit == nil {
		return
	}
	msg := st.DraftText.Peek()
	st.OnCommit(msg)
}

// MarkSaved clears or rebases the stored draft for changeID after a successful
// jj describe write operation.
func (st *State) MarkSaved(changeID, savedText string) {
	if st == nil || changeID == "" {
		return
	}
	curDraft := st.DraftText.Peek()
	normSaved := normalizeDesc(savedText)

	var (
		isActive   bool
		clearDirty bool
	)

	st.mu.Lock()
	isActive = st.activeChangeID == changeID
	if !isActive {
		if entry, ok := st.drafts[changeID]; ok && (entry.Text == savedText || normalizeDesc(entry.Text) == normSaved) {
			delete(st.drafts, changeID)
		}
		st.mu.Unlock()
		return
	}

	st.activeBase = savedText
	st.activeRawBase = savedText
	if curDraft == savedText || normalizeDesc(curDraft) == normSaved {
		st.activeBase = curDraft
		delete(st.drafts, changeID)
		clearDirty = true
	} else {
		st.drafts[changeID] = DraftEntry{
			Base:    savedText,
			RawBase: savedText,
			Text:    curDraft,
		}
	}
	st.mu.Unlock()

	if clearDirty {
		st.Dirty.Set(false)
		st.ExternalConflict.Set(false)
		st.ExternalText.Set("")
	} else {
		st.Dirty.Set(true)
	}
}

// MarkCommitted clears the stored draft for changeID after a successful
// jj commit write operation.
func (st *State) MarkCommitted(changeID string) {
	if st == nil || changeID == "" {
		return
	}
	st.mu.Lock()
	delete(st.drafts, changeID)
	isActive := st.activeChangeID == changeID
	if isActive {
		st.activeBase = ""
		st.activeRawBase = ""
	}
	st.mu.Unlock()

	if isActive {
		st.Dirty.Set(false)
		st.ExternalConflict.Set(false)
		st.ExternalText.Set("")
	}
}

// View renders either a read-only description box (root, immutable, or --at-op)
// or the interactive TextArea with external-change conflict resolution and
// Describe / Commit actions.
func View(st *State) {
	if st == nil {
		return
	}

	ui.Watch(st.DraftText.Get, func(val, _ string) {
		st.syncFromInput(val)
	})

	ui.Show(st.HasSelection.Get, func() {
		ui.Column().Style(s.Gap(6), s.Width(s.Fill)).Children(func() {
			ui.Show(func() bool { return !st.CanEdit.Get() }, func() {
				ui.Show(func() bool { return st.ReadOnlyReason.Get() != "" }, func() {
					ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
						icons.XS(icons.Lock).Style(s.TextColor(theme.TextMuted))
						ui.Text(st.ReadOnlyReason).Style(
							s.FontSize(theme.TextXS),
							s.TextColor(theme.TextMuted),
						)
					})
				})
				ui.Text(st.ReadOnlyDesc).Style(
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

			ui.Show(st.CanEdit.Get, func() {
				ui.DynamicOn(i18n.Locale.Get, func(string) {
					ui.TextArea(st.DraftText).
						Lines(2, 6).
						Placeholder(i18n.TPeek("describe_placeholder")).
						OnSubmit(func() {
							st.Commit()
						}).
						OnTextKey(func(k ui.TextKey) bool {
							if k.Key == ui.KeyS && k.Mods == ui.Cmd {
								st.SaveDescribe()
								return true
							}
							return false
						}).
						Label("Revision description").
						Ref(&st.InputEl)

					ui.Show(st.ExternalConflict.Get, func() {
						ui.Row().Role(ui.RoleAlert).Style(
							theme.CompactBanner(theme.WarnBannerBG, theme.WarnBannerBorder, theme.WarnBannerText),
							s.Radius(theme.RadiusMD),
							s.BorderWidth(1),
							s.Justify(s.SpaceBetween),
						).Children(func() {
							ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Shrink(1)).Children(func() {
								icons.XS(icons.AlertTriangle).Style(s.TextColor(theme.WarnBannerText), s.Shrink(0))
								ui.Text(i18n.TPeek("describe_externalConflict")).Style(
									s.FontSize(theme.TextSM),
									s.TextColor(theme.WarnBannerText),
								)
							})
							ui.Row().Style(s.Gap(6), s.Shrink(0)).Children(func() {
								ui.Button(i18n.TPeek("describe_useTheirs")).Style(
									s.Height(24),
									s.Padding(0, theme.Space2),
									s.FontSize(theme.TextSM),
									s.Radius(theme.RadiusMD),
								).OnClick(func() {
									st.UseTheirs()
								})
								ui.Button(i18n.TPeek("describe_keepMine")).Style(
									s.Height(24),
									s.Padding(0, theme.Space2),
									s.FontSize(theme.TextSM),
									s.Background(theme.Accent),
									s.TextColor(s.Palette.AccentText),
									s.Radius(theme.RadiusMD),
								).OnClick(func() {
									st.KeepMine()
								})
							})
						})
					})

					ui.Row().Style(
						s.Gap(theme.Space2),
						s.Align(s.Center),
						s.Justify(s.SpaceBetween),
					).Children(func() {
						ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
							ui.Show(st.Dirty.Get, func() {
								ui.Text(i18n.TPeek("describe_unsavedDraft")).Style(
									theme.Pill(theme.BadgeInheritedBG, theme.BadgeInheritedText),
								)
							})
						})
						ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
							ui.Button(i18n.TPeek("describe_saveBtn")).
								Tooltip(i18n.TPeek("describe_saveTip")).
								Style(
									s.Height(26),
									s.Padding(0, 10),
									s.FontSize(theme.TextSM),
									s.Radius(theme.RadiusMD),
								).OnClick(func() {
								st.SaveDescribe()
							})
							ui.Button(i18n.TPeek("describe_commitBtn")).
								Tooltip(i18n.TPeek("describe_commitTip")).
								Style(
									s.Height(26),
									s.Padding(0, 10),
									s.FontSize(theme.TextSM),
									s.FontWeight(s.Medium),
									s.Background(theme.Accent),
									s.TextColor(s.Palette.AccentText),
									s.Radius(theme.RadiusMD),
									s.Disabled(s.Opacity(0.45)),
								).Disabled(func() bool { return !st.CanCommit.Get() }).OnClick(func() {
								st.Commit()
							})
						})
					})

					ui.Show(func() bool {
						return st.CanCommit.Get() && st.BeginnerHints != nil && st.BeginnerHints.Get()
					}, func() {
						ui.Row().Style(
							s.Width(s.Fill),
							s.Padding(theme.Space1, theme.Space2),
							s.Gap(6),
							s.Align(s.Center),
							s.Background(theme.SurfaceBG),
							s.BorderWidth(1),
							s.BorderColor(theme.HairlineBorder),
							s.Radius(theme.RadiusSM),
						).Children(func() {
							icons.XS(icons.HelpCircle).Style(s.TextColor(theme.AccentLink), s.Shrink(0))
							ui.Text(i18n.TPeek("hint_describeWC")).Style(theme.MutedSmall, s.Grow(1))
						})
					})
				})
			})
		})
	})
}
