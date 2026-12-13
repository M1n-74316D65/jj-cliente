package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/jjdl"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
	"github.com/M1n-74316D65/jj-cliente/internal/updater"
	"github.com/M1n-74316D65/jj-cliente/internal/views/crashreport"
	"github.com/M1n-74316D65/jj-cliente/internal/views/settings"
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
	userConfigRoot string

	mu            sync.Mutex
	cfg           guiLaunchConfig
	updater       *updater.Manager
	crashState    *crashreport.State
	startModel    *start.Model
	repoModels    map[string]*workspace.Model
	settingsWin   *mygo.Window
	settingsState *settings.State
}

func newMyGoHost(cfg guiLaunchConfig, userConfigRoot string, crashState *crashreport.State) *mygoHost {
	return &mygoHost{
		cfg:            cfg,
		userConfigRoot: userConfigRoot,
		crashState:     crashState,
		repoModels:     make(map[string]*workspace.Model),
	}
}

func (h *mygoHost) snapshotCfg() guiLaunchConfig {
	h.mu.Lock()
	c := h.cfg
	h.mu.Unlock()
	return c
}

func (h *mygoHost) OpenSettings(mgr *app.WindowManager) {
	h.mu.Lock()
	if h.settingsWin != nil {
		w := h.settingsWin
		h.mu.Unlock()
		w.Focus()
		return
	}
	userPATH := h.cfg.UserPATH
	h.mu.Unlock()

	var st *settings.State
	st = settings.NewState(settings.Options{
		Prefs:      mgr.Prefs(),
		FilePicker: app.NativeFilePicker{},
		ValidateJJ: func(path string) (string, bool, error) {
			_, ver, ok, status := resolveJJBinary(path, userPATH)
			if !ok {
				return "", false, errors.New(status)
			}
			return ver.String(), true, nil
		},
		OnChanged: func() {
			jjBin, jjVer, jjOK, jjStatus := resolveJJBinary(mgr.Prefs().JJPath(), userPATH)

			h.mu.Lock()
			var startToUpdate *start.Model
			updateStart := false
			if jjOK || strings.TrimSpace(mgr.Prefs().JJPath()) == "" {
				h.cfg.JJBin = jjBin
				h.cfg.JJVersion = jjVer
				h.cfg.JJOK = jjOK
				h.cfg.JJStatus = jjStatus
				if h.startModel != nil {
					startToUpdate = h.startModel
					updateStart = true
				}
			}
			openRepos := make([]*workspace.Model, 0, len(h.repoModels))
			for _, m := range h.repoModels {
				if m != nil {
					openRepos = append(openRepos, m)
				}
			}
			h.mu.Unlock()

			if updateStart && startToUpdate != nil {
				startToUpdate.SetJJStatus(jjBin, jjStatus, jjOK)
			}
			h.mu.Lock()
			startForHints := h.startModel
			h.mu.Unlock()
			if startForHints != nil && startForHints.BeginnerHints != nil {
				startForHints.BeginnerHints.Set(mgr.Prefs().BeginnerHints())
			}

			for _, ws := range openRepos {
				model := ws
				if post := model.GetPost(); post != nil {
					post(func() {
						model.ReloadPreferences()
					})
				} else {
					model.ReloadPreferences()
				}
			}
		},
	})

	win := mygo.NewWindow(mygo.WindowOptions{
		Title:     i18n.TPeek("settings_title"),
		Width:     760,
		Height:    680,
		MinWidth:  560,
		MinHeight: 460,
		StateKey:  "settings",
		Content: ui.View(func() {
			theme.Root(func() {
				settings.View(st)
			})
		}),
	})
	st.ParentWin = win

	h.mu.Lock()
	h.settingsWin = win
	h.settingsState = st
	h.mu.Unlock()

	win.OnClosed(func() {
		h.mu.Lock()
		if h.settingsWin == win {
			h.settingsWin = nil
			h.settingsState = nil
		}
		h.mu.Unlock()
	})
}

