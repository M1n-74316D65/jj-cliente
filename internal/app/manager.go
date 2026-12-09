package app

import (
	"path/filepath"
	"strings"
	"sync"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

// WindowHandle represents an open application window owned by WindowManager.
type WindowHandle interface {
	Focus()
	Close()
	SetTitle(title string)
}

// WindowHost creates native UI windows and raises the application on demand.
// Abstracting it enables headless single-instance and multi-repo tests without
// spawning GUI windows.
type WindowHost interface {
	OpenStartScreen(mgr *WindowManager) WindowHandle
	OpenRepoWindow(mgr *WindowManager, key string, layout jj.WorkspaceLayout) WindowHandle
	FocusApp()
}

// WindowManagerConfig configures WindowManager.
type WindowManagerConfig struct {
	Prefs          *AppPrefs
	Host           WindowHost
	UserConfigRoot string
}

// OpenDecision describes the outcome of inspecting or opening a repository.
type OpenDecision struct {
	Allowed         bool
	NeedsTrust      bool
	FocusedExisting bool
	Key             string
	Layout          jj.WorkspaceLayout
	Report          jj.TrustReport
	Err             error
}

// WindowManager coordinates Start Screen, per-repository window lifecycle,
// untrusted repository gating before jj execution, and single-instance focus.
type WindowManager struct {
	mu             sync.Mutex
	prefs          *AppPrefs
	host           WindowHost
	userConfigRoot string
	repos          map[string]WindowHandle
	startWin       WindowHandle
	quitting       bool
}

// NewWindowManager creates a WindowManager with empty window maps.
func NewWindowManager(cfg WindowManagerConfig) *WindowManager {
	prefs := cfg.Prefs
	if prefs == nil {
		prefs = NewAppPrefs(NewMemoryPrefsStore())
	}
	return &WindowManager{
		prefs:          prefs,
		host:           cfg.Host,
		userConfigRoot: cfg.UserConfigRoot,
		repos:          make(map[string]WindowHandle),
	}
}

// Prefs returns the application's preference store.
func (m *WindowManager) Prefs() *AppPrefs {
	return m.prefs
}

// OpenRepoCount returns the number of currently open repository windows.
func (m *WindowManager) OpenRepoCount() int {
	m.mu.Lock()
	n := len(m.repos)
	m.mu.Unlock()
	return n
}

// InspectRepo resolves dir and scans repository/git/user configs without
// spawning any jj subprocess.
func (m *WindowManager) InspectRepo(dir string) OpenDecision {
	ws, err := jj.ResolveWorkspace(dir)
	if err != nil {
		return OpenDecision{Err: err}
	}
	report, err := jj.ScanRepoTrust(ws, m.userConfigRoot)
	if err != nil {
		return OpenDecision{Layout: ws, Err: err}
	}
	key := canonicalRepoKey(ws.WorkspaceRoot)
	if key == "" {
		key = canonicalRepoKey(ws.RepoDir)
	}
	needsTrust := report.RequiresPrompt() && !m.prefs.IsTrusted(report)
	return OpenDecision{
		Allowed:    !needsTrust,
		NeedsTrust: needsTrust,
		Key:        key,
		Layout:     ws,
		Report:     report,
	}
}

// OpenRepo validates trust, focuses an existing window if the workspace is
// already open, or creates a new isolated repository window when allowed.
func (m *WindowManager) OpenRepo(dir string, trusted bool) OpenDecision {
	ws, err := jj.ResolveWorkspace(dir)
	if err != nil {
		return OpenDecision{Err: err}
	}
	key := canonicalRepoKey(ws.WorkspaceRoot)
	if key == "" {
		key = canonicalRepoKey(ws.RepoDir)
	}

	// If already open, focus the existing window instead of opening a duplicate.
	m.mu.Lock()
	existing := m.repos[key]
	m.mu.Unlock()
	if existing != nil {
		existing.Focus()
		if m.host != nil {
			m.host.FocusApp()
		}
		return OpenDecision{
			Allowed:         true,
			FocusedExisting: true,
			Key:             key,
			Layout:          ws,
		}
	}

	report, err := jj.ScanRepoTrust(ws, m.userConfigRoot)
	if err != nil {
		return OpenDecision{Key: key, Layout: ws, Err: err}
	}

	needsTrust := report.RequiresPrompt() && !m.prefs.IsTrusted(report)
	if needsTrust && !trusted {
		return OpenDecision{
			Allowed:    false,
			NeedsTrust: true,
			Key:        key,
			Layout:     ws,
			Report:     report,
		}
	}
	if trusted && report.RequiresPrompt() {
		_ = m.prefs.TrustRepo(report)
	}

	_ = m.prefs.AddRecentRepo(ws.WorkspaceRoot)

	if m.host == nil {
		return OpenDecision{
			Allowed: true,
			Key:     key,
			Layout:  ws,
			Report:  report,
		}
	}

	m.mu.Lock()
	if existing = m.repos[key]; existing != nil {
		m.mu.Unlock()
		existing.Focus()
		m.host.FocusApp()
		return OpenDecision{
			Allowed:         true,
			FocusedExisting: true,
			Key:             key,
			Layout:          ws,
		}
	}
	win := m.host.OpenRepoWindow(m, key, ws)
	if win != nil {
		m.repos[key] = win
	}
	start := m.startWin
	m.startWin = nil
	m.mu.Unlock()

	if start != nil {
		start.Close()
	}
	if win != nil {
		win.Focus()
		m.host.FocusApp()
	}
	return OpenDecision{
		Allowed: true,
		Key:     key,
		Layout:  ws,
		Report:  report,
	}
}

// OpenStartScreen focuses the existing Start Screen window or creates a new one.
func (m *WindowManager) OpenStartScreen() WindowHandle {
	m.mu.Lock()
	existing := m.startWin
	host := m.host
	m.mu.Unlock()
	if existing != nil {
		existing.Focus()
		if host != nil {
			host.FocusApp()
		}
		return existing
	}
	if host == nil {
		return nil
	}

	win := host.OpenStartScreen(m)
	m.mu.Lock()
	if m.startWin == nil && win != nil {
		m.startWin = win
	} else if m.startWin != nil && win != nil && win != m.startWin {
		old := m.startWin
		m.mu.Unlock()
		win.Close()
		old.Focus()
		host.FocusApp()
		return old
	}
	m.mu.Unlock()
	if win != nil {
		win.Focus()
		host.FocusApp()
	}
	return win
}

// OnRepoClosed removes key from open repo windows and returns to the Start
// Screen when the last repository window closes (unless quitting).
func (m *WindowManager) OnRepoClosed(key string) {
	m.mu.Lock()
	delete(m.repos, key)
	remaining := len(m.repos)
	quitting := m.quitting
	m.mu.Unlock()

	if remaining == 0 && !quitting {
		m.OpenStartScreen()
	}
}

// OnStartClosed forgets the cached Start Screen handle after it closes.
func (m *WindowManager) OnStartClosed() {
	m.mu.Lock()
	m.startWin = nil
	m.mu.Unlock()
}

// SetQuitting marks the application as shutting down so closing repo windows
// does not spawn a fresh Start Screen during shutdown.
func (m *WindowManager) SetQuitting(v bool) {
	m.mu.Lock()
	m.quitting = v
	m.mu.Unlock()
}

// HandleSecondInstance handles args/workingDir forwarded by MyGo's single-instance lock.
func (m *WindowManager) HandleSecondInstance(args []string, workingDir string) OpenDecision {
	var target string
	for _, a := range args {
		if a != "" && !strings.HasPrefix(a, "-") {
			target = a
			break
		}
	}
	if target == "" {
		m.mu.Lock()
		var anyRepo WindowHandle
		for _, w := range m.repos {
			anyRepo = w
			break
		}
		start := m.startWin
		host := m.host
		m.mu.Unlock()

		if anyRepo != nil {
			anyRepo.Focus()
			if host != nil {
				host.FocusApp()
			}
			return OpenDecision{Allowed: true, FocusedExisting: true}
		}
		if start != nil {
			start.Focus()
			if host != nil {
				host.FocusApp()
			}
			return OpenDecision{Allowed: true}
		}
		m.OpenStartScreen()
		return OpenDecision{Allowed: true}
	}

	if !filepath.IsAbs(target) && strings.TrimSpace(workingDir) != "" {
		target = filepath.Join(workingDir, target)
	}
	return m.OpenRepo(target, false)
}
