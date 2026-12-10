package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/views/start"
	"github.com/M1n-74316D65/jj-cliente/internal/views/trust"
	"github.com/M1n-74316D65/jj-cliente/internal/views/workspace"
)

func newStartViewModel(cfg guiLaunchConfig, recents []string, picker app.FolderPicker) *start.Model {
	m := start.NewModel(cfg.JJStatus, cfg.JJOK, recents, picker)
	m.JJBin = cfg.JJBin
	m.GitBin = cfg.GitBin
	if cfg.UserPATH != "" {
		m.ExtraEnv = []string{"PATH=" + cfg.UserPATH}
	}
	return m
}

type mygoHost struct {
	cfg            guiLaunchConfig
	userConfigRoot string

	mu         sync.Mutex
	startModel *start.Model
}

func newMyGoHost(cfg guiLaunchConfig, userConfigRoot string) *mygoHost {
	return &mygoHost{
		cfg:            cfg,
		userConfigRoot: userConfigRoot,
	}
}

func (h *mygoHost) OpenStartScreen(mgr *app.WindowManager) app.WindowHandle {
	m := newStartViewModel(h.cfg, mgr.Prefs().RecentRepos(), app.NativeFolderPicker{})
	m.OnOpenPath = func(p string) {
		h.RequestOpenRepo(mgr, p)
	}
	m.OnRemoveRecent = func(p string) {
		_ = mgr.Prefs().RemoveRecentRepo(p)
		m.Recents.Set(mgr.Prefs().RecentRepos())
	}
	m.Trust = trust.NewState(func(rep jj.TrustReport) {
		dec := mgr.OpenRepo(rep.CanonicalRoot, true)
		if dec.Err != nil {
			m.ErrMsg.Set(dec.Err.Error())
		}
	}, nil)

	win := mygo.NewWindow(mygo.WindowOptions{
		Title:     "jj-cliente",
		Width:     760,
		Height:    580,
		MinWidth:  540,
		MinHeight: 420,
		StateKey:  "start-screen",
		Content: ui.View(func() {
			start.View(m)
		}),
	})
	m.ParentWin = win

	h.mu.Lock()
	h.startModel = m
	h.mu.Unlock()

	win.OnClosed(func() {
		m.Close()
		h.clearStartModel(m)
		mgr.OnStartClosed()
	})
	return win
}

func (h *mygoHost) clearStartModel(m *start.Model) {
	h.mu.Lock()
	if h.startModel == m {
		h.startModel = nil
	}
	h.mu.Unlock()
}

func (h *mygoHost) currentStartModel(mgr *app.WindowManager) *start.Model {
	mgr.OpenStartScreen()
	h.mu.Lock()
	m := h.startModel
	h.mu.Unlock()
	return m
}

// RequestOpenRepo gates jj execution on JJ availability and repository trust
// before constructing a workspace Window and spawning any jj subprocess.
func (h *mygoHost) RequestOpenRepo(mgr *app.WindowManager, dir string) {
	if !h.cfg.JJOK {
		h.ShowStartError(mgr, "jj >= 0.48.0 is required on your PATH to open repositories.")
		return
	}
	dec := mgr.OpenRepo(dir, false)
	if dec.Err != nil {
		h.ShowStartError(mgr, dec.Err.Error())
		return
	}
	if dec.NeedsTrust {
		h.ShowTrustPrompt(mgr, dec.Report)
	}
}

// ShowTrustPrompt opens the Start Screen if needed and displays the repository
// configuration trust dialog before any jj command runs.
func (h *mygoHost) ShowTrustPrompt(mgr *app.WindowManager, rep jj.TrustReport) {
	m := h.currentStartModel(mgr)
	if m == nil || m.Trust == nil {
		return
	}
	m.ErrMsg.Set("")
	m.Trust.Report.Set(rep)
	m.Trust.Open.Set(true)
}

// ShowStartError opens the Start Screen if needed and displays msg inline.
func (h *mygoHost) ShowStartError(mgr *app.WindowManager, msg string) {
	m := h.currentStartModel(mgr)
	if m == nil {
		return
	}
	m.ErrMsg.Set(msg)
}

func (h *mygoHost) OpenRepoWindow(mgr *app.WindowManager, key string, layout jj.WorkspaceLayout) app.WindowHandle {
	runner := &jj.ExecRunner{
		Bin:    h.cfg.JJBin,
		Repo:   layout.WorkspaceRoot,
		GitBin: h.cfg.GitBin,
	}

	var (
		wsModel      *workspace.Model
		win          *mygo.Window
		watchStarted sync.Once
	)

	svc := repo.NewService(repo.ServiceOptions{
		Layout:         layout,
		Version:        h.cfg.JJVersion,
		Runner:         runner,
		UserConfigRoot: h.userConfigRoot,
		OnRepoChanged: func(repo.ChangeKind) {
			if wsModel != nil {
				wsModel.NotifyRepoChanged()
			}
		},
		OnStaleChanged: func(stale bool, msg string) {
			if wsModel != nil {
				wsModel.NotifyStale(stale, msg)
			}
		},
		OnSnapshotWarn: func(msg string) {
			if wsModel != nil {
				wsModel.NotifySnapshotWarning(msg)
			}
		},
		OnWatchWarning: func(msg string) {
			if wsModel != nil {
				wsModel.NotifyWatchWarning(msg)
			}
		},
		OnWarnings: func(warnings []jj.WarningKind, stderr string) {
			if wsModel != nil {
				wsModel.NotifyWarnings(warnings, stderr)
			}
		},
	})

	openRepoFromWindow := func() {
		post := wsModel.GetPost()
		if post == nil {
			post = mygo.RunOnMain
		}
		parentWin := win
		go func() {
			dir, err := (app.NativeFolderPicker{}).PickDirectory(parentWin, "Open Jujutsu Repository")
			post(func() {
				if err != nil {
					if !errors.Is(err, mygo.ErrCanceled) {
						h.ShowStartError(mgr, err.Error())
					}
					return
				}
				h.RequestOpenRepo(mgr, dir)
			})
		}()
	}

	wsModel = workspace.NewModel(svc, mgr.Prefs(), openRepoFromWindow)

	win = mygo.NewWindow(mygo.WindowOptions{
		Title:     repoWindowTitle(layout),
		Width:     1200,
		Height:    780,
		MinWidth:  760,
		MinHeight: 480,
		StateKey:  "repo-" + shortStateHash(key),
		Content: ui.View(func() {
			wsModel.View()
			watchStarted.Do(func() {
				if err := svc.StartWatching(); err != nil {
					wsModel.NotifyWatchWarning(err.Error())
				}
			})
		}),
	})

	win.OnClosed(func() {
		wsModel.Close()
		mgr.OnRepoClosed(key)
	})
	win.OnFocus(func() {
		wsModel.SnapshotOnFocus()
	})

	return win
}

func (h *mygoHost) FocusApp() {
	mygo.App.Focus()
}

func repoWindowTitle(layout jj.WorkspaceLayout) string {
	base := filepath.Base(layout.WorkspaceRoot)
	if base == "" || base == "." || base == string(filepath.Separator) {
		base = layout.WorkspaceRoot
	}
	if layout.IsSecondary {
		return base + " [secondary] — jj-cliente"
	}
	return base + " — jj-cliente"
}

func shortStateHash(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:8])
}
