// Package diffview renders the changed-file selector, pre-flight metadata cards
// (binary/non-UTF-8, symlink, mode-only, >1 MiB), and MyGo editor.DiffView.
package diffview

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/icons"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
)

// State holds reactive state and callbacks for the Diff pane.
type State struct {
	Revision        *ui.Signal[*repo.RevisionBundle]
	CompareFrom     *ui.Signal[string]
	CompareTo       *ui.Signal[string]
	CompareFiles    *ui.Signal[[]repo.FileDiff]
	SelectedFile    *ui.Signal[string]
	Layout          *ui.Signal[editor.DiffLayout]
	ContextLines    *ui.Signal[int]
	RevisionVersion *ui.Signal[int]
	ForceLoadPath   *ui.Signal[string]

	OnToggleLayout func()
	OnClearCompare func()
	OnResolveFile  func(file repo.FileDiff)
	OnResolveAll   func()
	ReadOnly       func() bool
}

func (st *State) isReadOnly() bool {
	return st != nil && st.ReadOnly != nil && st.ReadOnly()
}

type diffMountKey struct {
	RevVer       int
	FilePath     string
	Layout       editor.DiffLayout
	ContextLines int
	ForceLoad    bool
	CompareFrom  string
	CompareTo    string
	Locale       string
}

var (
	fileChipBaseStyle = s.Of(
		s.Height(24),
		s.Padding(0, 8),
		s.Gap(5),
		s.Align(s.Center),
		s.Radius(theme.RadiusMD),
		s.Background(theme.SurfaceBG),
		s.BorderWidth(1),
		s.BorderColor(theme.HairlineBorder),
		s.TextColor(theme.TextPrimary),
		s.Hover(s.Background(theme.SurfaceHoverBG), s.BorderColor(theme.StrongBorder)),
		s.Pressed(s.Background(theme.SurfacePressedBG)),
		theme.FocusRing,
	)

	fileChipSelectedStyle = s.Of(
		s.Background(theme.RowSelectedBG),
		s.BorderColor(theme.RowSelectedBorder),
		s.TextColor(theme.AccentLink),
	)

	layoutToggleBtnStyle = s.Of(
		s.Height(24),
		s.Padding(0, 8),
		s.Gap(5),
		s.Align(s.Center),
		s.Radius(theme.RadiusMD),
		s.Background(theme.CanvasBG),
		s.BorderWidth(1),
		s.BorderColor(theme.HairlineBorder),
		s.TextColor(theme.TextPrimary),
		s.Hover(s.Background(theme.SurfaceHoverBG), s.BorderColor(theme.StrongBorder)),
		s.Pressed(s.Background(theme.SurfacePressedBG)),
		theme.FocusRing,
	)
)

