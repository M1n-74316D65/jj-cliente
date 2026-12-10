// Package settings renders and manages jj-cliente's standalone Settings
// window (jj binary path, theme, language, diff defaults, revset presets, and
// global + single-key keymap bindings).
package settings

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/keymap"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
)

// Options configures a Settings State instance.
type Options struct {
	Prefs      *app.AppPrefs
	Keymap     *keymap.Map
	FilePicker app.FilePicker
	ParentWin  *mygo.Window
	ValidateJJ func(path string) (version string, ok bool, err error)
	OnChanged  func()
}

// State holds reactive preferences, validation feedback, and keymap capture state.
type State struct {
	Prefs      *app.AppPrefs
	Keymap     *keymap.Map
	FilePicker app.FilePicker
	ParentWin  *mygo.Window
	ValidateJJ func(path string) (version string, ok bool, err error)
	OnChanged  func()

	JJPath            *ui.Signal[string]
	JJValid           *ui.Signal[bool]
	JJStatus          *ui.Signal[string]
	ThemeIdx          *ui.Signal[int]
	LangIdx           *ui.Signal[int]
	DiffLayoutIdx     *ui.Signal[int]
	DiffContextStr    *ui.Signal[string]
	DiffContextErr    *ui.Signal[string]
	AutoSnapshot      *ui.Signal[bool]
	Presets           *ui.Signal[[]string]
	PresetDraft       *ui.Signal[string]
	GlobalShortcuts   map[string]*ui.Signal[ui.KeyShortcut]
	SingleCapturingID *ui.Signal[string]
	KeymapVersion     *ui.Signal[int]
	KeymapErr         *ui.Signal[string]

	post func(func())
}

// NewState initializes a Settings State synchronized with opts.Prefs and opts.Keymap.
func NewState(opts Options) *State {
	prefs := opts.Prefs
	if prefs == nil {
		prefs = app.NewAppPrefs(app.NewMemoryPrefsStore())
	}
	km := opts.Keymap
	if km == nil {
		km = keymap.FromOverrides(prefs.Keymap())
	}
	fp := opts.FilePicker
	if fp == nil {
		fp = app.NativeFilePicker{}
	}

	globalSigs := make(map[string]*ui.Signal[ui.KeyShortcut])
	for _, spec := range keymap.SpecsForScope(keymap.ScopeGlobal) {
		globalSigs[spec.ID] = ui.NewSignal(km.Global(spec.ID))
	}

	st := &State{
		Prefs:             prefs,
		Keymap:            km,
		FilePicker:        fp,
		ParentWin:         opts.ParentWin,
		ValidateJJ:        opts.ValidateJJ,
		OnChanged:         opts.OnChanged,
		JJPath:            ui.NewSignal(prefs.JJPath()),
		JJValid:           ui.NewSignal(true),
		JJStatus:          ui.NewSignal(""),
		ThemeIdx:          ui.NewSignal(themeModeToIndex(prefs.Theme())),
		LangIdx:           ui.NewSignal(langToIndex(prefs.Language())),
		DiffLayoutIdx:     ui.NewSignal(diffLayoutToIndex(prefs.DiffLayout())),
		DiffContextStr:    ui.NewSignal(strconv.Itoa(prefs.DiffContextLines())),
		DiffContextErr:    ui.NewSignal(""),
		AutoSnapshot:      ui.NewSignal(prefs.AutoSnapshot()),
		Presets:           ui.NewSignalFunc(prefs.RevsetPresets(), nil),
		PresetDraft:       ui.NewSignal(""),
		GlobalShortcuts:   globalSigs,
		SingleCapturingID: ui.NewSignal(""),
		KeymapVersion:     ui.NewSignal(0),
		KeymapErr:         ui.NewSignal(""),
	}

	st.refreshInitialJJStatus()
	return st
}

