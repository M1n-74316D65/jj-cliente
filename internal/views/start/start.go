// Package start renders the Start Screen window with Open Repository picker,
// direct workspace path entry, Recent Repositories MRU list, Clone stub, and Trust gate.
package start

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
	"github.com/M1n-74316D65/jj-cliente/internal/views/trust"
)

// Model holds state and callbacks for the Start Screen view.
type Model struct {
	JJStatus       string
	JJOK           bool
	Recents        *ui.Signal[[]string]
	PathInput      *ui.Signal[string]
	ErrMsg         *ui.Signal[string]
	CloneOpen      *ui.Signal[bool]
	Trust          *trust.State
	Picker         app.FolderPicker
	ParentWin      *mygo.Window
	OnOpenPath     func(path string)
	OnRemoveRecent func(path string)
}

// NewModel constructs a Start Screen model initialized with recents and trust callbacks.
func NewModel(jjStatus string, jjOK bool, recents []string, picker app.FolderPicker) *Model {
	m := &Model{
		JJStatus:  jjStatus,
		JJOK:      jjOK,
		Recents:   ui.NewSignalFunc(append([]string(nil), recents...), nil),
		PathInput: ui.NewSignal(""),
		ErrMsg:    ui.NewSignal(""),
		CloneOpen: ui.NewSignal(false),
		Picker:    picker,
	}
	if m.Picker == nil {
		m.Picker = app.NativeFolderPicker{}
	}
	return m
}

// View renders the Start Screen UI.
func View(m *Model) {
	c := ui.Current()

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

	pickRepo := func() {
		if m.Picker == nil {
			return
		}
		// Run directory selection outside the current UI frame in case native
		// pickers block waiting for modal OS events.
		if _, isFake := m.Picker.(*app.FakeFolderPicker); isFake {
			dir, err := m.Picker.PickDirectory(m.ParentWin, "Open Jujutsu Repository")
			if err != nil {
				if !errors.Is(err, mygo.ErrCanceled) {
					m.ErrMsg.Set(err.Error())
				}
				return
			}
			openSubmitted(dir)
			return
		}
		go func() {
			dir, err := m.Picker.PickDirectory(m.ParentWin, "Open Jujutsu Repository")
			c.Post(func() {
				if err != nil {
					if !errors.Is(err, mygo.ErrCanceled) {
						m.ErrMsg.Set(err.Error())
					}
					return
				}
				openSubmitted(dir)
			})
		}()
	}

	ui.Column().Style(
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
					ui.Text("Native Jujutsu GUI").Style(theme.MutedSmall)
				})
				statusBG := theme.BadgeLocalBMBG
				statusFG := theme.BadgeLocalBMText
				if !m.JJOK {
					statusBG = theme.BadgeConflictBG
					statusFG = theme.BadgeConflictText
				}
				ui.Text(m.JJStatus).Style(theme.Pill(statusBG, statusFG), theme.MonoSmall)
			})

			if !m.JJOK {
				ui.Column().Style(
					s.Padding(10),
					s.Background(theme.DangerBannerBG),
					s.BorderWidth(1),
					s.BorderColor(theme.DangerBannerBorder),
					s.Radius(6),
				).Children(func() {
					ui.Text("jj >= 0.48.0 is required on your PATH to browse repositories.").
						Style(s.TextColor(s.Palette.Danger), s.FontSize(12))
				})
			}

			ui.Row().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
				ui.Button("Open Repository…").Style(
					s.Background(s.Palette.Accent),
					s.TextColor(s.Palette.AccentText),
				).OnClick(pickRepo)
				ui.Button("Clone Repository…").OnClick(func() {
					m.CloneOpen.Set(true)
				})
			})

			ui.Row().Style(s.Gap(8), s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				ui.TextInput(m.PathInput).
					Placeholder("Path to local Jujutsu workspace...").
					OnSubmit(func() {
						openSubmitted(m.PathInput.Peek())
					}).
					Style(s.Grow(1), s.Width(s.Fill))
				ui.Button("Open").OnClick(func() {
					openSubmitted(m.PathInput.Peek())
				})
			})

			ui.Show(func() bool { return m.ErrMsg.Get() != "" }, func() {
				ui.Column().Style(
					s.Width(s.Fill),
					s.Padding(8, 10),
					s.Background(theme.DangerBannerBG),
					s.BorderWidth(1),
					s.BorderColor(theme.DangerBannerBorder),
					s.Radius(6),
				).Children(func() {
					ui.Text(m.ErrMsg).Style(s.TextColor(s.Palette.Danger), s.FontSize(12))
				})
			})

			ui.Divider()

			ui.Text("RECENT REPOSITORIES").Style(theme.SectionHdr)
			ui.Column().Style(s.Width(s.Fill), s.MaxHeight(220), s.Overflow(s.Scroll), s.Gap(4)).Children(func() {
				ui.Dynamic(func() {
					recents := m.Recents.Get()
					if len(recents) == 0 {
						ui.Text("No recent repositories yet.").Style(theme.MutedSmall)
						return
					}
					for _, repoPath := range recents {
						p := repoPath
						ui.Row().Style(
							s.Width(s.Fill),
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
							ui.Text(p).Style(theme.MutedSmall, s.Grow(1), s.Width(s.Fill)).TruncateMiddle()
							if m.OnRemoveRecent != nil {
								ui.Button("Remove").OnClick(func() {
									m.OnRemoveRecent(p)
								})
							}
						})
					}
				})
			})
		})
	})

	ui.Dialog(m.CloneOpen, func(panel ui.Element) {
		panel.Style(s.Width(440), s.Padding(20), s.Gap(12))
		ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
			ui.Text("Clone Repository").Style(s.FontSize(16), s.FontWeight(s.Bold))
			ui.Text("Interactive remote cloning and SSH/Git askpass flows will be added in Milestone 4 (Remotes & History). For now, clone from a terminal with `jj git clone <url>` and open the workspace folder here.").
				Style(theme.Muted)
			ui.Row().Style(s.Justify(s.End), s.Width(s.Fill)).Children(func() {
				ui.Button("Close").OnClick(func() { m.CloneOpen.Set(false) })
			})
		})
	})

	if m.Trust != nil {
		trust.Modal(m.Trust)
	}
}