// View renders the Diff toolbar, changed-file list, and DynamicOn-remounted DiffView/cards.
func View(st *State) {
	activeFilesPeek := func() []repo.FileDiff {
		if st.CompareFrom.Peek() != "" && st.CompareTo.Peek() != "" {
			return st.CompareFiles.Peek()
		}
		if b := st.Revision.Peek(); b != nil {
			return b.Files
		}
		return nil
	}

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		// Sub-toolbar: file count + Compare banner + Unified/Split toggle.
		ui.Row().Style(theme.ChromeSubBar, s.Width(s.Fill), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Row().Style(s.Gap(theme.Space2), s.Align(s.Center)).Children(func() {
				icons.XS(icons.FileDiff).Style(s.TextColor(theme.TextMuted))
				ui.Text(func() string {
					if from, to := st.CompareFrom.Get(), st.CompareTo.Get(); from != "" && to != "" {
						files := st.CompareFiles.Get()
						return i18n.Tf("diff_compareHeader", map[string]any{
							"from":  shortID(from),
							"to":    shortID(to),
							"count": len(files),
						})
					}
					b := st.Revision.Get()
					if b == nil {
						return i18n.Tf("diff_filesCount", map[string]any{"count": 0})
					}
					suffix := ""
					if b.IsMerge {
						patchOnly := false
						for _, f := range b.Files {
							if f.Kind == repo.DiffKindPatchOnly {
								patchOnly = true
								break
							}
						}
						if patchOnly {
							suffix = " · merge patch"
						} else {
							suffix = " · merge"
						}
					}
					return i18n.Tf("diff_filesCount", map[string]any{"count": len(b.Files)}) + suffix
				}).Style(theme.SectionHdr, theme.Tabular)

				ui.Show(func() bool {
					return st.CompareFrom.Get() != "" && st.CompareTo.Get() != ""
				}, func() {
					ui.Button(func() string { return i18n.T("diff_clearCompare") }).Style(
						s.Height(22),
						s.Padding(0, 8),
						s.FontSize(theme.TextXS),
						s.Radius(theme.RadiusSM),
					).OnClick(func() {
						if st.OnClearCompare != nil {
							st.OnClearCompare()
						}
					})
				})
			})

			ui.ButtonBase().
				Label(func() string {
					if st.Layout.Get() == editor.DiffSplit {
						return i18n.T("common_viewSplit")
					}
					return i18n.T("common_viewUnified")
				}).
				Style(layoutToggleBtnStyle).
				OnClick(func() {
					if st.OnToggleLayout != nil {
						st.OnToggleLayout()
					}
				}).
				Children(func() {
					icons.XS(icons.PanelLeft).Style(s.TextColor(theme.TextMuted))
					ui.Text(func() string {
						if st.Layout.Get() == editor.DiffSplit {
							return i18n.T("common_viewSplit")
						}
						return i18n.T("common_viewUnified")
					}).Style(s.FontSize(theme.TextXS), s.FontWeight(s.Medium), s.NoWrap(true))
				})
		})

		// Changed files selector bar. Rebuilds only when the file list changes;
		// selection state is bound reactively per chip so element identity and
		// keyboard focus are preserved across file switches.
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(6, theme.Space3),
			s.Gap(6),
			s.Wrap(true),
			s.MaxHeight(120),
			s.Overflow(s.Scroll),
			s.Background(theme.CanvasBG),
			s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(theme.HairlineBorder),
		).Children(func() {
			ui.Dynamic(func() {
				_ = i18n.Current()
				var files []repo.FileDiff
				if st.CompareFrom.Get() != "" && st.CompareTo.Get() != "" {
					files = st.CompareFiles.Get()
				} else if b := st.Revision.Get(); b != nil {
					files = b.Files
				}

				if len(files) == 0 {
					ui.Text(i18n.TPeek("diff_noChangedFiles")).Style(theme.MutedSmall)
					return
				}

				for _, f := range files {
					file := f
					p := file.DisplayPath()
					fullLabel := formatFileChipLabel(file)
					statusCode, statusColor := fileStatusGlyph(file)
					name := fileDisplayName(file)
					tags := fileMetaTags(file)

					ui.ButtonBase().
						Label(fullLabel).
						Tooltip(fullLabel).
						Style(
							fileChipBaseStyle,
							s.When(func() bool { return st.SelectedFile.Get() == p }, fileChipSelectedStyle),
						).
						OnClick(func() {
							st.SelectedFile.Set(p)
						}).
						Children(func() {
							ui.Text(statusCode).Style(
								theme.MonoXS,
								s.FontWeight(s.Bold),
								s.TextColor(statusColor),
							)
							ui.Text(name).Style(
								theme.MonoXS,
								s.FontWeight(s.Medium),
							)
							if len(tags) > 0 {
								ui.Text("(" + strings.Join(tags, ", ") + ")").Style(
									s.FontSize(theme.TextXS),
									s.TextColor(theme.TextMuted),
								)
							}
						})
				}
			})
		})

		// Diff body remounted cleanly only when revision version, file, layout, force-load, compare target, or locale changes.
		ui.DynamicOn(func() diffMountKey {
			sel := st.SelectedFile.Get()
			ctxLines := 3
			if st.ContextLines != nil {
				ctxLines = st.ContextLines.Get()
			}
			return diffMountKey{
				RevVer:       st.RevisionVersion.Get(),
				FilePath:     sel,
				Layout:       st.Layout.Get(),
				ContextLines: ctxLines,
				ForceLoad:    sel != "" && st.ForceLoadPath.Get() == sel,
				CompareFrom:  st.CompareFrom.Get(),
				CompareTo:    st.CompareTo.Get(),
				Locale:       i18n.Current(),
			}
		}, func(k diffMountKey) {
			files := activeFilesPeek()
			if len(files) == 0 {
				ui.Column().Style(
					s.Grow(1),
					s.Width(s.Fill),
					s.Padding(theme.Space6),
					s.Gap(theme.Space2),
					s.Align(s.Center),
					s.Justify(s.Center),
				).Children(func() {
					icons.LG(icons.FileCode).Style(s.TextColor(theme.TextMuted))
					ui.Text(i18n.TPeek("diff_noChanges")).Style(theme.Muted)
				})
				return
			}

			var selected *repo.FileDiff
			for i := range files {
				if files[i].DisplayPath() == k.FilePath {
					selected = &files[i]
					break
				}
			}
			if selected == nil {
				selected = &files[0]
			}

			if k.CompareFrom == "" && k.CompareTo == "" && selected.Meta.Conflict {
				renderConflictBanner(st, *selected)
			}

			renderSelectedFileDiff(st, *selected, k)
		})
	})
}

