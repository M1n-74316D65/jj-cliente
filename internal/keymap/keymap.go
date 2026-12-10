// Package keymap defines customizable keyboard bindings across the global
// window scope (modified ui.KeyShortcut) and the log list scope (single-key),
// including serialization, conflict validation, and default restoration.
package keymap

import (
	"fmt"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

// Scope classifies where a key binding applies.
type Scope uint8

const (
	// ScopeGlobal holds modified window shortcuts (`ui.Shortcut` & Palette hints).
	ScopeGlobal Scope = iota
	// ScopeLogList holds single-key navigation/action bindings on `revList.OnKey`.
	ScopeLogList
)

// Global action identifiers.
const (
	ActionGlobalPalette      = "global.palette"
	ActionGlobalDescribeSave = "global.describe_save"
	ActionGlobalCommit       = "global.commit"
	ActionGlobalUndo         = "global.undo"
	ActionGlobalRedo         = "global.redo"
	ActionGlobalFocusRevset  = "global.focus_revset"
	ActionGlobalRefresh      = "global.refresh"
	ActionGlobalOpLog        = "global.op_log"
	ActionGlobalCmdLog       = "global.cmd_log"
	ActionGlobalDiffMode     = "global.diff_mode"
	ActionGlobalFetch        = "global.fetch"
	ActionGlobalPush         = "global.push"
	ActionGlobalOpenRepo     = "global.open_repo"
	ActionGlobalSettings     = "global.settings"
)

// Log-list single-key action identifiers.
const (
	ActionLogDown         = "log.down"
	ActionLogUp           = "log.up"
	ActionLogFocusRevset  = "log.focus_revset"
	ActionLogJumpWC       = "log.jump_wc"
	ActionLogNew          = "log.new"
	ActionLogEdit         = "log.edit"
	ActionLogDuplicate    = "log.duplicate"
	ActionLogSquash       = "log.squash"
	ActionLogRebase       = "log.rebase"
	ActionLogSplit        = "log.split"
	ActionLogAbandon      = "log.abandon"
	ActionLogDescribe     = "log.describe"
	ActionLogBookmark     = "log.bookmark"
	ActionLogNextConflict = "log.next_conflict"
	ActionLogPrevConflict = "log.prev_conflict"
	ActionLogResolve      = "log.resolve"
)

// SingleKey identifies an unmodified (or Shift-modified) key binding used inside
// the virtualized revision list.
type SingleKey struct {
	Key   ui.Key
	Shift bool
}

// IsZero reports whether sk represents an unassigned single-key binding.
func (sk SingleKey) IsZero() bool {
	return sk.Key == 0 || sk.Key == ui.KeyUnknown
}

// Serialize encodes sk into a deterministic preference string (e.g. "j", "Shift+R", "Slash").
func (sk SingleKey) Serialize() string {
	if sk.IsZero() {
		return ""
	}
	name, ok := keyNames[sk.Key]
	if !ok {
		return ""
	}
	if sk.Shift {
		return "Shift+" + name
	}
	return name
}

// Format returns a compact display label for UI chips (e.g. "j", "⇧R", "/").
func (sk SingleKey) Format() string {
	if sk.IsZero() {
		return ""
	}
	disp, ok := keyDisplay[sk.Key]
	if !ok {
		disp = sk.Serialize()
	}
	if sk.Shift {
		return "⇧" + disp
	}
	return disp
}

// MatchKeyEvent reports whether ev matches sk cleanly (including Shift).
func (sk SingleKey) MatchKeyEvent(ev ui.KeyEvent) bool {
	if sk.IsZero() {
		return false
	}
	wantMods := ui.Modifiers(0)
	if sk.Shift {
		wantMods = ui.Shift
	}
	return ev.Key == sk.Key && ev.Mods == wantMods
}

// ParseSingleKey parses a serialized single-key binding back into SingleKey.
// Empty strings return zero SingleKey without error.
func ParseSingleKey(raw string) (SingleKey, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return SingleKey{}, nil
	}
	shift := false
	lower := strings.ToLower(trimmed)
	if rest, ok := strings.CutPrefix(lower, "shift+"); ok {
		shift = true
		trimmed = strings.TrimSpace(trimmed[len("shift+"):])
		lower = rest
	}
	k, ok := nameToKey[lower]
	if !ok {
		return SingleKey{}, fmt.Errorf("unknown single-key binding %q", raw)
	}
	if IsReservedSingleKey(k) {
		return SingleKey{}, fmt.Errorf("key %q is reserved for list navigation", trimmed)
	}
	return SingleKey{Key: k, Shift: shift}, nil
}

