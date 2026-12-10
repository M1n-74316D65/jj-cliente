// Package start renders the Start Screen window with Open Repository picker,
// direct workspace path entry, Recent Repositories MRU list, Clone & Init flows
// (with Askpass support), and Trust gate.
package start

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/bridge"
	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/jjdl"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
	"github.com/M1n-74316D65/jj-cliente/internal/views/askpass"
	"github.com/M1n-74316D65/jj-cliente/internal/views/crashreport"
	"github.com/M1n-74316D65/jj-cliente/internal/views/trust"
)

const maxCloneLogLines = 200

// Model holds state and callbacks for the Start Screen view.
type Model struct {
	JJStatus       string
	JJOK           bool
	JJStatusSig    *ui.Signal[string]
	JJOKSig        *ui.Signal[bool]
	DownloadingJJ  *ui.Signal[bool]
	DownloadJJErr  *ui.Signal[string]
	JJBin          string
	GitBin         string
	AskpassBin     string
	ExtraEnv       []string
	Runner         jj.Runner
	Recents        *ui.Signal[[]string]
	PathInput      *ui.Signal[string]
	ErrMsg         *ui.Signal[string]
	CloneOpen      *ui.Signal[bool]
	CloneURL       *ui.Signal[string]
	CloneDest      *ui.Signal[string]
	CloneColocate  *ui.Signal[bool]
	CloneRunning   *ui.Signal[bool]
	CloneLines     *ui.Signal[[]string]
	CloneErr       *ui.Signal[string]
	InitOpen       *ui.Signal[bool]
	InitDest       *ui.Signal[string]
	InitHasGit     *ui.Signal[bool]
	InitColocate   *ui.Signal[bool]
	InitRunning    *ui.Signal[bool]
	InitErr        *ui.Signal[string]
	AskpassState   *askpass.State
	Trust          *trust.State
	CrashReport    *crashreport.State
	Picker         app.FolderPicker
	ParentWin      *mygo.Window
	OnOpenPath     func(path string)
	OnRemoveRecent func(path string)
	OnOpenSettings func()
	OnDownloadJJ   func(ctx context.Context, onDone func(jjBin, jjStatus string, jjOK bool, err error))

	postMu      sync.RWMutex
	dispatchFn  func(func())
	mu          sync.Mutex
	ctx         context.Context
	cancel      context.CancelFunc
	bridgeSrv   *bridge.Server
	cancelClone context.CancelFunc
	cancelInit  context.CancelFunc
	closed      bool
}

// NewModel constructs a Start Screen model initialized with recents, dialogs, askpass, and picker defaults.
func NewModel(jjStatus string, jjOK bool, recents []string, picker app.FolderPicker) *Model {
	ctx, cancel := context.WithCancel(context.Background())
	m := &Model{
		JJStatus:      jjStatus,
		JJOK:          jjOK,
		JJStatusSig:   ui.NewSignal(jjStatus),
		JJOKSig:       ui.NewSignal(jjOK),
		DownloadingJJ: ui.NewSignal(false),
		DownloadJJErr: ui.NewSignal(""),
		Recents:       ui.NewSignalFunc(append([]string(nil), recents...), nil),
		PathInput:     ui.NewSignal(""),
		ErrMsg:        ui.NewSignal(""),
		CloneOpen:     ui.NewSignal(false),
		CloneURL:      ui.NewSignal(""),
		CloneDest:     ui.NewSignal(""),
		CloneColocate: ui.NewSignal(true),
		CloneRunning:  ui.NewSignal(false),
		CloneLines:    ui.NewSignalFunc([]string(nil), nil),
		CloneErr:      ui.NewSignal(""),
		InitOpen:      ui.NewSignal(false),
		InitDest:      ui.NewSignal(""),
		InitHasGit:    ui.NewSignal(false),
		InitColocate:  ui.NewSignal(false),
		InitRunning:   ui.NewSignal(false),
		InitErr:       ui.NewSignal(""),
		AskpassState:  askpass.NewState(nil),
		Picker:        picker,
		ctx:           ctx,
		cancel:        cancel,
	}
	if m.Picker == nil {
		m.Picker = app.NativeFolderPicker{}
	}
	return m
}

func (m *Model) setPost(fn func(func())) {
	m.postMu.Lock()
	m.dispatchFn = fn
	m.postMu.Unlock()
}

