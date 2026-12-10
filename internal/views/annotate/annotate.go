// Package annotate renders the virtualized `jj file annotate` blame viewer
// with clickable change IDs, hunk grouping, file switcher chips, and disabled
// pre-flight notices for binary, symlink, and removed files.
package annotate

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
)

// State holds reactive state and callbacks for the Annotate tab.
type State struct {
	CommitID       *ui.Signal[string]
	FilePath       *ui.Signal[string]
	Files          *ui.Signal[[]repo.FileDiff]
	Lines          *ui.Signal[[]jj.AnnotationLine]
	Loading        *ui.Signal[bool]
	ErrMsg         *ui.Signal[string]
	DisabledReason *ui.Signal[string]

	Now            func() time.Time
	OnSelectFile   func(path string)
	OnSelectCommit func(commitID string)
}

// NewState initializes reactive signals for the Annotate view.
func NewState() *State {
	return &State{
		CommitID:       ui.NewSignal(""),
		FilePath:       ui.NewSignal(""),
		Files:          ui.NewSignalFunc([]repo.FileDiff(nil), nil),
		Lines:          ui.NewSignalFunc([]jj.AnnotationLine(nil), nil),
		Loading:        ui.NewSignal(false),
		ErrMsg:         ui.NewSignal(""),
		DisabledReason: ui.NewSignal(""),
		Now:            time.Now,
	}
}

// SetResult stores loaded annotation lines or an error for commitID/path.
func (st *State) SetResult(commitID, path string, lines []jj.AnnotationLine, err error) {
	if st == nil {
		return
	}
	st.Loading.Set(false)
	st.CommitID.Set(commitID)
	st.FilePath.Set(path)
	st.DisabledReason.Set("")
	if err != nil {
		st.ErrMsg.Set(err.Error())
		st.Lines.Set(nil)
		return
	}
	st.ErrMsg.Set("")
	st.Lines.Set(lines)
}

// SetDisabled clears annotations and shows reason without spawning jj.
func (st *State) SetDisabled(commitID, path, reason string) {
	if st == nil {
		return
	}
	st.Loading.Set(false)
	st.CommitID.Set(commitID)
	st.FilePath.Set(path)
	st.ErrMsg.Set("")
	st.Lines.Set(nil)
	st.DisabledReason.Set(reason)
}

func (st *State) now() time.Time {
	if st != nil && st.Now != nil {
		return st.Now()
	}
	return time.Now()
}

// FormatCompactAge formats an author RFC3339 timestamp into a short relative age.
func FormatCompactAge(ts string, ref time.Time) string {
	raw := strings.TrimSpace(ts)
	if raw == "" {
		return ""
	}
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		parsed, err = time.Parse(time.RFC3339, raw)
		if err != nil {
			return raw
		}
	}
	d := ref.Sub(parsed)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	default:
		return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
	}
}

func shortChangeID(line jj.AnnotationLine) string {
	s := line.ChangeShort.Prefix + line.ChangeShort.Rest
	if s != "" {
		return s
	}
	if len(line.ChangeID) > 8 {
		return line.ChangeID[:8]
	}
	if line.ChangeID != "" {
		return line.ChangeID
	}
	if len(line.CommitID) > 8 {
		return line.CommitID[:8]
	}
	return line.CommitID
}