// SingleKeyFromEvent converts an unmodified or Shift-modified ui.KeyEvent into
// a bindable SingleKey, returning an error if non-Shift modifiers or reserved
// navigation keys are used.
func SingleKeyFromEvent(ev ui.KeyEvent) (SingleKey, error) {
	if ev.Mods&^ui.Shift != 0 {
		return SingleKey{}, fmt.Errorf("single-key shortcut cannot include Ctrl/Cmd/Alt")
	}
	if ev.Key == 0 || ev.Key == ui.KeyUnknown {
		return SingleKey{}, fmt.Errorf("modifier-only key cannot be bound")
	}
	if IsReservedSingleKey(ev.Key) {
		return SingleKey{}, fmt.Errorf("key is reserved for navigation or dialog controls")
	}
	if _, ok := keyNames[ev.Key]; !ok {
		return SingleKey{}, fmt.Errorf("unsupported key for single-key shortcut")
	}
	return SingleKey{
		Key:   ev.Key,
		Shift: (ev.Mods & ui.Shift) != 0,
	}, nil
}

// IsReservedSingleKey reports whether k is reserved for list/dialog navigation
// and must never be stolen by customizable single-key actions.
func IsReservedSingleKey(k ui.Key) bool {
	switch k {
	case ui.KeyUnknown,
		ui.KeyEnter,
		ui.KeyEscape,
		ui.KeyBackspace,
		ui.KeyDelete,
		ui.KeyTab,
		ui.KeySpace,
		ui.KeyLeft,
		ui.KeyRight,
		ui.KeyUp,
		ui.KeyDown,
		ui.KeyHome,
		ui.KeyEnd,
		ui.KeyPageUp,
		ui.KeyPageDown:
		return true
	default:
		return false
	}
}

// ConflictError describes a duplicate binding conflict inside the same scope.
type ConflictError struct {
	ConflictActionID string
	ConflictLabelKey string
	Binding          string
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("shortcut %s is already assigned to %s", e.Binding, e.ConflictActionID)
}

// ActionSpec describes a bindable action and its default binding.
type ActionSpec struct {
	ID            string
	Scope         Scope
	LabelKey      string
	DefaultGlobal ui.KeyShortcut
	DefaultSingle SingleKey
}