func (h *mygoHost) OpenStartScreen(mgr *app.WindowManager) app.WindowHandle {
	m := newStartViewModel(h.snapshotCfg(), mgr.Prefs().RecentRepos(), app.NativeFolderPicker{})
	h.mu.Lock()
	m.CrashReport = h.crashState
	h.mu.Unlock()
	m.OnOpenPath = func(p string) {
		h.RequestOpenRepo(mgr, p)
	}
	m.OnRemoveRecent = func(p string) {
		_ = mgr.Prefs().RemoveRecentRepo(p)
		m.Recents.Set(mgr.Prefs().RecentRepos())
	}
	m.OnOpenSettings = func() {
		h.OpenSettings(mgr)
	}
	m.OnDownloadJJ = func(ctx context.Context, onDone func(jjBin, jjStatus string, jjOK bool, err error)) {
		h.mu.Lock()
		userPATH := h.cfg.UserPATH
		h.mu.Unlock()
		go func() {
			pin, err := jjdl.LookupPin(runtime.GOOS, runtime.GOARCH)
			if err != nil {
				onDone("", "", false, err)
				return
			}
			installDir, err := jjdl.DefaultInstallDir()
			if err != nil {
				onDone("", "", false, err)
				return
			}
			if ctx == nil {
				ctx = context.Background()
			}
			dlCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
			defer cancel()

			res, err := jjdl.Download(dlCtx, jjdl.Options{
				Pin:        pin,
				InstallDir: installDir,
			})
			if err != nil {
				onDone("", "", false, err)
				return
			}
			jjBin, jjVer, jjOK, jjStatus := resolveJJBinary(res.BinaryPath, userPATH)
			if !jjOK {
				onDone("", "", false, errors.New(jjStatus))
				return
			}
			_ = mgr.Prefs().SetJJPath(jjBin)
			h.mu.Lock()
			h.cfg.JJBin = jjBin
			h.cfg.JJVersion = jjVer
			h.cfg.JJOK = true
			h.cfg.JJStatus = jjStatus
			h.mu.Unlock()
			onDone(jjBin, jjStatus, true, nil)
		}()
	}
	m.Trust = trust.NewState(func(rep jj.TrustReport) {
		dec := mgr.OpenRepo(rep.CanonicalRoot, true)
		if dec.Err != nil {
			m.ErrMsg.Set(dec.Err.Error())
		}
	}, nil)
	if m.BeginnerHints != nil {
		m.BeginnerHints.Set(mgr.Prefs().BeginnerHints())
	}
	m.OnToggleBeginnerHints = func(enabled bool) {
		_ = mgr.Prefs().SetBeginnerHints(enabled)
		h.mu.Lock()
		models := make([]*workspace.Model, 0, len(h.repoModels))
		for _, ws := range h.repoModels {
			if ws != nil {
				models = append(models, ws)
			}
		}
		h.mu.Unlock()
		for _, ws := range models {
			model := ws
			if post := model.GetPost(); post != nil {
				post(func() { model.ReloadPreferences() })
			} else {
				model.ReloadPreferences()
			}
		}
	}

	win := mygo.NewWindow(mygo.WindowOptions{
		Title:     "jj-cliente",
		Width:     760,
		Height:    580,
		MinWidth:  540,
		MinHeight: 420,
		StateKey:  "start-screen",
		Content: ui.View(func() {
			theme.Root(func() {
				start.View(m)
			})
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
	if !h.snapshotCfg().JJOK {
		h.ShowStartError(mgr, "jj >= 0.48.0 is required on your PATH to open repositories.")
		return
	}
	dec := mgr.OpenRepo(dir, false)
	if dec.Err != nil {
		if errors.Is(dec.Err, jj.ErrNotWorkspace) {
			if gitRoot, jjRoot := start.DetectGitRepoRoot(dir); gitRoot != "" && jjRoot == "" {
				h.ShowImportGitPrompt(mgr, gitRoot)
				return
			}
		}
		h.ShowStartError(mgr, dec.Err.Error())
		return
	}
	if dec.NeedsTrust {
		h.ShowTrustPrompt(mgr, dec.Report)
	}
}

// ShowImportGitPrompt opens the Start Screen if needed and opens the Import Git
// Repository dialog pre-populated with gitRoot.
func (h *mygoHost) ShowImportGitPrompt(mgr *app.WindowManager, gitRoot string) {
	m := h.currentStartModel(mgr)
	if m == nil {
		return
	}
	m.OpenImportPrompt(gitRoot)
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
	cfgSnap := h.snapshotCfg()
	runner := &jj.ExecRunner{
		Bin:    cfgSnap.JJBin,
		Repo:   layout.WorkspaceRoot,
		GitBin: cfgSnap.GitBin,
	}

	var (
		wsModel      *workspace.Model
		win          *mygo.Window
		watchStarted sync.Once
	)

	svc := repo.NewService(repo.ServiceOptions{
		Layout:         layout,
		Version:        cfgSnap.JJVersion,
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
	wsModel.OnOpenSettings = func() {
		h.OpenSettings(mgr)
	}

	h.mu.Lock()
	if h.updater == nil {
		h.updater = updater.NewManager(mgr.Prefs(), updater.NewMyGoBackend(&updater.GitHubReleaseSource{}))
	}
	upMgr := h.updater
	crashSt := h.crashState
	if h.repoModels == nil {
		h.repoModels = make(map[string]*workspace.Model)
	}
	h.repoModels[key] = wsModel
	h.mu.Unlock()
	wsModel.CrashReport = crashSt
	wsModel.Updater = upMgr
	wsModel.CheckForUpdates(false)

	win = mygo.NewWindow(mygo.WindowOptions{
		Title:     repoWindowTitle(layout),
		Width:     1200,
		Height:    780,
		MinWidth:  760,
		MinHeight: 480,
		StateKey:  "repo-" + shortStateHash(key),
		Content: ui.View(func() {
			theme.Root(func() {
				wsModel.View()
			})
			watchStarted.Do(func() {
				if err := svc.StartWatching(); err != nil {
					wsModel.NotifyWatchWarning(err.Error())
				}
			})
		}),
	})

	win.OnClosed(func() {
		h.mu.Lock()
		delete(h.repoModels, key)
		h.mu.Unlock()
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
