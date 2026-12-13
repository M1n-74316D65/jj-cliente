package app

import (
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/egoist/mygo/plugins/preferences"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

const (
	prefRecentRepos      = "recentRepos"
	prefTrustedRepos     = "trustedRepos"
	prefSplitWidth       = "splitWidth"
	prefDiffLayout       = "diffLayout"
	prefDiffContextLines = "diffContextLines"
	prefRevsetHistory    = "revsetHistory"
	prefRevsetPresets    = "revsetPresets"
	prefShowGitRemote    = "showGitRemote"
	prefShowRawGraph     = "showRawGraph"
	prefJJPath           = "jjPath"
	prefTheme            = "theme"
	prefLanguage         = "language"
	prefAutoSnapshot     = "autoSnapshot"
	prefBeginnerHints    = "beginnerHints"
	prefKeymap           = "keymap"
	prefLastUpdateCheck  = "lastUpdateCheck"

	maxRecentRepos     = 20
	maxRevsetHistory   = 30
	defaultSplitWidth  = float32(440)
	defaultDiffLayout  = "unified"
	defaultDiffContext = 3
	maxDiffContext     = 20
	defaultTheme       = "system"
	defaultLanguage    = "en"
)

// DefaultRevsetPresets returns the built-in quick-select revset chips.
func DefaultRevsetPresets() []string {
	return []string{
		"default",
		"::@",
		"mine()",
		"conflicts()",
		"bookmarks()",
		"trunk()..@",
		"all()",
	}
}

// PrefsStore abstracts persistent key-value JSON storage (production MyGo
// preferences vs deterministic in-memory test store).
type PrefsStore interface {
	Get(key string, v any) bool
	Set(key string, v any) error
	Delete(key string) error
}

// MyGoPrefsStore persists application preferences via github.com/egoist/mygo/plugins/preferences.
type MyGoPrefsStore struct{}

// Get reads key into v.
func (MyGoPrefsStore) Get(key string, v any) bool {
	return preferences.Get(key, v)
}

// Set writes v under key.
func (MyGoPrefsStore) Set(key string, v any) error {
	return preferences.Set(key, v)
}

// Delete removes key.
func (MyGoPrefsStore) Delete(key string) error {
	return preferences.Delete(key)
}

// MemoryPrefsStore is an in-memory JSON-backed PrefsStore for isolated tests.
type MemoryPrefsStore struct {
	mu     sync.Mutex
	values map[string]json.RawMessage
}

// NewMemoryPrefsStore creates an empty MemoryPrefsStore.
func NewMemoryPrefsStore() *MemoryPrefsStore {
	return &MemoryPrefsStore{
		values: make(map[string]json.RawMessage),
	}
}

// Get decodes key into v.
func (m *MemoryPrefsStore) Get(key string, v any) bool {
	m.mu.Lock()
	raw, ok := m.values[key]
	m.mu.Unlock()
	if !ok {
		return false
	}
	return json.Unmarshal(raw, v) == nil
}

// Set encodes v under key.
func (m *MemoryPrefsStore) Set(key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	m.mu.Lock()
	if m.values == nil {
		m.values = make(map[string]json.RawMessage)
	}
	m.values[key] = raw
	m.mu.Unlock()
	return nil
}

// Delete removes key.
func (m *MemoryPrefsStore) Delete(key string) error {
	m.mu.Lock()
	delete(m.values, key)
	m.mu.Unlock()
	return nil
}

// AppPrefs wraps a PrefsStore with typed accessors for UI layout, recent
// repositories, revset history, and trusted repository fingerprints.
type AppPrefs struct {
	mu    sync.Mutex
	store PrefsStore
}

// NewAppPrefs returns an AppPrefs backed by store (or MemoryPrefsStore if nil).
func NewAppPrefs(store PrefsStore) *AppPrefs {
	if store == nil {
		store = NewMemoryPrefsStore()
	}
	return &AppPrefs{store: store}
}

// RecentRepos returns persisted recent workspace roots in MRU order.
func (p *AppPrefs) RecentRepos() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var list []string
	p.store.Get(prefRecentRepos, &list)
	return append([]string(nil), list...)
}

// AddRecentRepo prepends canonRoot to recent repositories (deduped, capped at 20).
func (p *AppPrefs) AddRecentRepo(canonRoot string) error {
	trimmed := strings.TrimSpace(canonRoot)
	if trimmed == "" {
		return nil
	}
	cleaned := filepath.Clean(trimmed)

	p.mu.Lock()
	defer p.mu.Unlock()
	var cur []string
	p.store.Get(prefRecentRepos, &cur)
	next := make([]string, 0, len(cur)+1)
	next = append(next, cleaned)
	for _, existing := range cur {
		if pathKeyEqual(existing, cleaned) {
			continue
		}
		next = append(next, existing)
		if len(next) >= maxRecentRepos {
			break
		}
	}
	return p.store.Set(prefRecentRepos, next)
}