func (m *Model) post(fn func()) {
	if fn == nil {
		return
	}
	m.postMu.RLock()
	p := m.dispatchFn
	m.postMu.RUnlock()
	if p != nil {
		p(fn)
		return
	}
	fn()
}

func (m *Model) jjOK() bool {
	if m != nil && m.JJOKSig != nil {
		return m.JJOKSig.Get()
	}
	return m != nil && m.JJOK
}

func (m *Model) jjOKPeek() bool {
	if m != nil && m.JJOKSig != nil {
		return m.JJOKSig.Peek()
	}
	return m != nil && m.JJOK
}

func (m *Model) jjStatus() string {
	if m != nil && m.JJStatusSig != nil {
		return m.JJStatusSig.Get()
	}
	if m == nil {
		return ""
	}
	return m.JJStatus
}

func (m *Model) applyJJStatus(jjBin, jjStatus string, jjOK bool) {
	m.JJBin = jjBin
	m.JJStatus = jjStatus
	m.JJOK = jjOK
	if m.JJStatusSig != nil {
		m.JJStatusSig.Set(jjStatus)
	}
	if m.JJOKSig != nil {
		m.JJOKSig.Set(jjOK)
	}
	if jjOK && m.DownloadJJErr != nil {
		m.DownloadJJErr.Set("")
	}
}

// SetJJStatus updates the Start Screen's detected jj binary and status reactively.
func (m *Model) SetJJStatus(jjBin, jjStatus string, jjOK bool) {
	if m == nil {
		return
	}
	m.post(func() {
		m.applyJJStatus(jjBin, jjStatus, jjOK)
	})
}

// StartDownloadJJ invokes OnDownloadJJ and updates reactive download & JJ status signals.
func (m *Model) StartDownloadJJ() {
	if m == nil || m.OnDownloadJJ == nil {
		return
	}
	if m.DownloadingJJ != nil && m.DownloadingJJ.Peek() {
		return
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	dlCtx := m.ctx
	m.mu.Unlock()

	if m.DownloadJJErr != nil {
		m.DownloadJJErr.Set("")
	}
	if m.DownloadingJJ != nil {
		m.DownloadingJJ.Set(true)
	}
	m.OnDownloadJJ(dlCtx, func(jjBin, jjStatus string, jjOK bool, err error) {
		m.post(func() {
			if m.DownloadingJJ != nil {
				m.DownloadingJJ.Set(false)
			}
			if err != nil {
				if m.DownloadJJErr != nil {
					m.DownloadJJErr.Set(i18n.TfPeek("start_downloadJJFailed", map[string]any{"error": err.Error()}))
				}
				return
			}
			m.applyJJStatus(jjBin, jjStatus, jjOK)
		})
	})
}

// Close cancels active clone/init operations and releases Askpass and bridge resources.
func (m *Model) Close() {
	if m == nil {
		return
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	cancelMain := m.cancel
	cancelClone := m.cancelClone
	cancelInit := m.cancelInit
	srv := m.bridgeSrv
	m.cancelClone = nil
	m.cancelInit = nil
	m.bridgeSrv = nil
	m.mu.Unlock()

	if cancelClone != nil {
		cancelClone()
	}
	if cancelInit != nil {
		cancelInit()
	}
	if cancelMain != nil {
		cancelMain()
	}
	if m.AskpassState != nil {
		m.AskpassState.Close()
	}
	if srv != nil {
		_ = srv.Close()
	}
}

func (m *Model) ensureBridge() (*bridge.Server, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, context.Canceled
	}
	if m.bridgeSrv != nil {
		return m.bridgeSrv, nil
	}
	srv, err := bridge.Listen(m.ctx, "", nil)
	if err != nil {
		return nil, err
	}
	m.bridgeSrv = srv
	return srv, nil
}

func (m *Model) activeRunner() jj.Runner {
	if m.Runner != nil {
		return m.Runner
	}
	jjBin := strings.TrimSpace(m.JJBin)
	if jjBin == "" {
		jjBin = "jj"
	}
	return &jj.ExecRunner{
		Bin:      jjBin,
		GitBin:   strings.TrimSpace(m.GitBin),
		ExtraEnv: append([]string(nil), m.ExtraEnv...),
	}
}

func (m *Model) resolveAskpassBin() string {
	if bin := strings.TrimSpace(m.AskpassBin); bin != "" {
		return bin
	}
	name := "jj-cliente-askpass"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if exe, err := os.Executable(); err == nil && strings.TrimSpace(exe) != "" {
		exeDir := filepath.Dir(exe)
		for _, cand := range []string{
			filepath.Join(exeDir, name),
			filepath.Join(exeDir, "..", "Resources", name),
		} {
			if info, stErr := os.Stat(cand); stErr == nil && !info.IsDir() {
				return cand
			}
		}
	}
	if found, err := exec.LookPath("jj-cliente-askpass"); err == nil {
		return found
	}
	return ""
}

// InspectInitDir checks whether dir contains an existing .git entry and updates
// InitHasGit and InitColocate accordingly.
func (m *Model) InspectInitDir(dir string) {
	if m == nil || m.InitHasGit == nil || m.InitColocate == nil {
		return
	}
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		m.InitHasGit.Set(false)
		m.InitColocate.Set(false)
		return
	}
	_, err := os.Stat(filepath.Join(trimmed, ".git"))
	hasGit := err == nil
	m.InitHasGit.Set(hasGit)
	m.InitColocate.Set(hasGit)
}