var defaultSpecs = []ActionSpec{
	// Global modified shortcuts.
	{ID: ActionGlobalPalette, Scope: ScopeGlobal, LabelKey: "keymap_global_palette", DefaultGlobal: ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyK}},
	{ID: ActionGlobalDescribeSave, Scope: ScopeGlobal, LabelKey: "keymap_global_describeSave", DefaultGlobal: ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyS}},
	{ID: ActionGlobalCommit, Scope: ScopeGlobal, LabelKey: "keymap_global_commit", DefaultGlobal: ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyEnter}},
	{ID: ActionGlobalUndo, Scope: ScopeGlobal, LabelKey: "keymap_global_undo", DefaultGlobal: ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyZ}},
	{ID: ActionGlobalRedo, Scope: ScopeGlobal, LabelKey: "keymap_global_redo", DefaultGlobal: ui.KeyShortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyZ}},
	{ID: ActionGlobalFocusRevset, Scope: ScopeGlobal, LabelKey: "keymap_global_focusRevset", DefaultGlobal: ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyF}},
	{ID: ActionGlobalRefresh, Scope: ScopeGlobal, LabelKey: "keymap_global_refresh", DefaultGlobal: ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyR}},
	{ID: ActionGlobalOpLog, Scope: ScopeGlobal, LabelKey: "keymap_global_opLog", DefaultGlobal: ui.KeyShortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyO}},
	{ID: ActionGlobalCmdLog, Scope: ScopeGlobal, LabelKey: "keymap_global_cmdLog", DefaultGlobal: ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyL}},
	{ID: ActionGlobalDiffMode, Scope: ScopeGlobal, LabelKey: "keymap_global_diffMode", DefaultGlobal: ui.KeyShortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyD}},
	{ID: ActionGlobalFetch, Scope: ScopeGlobal, LabelKey: "keymap_global_fetch", DefaultGlobal: ui.KeyShortcut{}},
	{ID: ActionGlobalPush, Scope: ScopeGlobal, LabelKey: "keymap_global_push", DefaultGlobal: ui.KeyShortcut{}},
	{ID: ActionGlobalOpenRepo, Scope: ScopeGlobal, LabelKey: "keymap_global_openRepo", DefaultGlobal: ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyO}},
	{ID: ActionGlobalSettings, Scope: ScopeGlobal, LabelKey: "keymap_global_settings", DefaultGlobal: ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyComma}},

	// Single-key log list shortcuts.
	{ID: ActionLogDown, Scope: ScopeLogList, LabelKey: "keymap_log_down", DefaultSingle: SingleKey{Key: ui.KeyJ}},
	{ID: ActionLogUp, Scope: ScopeLogList, LabelKey: "keymap_log_up", DefaultSingle: SingleKey{Key: ui.KeyK}},
	{ID: ActionLogFocusRevset, Scope: ScopeLogList, LabelKey: "keymap_log_focusRevset", DefaultSingle: SingleKey{Key: ui.KeySlash}},
	{ID: ActionLogJumpWC, Scope: ScopeLogList, LabelKey: "keymap_log_jumpWC", DefaultSingle: SingleKey{Key: ui.KeyG}},
	{ID: ActionLogNew, Scope: ScopeLogList, LabelKey: "keymap_log_new", DefaultSingle: SingleKey{Key: ui.KeyN}},
	{ID: ActionLogEdit, Scope: ScopeLogList, LabelKey: "keymap_log_edit", DefaultSingle: SingleKey{Key: ui.KeyE}},
	{ID: ActionLogSquash, Scope: ScopeLogList, LabelKey: "keymap_log_squash", DefaultSingle: SingleKey{Key: ui.KeyS}},
	{ID: ActionLogDuplicate, Scope: ScopeLogList, LabelKey: "keymap_log_duplicate", DefaultSingle: SingleKey{Key: ui.KeyD}},
	{ID: ActionLogRebase, Scope: ScopeLogList, LabelKey: "keymap_log_rebase", DefaultSingle: SingleKey{Key: ui.KeyR, Shift: true}},
	{ID: ActionLogSplit, Scope: ScopeLogList, LabelKey: "keymap_log_split", DefaultSingle: SingleKey{Key: ui.KeyS, Shift: true}},
	{ID: ActionLogAbandon, Scope: ScopeLogList, LabelKey: "keymap_log_abandon", DefaultSingle: SingleKey{Key: ui.KeyA}},
	{ID: ActionLogDescribe, Scope: ScopeLogList, LabelKey: "keymap_log_describe", DefaultSingle: SingleKey{Key: ui.KeyC}},
	{ID: ActionLogBookmark, Scope: ScopeLogList, LabelKey: "keymap_log_bookmark", DefaultSingle: SingleKey{Key: ui.KeyB}},
	{ID: ActionLogNextConflict, Scope: ScopeLogList, LabelKey: "keymap_log_nextConflict", DefaultSingle: SingleKey{Key: ui.KeyBracketRight}},
	{ID: ActionLogPrevConflict, Scope: ScopeLogList, LabelKey: "keymap_log_prevConflict", DefaultSingle: SingleKey{Key: ui.KeyBracketLeft}},
	{ID: ActionLogResolve, Scope: ScopeLogList, LabelKey: "keymap_log_resolve", DefaultSingle: SingleKey{Key: ui.KeyX}},
}