// RemoveRecentRepo removes canonRoot from recent repositories.
func (p *AppPrefs) RemoveRecentRepo(canonRoot string) error {
	cleaned := filepath.Clean(strings.TrimSpace(canonRoot))
	if cleaned == "" {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var cur []string
	p.store.Get(prefRecentRepos, &cur)
	next := make([]string, 0, len(cur))
	for _, existing := range cur {
		if pathKeyEqual(existing, cleaned) {
			continue
		}
		next = append(next, existing)
	}
	return p.store.Set(prefRecentRepos, next)
}

// IsTrusted reports whether report's findings match a previously trusted
// fingerprint stored for its canonical workspace root. Clean reports are always trusted.
func (p *AppPrefs) IsTrusted(report jj.TrustReport) bool {
	if !report.RequiresPrompt() {
		return true
	}
	fp := jj.TrustFingerprint(report)
	key := canonicalRepoKey(report.CanonicalRoot)
	if key == "" || fp == "" {
		return false
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	var trusted map[string]string
	if !p.store.Get(prefTrustedRepos, &trusted) {
		return false
	}
	return trusted[key] == fp
}

// TrustRepo records report's fingerprint so matching findings are remembered.
func (p *AppPrefs) TrustRepo(report jj.TrustReport) error {
	if !report.RequiresPrompt() {
		return nil
	}
	key := canonicalRepoKey(report.CanonicalRoot)
	fp := jj.TrustFingerprint(report)
	if key == "" || fp == "" {
		return nil
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	var trusted map[string]string
	p.store.Get(prefTrustedRepos, &trusted)
	if trusted == nil {
		trusted = make(map[string]string)
	}
	trusted[key] = fp
	return p.store.Set(prefTrustedRepos, trusted)
}

// SplitWidth returns the persisted log/detail split pane width in DIPs.
func (p *AppPrefs) SplitWidth() float32 {
	p.mu.Lock()
	defer p.mu.Unlock()
	var w float32
	if !p.store.Get(prefSplitWidth, &w) || w < 200 || w > 1600 {
		return defaultSplitWidth
	}
	return w
}

// SetSplitWidth stores the log/detail split pane width.
func (p *AppPrefs) SetSplitWidth(w float32) error {
	if w < 200 {
		w = defaultSplitWidth
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.store.Set(prefSplitWidth, w)
}

// DiffLayout returns the persisted diff layout mode ("unified" or "split").
func (p *AppPrefs) DiffLayout() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var layout string
	if !p.store.Get(prefDiffLayout, &layout) {
		return defaultDiffLayout
	}
	if layout == "split" || layout == "unified" {
		return layout
	}
	return defaultDiffLayout
}

// SetDiffLayout stores the preferred diff layout mode ("unified" or "split").
func (p *AppPrefs) SetDiffLayout(layout string) error {
	if layout != "split" {
		layout = "unified"
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.store.Set(prefDiffLayout, layout)
}

// RevsetHistory returns recently used revsets in MRU order.
func (p *AppPrefs) RevsetHistory() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var hist []string
	p.store.Get(prefRevsetHistory, &hist)
	return append([]string(nil), hist...)
}

// AddRevsetHistory records a revset query at the head of history (capped at 30).
func (p *AppPrefs) AddRevsetHistory(revset string) error {
	trimmed := strings.TrimSpace(revset)
	if trimmed == "" {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var cur []string
	p.store.Get(prefRevsetHistory, &cur)
	next := make([]string, 0, len(cur)+1)
	next = append(next, trimmed)
	for _, r := range cur {
		if r == trimmed {
			continue
		}
		next = append(next, r)
		if len(next) >= maxRevsetHistory {
			break
		}
	}
	return p.store.Set(prefRevsetHistory, next)
}

// ShowGitRemote returns whether pseudo-remote "git" bookmark badges are visible.
func (p *AppPrefs) ShowGitRemote() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	var v bool
	p.store.Get(prefShowGitRemote, &v)
	return v
}

// SetShowGitRemote persists whether pseudo-remote "git" bookmark badges are visible.
func (p *AppPrefs) SetShowGitRemote(v bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.store.Set(prefShowGitRemote, v)
}

// ShowRawGraph returns whether raw jj ASCII/Unicode graph gutters are overlaid.
func (p *AppPrefs) ShowRawGraph() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	var v bool
	p.store.Get(prefShowRawGraph, &v)
	return v
}

// SetShowRawGraph persists whether raw jj graph text is shown.
func (p *AppPrefs) SetShowRawGraph(v bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.store.Set(prefShowRawGraph, v)
}

// JJPath returns the persisted custom jj binary path ("" = auto-detect on PATH).
func (p *AppPrefs) JJPath() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var s string
	p.store.Get(prefJJPath, &s)
	return strings.TrimSpace(s)
}

// SetJJPath persists a custom jj binary path (or "" to auto-detect).
func (p *AppPrefs) SetJJPath(path string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.store.Set(prefJJPath, strings.TrimSpace(path))
}

// Theme returns the preferred theme mode ("system", "light", or "dark").
func (p *AppPrefs) Theme() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var t string
	p.store.Get(prefTheme, &t)
	return normalizeThemePref(t)
}