// CancelClone aborts an in-flight repository clone operation and dismisses any active askpass prompt.
func (m *Model) CancelClone() {
	if m == nil {
		return
	}
	m.mu.Lock()
	cancelClone := m.cancelClone
	m.mu.Unlock()
	if cancelClone != nil {
		cancelClone()
	}
	if m.AskpassState != nil {
		m.AskpassState.CancelPrompt()
	}
}

// StartClone validates URL/destination inputs and runs `jj git clone` with
// streaming stderr, secret redaction, and interactive Askpass support.
func (m *Model) StartClone() {
	if m == nil || m.CloneRunning.Peek() {
		return
	}
	if !m.jjOKPeek() {
		m.CloneErr.Set("jj >= 0.48.0 is required on your PATH to clone repositories.")
		return
	}
	url := strings.TrimSpace(m.CloneURL.Peek())
	if url == "" {
		m.CloneErr.Set("Please enter a repository URL or path to clone.")
		return
	}
	dest := strings.TrimSpace(m.CloneDest.Peek())
	if dest == "" {
		m.CloneErr.Set("Please choose or enter a destination folder.")
		return
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	opCtx, cancelOp := context.WithCancel(m.ctx)
	m.cancelClone = cancelOp
	m.mu.Unlock()

	srv, err := m.ensureBridge()
	if err != nil {
		cancelOp()
		m.CloneErr.Set(err.Error())
		return
	}
	reqID, err := randomHex(16)
	if err != nil {
		cancelOp()
		m.CloneErr.Set(err.Error())
		return
	}

	redactor := repo.NewRedactor()
	if m.AskpassState != nil {
		m.AskpassState.OnSecretUsed = redactor.Register
	}
	session := askpass.NewSession(m.AskpassState, cancelOp)
	unregister := srv.Register(reqID, func(hctx context.Context, req bridge.Request) bridge.Response {
		if req.Kind != "askpass" {
			return bridge.Response{OK: false, Error: "unsupported interactive tool during clone: " + req.Kind}
		}
		return session.Handle(hctx, req, m.post)
	})

	baseEnv := make([]string, 0, len(os.Environ())+len(m.ExtraEnv))
	baseEnv = append(baseEnv, os.Environ()...)
	baseEnv = append(baseEnv, m.ExtraEnv...)
	askEnv := bridge.AskpassEnv(m.resolveAskpassBin(), baseEnv)
	extraEnv := make([]string, 0, 3+len(askEnv))
	extraEnv = append(extraEnv,
		bridge.EnvSock+"="+srv.Path,
		bridge.EnvToken+"="+srv.Token,
		bridge.EnvRequestID+"="+reqID,
	)
	extraEnv = append(extraEnv, askEnv...)

	colocate := m.CloneColocate.Peek()
	args := jj.GitCloneArgs(url, dest, colocate)
	runner := m.activeRunner()

	m.CloneErr.Set("")
	m.CloneLines.Set(nil)
	m.CloneRunning.Set(true)

	appendLine := func(line string) {
		redacted := redactor.Redact(line)
		m.post(func() {
			m.CloneLines.Update(func(prev []string) []string {
				next := append(prev, redacted)
				if len(next) > maxCloneLogLines {
					next = append([]string(nil), next[len(next)-maxCloneLogLines:]...)
				}
				return next
			})
		})
	}

	go func() {
		defer unregister()
		defer func() {
			m.mu.Lock()
			m.cancelClone = nil
			m.mu.Unlock()
			cancelOp()
		}()

		var (
			res         jj.Result
			runErr      error
			streamedAny bool
		)
		switch r := runner.(type) {
		case jj.StreamWriter:
			res, runErr = r.WriteStream(opCtx, func(raw []byte) error {
				streamedAny = true
				appendLine(string(raw))
				return nil
			}, nil, false, extraEnv, args...)
		case jj.EnvWriter:
			res, runErr = r.WriteEnv(opCtx, nil, false, extraEnv, args...)
		default:
			res, runErr = runner.Write(opCtx, args...)
		}

		if runErr == nil && len(res.Stderr) > 0 && !streamedAny {
			for _, ln := range strings.Split(strings.TrimRight(string(res.Stderr), "\r\n"), "\n") {
				if strings.TrimSpace(ln) != "" {
					appendLine(ln)
				}
			}
		}

		errText := ""
		if runErr != nil {
			if errors.Is(runErr, context.Canceled) {
				errText = "Clone cancelled."
			} else {
				errText = redactor.Redact(runErr.Error())
			}
		}

		m.post(func() {
			m.CloneRunning.Set(false)
			if runErr != nil {
				m.CloneErr.Set(errText)
				return
			}
			m.CloneErr.Set("")
			m.CloneOpen.Set(false)
			if m.OnOpenPath != nil {
				m.OnOpenPath(dest)
			}
		})
	}()
}

// StartInit initializes a Jujutsu repository at InitDest with --colocate or --no-colocate
// and opens the resulting workspace via OnOpenPath.
func (m *Model) StartInit() {
	if m == nil || m.InitRunning.Peek() {
		return
	}
	if !m.jjOKPeek() {
		m.InitErr.Set("jj >= 0.48.0 is required on your PATH to initialize repositories.")
		return
	}
	dest := strings.TrimSpace(m.InitDest.Peek())
	if dest == "" {
		m.InitErr.Set("Please choose or enter a folder to initialize.")
		return
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	opCtx, cancelOp := context.WithCancel(m.ctx)
	m.cancelInit = cancelOp
	m.mu.Unlock()

	args := jj.GitInitArgs(dest, m.InitColocate.Peek())
	runner := m.activeRunner()
	m.InitErr.Set("")
	m.InitRunning.Set(true)

	go func() {
		defer func() {
			m.mu.Lock()
			m.cancelInit = nil
			m.mu.Unlock()
			cancelOp()
		}()
		_, runErr := runner.Write(opCtx, args...)
		m.post(func() {
			m.InitRunning.Set(false)
			if runErr != nil {
				m.InitErr.Set(runErr.Error())
				return
			}
			m.InitErr.Set("")
			m.InitOpen.Set(false)
			if m.OnOpenPath != nil {
				m.OnOpenPath(dest)
			}
		})
	}()
}

func randomHex(numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("start: generate request id: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// View renders the Start Screen UI.
func View(m *Model) {
	c := ui.Current()
	m.setPost(c.Post)
	ui.OnCleanup(func() {
		m.Close()
	})

	ui.Watch(m.InitDest.Get, func(dir, prev string) {
		if dir != prev {
			m.InspectInitDir(dir)
		}
	})

	openSubmitted := func(raw string) {
		p := strings.TrimSpace(raw)
		if p == "" {
			m.ErrMsg.Set("Please choose or enter a Jujutsu repository path.")
			return
		}
		m.ErrMsg.Set("")
		if m.OnOpenPath != nil {
			m.OnOpenPath(p)
		}
	}

	pickDirectory := func(title string, onPicked func(string)) {
		if m.Picker == nil {
			return
		}
		// Run directory selection outside the current UI frame in case native
		// pickers block waiting for modal OS events.
		if _, isFake := m.Picker.(*app.FakeFolderPicker); isFake {
			dir, err := m.Picker.PickDirectory(m.ParentWin, title)
			if err != nil {
				if !errors.Is(err, mygo.ErrCanceled) {
					m.ErrMsg.Set(err.Error())
				}
				return
			}
			onPicked(dir)
			return
		}
		go func() {
			dir, err := m.Picker.PickDirectory(m.ParentWin, title)
			c.Post(func() {
				if err != nil {
					if !errors.Is(err, mygo.ErrCanceled) {
						m.ErrMsg.Set(err.Error())
					}
					return
				}
				onPicked(dir)
			})
		}()
	}

	ui.DynamicOn(i18n.Locale.Get, func(string) {
		ui.Column().Role(ui.RoleMain).Label("Start screen").Style(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Padding(24),
		).Children(func() {
			ui.Column().Style(
				s.Width(640),
				s.MaxWidth(s.Percent(96)),
				s.Gap(16),
				s.Padding(24),
				s.Background(s.Palette.Surface),
				s.BorderWidth(1),
				s.BorderColor(s.Palette.Border),
				s.Radius(10),
			).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween), s.Width(s.Fill)).Children(func() {
					ui.Column().Style(s.Gap(2)).Children(func() {
						ui.Text("jj-cliente").Style(s.FontSize(24), s.FontWeight(s.Bold))
						ui.Text(i18n.TPeek("start_subtitle")).Style(theme.MutedSmall)
					})
					ui.Dynamic(func() {
						statusBG := theme.BadgeLocalBMBG
						statusFG := theme.BadgeLocalBMText
						if !m.jjOK() {
							statusBG = theme.BadgeConflictBG
							statusFG = theme.BadgeConflictText
						}
						ui.Text(m.jjStatus()).Style(theme.Pill(statusBG, statusFG), theme.MonoSmall)
					})
				})

				ui.Show(func() bool { return !m.jjOK() }, func() {
					ui.Column().Role(ui.RoleAlert).Style(
						s.Width(s.Fill),
						s.Gap(8),
						s.Padding(10),
						s.Background(theme.DangerBannerBG),
						s.BorderWidth(1),
						s.BorderColor(theme.DangerBannerBorder),
						s.Radius(6),
					).Children(func() {
						ui.Text(i18n.TPeek("start_jjMissingBanner")).
							Style(s.TextColor(theme.DangerBannerText), s.FontSize(12))
						if m.OnDownloadJJ != nil {
							ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.Button(func() string {
									if m.DownloadingJJ != nil && m.DownloadingJJ.Get() {
										return i18n.TfPeek("start_downloadingJJ", map[string]any{"version": jjdl.PinnedVersion})
									}
									return i18n.TfPeek("start_downloadJJBtn", map[string]any{"version": jjdl.PinnedVersion})
								}).Style(
									s.Background(s.Palette.Accent),
									s.TextColor(s.Palette.AccentText),
								).Disabled(func() bool {
									return m.DownloadingJJ != nil && m.DownloadingJJ.Get()
								}).OnClick(func() {
									m.StartDownloadJJ()
								})
							})
						}
						ui.Show(func() bool { return m.DownloadJJErr != nil && m.DownloadJJErr.Get() != "" }, func() {
							ui.Text(func() string { return m.DownloadJJErr.Get() }).
								Style(s.TextColor(theme.DangerBannerText), s.FontSize(12))
						})
					})
				})

				ui.Row().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
					ui.Button(i18n.TPeek("start_openRepoBtn")).Style(
						s.Background(s.Palette.Accent),
						s.TextColor(s.Palette.AccentText),
					).OnClick(func() {
						pickDirectory(i18n.TPeek("start_openPickerTitle"), openSubmitted)
					})
					ui.Button(i18n.TPeek("start_cloneRepoBtn")).OnClick(func() {
						m.CloneErr.Set("")
						m.CloneOpen.Set(true)
					})
					ui.Button(i18n.TPeek("start_initRepoBtn")).OnClick(func() {
						m.InitErr.Set("")
						m.InspectInitDir(m.InitDest.Peek())
						m.InitOpen.Set(true)
					})
					if m.OnOpenSettings != nil {
						ui.Button(i18n.TPeek("workspace_settings")).OnClick(m.OnOpenSettings)
					}
				})

				ui.Row().Style(s.Gap(8), s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					ui.TextInput(m.PathInput).
						Placeholder(i18n.TPeek("start_pathPlaceholder")).
						OnSubmit(func() {
							openSubmitted(m.PathInput.Peek())
						}).
						Style(s.Grow(1), s.Width(s.Fill))
					ui.Button(i18n.TPeek("common_open")).OnClick(func() {
						openSubmitted(m.PathInput.Peek())
					})
				})

				ui.Show(func() bool { return m.ErrMsg.Get() != "" }, func() {
					ui.Column().Role(ui.RoleAlert).Style(
						s.Width(s.Fill),
						s.Padding(8, 10),
						s.Background(theme.DangerBannerBG),
						s.BorderWidth(1),
						s.BorderColor(theme.DangerBannerBorder),
						s.Radius(6),
					).Children(func() {
						ui.Text(m.ErrMsg).Style(s.TextColor(theme.DangerBannerText), s.FontSize(12))
					})
				})

				ui.Divider()

				ui.Text(i18n.TPeek("start_recentHeader")).Style(theme.SectionHdr)
				ui.Column().Style(s.Width(s.Fill), s.MaxHeight(220), s.Overflow(s.Scroll), s.Gap(4)).Children(func() {
					ui.Dynamic(func() {
						recents := m.Recents.Get()
						if len(recents) == 0 {
							ui.Text(i18n.TPeek("start_noRecents")).Style(theme.MutedSmall)
							return
						}
						for _, repoPath := range recents {
							p := repoPath
							ui.Row().Style(
								s.Width(s.Fill),
								s.NoShrink(true),
								s.Align(s.Center),
								s.Gap(8),
								s.Padding(6, 8),
								s.Background(s.Palette.Background),
								s.BorderWidth(1),
								s.BorderColor(s.Palette.Border),
								s.Radius(6),
							).Children(func() {
								ui.Button(filepath.Base(p)).OnClick(func() {
									openSubmitted(p)
								})
								ui.Text(p).Style(theme.MutedSmall, s.Grow(1), s.Width(s.Fill), s.MinWidth(0)).TruncateMiddle()
								if m.OnRemoveRecent != nil {
									ui.Button(i18n.TPeek("common_remove")).OnClick(func() {
										m.OnRemoveRecent(p)
									})
								}
							})
						}
					})
				})
			})
		})
	})

	// Clone Repository modal.
	ui.Dialog(m.CloneOpen, func(panel ui.Element) {
		panel.Style(
			s.Width(540),
			s.MaxWidth(s.Percent(94)),
			s.Padding(20),
			s.Gap(12),
			s.Background(s.Palette.Surface),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.BorderStrong),
			s.Radius(10),
		)
		ui.DynamicOn(i18n.Locale.Get, func(string) {
			ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
				ui.Text(i18n.TPeek("start_cloneTitle")).Style(s.FontSize(16), s.FontWeight(s.Bold))
				ui.Text(i18n.TPeek("start_cloneDesc")).Style(theme.MutedSmall)

				ui.Text(i18n.TPeek("start_cloneURLLabel")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
				ui.TextInput(m.CloneURL).
					Placeholder(i18n.TPeek("start_cloneURLPlaceholder")).
					Label("Clone URL").
					Style(s.Width(s.Fill))

				ui.Text(i18n.TPeek("start_cloneDestLabel")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
				ui.Row().Style(s.Gap(8), s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					ui.TextInput(m.CloneDest).
						Placeholder(i18n.TPeek("start_cloneDestPlaceholder")).
						Label("Clone Destination").
						Style(s.Grow(1), s.Width(s.Fill))
					ui.Button(i18n.TPeek("common_browse")).
						Label("Browse clone destination").
						Disabled(m.CloneRunning.Get).
						OnClick(func() {
							pickDirectory(i18n.TPeek("start_clonePickTitle"), func(dir string) {
								m.CloneDest.Set(dir)
							})
						})
				})

				ui.Checkbox(m.CloneColocate, i18n.TPeek("start_colocateGit"))

				ui.Show(func() bool { return m.CloneErr.Get() != "" }, func() {
					ui.Column().Style(
						s.Width(s.Fill),
						s.Padding(8, 10),
						s.Background(theme.DangerBannerBG),
						s.BorderWidth(1),
						s.BorderColor(theme.DangerBannerBorder),
						s.Radius(6),
					).Children(func() {
						ui.Text(m.CloneErr.Get).Style(s.TextColor(theme.DangerBannerText), s.FontSize(12))
					})
				})

				ui.Show(func() bool { return len(m.CloneLines.Get()) > 0 }, func() {
					ui.Column().Style(
						s.Width(s.Fill),
						s.MaxHeight(140),
						s.Overflow(s.Scroll),
						s.Padding(8),
						s.Gap(2),
						s.Background(s.Palette.Background),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
						s.Radius(6),
					).Children(func() {
						ui.Dynamic(func() {
							for _, line := range m.CloneLines.Get() {
								ui.Text(line).Style(theme.MonoSmall, s.NoShrink(true))
							}
						})
					})
				})

				ui.Row().Style(s.Justify(s.End), s.Gap(8), s.Width(s.Fill), s.PaddingTop(4)).Children(func() {
					ui.Show(func() bool { return !m.CloneRunning.Get() }, func() {
						ui.Row().Style(s.Gap(8)).Children(func() {
							ui.Button(i18n.TPeek("common_close")).OnClick(func() { m.CloneOpen.Set(false) })
							ui.Button(i18n.TPeek("start_cloneBtn")).Style(
								s.Background(s.Palette.Accent),
								s.TextColor(s.Palette.AccentText),
							).Disabled(func() bool {
								return !m.jjOK() || m.CloneRunning.Get()
							}).OnClick(func() {
								m.StartClone()
							})
						})
					})
					ui.Show(m.CloneRunning.Get, func() {
						ui.Button(i18n.TPeek("start_cancelClone")).Style(
							s.TextColor(s.Palette.Danger),
						).OnClick(func() {
							m.CancelClone()
						})
					})
				})
			})
		})
	})

	// Initialize Repository modal.
	ui.Dialog(m.InitOpen, func(panel ui.Element) {
		panel.Style(
			s.Width(520),
			s.MaxWidth(s.Percent(94)),
			s.Padding(20),
			s.Gap(12),
			s.Background(s.Palette.Surface),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.BorderStrong),
			s.Radius(10),
		)
		ui.DynamicOn(i18n.Locale.Get, func(string) {
			ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
				ui.Text(i18n.TPeek("start_initTitle")).Style(s.FontSize(16), s.FontWeight(s.Bold))
				ui.Text(i18n.TPeek("start_initDesc")).Style(theme.MutedSmall)

				ui.Text(i18n.TPeek("start_initFolderLabel")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
				ui.Row().Style(s.Gap(8), s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					ui.TextInput(m.InitDest).
						Placeholder(i18n.TPeek("start_initFolderPlaceholder")).
						Label("Init Folder").
						Style(s.Grow(1), s.Width(s.Fill))
					ui.Button(i18n.TPeek("common_browse")).
						Label("Browse init folder").
						Disabled(m.InitRunning.Get).
						OnClick(func() {
							pickDirectory(i18n.TPeek("start_initPickTitle"), func(dir string) {
								m.InitDest.Set(dir)
								m.InspectInitDir(dir)
							})
						})
				})

				ui.Show(m.InitHasGit.Get, func() {
					ui.Row().Style(
						s.Width(s.Fill),
						s.Padding(8, 10),
						s.Background(theme.WarnBannerBG),
						s.BorderWidth(1),
						s.BorderColor(theme.WarnBannerBorder),
						s.Radius(6),
					).Children(func() {
						ui.Text(i18n.TPeek("start_initGitDetected")).
							Style(s.FontSize(12), s.TextColor(theme.WarnBannerText))
					})
				})

				ui.Checkbox(m.InitColocate, i18n.TPeek("start_colocateGit"))

				ui.Show(func() bool { return m.InitErr.Get() != "" }, func() {
					ui.Column().Style(
						s.Width(s.Fill),
						s.Padding(8, 10),
						s.Background(theme.DangerBannerBG),
						s.BorderWidth(1),
						s.BorderColor(theme.DangerBannerBorder),
						s.Radius(6),
					).Children(func() {
						ui.Text(m.InitErr.Get).Style(s.TextColor(theme.DangerBannerText), s.FontSize(12))
					})
				})

				ui.Row().Style(s.Justify(s.End), s.Gap(8), s.Width(s.Fill), s.PaddingTop(4)).Children(func() {
					ui.Button(i18n.TPeek("common_close")).
						Label("Close Init").
						Disabled(m.InitRunning.Get).
						OnClick(func() { m.InitOpen.Set(false) })
					ui.Button(i18n.TPeek("start_initBtn")).Style(
						s.Background(s.Palette.Accent),
						s.TextColor(s.Palette.AccentText),
					).Disabled(func() bool {
						return !m.jjOK() || m.InitRunning.Get()
					}).OnClick(func() {
						m.StartInit()
					})
				})
			})
		})
	})

	if m.AskpassState != nil {
		askpass.View(m.AskpassState)
	}
	if m.Trust != nil {
		trust.Modal(m.Trust)
	}
	if m.CrashReport != nil {
		crashreport.View(m.CrashReport)
	}
}