// Specs returns an ordered copy of all supported bindable actions.
func Specs() []ActionSpec {
	out := make([]ActionSpec, len(defaultSpecs))
	copy(out, defaultSpecs)
	return out
}

// SpecsForScope returns all action specifications belonging to scope.
func SpecsForScope(scope Scope) []ActionSpec {
	var out []ActionSpec
	for _, sp := range defaultSpecs {
		if sp.Scope == scope {
			out = append(out, sp)
		}
	}
	return out
}

// SpecByID returns the ActionSpec for id, if present.
func SpecByID(id string) (ActionSpec, bool) {
	for _, sp := range defaultSpecs {
		if sp.ID == id {
			return sp, true
		}
	}
	return ActionSpec{}, false
}

// Map holds active key bindings across both scopes with thread-safe lookup and updates.
type Map struct {
	mu     sync.RWMutex
	global map[string]ui.KeyShortcut
	single map[string]SingleKey
}

// DefaultMap creates a Map populated with all built-in default bindings.
func DefaultMap() *Map {
	m := &Map{
		global: make(map[string]ui.KeyShortcut),
		single: make(map[string]SingleKey),
	}
	m.ResetDefaults()
	return m
}

// FromOverrides constructs a Map from defaults merged with persisted overrides.
func FromOverrides(overrides map[string]string) *Map {
	m := DefaultMap()
	m.ApplyOverrides(overrides)
	return m
}

// ResetDefaults restores every action to its built-in default binding.
func (m *Map) ResetDefaults() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.global = make(map[string]ui.KeyShortcut)
	m.single = make(map[string]SingleKey)
	for _, sp := range defaultSpecs {
		if sp.Scope == ScopeGlobal {
			m.global[sp.ID] = sp.DefaultGlobal
		} else {
			m.single[sp.ID] = sp.DefaultSingle
		}
	}
}