func (st *State) refreshInitialJJStatus() {
	raw := strings.TrimSpace(st.JJPath.Peek())
	if st.ValidateJJ != nil {
		ver, ok, err := st.ValidateJJ(raw)
		if ok {
			st.JJValid.Set(true)
			if ver != "" {
				st.JJStatus.Set(i18n.TfPeek("settings_jjFound", map[string]any{"version": ver}))
			} else if raw == "" {
				st.JJStatus.Set(i18n.TPeek("settings_jjUsingAuto"))
			}
			return
		}
		if err != nil {
			st.JJValid.Set(false)
			st.JJStatus.Set(i18n.TfPeek("settings_jjNotFound", map[string]any{"error": err.Error()}))
			return
		}
	}
	if raw == "" {
		st.JJValid.Set(true)
		st.JJStatus.Set(i18n.TPeek("settings_jjUsingAuto"))
	}
}

func (st *State) dispatch(fn func()) {
	if fn == nil {
		return
	}
	if st.post != nil {
		st.post(fn)
		return
	}
	fn()
}

func (st *State) notifyChanged() {
	if st.OnChanged != nil {
		st.OnChanged()
	}
}

func themeModeToIndex(mode string) int {
	switch theme.NormalizeMode(mode) {
	case "light":
		return 1
	case "dark":
		return 2
	default:
		return 0
	}
}

func indexToThemeMode(idx int) string {
	switch idx {
	case 1:
		return "light"
	case 2:
		return "dark"
	default:
		return "system"
	}
}

func langToIndex(lang string) int {
	if i18n.Normalize(lang) == i18n.LangSpanish {
		return 1
	}
	return 0
}

func indexToLang(idx int) string {
	if idx == 1 {
		return i18n.LangSpanish
	}
	return i18n.LangEnglish
}

func diffLayoutToIndex(lay string) int {
	if strings.EqualFold(strings.TrimSpace(lay), "split") {
		return 1
	}
	return 0
}

func indexToDiffLayout(idx int) string {
	if idx == 1 {
		return "split"
	}
	return "unified"
}

func (st *State) validateJJ(path string) (string, bool, error) {
	if st.ValidateJJ != nil {
		return st.ValidateJJ(path)
	}
	return defaultValidateJJ(path)
}

func defaultValidateJJ(path string) (string, bool, error) {
	target := strings.TrimSpace(path)
	if target == "" {
		resolved, err := exec.LookPath("jj")
		if err != nil {
			return "", false, err
		}
		target = resolved
	} else {
		info, err := os.Stat(target)
		if err != nil {
			return "", false, err
		}
		if info.IsDir() {
			return "", false, errors.New("path is a directory")
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, target, "--version").CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return "", false, errors.New(msg)
	}
	ver := strings.TrimSpace(string(out))
	if ver == "" {
		ver = target
	}
	return ver, true, nil
}

// ValidateBinaryPath validates st.JJPath, updating status signals and persisting
// valid overrides (or clearing on empty input) without overwriting prior valid paths on error.
func (st *State) ValidateBinaryPath() bool {
	raw := strings.TrimSpace(st.JJPath.Peek())
	ver, ok, err := st.validateJJ(raw)
	if raw == "" {
		if st.Prefs.JJPath() != "" {
			_ = st.Prefs.SetJJPath("")
			st.notifyChanged()
		}
		if ok {
			st.JJValid.Set(true)
			if ver != "" {
				st.JJStatus.Set(i18n.TfPeek("settings_jjFound", map[string]any{"version": ver}))
			} else {
				st.JJStatus.Set(i18n.TPeek("settings_jjUsingAuto"))
			}
			return true
		}
		if err != nil {
			st.JJValid.Set(false)
			st.JJStatus.Set(i18n.TfPeek("settings_jjNotFound", map[string]any{"error": err.Error()}))
			return false
		}
		st.JJValid.Set(true)
		st.JJStatus.Set(i18n.TPeek("settings_jjUsingAuto"))
		return true
	}

	if !ok {
		errMsg := "not found"
		if err != nil && strings.TrimSpace(err.Error()) != "" {
			errMsg = err.Error()
		}
		st.JJValid.Set(false)
		st.JJStatus.Set(i18n.TfPeek("settings_jjNotFound", map[string]any{"error": errMsg}))
		return false
	}

	st.JJValid.Set(true)
	if ver != "" {
		st.JJStatus.Set(i18n.TfPeek("settings_jjFound", map[string]any{"version": ver}))
	} else {
		st.JJStatus.Set(raw)
	}
	if st.Prefs.JJPath() != raw {
		_ = st.Prefs.SetJJPath(raw)
		st.notifyChanged()
	}
	return true
}