func renderSelectedFileDiff(st *State, f repo.FileDiff, k diffMountKey) {
	switch f.Kind {
	case repo.DiffKindBinary:
		renderNoticeCard(i18n.TPeek("diff_binaryTitle"), f.DisplayPath(), f.Reason, f)
	case repo.DiffKindSymlink:
		targetInfo := fmt.Sprintf("old target: %q → new target: %q", f.SymlinkOld, f.SymlinkNew)
		renderNoticeCard(i18n.TPeek("diff_symlinkTitle"), f.DisplayPath(), targetInfo, f)
	case repo.DiffKindModeOnly:
		renderNoticeCard(i18n.TPeek("diff_modeOnlyTitle"), f.DisplayPath(), f.Reason, f)
	case repo.DiffKindEmpty:
		renderNoticeCard(i18n.TPeek("diff_emptyTitle"), f.DisplayPath(), f.Reason, f)
	case repo.DiffKindTooLarge:
		if k.ForceLoad && f.Patch != nil {
			mountPatchOnly(f, k.Layout, k.ContextLines)
			return
		}
		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Padding(theme.Space4), s.Gap(theme.Space2)).Children(func() {
			ui.Column().Style(theme.CardStyle, s.Width(s.Fill)).Children(func() {
				ui.Text(i18n.TPeek("diff_largeTitle")).Style(theme.HeadingMD)
				ui.Text(f.DisplayPath()).Style(theme.MonoSmall)
				ui.Text(f.Reason).Style(theme.Muted)
				if f.Patch != nil {
					ui.Button(i18n.TPeek("diff_loadAnyway")).OnClick(func() {
						st.ForceLoadPath.Set(f.DisplayPath())
					})
				}
			})
		})
	case repo.DiffKindFullText:
		if f.Patch == nil {
			mountFullTextSynthetic(f, k.Layout, k.ContextLines)
			return
		}
		d := &editor.DiffState{
			Layout:       k.Layout,
			ContextLines: editorContextLines(k.ContextLines),
		}
		if err := d.SetPatchFiles(*f.Patch, f.OldText, f.NewText); err != nil {
			d.SetPatch(*f.Patch)
		}
		editor.DiffView(d).Style(s.Grow(1), s.Width(s.Fill))
	case repo.DiffKindPatchOnly:
		if f.Patch == nil {
			renderNoticeCard(i18n.TPeek("diff_emptyPatchTitle"), f.DisplayPath(), i18n.TPeek("diff_noHunks"), f)
			return
		}
		mountPatchOnly(f, k.Layout, k.ContextLines)
	}
}

func editorContextLines(n int) int {
	if n <= 0 {
		return -1
	}
	if n > 20 {
		return 20
	}
	return n
}

func mountFullTextSynthetic(f repo.FileDiff, layout editor.DiffLayout, contextLines int) {
	p := editor.DiffPatch(f.Meta.SourcePath, f.DisplayPath(), f.OldText, f.NewText)
	d := &editor.DiffState{
		Layout:       layout,
		ContextLines: editorContextLines(contextLines),
	}
	if err := d.SetPatchFiles(p, f.OldText, f.NewText); err != nil {
		d.SetPatch(p)
	}
	editor.DiffView(d).Style(s.Grow(1), s.Width(s.Fill))
}

func mountPatchOnly(f repo.FileDiff, layout editor.DiffLayout, contextLines int) {
	d := &editor.DiffState{
		Layout:       layout,
		ContextLines: editorContextLines(contextLines),
	}
	d.SetPatch(*f.Patch)
	editor.DiffView(d).Style(s.Grow(1), s.Width(s.Fill))
}