// Clone returns an independent copy of m.
func (m *Map) Clone() *Map {
	if m == nil {
		return DefaultMap()
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	c := &Map{
		global: make(map[string]ui.KeyShortcut, len(m.global)),
		single: make(map[string]SingleKey, len(m.single)),
	}
	for k, v := range m.global {
		c.global[k] = v
	}
	for k, v := range m.single {
		c.single[k] = v
	}
	return c
}

// Global returns the active ui.KeyShortcut for a ScopeGlobal action.
func (m *Map) Global(id string) ui.KeyShortcut {
	if m == nil {
		if sp, ok := SpecByID(id); ok && sp.Scope == ScopeGlobal {
			return sp.DefaultGlobal
		}
		return ui.KeyShortcut{}
	}
	m.mu.RLock()
	sc := m.global[id]
	m.mu.RUnlock()
	return sc
}

// Single returns the active SingleKey for a ScopeLogList action.
func (m *Map) Single(id string) SingleKey {
	if m == nil {
		if sp, ok := SpecByID(id); ok && sp.Scope == ScopeLogList {
			return sp.DefaultSingle
		}
		return SingleKey{}
	}
	m.mu.RLock()
	sk := m.single[id]
	m.mu.RUnlock()
	return sk
}

// MatchSingle checks whether ev matches the bound SingleKey for action id.
func (m *Map) MatchSingle(id string, ev ui.KeyEvent) bool {
	return m.Single(id).MatchKeyEvent(ev)
}

// ValidateGlobal checks whether binding sc to actionID conflicts with any other ScopeGlobal action.
func (m *Map) ValidateGlobal(actionID string, sc ui.KeyShortcut) error {
	sp, ok := SpecByID(actionID)
	if !ok || sp.Scope != ScopeGlobal {
		return fmt.Errorf("unknown global action %q", actionID)
	}
	if sc.IsZero() {
		return nil
	}
	wantAcc := sc.Accelerator()
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, other := range defaultSpecs {
		if other.Scope != ScopeGlobal || other.ID == actionID {
			continue
		}
		otherSC := m.global[other.ID]
		if !otherSC.IsZero() && otherSC.Accelerator() == wantAcc {
			return &ConflictError{
				ConflictActionID: other.ID,
				ConflictLabelKey: other.LabelKey,
				Binding:          sc.String(),
			}
		}
	}
	return nil
}

// ValidateSingle checks whether binding sk to actionID conflicts with reserved navigation
// keys or any other ScopeLogList action.
func (m *Map) ValidateSingle(actionID string, sk SingleKey) error {
	sp, ok := SpecByID(actionID)
	if !ok || sp.Scope != ScopeLogList {
		return fmt.Errorf("unknown single-key action %q", actionID)
	}
	if sk.IsZero() {
		return nil
	}
	if IsReservedSingleKey(sk.Key) {
		return fmt.Errorf("key is reserved for list navigation")
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, other := range defaultSpecs {
		if other.Scope != ScopeLogList || other.ID == actionID {
			continue
		}
		otherSK := m.single[other.ID]
		if otherSK == sk {
			return &ConflictError{
				ConflictActionID: other.ID,
				ConflictLabelKey: other.LabelKey,
				Binding:          sk.Format(),
			}
		}
	}
	return nil
}

// SetGlobal validates and stores sc for a ScopeGlobal action.
func (m *Map) SetGlobal(actionID string, sc ui.KeyShortcut) error {
	if err := m.ValidateGlobal(actionID, sc); err != nil {
		return err
	}
	m.mu.Lock()
	m.global[actionID] = sc
	m.mu.Unlock()
	return nil
}

// SetSingle validates and stores sk for a ScopeLogList action.
func (m *Map) SetSingle(actionID string, sk SingleKey) error {
	if err := m.ValidateSingle(actionID, sk); err != nil {
		return err
	}
	m.mu.Lock()
	m.single[actionID] = sk
	m.mu.Unlock()
	return nil
}

// ApplyOverrides resets to defaults and applies valid non-conflicting overrides
// from overrides (`actionID -> binding`). Invalid or conflicting entries are ignored safely.
func (m *Map) ApplyOverrides(overrides map[string]string) {
	m.ResetDefaults()
	if len(overrides) == 0 {
		return
	}
	for _, sp := range defaultSpecs {
		raw, ok := overrides[sp.ID]
		if !ok {
			continue
		}
		if sp.Scope == ScopeGlobal {
			sc, err := ui.ParseKeyShortcut(strings.TrimSpace(raw))
			if err != nil {
				continue
			}
			_ = m.SetGlobal(sp.ID, sc)
		} else {
			sk, err := ParseSingleKey(raw)
			if err != nil {
				continue
			}
			_ = m.SetSingle(sp.ID, sk)
		}
	}
}

// Overrides exports only bindings that differ from their built-in defaults.
func (m *Map) Overrides() map[string]string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[string]string)
	for _, sp := range defaultSpecs {
		if sp.Scope == ScopeGlobal {
			cur := m.global[sp.ID].Accelerator()
			def := sp.DefaultGlobal.Accelerator()
			if cur != def {
				out[sp.ID] = cur
			}
		} else {
			cur := m.single[sp.ID].Serialize()
			def := sp.DefaultSingle.Serialize()
			if cur != def {
				out[sp.ID] = cur
			}
		}
	}
	return out
}