// BrowseJJPath opens the native/injected file picker to select a jj executable.
func (st *State) BrowseJJPath() {
	if st.FilePicker == nil {
		return
	}
	title := i18n.TPeek("settings_jjPathBrowseTitle")
	parent := st.ParentWin
	go func() {
		picked, err := st.FilePicker.PickFile(parent, title)
		st.dispatch(func() {
			if err != nil || strings.TrimSpace(picked) == "" {
				return
			}
			st.JJPath.Set(picked)
			st.ValidateBinaryPath()
		})
	}()
}

// ClearJJPath resets the jj binary override back to automatic PATH detection.
func (st *State) ClearJJPath() {
	st.JJPath.Set("")
	st.ValidateBinaryPath()
}

// CommitDiffContext validates and persists DiffContextStr if in [0, 20].
func (st *State) CommitDiffContext() bool {
	raw := strings.TrimSpace(st.DiffContextStr.Peek())
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 || n > 20 {
		st.DiffContextErr.Set(i18n.TPeek("settings_diffContextErr"))
		return false
	}
	st.DiffContextErr.Set("")
	if st.Prefs.DiffContextLines() != n {
		_ = st.Prefs.SetDiffContextLines(n)
		st.notifyChanged()
	}
	return true
}

// AddPreset appends raw to Presets if non-empty and unique, and persists the list.
func (st *State) AddPreset(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	cur := st.Presets.Peek()
	if slices.Contains(cur, trimmed) {
		st.PresetDraft.Set("")
		return false
	}
	next := make([]string, len(cur)+1)
	copy(next, cur)
	next[len(cur)] = trimmed
	st.Presets.Set(next)
	st.PresetDraft.Set("")
	_ = st.Prefs.SetRevsetPresets(next)
	st.notifyChanged()
	return true
}

// RemovePreset removes the preset at index idx and persists the list.
func (st *State) RemovePreset(idx int) {
	cur := st.Presets.Peek()
	if idx < 0 || idx >= len(cur) {
		return
	}
	next := make([]string, 0, len(cur)-1)
	next = append(next, cur[:idx]...)
	next = append(next, cur[idx+1:]...)
	st.Presets.Set(next)
	_ = st.Prefs.SetRevsetPresets(next)
	st.notifyChanged()
}

// ResetPresets restores default revset presets and persists them.
func (st *State) ResetPresets() {
	def := app.DefaultRevsetPresets()
	st.Presets.Set(def)
	_ = st.Prefs.SetRevsetPresets(def)
	st.notifyChanged()
}

func (st *State) localizeConflictError(ce *keymap.ConflictError) string {
	loc := i18n.CurrentPeek()
	actionName := ce.ConflictActionID
	if ce.ConflictLabelKey != "" {
		actionName = i18n.FormatIn(loc, ce.ConflictLabelKey, nil)
	}
	return i18n.FormatIn(loc, "settings_keymapConflict", map[string]any{
		"binding": ce.Binding,
		"action":  actionName,
	})
}

func (st *State) validateGlobalShortcut(actionID string, sc ui.KeyShortcut) error {
	if err := st.Keymap.ValidateGlobal(actionID, sc); err != nil {
		var ce *keymap.ConflictError
		if errors.As(err, &ce) {
			msg := st.localizeConflictError(ce)
			st.KeymapErr.Set(msg)
			return errors.New(msg)
		}
		st.KeymapErr.Set(err.Error())
		return err
	}
	return nil
}