func renderConflictBanner(st *State, f repo.FileDiff) {
	sides := f.Meta.ConflictSides
	if sides < 2 {
		sides = 2
	}
	conflictCount := 0
	if b := st.Revision.Peek(); b != nil {
		for _, rf := range b.Files {
			if rf.Meta.Conflict {
				conflictCount++
			}
		}
	}

	ui.Row().Role(ui.RoleAlert).Style(
		theme.CompactBanner(theme.DangerBannerBG, theme.DangerBannerBorder, theme.DangerBannerText),
		s.Justify(s.SpaceBetween),
	).Children(func() {
		sidesText := i18n.TfPeek("diff_conflictSides", map[string]any{"count": sides})
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Grow(1), s.Shrink(1)).Children(func() {
			icons.XS(icons.AlertTriangle).Style(s.TextColor(theme.DangerBannerText), s.Shrink(0))
			ui.Text(i18n.TfPeek("diff_conflictBanner", map[string]any{"sides": sidesText})).
				Style(s.TextColor(theme.DangerBannerText), s.FontSize(theme.TextSM), s.FontWeight(s.Semibold))
		})
		ui.Row().Style(s.Gap(6), s.Shrink(0)).Children(func() {
			ui.Button(i18n.TPeek("diff_resolveFile")).
				Style(s.Height(22), s.Padding(0, 10), s.FontSize(theme.TextXS), s.Radius(theme.RadiusSM)).
				Disabled(func() bool { return st.OnResolveFile == nil || st.isReadOnly() }).
				OnClick(func() {
					if !st.isReadOnly() && st.OnResolveFile != nil {
						st.OnResolveFile(f)
					}
				})
			if conflictCount > 1 && st.OnResolveAll != nil {
				ui.Button(i18n.TPeek("diff_resolveAll")).
					Style(s.Height(22), s.Padding(0, 10), s.FontSize(theme.TextXS), s.Radius(theme.RadiusSM)).
					Disabled(st.isReadOnly).
					OnClick(func() {
						if !st.isReadOnly() {
							st.OnResolveAll()
						}
					})
			}
		})
	})
}

func renderNoticeCard(title, path, details string, f repo.FileDiff) {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Padding(theme.Space4)).Children(func() {
		ui.Column().Style(theme.CardStyle, s.Width(s.Fill)).Children(func() {
			ui.Text(title).Style(theme.HeadingMD)
			ui.Text(path).Style(theme.MonoSmall)
			if details != "" {
				ui.Text(details).Style(theme.Muted)
			}
			if f.OldBytes > 0 || f.NewBytes > 0 {
				ui.Text(fmt.Sprintf("Size: old %d bytes → new %d bytes", f.OldBytes, f.NewBytes)).Style(theme.MutedSmall, theme.Tabular)
			}
			if f.Meta.Conflict {
				ui.Text(fmt.Sprintf("Conflict: %d sides", f.Meta.ConflictSides)).
					Style(s.TextColor(theme.DangerBannerText), s.FontSize(theme.TextSM))
			}
		})
	})
}

func fileStatusGlyph(f repo.FileDiff) (string, s.Color) {
	if f.Meta.Conflict {
		return "!", theme.DangerBannerText
	}
	switch strings.ToLower(f.Meta.Status) {
	case "added":
		return "A", theme.DiffAddText
	case "removed", "deleted":
		return "D", theme.DiffDelText
	case "renamed":
		return "R", theme.AccentLink
	case "copied":
		return "C", theme.AccentLink
	case "conflict":
		return "!", theme.DangerBannerText
	default:
		return "M", theme.DiffModText
	}
}

func fileDisplayName(f repo.FileDiff) string {
	name := f.DisplayPath()
	if f.Meta.Status == "renamed" && f.Meta.SourcePath != "" && f.Meta.SourcePath != name {
		name = f.Meta.SourcePath + " → " + name
	}
	return name
}

func fileMetaTags(f repo.FileDiff) []string {
	var tags []string
	if f.Kind == repo.DiffKindSymlink {
		tags = append(tags, "symlink")
	} else if f.Kind == repo.DiffKindBinary {
		tags = append(tags, "binary")
	} else if f.Kind == repo.DiffKindModeOnly {
		tags = append(tags, "mode")
	} else if f.Kind == repo.DiffKindTooLarge {
		tags = append(tags, ">1 MiB")
	}
	if f.Meta.Executable {
		tags = append(tags, "+x")
	}
	if f.Meta.Conflict {
		tags = append(tags, fmt.Sprintf("conflict:%d", f.Meta.ConflictSides))
	}
	return tags
}

func formatFileChipLabel(f repo.FileDiff) string {
	prefix, _ := fileStatusGlyph(f)
	name := fileDisplayName(f)
	tags := fileMetaTags(f)
	if len(tags) > 0 {
		return fmt.Sprintf("[%s] %s (%s)", prefix, name, strings.Join(tags, ", "))
	}
	return fmt.Sprintf("[%s] %s", prefix, name)
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