var (
	keyNames = map[ui.Key]string{
		ui.KeyA: "a", ui.KeyB: "b", ui.KeyC: "c", ui.KeyD: "d", ui.KeyE: "e",
		ui.KeyF: "f", ui.KeyG: "g", ui.KeyH: "h", ui.KeyI: "i", ui.KeyJ: "j",
		ui.KeyK: "k", ui.KeyL: "l", ui.KeyM: "m", ui.KeyN: "n", ui.KeyO: "o",
		ui.KeyP: "p", ui.KeyQ: "q", ui.KeyR: "r", ui.KeyS: "s", ui.KeyT: "t",
		ui.KeyU: "u", ui.KeyV: "v", ui.KeyW: "w", ui.KeyX: "x", ui.KeyY: "y",
		ui.KeyZ: "z",
		ui.Key0: "0", ui.Key1: "1", ui.Key2: "2", ui.Key3: "3", ui.Key4: "4",
		ui.Key5: "5", ui.Key6: "6", ui.Key7: "7", ui.Key8: "8", ui.Key9: "9",
		ui.KeyF1: "F1", ui.KeyF2: "F2", ui.KeyF3: "F3", ui.KeyF4: "F4",
		ui.KeyF5: "F5", ui.KeyF6: "F6", ui.KeyF7: "F7", ui.KeyF8: "F8",
		ui.KeyF9: "F9", ui.KeyF10: "F10", ui.KeyF11: "F11", ui.KeyF12: "F12",
		ui.KeyMinus: "Minus", ui.KeyEqual: "Equal", ui.KeyComma: "Comma",
		ui.KeyPeriod: "Period", ui.KeySlash: "Slash", ui.KeySemicolon: "Semicolon",
		ui.KeyQuote: "Quote", ui.KeyBracketLeft: "BracketLeft", ui.KeyBracketRight: "BracketRight",
		ui.KeyBackslash: "Backslash", ui.KeyBackquote: "Backquote",
	}

	keyDisplay = map[ui.Key]string{
		ui.KeyA: "A", ui.KeyB: "B", ui.KeyC: "C", ui.KeyD: "D", ui.KeyE: "E",
		ui.KeyF: "F", ui.KeyG: "G", ui.KeyH: "H", ui.KeyI: "I", ui.KeyJ: "J",
		ui.KeyK: "K", ui.KeyL: "L", ui.KeyM: "M", ui.KeyN: "N", ui.KeyO: "O",
		ui.KeyP: "P", ui.KeyQ: "Q", ui.KeyR: "R", ui.KeyS: "S", ui.KeyT: "T",
		ui.KeyU: "U", ui.KeyV: "V", ui.KeyW: "W", ui.KeyX: "X", ui.KeyY: "Y",
		ui.KeyZ: "Z",
		ui.Key0: "0", ui.Key1: "1", ui.Key2: "2", ui.Key3: "3", ui.Key4: "4",
		ui.Key5: "5", ui.Key6: "6", ui.Key7: "7", ui.Key8: "8", ui.Key9: "9",
		ui.KeyF1: "F1", ui.KeyF2: "F2", ui.KeyF3: "F3", ui.KeyF4: "F4",
		ui.KeyF5: "F5", ui.KeyF6: "F6", ui.KeyF7: "F7", ui.KeyF8: "F8",
		ui.KeyF9: "F9", ui.KeyF10: "F10", ui.KeyF11: "F11", ui.KeyF12: "F12",
		ui.KeyMinus: "-", ui.KeyEqual: "=", ui.KeyComma: ",",
		ui.KeyPeriod: ".", ui.KeySlash: "/", ui.KeySemicolon: ";",
		ui.KeyQuote: "'", ui.KeyBracketLeft: "[", ui.KeyBracketRight: "]",
		ui.KeyBackslash: `\`, ui.KeyBackquote: "`",
	}

	nameToKey map[string]ui.Key
)

func init() {
	nameToKey = make(map[string]ui.Key, len(keyNames)+16)
	for k, name := range keyNames {
		nameToKey[strings.ToLower(name)] = k
	}
	nameToKey["-"] = ui.KeyMinus
	nameToKey["="] = ui.KeyEqual
	nameToKey[","] = ui.KeyComma
	nameToKey["."] = ui.KeyPeriod
	nameToKey["/"] = ui.KeySlash
	nameToKey[";"] = ui.KeySemicolon
	nameToKey["'"] = ui.KeyQuote
	nameToKey["["] = ui.KeyBracketLeft
	nameToKey["]"] = ui.KeyBracketRight
	nameToKey[`\`] = ui.KeyBackslash
	nameToKey["`"] = ui.KeyBackquote
}
