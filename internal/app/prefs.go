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
	prefRecentRepos   = "recentRepos"
	prefTrustedRepos  = "trustedRepos"
	prefSplitWidth    = "splitWidth"
	prefDiffLayout    = "diffLayout"
	prefRevsetHistory = "revsetHistory"
	prefShowGitRemote = "showGitRemote"
	prefShowRawGraph  = "showRawGraph"

	maxRecentRepos      = 20
	maxRevsetHistory    = 30
	defaultSplitWidth   = float32(440)
	defaultDiffLayout   = "unified"
)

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
