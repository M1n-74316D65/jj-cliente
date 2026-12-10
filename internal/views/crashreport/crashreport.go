// Package crashreport renders the opt-in crash log inspection and GitHub
// issue reporting dialog shown at startup when an unexpected crash.log exists.
package crashreport

import (
	"runtime"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
)

// State holds reactive state and callbacks for the opt-in Crash Report modal.
type State struct {
	Open        *ui.Signal[bool]
	ShowDetails *ui.Signal[bool]
	LogPath     string
	LogText     *ui.Signal[string]
	AppVersion  string
	RepoSlug    string
	OnOpenURL   func(string)
	OnDismiss   func()
}

// NewState initializes a Crash Report modal that opens automatically when logText is non-empty.
func NewState(logPath, logText, appVersion string) *State {
	clean := strings.TrimSpace(app.RedactCrashOutput(logText))
	if strings.TrimSpace(appVersion) == "" {
		appVersion = "v0.1.0"
	}
	return &State{
		Open:        ui.NewSignal(clean != ""),
		ShowDetails: ui.NewSignal(false),
		LogPath:     logPath,
		LogText:     ui.NewSignal(clean),
		AppVersion:  appVersion,
		RepoSlug:    app.DefaultGitHubIssuesRepo,
	}
}

// ToggleDetails switches visibility of the local redacted crash log viewer.
func (st *State) ToggleDetails() {
	if st == nil || st.ShowDetails == nil {
		return
	}
	st.ShowDetails.Set(!st.ShowDetails.Peek())
}

// Dismiss deletes any pending crash log from disk and closes the dialog.
func (st *State) Dismiss() {
	if st == nil {
		return
	}
	if strings.TrimSpace(st.LogPath) != "" {
		_ = app.DismissCrashLog(st.LogPath)
	}
	if st.Open != nil {
		st.Open.Set(false)
	}
	if st.ShowDetails != nil {
		st.ShowDetails.Set(false)
	}
	if st.OnDismiss != nil {
		st.OnDismiss()
	}
}

// IssueURL returns the redacted, truncated GitHub issue creation URL for the current crash log.
func (st *State) IssueURL() string {
	if st == nil {
		return ""
	}
	var logText string
	if st.LogText != nil {
		logText = st.LogText.Peek()
	}
	return app.BuildGitHubIssueURL(st.RepoSlug, st.AppVersion, runtime.GOOS, runtime.GOARCH, logText)
}

// OpenGitHubIssue builds the opt-in issue URL and opens it via OnOpenURL or ctx.OpenURL.
func (st *State) OpenGitHubIssue(ctx *ui.Context) {
	if st == nil {
		return
	}
	issueURL := st.IssueURL()
	if issueURL == "" {
		return
	}
	if st.OnOpenURL != nil {
		st.OnOpenURL(issueURL)
		return
	}
	if ctx != nil {
		ctx.OpenURL(issueURL)
	}
}

// View renders the opt-in Crash Report modal when st != nil.
func View(st *State) {
	if st == nil {
		return
	}
	c := ui.Current()
	ui.Dialog(st.Open, func(panel ui.Element) {
		panel.Style(
			s.Width(600),
			s.MaxWidth(s.Percent(92)),
			s.Padding(20),
			s.Gap(12),
			s.Background(s.Palette.Surface),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.BorderStrong),
			s.Radius(10),
		)

		ui.DynamicOn(i18n.Locale.Get, func(string) {
			ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
				ui.Text(i18n.TPeek("crash_title")).Style(s.FontSize(18), s.FontWeight(s.Bold))
				ui.Text(i18n.TPeek("crash_desc")).Style(theme.Muted)

				ui.Show(func() bool { return st.ShowDetails.Get() }, func() {
					ui.Column().Style(
						s.Width(s.Fill),
						s.MaxHeight(220),
						s.Overflow(s.Scroll),
						s.Padding(10),
						s.Background(s.Palette.Background),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
						s.Radius(6),
					).Children(func() {
						ui.Text(func() string {
							txt := st.LogText.Get()
							if txt == "" {
								return i18n.TPeek("crash_emptyLog")
							}
							return txt
						}).Style(theme.MonoSmall, s.Width(s.Fill))
					})
				})

				ui.Row().Style(s.Gap(8), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Width(s.Fill), s.PaddingTop(4)).Children(func() {
					ui.Button(func() string {
						if st.ShowDetails.Get() {
							return i18n.T("crash_hideBtn")
						}
						return i18n.T("crash_viewBtn")
					}).OnClick(func() {
						st.ToggleDetails()
					})

					ui.Row().Style(s.Gap(8)).Children(func() {
						ui.Button(i18n.TPeek("common_dismiss")).OnClick(func() {
							st.Dismiss()
						})
						ui.Button(i18n.TPeek("crash_openIssueBtn")).Style(
							s.Background(s.Palette.Accent),
							s.TextColor(s.Palette.AccentText),
						).OnClick(func() {
							st.OpenGitHubIssue(c)
						})
					})
				})
			})
		})
	})
}
