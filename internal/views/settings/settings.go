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
	"github.com/M1n-74316D65/jj-cliente/internal/icons"
	"github.com/M1n-74316D65/jj-cliente/internal/keymap"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
)

const (
	sectionGeneral = "general"
	sectionDiff    = "diff"
	sectionPresets = "presets"
	sectionKeymap  = "keymap"
)

var (
	settingsNavBtnStyle = s.Of(
		s.Width(s.Fill),
		s.Height(30),
		s.Padding(0, theme.Space2),
		s.Radius(theme.RadiusMD),
		s.Gap(theme.Space2),
		s.Align(s.Center),
		s.Justify(s.Start),
		s.TextColor(theme.TextMuted),
		s.Hover(s.Background(theme.SurfaceHoverBG), s.TextColor(theme.TextPrimary)),
		s.Pressed(s.Background(theme.SurfacePressedBG)),
		theme.FocusRing,
	)

	settingsNavActiveStyle = s.Of(
		s.Background(theme.RowSelectedBG),
		s.TextColor(theme.AccentLink),
	)

	settingsStepperBtnStyle = s.Of(
		s.Width(28),
		s.Height(28),
		s.Radius(theme.RadiusMD),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(theme.SurfaceBG),
		s.BorderWidth(1),
		s.BorderColor(theme.StrongBorder),
		s.TextColor(theme.TextPrimary),
		s.Hover(s.Background(theme.SurfaceHoverBG)),
		s.Pressed(s.Background(theme.SurfacePressedBG)),
		theme.FocusRing,
	)

	settingsPresetRemoveBtnStyle = s.Of(
		s.Width(24),
		s.Height(24),
		s.Radius(theme.RadiusSM),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.TextColor(theme.TextMuted),
		s.Hover(s.Background(theme.SurfaceHoverBG), s.TextColor(theme.TextPrimary)),
		s.Pressed(s.Background(theme.SurfacePressedBG)),
		theme.FocusRing,
	)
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
	BeginnerHints     *ui.Signal[bool]
	Presets           *ui.Signal[[]string]
	PresetDraft       *ui.Signal[string]
	GlobalShortcuts   map[string]*ui.Signal[ui.KeyShortcut]
	SingleCapturingID *ui.Signal[string]
	KeymapVersion     *ui.Signal[int]
	KeymapErr         *ui.Signal[string]
	ActiveSection     *ui.Signal[string]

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
		BeginnerHints:     ui.NewSignal(prefs.BeginnerHints()),
		Presets:           ui.NewSignalFunc(prefs.RevsetPresets(), nil),
		PresetDraft:       ui.NewSignal(""),
		GlobalShortcuts:   globalSigs,
		SingleCapturingID: ui.NewSignal(""),
		KeymapVersion:     ui.NewSignal(0),
		KeymapErr:         ui.NewSignal(""),
		ActiveSection:     ui.NewSignal(sectionGeneral),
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
	ui.Watch(st.BeginnerHints.Get, func(on, _ bool) {
		if st.Prefs.BeginnerHints() != on {
			_ = st.Prefs.SetBeginnerHints(on)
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
		var generalSec, diffSec, presetsSec, keymapSec ui.Element

		renderNavItem := func(id string, icon *ui.SVG, label string, target *ui.Element) {
			ui.ButtonBase().
				Label(label).
				Style(
					settingsNavBtnStyle,
					s.When(func() bool { return st.ActiveSection.Get() == id }, settingsNavActiveStyle),
				).
				OnClick(func() {
					st.ActiveSection.Set(id)
					if target != nil {
						target.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Start})
					}
				}).
				Children(func() {
					icons.SM(icon).Style(s.Shrink(0))
					ui.Text(label).Style(s.FontSize(theme.TextSM), s.FontWeight(s.Medium), s.NoWrap(true))
				})
		}

		ui.Row().Style(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Background(theme.CanvasBG),
		).Children(func() {
			// Left navigation rail (NetPulse / macOS Settings two-pane layout).
			ui.Column().Style(
				theme.SidebarPane,
				s.Width(theme.SettingsSidebarW),
				s.Shrink(0),
				s.Height(s.Fill),
				s.Padding(theme.Space4, theme.Space3),
				s.Justify(s.SpaceBetween),
			).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Space4)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Padding(0, theme.Space2), s.Gap(2)).Children(func() {
						ui.Text(i18n.TPeek("settings_title")).Role(ui.RoleHeading).Style(theme.HeadingMD, s.TextColor(theme.TextPrimary))
						ui.Text(i18n.TPeek("settings_subtitle")).Style(theme.Caption)
					})
					ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
						renderNavItem(sectionGeneral, icons.Sliders, i18n.TPeek("settings_sectionGeneral"), &generalSec)
						renderNavItem(sectionDiff, icons.FileDiff, i18n.TPeek("settings_sectionDiff"), &diffSec)
						renderNavItem(sectionPresets, icons.Filter, i18n.TPeek("settings_sectionPresets"), &presetsSec)
						renderNavItem(sectionKeymap, icons.Keyboard, i18n.TPeek("settings_sectionKeymap"), &keymapSec)
					})
				})

				// Sidebar footer: live jj health indicator.
				ui.Column().Style(
					s.Width(s.Fill),
					s.PaddingTop(theme.Space3),
					s.BorderWidth(1, 0, 0, 0),
					s.BorderColor(theme.HairlineBorder),
					s.Gap(2),
				).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(5), s.Align(s.Center), s.Overflow(s.Clip)).Children(func() {
						ui.Show(st.JJValid.Get, func() {
							icons.XS(icons.Check).Style(s.TextColor(theme.DiffAddText), s.Shrink(0))
						})
						ui.Show(func() bool { return !st.JJValid.Get() }, func() {
							icons.XS(icons.AlertTriangle).Style(s.TextColor(theme.DangerBannerText), s.Shrink(0))
						})
						ui.Text(func() string {
							if str := st.JJStatus.Get(); str != "" {
								return str
							}
							return "jj"
						}).Style(theme.MonoXS, s.TextColor(theme.TextMuted), s.Grow(1), s.MinWidth(0), s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip), s.Ellipsis("…"))
					})
				})
			})

			// Right scrollable content pane with capped readable measure (680px).
			ui.Column().Style(
				s.Grow(1),
				s.MinWidth(0),
				s.Height(s.Fill),
				s.Overflow(s.Scroll),
				s.Padding(theme.Space5, theme.Space6),
				s.Background(theme.CanvasBG),
			).Children(func() {
				ui.Column().Style(
					s.Width(s.Fill),
					s.MaxWidth(theme.SettingsMaxContentW),
					s.Gap(theme.Space5),
				).Children(func() {
					// Section 1: General
					renderSectionCard(&generalSec, i18n.TPeek("settings_sectionGeneral"), func() {
						// jj Binary Path
						ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Space2)).Children(func() {
							ui.Text(i18n.TPeek("settings_jjPathLabel")).Style(s.FontSize(theme.TextSM), s.FontWeight(s.Semibold), s.TextColor(theme.TextPrimary))
							ui.Row().Style(s.Width(s.Fill), s.Gap(theme.Space2), s.Align(s.Center)).Children(func() {
								ui.TextInput(st.JJPath).
									Placeholder(i18n.TPeek("settings_jjPathPlaceholder")).
									OnSubmit(func() { st.ValidateBinaryPath() }).
									Label(i18n.TPeek("settings_jjPathLabel")).
									Style(s.Grow(1), theme.FocusRing)
								ui.Button(i18n.TPeek("settings_jjPathBrowse")).
									Style(s.Height(28), s.Padding(0, theme.Space3), s.Radius(theme.RadiusMD)).
									OnClick(func() { st.BrowseJJPath() })
								ui.Button(i18n.TPeek("settings_jjPathValidate")).
									Style(s.Height(28), s.Padding(0, theme.Space3), s.Radius(theme.RadiusMD)).
									OnClick(func() { st.ValidateBinaryPath() })
								ui.Button(i18n.TPeek("settings_jjPathAuto")).
									Style(s.Height(28), s.Padding(0, theme.Space3), s.Radius(theme.RadiusMD)).
									OnClick(func() { st.ClearJJPath() })
							})
							ui.Show(func() bool { return st.JJStatus.Get() != "" && st.JJValid.Get() }, func() {
								ui.Text(st.JJStatus.Get).Style(theme.MutedSmall)
							})
							ui.Show(func() bool { return st.JJStatus.Get() != "" && !st.JJValid.Get() }, func() {
								ui.Text(st.JJStatus.Get).Style(s.TextColor(theme.DangerBannerText), s.FontSize(theme.TextSM))
							})
						})

						ui.Divider().Style(s.BorderColor(theme.HairlineBorder))

						// Theme row (strictly content-sized Segmented control).
						ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(theme.Space3)).Children(func() {
							ui.Text(i18n.TPeek("settings_themeLabel")).Style(s.FontSize(theme.TextSM), s.FontWeight(s.Semibold), s.TextColor(theme.TextPrimary))
							ui.Segmented(
								st.ThemeIdx,
								i18n.TPeek("settings_themeSystem"),
								i18n.TPeek("settings_themeLight"),
								i18n.TPeek("settings_themeDark"),
							).Label(i18n.TPeek("settings_themeLabel")).Style(theme.ContentFit)
						})

						ui.Divider().Style(s.BorderColor(theme.HairlineBorder))

						// Language row (strictly content-sized Segmented control).
						ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(theme.Space3)).Children(func() {
							ui.Text(i18n.TPeek("settings_langLabel")).Style(s.FontSize(theme.TextSM), s.FontWeight(s.Semibold), s.TextColor(theme.TextPrimary))
							ui.Segmented(
								st.LangIdx,
								i18n.TPeek("settings_langEn"),
								i18n.TPeek("settings_langEs"),
							).Label(i18n.TPeek("settings_langLabel")).Style(theme.ContentFit)
						})

						ui.Divider().Style(s.BorderColor(theme.HairlineBorder))

						// Auto-snapshot switch.
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
							ui.Switch(st.AutoSnapshot, i18n.TPeek("settings_autoSnapshotLabel")).
								Style(theme.FocusRing)
						})

						ui.Divider().Style(s.BorderColor(theme.HairlineBorder))

						// Git → jj beginner hints switch.
						ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
							ui.Switch(st.BeginnerHints, i18n.TPeek("settings_beginnerHintsLabel")).
								Style(theme.FocusRing)
							ui.Text(i18n.TPeek("settings_beginnerHintsHelp")).Style(theme.MutedSmall)
						})
					})

					// Section 2: Diff
					renderSectionCard(&diffSec, i18n.TPeek("settings_sectionDiff"), func() {
						ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(theme.Space3)).Children(func() {
							ui.Text(i18n.TPeek("settings_diffLayoutLabel")).Style(s.FontSize(theme.TextSM), s.FontWeight(s.Semibold), s.TextColor(theme.TextPrimary))
							ui.Segmented(
								st.DiffLayoutIdx,
								i18n.TPeek("settings_diffLayoutUnified"),
								i18n.TPeek("settings_diffLayoutSplit"),
							).Label(i18n.TPeek("settings_diffLayoutLabel")).Style(theme.ContentFit)
						})

						ui.Divider().Style(s.BorderColor(theme.HairlineBorder))

						ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Space1)).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(theme.Space3)).Children(func() {
								ui.Text(i18n.TPeek("settings_diffContextLabel")).Style(s.FontSize(theme.TextSM), s.FontWeight(s.Semibold), s.TextColor(theme.TextPrimary))
								ui.Row().Style(s.Gap(theme.Space1), s.Align(s.Center)).Children(func() {
									stepContext := func(delta int) {
										n, err := strconv.Atoi(strings.TrimSpace(st.DiffContextStr.Peek()))
										if err != nil {
											n = st.Prefs.DiffContextLines()
										}
										n += delta
										if n < 0 {
											n = 0
										}
										if n > 20 {
											n = 20
										}
										st.DiffContextStr.Set(strconv.Itoa(n))
										st.CommitDiffContext()
									}
									ui.ButtonBase().Label("Decrease context lines").Style(settingsStepperBtnStyle).OnClick(func() { stepContext(-1) }).Children(func() {
										ui.Text("−").Style(theme.MonoSmall, s.FontWeight(s.Semibold))
									})
									ui.TextInput(st.DiffContextStr).
										OnChange(func() { st.CommitDiffContext() }).
										OnSubmit(func() { st.CommitDiffContext() }).
										Label(i18n.TPeek("settings_diffContextLabel")).
										Style(s.Width(64), theme.MonoTabular, theme.FocusRing)
									ui.ButtonBase().Label("Increase context lines").Style(settingsStepperBtnStyle).OnClick(func() { stepContext(1) }).Children(func() {
										ui.Text("+").Style(theme.MonoSmall, s.FontWeight(s.Semibold))
									})
								})
							})
							ui.Show(func() bool { return st.DiffContextErr.Get() != "" }, func() {
								ui.Text(st.DiffContextErr.Get).Style(s.TextColor(theme.DangerBannerText), s.FontSize(theme.TextSM))
							})
						})
					})

					// Section 3: Revset Presets
					renderSectionCard(&presetsSec, i18n.TPeek("settings_sectionPresets"), func() {
						ui.Column().Style(
							s.Width(s.Fill),
							s.Background(theme.CanvasBG),
							s.BorderWidth(1),
							s.BorderColor(theme.HairlineBorder),
							s.Radius(theme.RadiusMD),
						).Children(func() {
							ui.Dynamic(func() {
								items := st.Presets.Get()
								for i, preset := range items {
									idx := i
									pText := preset
									rowStyle := s.Of(
										s.Width(s.Fill),
										s.Justify(s.SpaceBetween),
										s.Align(s.Center),
										s.Padding(theme.Space2, theme.Space3),
										theme.RowHover,
									)
									if i < len(items)-1 {
										rowStyle = s.Of(rowStyle, s.BorderWidth(0, 0, 1, 0), s.BorderColor(theme.HairlineBorder))
									}
									ui.Row().Style(rowStyle).Children(func() {
										ui.Text(pText).Style(theme.MonoSmall, s.TextColor(theme.TextPrimary))
										ui.ButtonBase().
											Label(i18n.TfPeek("settings_presetRemove", map[string]any{"preset": pText})).
											Style(settingsPresetRemoveBtnStyle).
											OnClick(func() { st.RemovePreset(idx) }).
											Children(func() {
												icons.XS(icons.Close)
											})
									})
								}
							})
						})

						ui.Row().Style(s.Width(s.Fill), s.Gap(theme.Space2), s.Align(s.Center)).Children(func() {
							ui.TextInput(st.PresetDraft).
								Placeholder(i18n.TPeek("settings_presetsPlaceholder")).
								OnSubmit(func() { st.AddPreset(st.PresetDraft.Peek()) }).
								Label(i18n.TPeek("settings_presetsPlaceholder")).
								Style(s.Grow(1), theme.FocusRing)
							ui.Button(i18n.TPeek("settings_presetsAdd")).
								Style(s.Height(28), s.Padding(0, theme.Space3), s.Radius(theme.RadiusMD)).
								OnClick(func() { st.AddPreset(st.PresetDraft.Peek()) })
							ui.Button(i18n.TPeek("settings_presetsReset")).
								Style(s.Height(28), s.Padding(0, theme.Space3), s.Radius(theme.RadiusMD)).
								OnClick(func() { st.ResetPresets() })
						})
					})

					// Section 4: Keyboard Shortcuts
					renderSectionCard(&keymapSec, i18n.TPeek("settings_sectionKeymap"), func() {
						ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
							ui.Column().Style(s.Gap(2)).Children(func() {
								ui.Text(i18n.TPeek("settings_keymapGlobalTitle")).Style(s.FontSize(theme.TextSM), s.FontWeight(s.Semibold), s.TextColor(theme.TextPrimary))
								ui.Text(i18n.TPeek("settings_keymapGlobalHint")).Style(theme.MutedSmall)
							})
							ui.Button(i18n.TPeek("settings_restoreDefaults")).
								Style(s.Height(26), s.Padding(0, theme.Space3), s.FontSize(theme.TextSM), s.Radius(theme.RadiusMD)).
								OnClick(func() { st.RestoreDefaultKeymap() })
						})

						ui.Show(func() bool { return st.KeymapErr.Get() != "" }, func() {
							ui.Row().Role(ui.RoleAlert).Style(
								theme.CompactBanner(theme.DangerBannerBG, theme.DangerBannerBorder, theme.DangerBannerText),
								s.Width(s.Fill),
								s.Radius(theme.RadiusMD),
								s.BorderWidth(1),
							).Children(func() {
								icons.SM(icons.AlertTriangle).Style(s.Shrink(0))
								ui.Text(st.KeymapErr.Get).Style(s.TextColor(theme.DangerBannerText), s.FontSize(theme.TextSM), s.FontWeight(s.Semibold))
							})
						})

						ui.Column().Style(
							s.Width(s.Fill),
							s.Background(theme.CanvasBG),
							s.BorderWidth(1),
							s.BorderColor(theme.HairlineBorder),
							s.Radius(theme.RadiusMD),
						).Children(func() {
							globalSpecs := keymap.SpecsForScope(keymap.ScopeGlobal)
							for i, spec := range globalSpecs {
								actionID := spec.ID
								actionLabel := i18n.TPeek(spec.LabelKey)
								sig := st.GlobalShortcuts[actionID]
								rowStyle := s.Of(
									s.Width(s.Fill),
									s.Justify(s.SpaceBetween),
									s.Align(s.Center),
									s.Padding(theme.Space2, theme.Space3),
									s.Gap(theme.Space3),
								)
								if i < len(globalSpecs)-1 {
									rowStyle = s.Of(rowStyle, s.BorderWidth(0, 0, 1, 0), s.BorderColor(theme.HairlineBorder))
								}
								ui.Row().Style(rowStyle).Children(func() {
									ui.Text(actionLabel).Style(s.FontSize(theme.TextSM), s.Grow(1), s.TextColor(theme.TextPrimary))
									ui.ShortcutRecorder(sig).
										Label(actionLabel).
										Placeholder(i18n.TPeek("settings_keymapRecorderPlaceholder")).
										Validate(func(sc ui.KeyShortcut) error {
											return st.validateGlobalShortcut(actionID, sc)
										}).
										Style(s.Width(200), theme.FocusRing)
								})
							}
						})

						ui.Column().Style(s.Width(s.Fill), s.PaddingTop(theme.Space2), s.Gap(2)).Children(func() {
							ui.Text(i18n.TPeek("settings_keymapLogTitle")).Style(s.FontSize(theme.TextSM), s.FontWeight(s.Semibold), s.TextColor(theme.TextPrimary))
							ui.Text(i18n.TPeek("settings_keymapLogHint")).Style(theme.MutedSmall)
						})

						ui.Column().Style(
							s.Width(s.Fill),
							s.Background(theme.CanvasBG),
							s.BorderWidth(1),
							s.BorderColor(theme.HairlineBorder),
							s.Radius(theme.RadiusMD),
						).Children(func() {
							logSpecs := keymap.SpecsForScope(keymap.ScopeLogList)
							for i, spec := range logSpecs {
								specID := spec.ID
								actionLabel := i18n.TPeek(spec.LabelKey)
								clearLabel := fmt.Sprintf("%s %s", i18n.TPeek("settings_keymapClear"), actionLabel)
								rowStyle := s.Of(
									s.Width(s.Fill),
									s.Justify(s.SpaceBetween),
									s.Align(s.Center),
									s.Padding(theme.Space2, theme.Space3),
									s.Gap(theme.Space2),
								)
								if i < len(logSpecs)-1 {
									rowStyle = s.Of(rowStyle, s.BorderWidth(0, 0, 1, 0), s.BorderColor(theme.HairlineBorder))
								}
								ui.Row().Style(rowStyle).Children(func() {
									ui.Text(actionLabel).Style(s.FontSize(theme.TextSM), s.Grow(1), s.TextColor(theme.TextPrimary))
									ui.Row().Style(s.Gap(theme.Space2), s.Align(s.Center)).Children(func() {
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
											Style(
												s.MinWidth(108),
												s.Height(26),
												s.Padding(0, theme.Space2),
												s.Radius(theme.RadiusSM),
												theme.MonoSmall,
												s.When(func() bool { return st.SingleCapturingID.Get() == specID }, s.Of(
													s.Background(theme.RowSelectedBG),
													s.BorderColor(theme.Accent),
													s.TextColor(theme.AccentLink),
												)),
												theme.FocusRing,
											).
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
											Style(s.Height(26), s.Padding(0, theme.Space2), s.FontSize(theme.TextXS), s.Radius(theme.RadiusSM)).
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
		})
	})
}

func renderSectionCard(ref *ui.Element, title string, body func()) {
	col := ui.Column().Style(
		s.Width(s.Fill),
		s.Gap(theme.Space3),
		s.Padding(theme.Space4),
		s.Background(theme.SurfaceBG),
		s.BorderWidth(1),
		s.BorderColor(theme.HairlineBorder),
		s.Radius(theme.RadiusLG),
	)
	if ref != nil {
		col.Ref(ref)
	}
	col.Children(func() {
		ui.Text(title).Role(ui.RoleHeading).Style(theme.HeadingMD, s.TextColor(theme.TextPrimary))
		body()
	})
}
