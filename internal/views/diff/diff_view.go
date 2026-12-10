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
		// Toolbar: file count + Compare banner + Unified/Split toggle.
		ui.Row().Style(theme.ToolbarStyle, s.Width(s.Fill), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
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
				}).Style(theme.SectionHdr)

				ui.Show(func() bool {
					return st.CompareFrom.Get() != "" && st.CompareTo.Get() != ""
				}, func() {
					ui.Button(func() string { return i18n.T("diff_clearCompare") }).Style(s.Padding(2, 8), s.FontSize(11)).OnClick(func() {
						if st.OnClearCompare != nil {
							st.OnClearCompare()
						}
					})
				})
			})

			ui.Button(func() string {
				if st.Layout.Get() == editor.DiffSplit {
					return i18n.T("common_viewSplit")
				}
				return i18n.T("common_viewUnified")
			}).Style(s.Padding(3, 10), s.FontSize(12)).OnClick(func() {
				if st.OnToggleLayout != nil {
					st.OnToggleLayout()
				}
			})
		})

		// Changed files selector bar.
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(6, 8),
			s.Gap(6),
			s.Wrap(true),
			s.MaxHeight(130),
			s.Overflow(s.Scroll),
			s.Background(s.Palette.Background),
			s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Dynamic(func() {
				_ = i18n.Current()
				var files []repo.FileDiff
				if st.CompareFrom.Get() != "" && st.CompareTo.Get() != "" {
					files = st.CompareFiles.Get()
				} else if b := st.Revision.Get(); b != nil {
					files = b.Files
				}
				sel := st.SelectedFile.Get()

				if len(files) == 0 {
					ui.Text(i18n.TPeek("diff_noChangedFiles")).Style(theme.MutedSmall)
					return
				}

				for _, f := range files {
					file := f
					p := file.DisplayPath()
					label := formatFileChipLabel(file)
					selected := p == sel
					if selected {
						ui.Button(label).Style(
							s.Padding(3, 8),
							s.FontSize(12),
							theme.MonoSmall,
							s.Background(s.Palette.Accent),
							s.TextColor(s.Palette.AccentText),
						).OnClick(func() {
							st.SelectedFile.Set(p)
						})
					} else {
						ui.Button(label).Style(
							s.Padding(3, 8),
							s.FontSize(12),
							theme.MonoSmall,
						).OnClick(func() {
							st.SelectedFile.Set(p)
						})
					}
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
				ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Padding(16)).Children(func() {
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
		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
			ui.Column().Style(theme.CardStyle, s.Width(s.Fill)).Children(func() {
				ui.Text(i18n.TPeek("diff_largeTitle")).Style(s.FontSize(15), s.FontWeight(s.Bold))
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

	ui.Row().Style(
		s.Width(s.Fill),
		s.Padding(6, 12),
		s.Gap(8),
		s.Align(s.Center),
		s.Background(s.RGBA(220, 38, 38, 0.10)),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Danger),
	).Children(func() {
		sidesText := i18n.TfPeek("diff_conflictSides", map[string]any{"count": sides})
		ui.Text(i18n.TfPeek("diff_conflictBanner", map[string]any{"sides": sidesText})).
			Style(s.TextColor(s.Palette.Danger), s.FontSize(12), s.FontWeight(s.Semibold), s.Grow(1))
		ui.Button(i18n.TPeek("diff_resolveFile")).
			Style(s.Padding(3, 10), s.FontSize(11)).
			Disabled(func() bool { return st.OnResolveFile == nil || st.isReadOnly() }).
			OnClick(func() {
				if !st.isReadOnly() && st.OnResolveFile != nil {
					st.OnResolveFile(f)
				}
			})
		if conflictCount > 1 && st.OnResolveAll != nil {
			ui.Button(i18n.TPeek("diff_resolveAll")).
				Style(s.Padding(3, 10), s.FontSize(11)).
				Disabled(st.isReadOnly).
				OnClick(func() {
					if !st.isReadOnly() {
						st.OnResolveAll()
					}
				})
		}
	})
}

func renderNoticeCard(title, path, details string, f repo.FileDiff) {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Padding(16)).Children(func() {
		ui.Column().Style(theme.CardStyle, s.Width(s.Fill)).Children(func() {
			ui.Text(title).Style(s.FontSize(15), s.FontWeight(s.Bold))
			ui.Text(path).Style(theme.MonoSmall)
			if details != "" {
				ui.Text(details).Style(theme.Muted)
			}
			if f.OldBytes > 0 || f.NewBytes > 0 {
				ui.Text(fmt.Sprintf("Size: old %d bytes → new %d bytes", f.OldBytes, f.NewBytes)).Style(theme.MutedSmall)
			}
			if f.Meta.Conflict {
				ui.Text(fmt.Sprintf("Conflict: %d sides", f.Meta.ConflictSides)).
					Style(s.TextColor(s.Palette.Danger), s.FontSize(12))
			}
		})
	})
}

func formatFileChipLabel(f repo.FileDiff) string {
	prefix := "M"
	switch strings.ToLower(f.Meta.Status) {
	case "added":
		prefix = "A"
	case "removed", "deleted":
		prefix = "D"
	case "renamed":
		prefix = "R"
	case "copied":
		prefix = "C"
	case "conflict":
		prefix = "!"
	}
	name := f.DisplayPath()
	if f.Meta.Status == "renamed" && f.Meta.SourcePath != "" && f.Meta.SourcePath != name {
		name = f.Meta.SourcePath + " → " + name
	}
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