// SetTheme stores the preferred theme mode ("system", "light", or "dark").
func (p *AppPrefs) SetTheme(mode string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.store.Set(prefTheme, normalizeThemePref(mode))
}

func normalizeThemePref(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "light":
		return "light"
	case "dark":
		return "dark"
	default:
		return defaultTheme
	}
}

// Language returns the preferred UI locale tag ("en" or "es").
func (p *AppPrefs) Language() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var lang string
	p.store.Get(prefLanguage, &lang)
	return normalizeLangPref(lang)
}

// SetLanguage stores the preferred UI locale tag ("en" or "es").
func (p *AppPrefs) SetLanguage(lang string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.store.Set(prefLanguage, normalizeLangPref(lang))
}

func normalizeLangPref(lang string) string {
	t := strings.ToLower(strings.TrimSpace(lang))
	if t == "es" || strings.HasPrefix(t, "es-") || strings.HasPrefix(t, "es_") {
		return "es"
	}
	return defaultLanguage
}

// DiffContextLines returns the configured diff context line count (default 3, 0..20).
func (p *AppPrefs) DiffContextLines() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	var n int
	if !p.store.Get(prefDiffContextLines, &n) {
		return defaultDiffContext
	}
	return clampDiffContext(n)
}

// SetDiffContextLines stores the diff context line count clamped to 0..20.
func (p *AppPrefs) SetDiffContextLines(n int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.store.Set(prefDiffContextLines, clampDiffContext(n))
}

func clampDiffContext(n int) int {
	if n < 0 {
		return 0
	}
	if n > maxDiffContext {
		return maxDiffContext
	}
	return n
}

// RevsetPresets returns the configured quick-select revset chips.
func (p *AppPrefs) RevsetPresets() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var raw []string
	if !p.store.Get(prefRevsetPresets, &raw) {
		return DefaultRevsetPresets()
	}
	cleaned := cleanPresets(raw)
	if len(cleaned) == 0 {
		return DefaultRevsetPresets()
	}
	return cleaned
}

// SetRevsetPresets persists custom quick-select revset chips (empty resets to defaults).
func (p *AppPrefs) SetRevsetPresets(presets []string) error {
	cleaned := cleanPresets(presets)
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(cleaned) == 0 {
		return p.store.Delete(prefRevsetPresets)
	}
	return p.store.Set(prefRevsetPresets, cleaned)
}

func cleanPresets(presets []string) []string {
	seen := make(map[string]struct{}, len(presets))
	out := make([]string, 0, len(presets))
	for _, raw := range presets {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if _, dup := seen[trimmed]; dup {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

// AutoSnapshot returns whether background filesystem events trigger `jj` snapshots (default true).
func (p *AppPrefs) AutoSnapshot() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	var v bool
	if !p.store.Get(prefAutoSnapshot, &v) {
		return true
	}
	return v
}

// SetAutoSnapshot persists whether background filesystem events trigger automatic snapshots.
func (p *AppPrefs) SetAutoSnapshot(v bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.store.Set(prefAutoSnapshot, v)
}

// BeginnerHints returns whether Git-to-jj beginner guidance hints and analogies
// are shown across the UI (default true).
func (p *AppPrefs) BeginnerHints() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	var v bool
	if !p.store.Get(prefBeginnerHints, &v) {
		return true
	}
	return v
}

// SetBeginnerHints persists whether Git-to-jj beginner guidance hints are shown.
func (p *AppPrefs) SetBeginnerHints(v bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.store.Set(prefBeginnerHints, v)
}

// Keymap returns a defensive copy of user shortcut overrides (`actionID -> accelerator/key`).
func (p *AppPrefs) Keymap() map[string]string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var raw map[string]string
	if !p.store.Get(prefKeymap, &raw) || len(raw) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		out[k] = v
	}
	return out
}

// SetKeymap persists custom shortcut overrides (`actionID -> binding`).
func (p *AppPrefs) SetKeymap(overrides map[string]string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(overrides) == 0 {
		return p.store.Delete(prefKeymap)
	}
	clean := make(map[string]string, len(overrides))
	for k, v := range overrides {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		clean[k] = strings.TrimSpace(v)
	}
	return p.store.Set(prefKeymap, clean)
}

// LastUpdateCheck returns the Unix timestamp (seconds) of the last update check.
func (p *AppPrefs) LastUpdateCheck() int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	var ts int64
	p.store.Get(prefLastUpdateCheck, &ts)
	return ts
}

// SetLastUpdateCheck persists the Unix timestamp (seconds) of the last update check.
func (p *AppPrefs) SetLastUpdateCheck(ts int64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.store.Set(prefLastUpdateCheck, ts)
}

func pathKeyEqual(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func canonicalRepoKey(root string) string {
	trimmed := strings.TrimSpace(root)
	if trimmed == "" {
		return ""
	}
	cleaned := filepath.Clean(trimmed)
	if eval, err := filepath.EvalSymlinks(cleaned); err == nil {
		cleaned = filepath.Clean(eval)
	}
	if runtime.GOOS == "windows" {
		return strings.ToLower(cleaned)
	}
	return cleaned
}