// View renders the Annotate file header, switcher chips, disabled/error banners,
// and virtualized ui.List blame rows.
func View(st *State) {
	if st == nil {
		return
	}

	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		// Toolbar: active file + line count + loading state.
		ui.Row().Style(theme.ToolbarStyle, s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				fp := st.FilePath.Get()
				if fp == "" {
					return i18n.T("annotate_noFile")
				}
				return i18n.Tf("annotate_header", map[string]any{
					"path":  fp,
					"count": len(st.Lines.Get()),
				})
			}).Style(theme.SectionHdr)

			ui.Show(st.Loading.Get, func() {
				ui.Text(func() string { return i18n.T("annotate_loading") }).Style(theme.MutedSmall)
			})
		})

		// Multi-file selector chips when current revision touches >1 file.
		ui.Show(func() bool { return len(st.Files.Get()) > 1 }, func() {
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(4, 8),
				s.Gap(6),
				s.Wrap(true),
				s.Background(s.Palette.Background),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(s.Palette.Border),
			).Children(func() {
				ui.Dynamic(func() {
					activePath := st.FilePath.Get()
					for _, f := range st.Files.Get() {
						p := f.DisplayPath()
						if p == "" {
							continue
						}
						btn := ui.Button(p).Label("Annotate file "+p).Style(s.Padding(2, 8), s.FontSize(11), theme.MonoSmall)
						if p == activePath {
							btn.Style(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))
						}
						btn.OnClick(func() {
							if st.OnSelectFile != nil {
								st.OnSelectFile(p)
							}
						})
					}
				})
			})
		})

		// Body container bounded for virtualized ui.List.
		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Show(func() bool { return st.DisabledReason.Get() != "" }, func() {
				ui.Column().Role(ui.RoleAlert).Style(
					s.Width(s.Fill),
					s.Padding(12),
					s.Gap(4),
					s.Background(theme.WarnBannerBG),
					s.BorderWidth(0, 0, 1, 0),
					s.BorderColor(theme.WarnBannerBorder),
				).Children(func() {
					ui.Text(func() string { return i18n.T("annotate_unavailable") }).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(theme.WarnBannerText))
					ui.Text(st.DisabledReason.Get).Style(s.FontSize(12), s.TextColor(theme.WarnBannerText))
				})
			})

			ui.Show(func() bool { return st.DisabledReason.Get() == "" && st.ErrMsg.Get() != "" }, func() {
				ui.Text(st.ErrMsg.Get).Style(s.TextColor(s.Palette.Danger), s.FontSize(12), s.Padding(10))
			})

			ui.Show(func() bool {
				return st.DisabledReason.Get() == "" && st.ErrMsg.Get() == "" && len(st.Lines.Get()) == 0 && !st.Loading.Get()
			}, func() {
				ui.Text(func() string { return i18n.T("annotate_empty") }).Style(theme.Muted, s.Padding(12))
			})

			ui.Show(func() bool {
				return st.DisabledReason.Get() == "" && st.ErrMsg.Get() == "" && len(st.Lines.Get()) > 0
			}, func() {
				ui.List(st.Lines, func(l jj.AnnotationLine) int {
					return l.LineNumber
				}, func(line jj.AnnotationLine, _ ui.ListRow) {
					showMeta := line.FirstLineInHunk || line.LineNumber == 1
					shortChg := shortChangeID(line)
					targetCID := line.CommitID
					age := FormatCompactAge(line.Author.Timestamp, st.now())
					content := strings.ReplaceAll(line.Content, "\t", "    ")

					rowBg := s.Palette.Background
					if line.HunkIndex%2 == 1 {
						rowBg = s.Palette.Surface
					}

					ui.Row().Style(
						s.Width(s.Fill),
						s.Height(s.Fill),
						s.Padding(0, 8),
						s.Gap(8),
						s.Align(s.Center),
						s.Background(rowBg),
					).Children(func() {
						if showMeta {
							ui.Row().
								Label(shortChg).
								Style(
									s.Width(84),
									s.NoShrink(true),
									s.Padding(1, 5),
									s.Background(s.Palette.Surface),
									s.BorderWidth(1),
									s.BorderColor(s.Palette.Border),
									s.Radius(4),
									theme.FocusRing,
								).
								OnClick(func() {
									if st.OnSelectCommit != nil && targetCID != "" {
										st.OnSelectCommit(targetCID)
									}
								}).
								Children(func() {
									if line.ChangeShort.Prefix != "" {
										ui.Text(line.ChangeShort.Prefix).Style(theme.MonoSmall, s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent))
										if line.ChangeShort.Rest != "" {
											ui.Text(line.ChangeShort.Rest).Style(theme.MonoSmall, theme.Muted)
										}
									} else {
										ui.Text(shortChg).Style(theme.MonoSmall, s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent))
									}
								})
							ui.Text(line.Author.Name).Style(s.Width(110), s.NoShrink(true), s.FontSize(11), theme.Muted, s.Ellipsis("…"))
							ui.Text(age).Style(s.Width(44), s.NoShrink(true), s.FontSize(11), theme.Muted)
						} else {
							ui.Text("│").Style(s.Width(84), s.NoShrink(true), s.Padding(0, 8), theme.MonoSmall, theme.Muted)
							ui.Box().Style(s.Width(110), s.NoShrink(true))
							ui.Box().Style(s.Width(44), s.NoShrink(true))
						}
						ui.Text(fmt.Sprintf("%4d", line.LineNumber)).Style(s.Width(44), s.NoShrink(true), theme.MonoSmall, theme.Muted)
						ui.Text(content).Style(theme.MonoSmall, s.Grow(1), s.Width(s.Fill), s.MinWidth(0), s.Ellipsis("…"))
					})
				}).
					Label("Annotate lines").
					RowHeight(22).
					RowLabel(func(l jj.AnnotationLine) string {
						if l.Author.Name != "" {
							return fmt.Sprintf("Line %d, Change %s, %s: %s", l.LineNumber, shortChangeID(l), l.Author.Name, l.Content)
						}
						return fmt.Sprintf("Line %d, Change %s: %s", l.LineNumber, shortChangeID(l), l.Content)
					}).
					Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill))
			})
		})
	})
}