func (st *State) applyGlobalShortcutFromSignal(actionID string, sc ui.KeyShortcut) {
	cur := st.Keymap.Global(actionID)
	if cur == sc {
		return
	}
	if err := st.Keymap.SetGlobal(actionID, sc); err != nil {
		var ce *keymap.ConflictError
		if errors.As(err, &ce) {
			st.KeymapErr.Set(st.localizeConflictError(ce))
		} else {
			st.KeymapErr.Set(err.Error())
		}
		if sig := st.GlobalShortcuts[actionID]; sig != nil {
			sig.Set(cur)
		}
		return
	}
	st.KeymapErr.Set("")
	_ = st.Prefs.SetKeymap(st.Keymap.Overrides())
	st.KeymapVersion.Update(func(v int) int { return v + 1 })
	st.notifyChanged()
}

// SetSingleBinding validates and applies sk to a ScopeLogList action, persisting overrides.
func (st *State) SetSingleBinding(actionID string, sk keymap.SingleKey) error {
	if err := st.Keymap.SetSingle(actionID, sk); err != nil {
		var ce *keymap.ConflictError
		if errors.As(err, &ce) {
			msg := st.localizeConflictError(ce)
			st.KeymapErr.Set(msg)
			return errors.New(msg)
		}
		if !sk.IsZero() && keymap.IsReservedSingleKey(sk.Key) {
			msg := i18n.TPeek("settings_keymapReservedErr")
			st.KeymapErr.Set(msg)
			return errors.New(msg)
		}
		st.KeymapErr.Set(err.Error())
		return err
	}
	st.KeymapErr.Set("")
	_ = st.Prefs.SetKeymap(st.Keymap.Overrides())
	st.KeymapVersion.Update(func(v int) int { return v + 1 })
	st.notifyChanged()
	return nil
}

// RestoreDefaultKeymap resets both global and single-key bindings to defaults.
func (st *State) RestoreDefaultKeymap() {
	st.Keymap.ResetDefaults()
	for _, spec := range keymap.SpecsForScope(keymap.ScopeGlobal) {
		if sig := st.GlobalShortcuts[spec.ID]; sig != nil {
			sig.Set(st.Keymap.Global(spec.ID))
		}
	}
	st.SingleCapturingID.Set("")
	st.KeymapErr.Set("")
	_ = st.Prefs.SetKeymap(nil)
	st.KeymapVersion.Update(func(v int) int { return v + 1 })
	st.notifyChanged()
}

func (st *State) handleSingleCaptureKey(specID string, ev ui.KeyEvent) bool {
	if st.SingleCapturingID.Peek() != specID {
		if ev.Mods == 0 && (ev.Key == ui.KeyEnter || ev.Key == ui.KeySpace) {
			st.KeymapErr.Set("")
			st.SingleCapturingID.Set(specID)
			return true
		}
		return false
	}

	// Ignore bare modifier presses while waiting for the actual key.
	if ev.Key == ui.KeyUnknown {
		return true
	}
	if ev.Key == ui.KeyEscape && ev.Mods == 0 {
		st.SingleCapturingID.Set("")
		st.KeymapErr.Set("")
		return true
	}
	if (ev.Key == ui.KeyBackspace || ev.Key == ui.KeyDelete) && ev.Mods == 0 {
		st.SingleCapturingID.Set("")
		_ = st.SetSingleBinding(specID, keymap.SingleKey{})
		return true
	}
	if ev.Key == ui.KeyTab {
		st.SingleCapturingID.Set("")
		return false
	}

	if ev.Mods&^ui.Shift != 0 {
		st.KeymapErr.Set(i18n.TPeek("settings_keymapModifierErr"))
		return true
	}
	if keymap.IsReservedSingleKey(ev.Key) {
		st.KeymapErr.Set(i18n.TPeek("settings_keymapReservedErr"))
		return true
	}
	sk, err := keymap.SingleKeyFromEvent(ev)
	if err != nil {
		st.KeymapErr.Set(err.Error())
		return true
	}
	if err := st.SetSingleBinding(specID, sk); err != nil {
		return true
	}
	st.SingleCapturingID.Set("")
	return true
}

// View renders the reactive, scrollable Settings UI.
func View(st *State) {
	if cur := ui.Current(); cur != nil {
		st.post = cur.Post
	}

	// Watch control signals outside DynamicOn so locale switches don't re-register watches.
	ui.Watch(st.ThemeIdx.Get, func(idx, _ int) {
		mode := indexToThemeMode(idx)
		if st.Prefs.Theme() != mode {
			_ = st.Prefs.SetTheme(mode)
			theme.ApplySource(mode)
			st.notifyChanged()
		}
	})
	ui.Watch(st.LangIdx.Get, func(idx, _ int) {
		lang := indexToLang(idx)
		if st.Prefs.Language() != lang {
			_ = st.Prefs.SetLanguage(lang)
			i18n.SetLocale(lang)
			st.notifyChanged()
		}
	})
	ui.Watch(st.DiffLayoutIdx.Get, func(idx, _ int) {
		lay := indexToDiffLayout(idx)
		if st.Prefs.DiffLayout() != lay {
			_ = st.Prefs.SetDiffLayout(lay)
			st.notifyChanged()
		}
	})
	ui.Watch(st.AutoSnapshot.Get, func(on, _ bool) {
		if st.Prefs.AutoSnapshot() != on {
			_ = st.Prefs.SetAutoSnapshot(on)
			st.notifyChanged()
		}
	})
	for _, spec := range keymap.SpecsForScope(keymap.ScopeGlobal) {
		actionID := spec.ID
		sig := st.GlobalShortcuts[actionID]
		if sig == nil {
			continue
		}
		ui.Watch(sig.Get, func(sc, _ ui.KeyShortcut) {
			st.applyGlobalShortcutFromSignal(actionID, sc)
		})
	}

	ui.DynamicOn(i18n.Locale.Get, func(string) {
		ui.Column().Style(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Overflow(s.Scroll),
			s.Padding(20),
			s.Gap(16),
			s.Background(s.Palette.Background),
		).Children(func() {
			// Header
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				ui.Text(i18n.TPeek("settings_title")).Role(ui.RoleHeading).Style(s.FontSize(20), s.FontWeight(s.Bold))
				ui.Text(i18n.TPeek("settings_subtitle")).Style(theme.MutedSmall)
			})

			// Section 1: General
			renderSectionCard(i18n.TPeek("settings_sectionGeneral"), func() {
				// jj Binary Path
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Text(i18n.TPeek("settings_jjPathLabel")).Style(s.FontSize(13), s.FontWeight(s.Semibold))
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.TextInput(st.JJPath).
							Placeholder(i18n.TPeek("settings_jjPathPlaceholder")).
							OnSubmit(func() { st.ValidateBinaryPath() }).
							Label(i18n.TPeek("settings_jjPathLabel")).
							Style(s.Grow(1), theme.FocusRing)
						ui.Button(i18n.TPeek("settings_jjPathBrowse")).
							Style(s.Padding(6, 12)).
							OnClick(func() { st.BrowseJJPath() })
						ui.Button(i18n.TPeek("settings_jjPathValidate")).
							Style(s.Padding(6, 12)).
							OnClick(func() { st.ValidateBinaryPath() })
						ui.Button(i18n.TPeek("settings_jjPathAuto")).
							Style(s.Padding(6, 12)).
							OnClick(func() { st.ClearJJPath() })
					})
					ui.Show(func() bool { return st.JJStatus.Get() != "" && st.JJValid.Get() }, func() {
						ui.Text(st.JJStatus.Get).Style(theme.MutedSmall)
					})
					ui.Show(func() bool { return st.JJStatus.Get() != "" && !st.JJValid.Get() }, func() {
						ui.Text(st.JJStatus.Get).Style(s.TextColor(s.Palette.Danger), s.FontSize(12))
					})
				})

				// Theme & Language row
				ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Center)).Children(func() {
					ui.Column().Style(s.Gap(6), s.Grow(1)).Children(func() {
						ui.Text(i18n.TPeek("settings_themeLabel")).Style(s.FontSize(13), s.FontWeight(s.Semibold))
						ui.Segmented(
							st.ThemeIdx,
							i18n.TPeek("settings_themeSystem"),
							i18n.TPeek("settings_themeLight"),
							i18n.TPeek("settings_themeDark"),
						).Label(i18n.TPeek("settings_themeLabel"))
					})
					ui.Column().Style(s.Gap(6), s.Grow(1)).Children(func() {
						ui.Text(i18n.TPeek("settings_langLabel")).Style(s.FontSize(13), s.FontWeight(s.Semibold))
						ui.Segmented(
							st.LangIdx,
							i18n.TPeek("settings_langEn"),
							i18n.TPeek("settings_langEs"),
						).Label(i18n.TPeek("settings_langLabel"))
					})
				})

				// Auto-snapshot checkbox
				ui.Checkbox(st.AutoSnapshot, i18n.TPeek("settings_autoSnapshotLabel")).
					Style(theme.FocusRing)
			})

			// Section 2: Diff
			renderSectionCard(i18n.TPeek("settings_sectionDiff"), func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Start)).Children(func() {
					ui.Column().Style(s.Gap(6), s.Grow(1)).Children(func() {
						ui.Text(i18n.TPeek("settings_diffLayoutLabel")).Style(s.FontSize(13), s.FontWeight(s.Semibold))
						ui.Segmented(
							st.DiffLayoutIdx,
							i18n.TPeek("settings_diffLayoutUnified"),
							i18n.TPeek("settings_diffLayoutSplit"),
						).Label(i18n.TPeek("settings_diffLayoutLabel"))
					})

					ui.Column().Style(s.Gap(6), s.Width(220)).Children(func() {
						ui.Text(i18n.TPeek("settings_diffContextLabel")).Style(s.FontSize(13), s.FontWeight(s.Semibold))
						ui.TextInput(st.DiffContextStr).
							OnChange(func() { st.CommitDiffContext() }).
							OnSubmit(func() { st.CommitDiffContext() }).
							Label(i18n.TPeek("settings_diffContextLabel")).
							Style(s.Width(s.Fill), theme.FocusRing)
						ui.Show(func() bool { return st.DiffContextErr.Get() != "" }, func() {
							ui.Text(st.DiffContextErr.Get).Style(s.TextColor(s.Palette.Danger), s.FontSize(12))
						})
					})
				})
			})

			// Section 3: Revset Presets
			renderSectionCard(i18n.TPeek("settings_sectionPresets"), func() {
				ui.Dynamic(func() {
					items := st.Presets.Get()
					ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
						for i, preset := range items {
							idx := i
							pText := preset
							ui.Row().Style(
								s.Width(s.Fill),
								s.Justify(s.SpaceBetween),
								s.Align(s.Center),
								s.Padding(4, 8),
								s.Radius(6),
								s.Background(s.Palette.Background),
								s.BorderWidth(1),
								s.BorderColor(s.Palette.Border),
							).Children(func() {
								ui.Text(pText).Style(theme.MonoSmall)
								ui.Button("✕").
									Label(i18n.TfPeek("settings_presetRemove", map[string]any{"preset": pText})).
									Style(s.Padding(2, 8), s.FontSize(11)).
									OnClick(func() { st.RemovePreset(idx) })
							})
						}
					})
				})

				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.TextInput(st.PresetDraft).
						Placeholder(i18n.TPeek("settings_presetsPlaceholder")).
						OnSubmit(func() { st.AddPreset(st.PresetDraft.Peek()) }).
						Label(i18n.TPeek("settings_presetsPlaceholder")).
						Style(s.Grow(1), theme.FocusRing)
					ui.Button(i18n.TPeek("settings_presetsAdd")).
						Style(s.Padding(6, 12)).
						OnClick(func() { st.AddPreset(st.PresetDraft.Peek()) })
					ui.Button(i18n.TPeek("settings_presetsReset")).
						Style(s.Padding(6, 12)).
						OnClick(func() { st.ResetPresets() })
				})
			})

			// Section 4: Keyboard Shortcuts
			renderSectionCard(i18n.TPeek("settings_sectionKeymap"), func() {
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
					ui.Text(i18n.TPeek("settings_keymapGlobalTitle")).Style(s.FontSize(13), s.FontWeight(s.Semibold))
					ui.Button(i18n.TPeek("settings_restoreDefaults")).
						Style(s.Padding(5, 12), s.FontSize(12)).
						OnClick(func() { st.RestoreDefaultKeymap() })
				})
				ui.Text(i18n.TPeek("settings_keymapGlobalHint")).Style(theme.MutedSmall)

				ui.Show(func() bool { return st.KeymapErr.Get() != "" }, func() {
					ui.Row().Role(ui.RoleAlert).Style(
						s.Width(s.Fill),
						s.Padding(8, 12),
						s.Radius(6),
						s.Background(theme.DangerBannerBG),
						s.BorderWidth(1),
						s.BorderColor(theme.DangerBannerBorder),
					).Children(func() {
						ui.Text(st.KeymapErr.Get).Style(s.TextColor(theme.DangerBannerText), s.FontSize(12), s.FontWeight(s.Semibold))
					})
				})

				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					for _, spec := range keymap.SpecsForScope(keymap.ScopeGlobal) {
						actionID := spec.ID
						actionLabel := i18n.TPeek(spec.LabelKey)
						sig := st.GlobalShortcuts[actionID]
						ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(12)).Children(func() {
							ui.Text(actionLabel).Style(s.FontSize(13), s.Grow(1))
							ui.ShortcutRecorder(sig).
								Label(actionLabel).
								Placeholder(i18n.TPeek("settings_keymapRecorderPlaceholder")).
								Validate(func(sc ui.KeyShortcut) error {
									return st.validateGlobalShortcut(actionID, sc)
								}).
								Style(s.Width(210), theme.FocusRing)
						})
					}
				})

				ui.Column().Style(s.Width(s.Fill), s.PaddingTop(8), s.Gap(4)).Children(func() {
					ui.Text(i18n.TPeek("settings_keymapLogTitle")).Style(s.FontSize(13), s.FontWeight(s.Semibold))
					ui.Text(i18n.TPeek("settings_keymapLogHint")).Style(theme.MutedSmall)
				})

				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					for _, spec := range keymap.SpecsForScope(keymap.ScopeLogList) {
						specID := spec.ID
						actionLabel := i18n.TPeek(spec.LabelKey)
						clearLabel := fmt.Sprintf("%s %s", i18n.TPeek("settings_keymapClear"), actionLabel)

						ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8)).Children(func() {
							ui.Text(actionLabel).Style(s.FontSize(13), s.Grow(1))
							ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
								var btnEl ui.Element
								btnEl = ui.Button(func() string {
									_ = st.KeymapVersion.Get()
									if st.SingleCapturingID.Get() == specID {
										return i18n.T("settings_keymapRecording")
									}
									sk := st.Keymap.Single(specID)
									if sk.IsZero() {
										return i18n.T("settings_keymapUnbound")
									}
									return sk.Format()
								}).
									Label(actionLabel).
									Ref(&btnEl).
									Style(s.Width(130), theme.MonoSmall, theme.FocusRing).
									OnClick(func() {
										st.KeymapErr.Set("")
										st.SingleCapturingID.Set(specID)
										btnEl.Focus()
									}).
									OnFocusLeave(func() {
										if st.SingleCapturingID.Peek() == specID {
											st.SingleCapturingID.Set("")
										}
									}).
									OnKey(func(ev ui.KeyEvent) bool {
										return st.handleSingleCaptureKey(specID, ev)
									})

								ui.Button(i18n.TPeek("settings_keymapClear")).
									Label(clearLabel).
									Style(s.Padding(4, 10), s.FontSize(11)).
									OnClick(func() {
										if st.SingleCapturingID.Peek() == specID {
											st.SingleCapturingID.Set("")
										}
										_ = st.SetSingleBinding(specID, keymap.SingleKey{})
									})
							})
						})
					}
				})
			})
		})
	})
}

func renderSectionCard(title string, body func()) {
	ui.Column().Style(theme.CardStyle, s.Width(s.Fill), s.Gap(10)).Children(func() {
		ui.Text(title).Role(ui.RoleHeading).Style(s.FontSize(15), s.FontWeight(s.Bold))
		body()
	})
}
