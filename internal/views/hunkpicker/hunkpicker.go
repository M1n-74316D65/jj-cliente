// Package hunkpicker provides the interactive file and hunk selection modal
// for bridge-backed left/right directory edits (`jj split`, `squash -i`,
// `restore -i`, and `diffedit`).
package hunkpicker

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/M1n-74316D65/jj-cliente/internal/conflicts"
	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
)

// FileKind classifies how an entry in a left/right diff directory pair is edited.
type FileKind uint8

const (
	FileKindText FileKind = iota
	FileKindBinary
	FileKindSymlink
	FileKindModeOnly
	FileKindTooLarge
)

// FileEntry holds metadata, tri-state inclusion, and editable DiffState for a
// single relative path differing between LeftDir and RightDir.
type FileEntry struct {
	Path          string
	Status        string // "added", "removed", "modified"
	Kind          FileKind
	Reason        string
	LeftExists    bool
	RightExists   bool
	LeftMode      os.FileMode
	RightMode     os.FileMode
	LeftLink      string
	RightLink     string
	LeftBytes     []byte
	RightBytes    []byte
	Check         *ui.Signal[ui.CheckState]
	Diff          *editor.DiffState
	InitialNewStr string
	Dirty         bool
}

// State holds reactive state and bridge callbacks for the Hunk Picker modal.
type State struct {
	Open         *ui.Signal[bool]
	Title        *ui.Signal[string]
	Subtitle     *ui.Signal[string]
	LeftDir      string
	RightDir     string
	OutputDir    string
	Files        *ui.Signal[[]*FileEntry]
	SelectedPath *ui.Signal[string]
	Layout       *ui.Signal[editor.DiffLayout]
	ErrorMsg     *ui.Signal[string]
	Version      *ui.Signal[int]

	OnApply  func() error
	OnCancel func()

	resolved bool
}

// NewState initializes reactive signals for a Hunk Picker modal.
func NewState() *State {
	return &State{
		Open:         ui.NewSignal(false),
		Title:        ui.NewSignal("Interactive Diff"),
		Subtitle:     ui.NewSignal(""),
		Files:        ui.NewSignalFunc([]*FileEntry(nil), nil),
		SelectedPath: ui.NewSignal(""),
		Layout:       ui.NewSignal(editor.DiffUnified),
		ErrorMsg:     ui.NewSignal(""),
		Version:      ui.NewSignal(0),
	}
}

type dirSnapshotEntry struct {
	rel     string
	mode    os.FileMode
	isSym   bool
	link    string
	content []byte
}

func scanSnapshotDir(root string) (map[string]dirSnapshotEntry, error) {
	out := make(map[string]dirSnapshotEntry)
	if strings.TrimSpace(root) == "" {
		return out, fmt.Errorf("hunkpicker: empty directory")
	}
	var walk func(relDir string) error
	walk = func(relDir string) error {
		absDir := root
		if relDir != "" {
			absDir = filepath.Join(root, relDir)
		}
		entries, err := os.ReadDir(absDir)
		if err != nil {
			return err
		}
		for _, de := range entries {
			rel := de.Name()
			if relDir != "" {
				rel = filepath.Join(relDir, de.Name())
			}
			abs := filepath.Join(root, rel)
			info, err := os.Lstat(abs)
			if err != nil {
				return err
			}
			mode := info.Mode()
			if mode&os.ModeSymlink != 0 {
				target, err := os.Readlink(abs)
				if err != nil {
					return err
				}
				slashRel := filepath.ToSlash(rel)
				out[slashRel] = dirSnapshotEntry{
					rel:   slashRel,
					mode:  mode,
					isSym: true,
					link:  target,
				}
				continue
			}
			if info.IsDir() {
				if err := walk(rel); err != nil {
					return err
				}
				continue
			}
			data, err := os.ReadFile(abs)
			if err != nil {
				return err
			}
			slashRel := filepath.ToSlash(rel)
			out[slashRel] = dirSnapshotEntry{
				rel:     slashRel,
				mode:    mode,
				content: data,
			}
		}
		return nil
	}
	if err := walk(""); err != nil {
		return nil, err
	}
	return out, nil
}

func sameExecBit(a, b os.FileMode) bool {
	if runtime.GOOS == "windows" {
		return true
	}
	return (a&0o111 != 0) == (b&0o111 != 0)
}

func isBinaryOrInvalidUTF8(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	if bytes.IndexByte(b, 0) >= 0 {
		return true
	}
	return !utf8.Valid(b)
}

// LoadDirs walks leftDir and rightDir with os.Lstat, filters unchanged files,
// and builds FileEntry items ready for interactive selection and editing.
func LoadDirs(leftDir, rightDir string, layout editor.DiffLayout) ([]*FileEntry, error) {
	leftMap, err := scanSnapshotDir(leftDir)
	if err != nil {
		return nil, fmt.Errorf("scan left dir: %w", err)
	}
	rightMap, err := scanSnapshotDir(rightDir)
	if err != nil {
		return nil, fmt.Errorf("scan right dir: %w", err)
	}

	seen := make(map[string]struct{}, len(leftMap)+len(rightMap))
	paths := make([]string, 0, len(leftMap)+len(rightMap))
	for p := range leftMap {
		seen[p] = struct{}{}
		paths = append(paths, p)
	}
	for p := range rightMap {
		if _, ok := seen[p]; !ok {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)

	var out []*FileEntry
	for _, p := range paths {
		l, hasL := leftMap[p]
		r, hasR := rightMap[p]
		if p == "JJ-INSTRUCTIONS" && !hasL {
			continue
		}
		if hasL && hasR {
			if l.isSym && r.isSym && l.link == r.link {
				continue
			}
			if !l.isSym && !r.isSym && bytes.Equal(l.content, r.content) && sameExecBit(l.mode, r.mode) {
				continue
			}
		}

		status := "modified"
		switch {
		case !hasL && hasR:
			status = "added"
		case hasL && !hasR:
			status = "removed"
		}

		e := &FileEntry{
			Path:        p,
			Status:      status,
			LeftExists:  hasL,
			RightExists: hasR,
			LeftMode:    l.mode,
			RightMode:   r.mode,
			LeftLink:    l.link,
			RightLink:   r.link,
			LeftBytes:   l.content,
			RightBytes:  r.content,
			Check:       ui.NewSignal(ui.CheckOn),
		}

		switch {
		case l.isSym || r.isSym:
			e.Kind = FileKindSymlink
			e.Reason = "Symbolic link (toggle checkbox to keep or revert)"
		case len(l.content) > repo.MaxInlineFileBytes || len(r.content) > repo.MaxInlineFileBytes:
			e.Kind = FileKindTooLarge
			e.Reason = fmt.Sprintf("File exceeds 1 MiB inline limit (left %d B, right %d B); toggle checkbox to keep or revert", len(l.content), len(r.content))
		case isBinaryOrInvalidUTF8(l.content) || isBinaryOrInvalidUTF8(r.content):
			e.Kind = FileKindBinary
			e.Reason = fmt.Sprintf("Binary or non-UTF-8 file (left %d B, right %d B); toggle checkbox to keep or revert", len(l.content), len(r.content))
		case hasL && hasR && bytes.Equal(l.content, r.content) && !sameExecBit(l.mode, r.mode):
			e.Kind = FileKindModeOnly
			e.Reason = fmt.Sprintf("File mode changed (%04o → %04o)", l.mode.Perm(), r.mode.Perm())
		default:
			e.Kind = FileKindText
			diff := &editor.DiffState{
				Old:             editor.NewBuffer(string(l.content)),
				New:             editor.NewBuffer(string(r.content)),
				Editable:        true,
				HunkActions:     true,
				LineSelection:   true,
				ExpandUnchanged: true,
				Layout:          layout,
			}
			diff.RenderHunkActions = func(bar ui.Element, a *editor.DiffHunkActions) {
				bar.Style(s.Direction(s.Horizontal), s.Gap(4))
				ui.Button(i18n.TPeek("hunkpicker_revertHunk")).Label("Revert hunk").
					Style(s.Padding(0, 8), s.FontSize(11)).
					OnClick(func() {
						a.Revert()
						e.Dirty = true
						SyncCheckState(e)
					})
			}
			e.Diff = diff
			e.InitialNewStr = diff.New.String()
		}
		out = append(out, e)
	}
	return out, nil
}

// Load populates st from leftDir/rightDir (editing rightDir in place) and opens the modal.
func (st *State) Load(title, subtitle, leftDir, rightDir string) error {
	return st.LoadWithOutput(title, subtitle, leftDir, rightDir, rightDir)
}

// LoadWithOutput populates st from leftDir/rightDir and writes applied edits into outputDir.
func (st *State) LoadWithOutput(title, subtitle, leftDir, rightDir, outputDir string) error {
	if st == nil {
		return fmt.Errorf("hunkpicker: nil state")
	}
	entries, err := LoadDirs(leftDir, rightDir, st.Layout.Peek())
	if err != nil {
		return err
	}
	if strings.TrimSpace(outputDir) == "" {
		outputDir = rightDir
	}
	st.resolved = false
	st.Title.Set(title)
	st.Subtitle.Set(subtitle)
	st.LeftDir = leftDir
	st.RightDir = rightDir
	st.OutputDir = outputDir
	st.Files.Set(entries)
	if len(entries) > 0 {
		st.SelectedPath.Set(entries[0].Path)
	} else {
		st.SelectedPath.Set("")
	}
	st.ErrorMsg.Set("")
	st.Version.Set(st.Version.Peek() + 1)
	st.Open.Set(true)
	return nil
}

// Close closes the modal and clears callbacks without applying edits.
func (st *State) Close() {
	if st == nil {
		return
	}
	st.resolved = true
	st.OnApply = nil
	st.OnCancel = nil
	st.Open.Set(false)
}

func (st *State) triggerCancel() {
	if st == nil || st.resolved {
		return
	}
	st.resolved = true
	cb := st.OnCancel
	st.OnApply = nil
	st.OnCancel = nil
	st.Open.Set(false)
	if cb != nil {
		cb()
	}
}

// SyncCheckState updates e.Check (CheckOn/CheckMixed/CheckOff) based on the
// current diff buffer relative to Left/Old and InitialNewStr.
func SyncCheckState(e *FileEntry) {
	if e == nil || e.Kind != FileKindText || e.Diff == nil {
		return
	}
	cur := e.Diff.New.String()
	old := e.Diff.Old.String()
	switch {
	case cur == old && (e.LeftExists || e.Dirty):
		e.Check.Set(ui.CheckOff)
	case cur == e.InitialNewStr && !e.Dirty:
		e.Check.Set(ui.CheckOn)
	case cur == e.InitialNewStr:
		e.Check.Set(ui.CheckOn)
	default:
		e.Check.Set(ui.CheckMixed)
	}
}

func applyCheckStateToDiff(e *FileEntry) {
	if e == nil || e.Kind != FileKindText || e.Diff == nil {
		return
	}
	switch e.Check.Peek() {
	case ui.CheckOff:
		e.Diff.New.Reset(string(e.LeftBytes))
		e.Dirty = true
	case ui.CheckOn:
		e.Diff.New.Reset(string(e.RightBytes))
		e.Dirty = false
	}
}

// ToggleFileCheck flips CheckOn -> CheckOff, or CheckOff/CheckMixed -> CheckOn,
// resetting the right-side DiffState buffer accordingly.
func ToggleFileCheck(e *FileEntry) {
	if e == nil || e.Check == nil {
		return
	}
	if e.Check.Peek() == ui.CheckOn {
		e.Check.Set(ui.CheckOff)
	} else {
		e.Check.Set(ui.CheckOn)
	}
	applyCheckStateToDiff(e)
}

// RevertHunk reverts hunk index idx on e.Diff and updates tri-state status.
func RevertHunk(e *FileEntry, hunkIdx int) {
	if e == nil || e.Kind != FileKindText || e.Diff == nil {
		return
	}
	e.Diff.Revert(hunkIdx)
	e.Dirty = true
	SyncCheckState(e)
}

func readBufferRaw(buf *editor.Buffer) string {
	if buf == nil {
		return ""
	}
	var out bytes.Buffer
	_, _ = buf.WriteTo(&out)
	return out.String()
}

// RevertSelectedLines reverts only the lines currently selected in e.Diff back
// to old text while preserving exact CRLF/LF line endings via Buffer.WriteTo.
func RevertSelectedLines(e *FileEntry) bool {
	if e == nil || e.Kind != FileKindText || e.Diff == nil {
		return false
	}
	sel, ok := e.Diff.SelectedLines()
	if !ok {
		return false
	}
	side := conflicts.LineSideNew
	if sel.Side == editor.DiffOld {
		side = conflicts.LineSideOld
	}
	oldRaw := readBufferRaw(e.Diff.Old)
	newRaw := readBufferRaw(e.Diff.New)
	next := conflicts.RevertLineRange(oldRaw, newRaw, conflicts.LineRange{
		Side:  side,
		Start: sel.Start,
		End:   sel.End,
	})
	if next == newRaw {
		return false
	}
	e.Diff.New.Reset(next)
	e.Dirty = true
	e.Diff.SetSelectedLines(editor.DiffLineRange{}, false)
	SyncCheckState(e)
	return true
}

// RevertAllHunks reverts every change on e and marks its checkbox CheckOff.
func RevertAllHunks(e *FileEntry) {
	if e == nil || e.Check == nil {
		return
	}
	e.Check.Set(ui.CheckOff)
	applyCheckStateToDiff(e)
}

// RestoreFile resets e back to its original RightDir content and CheckOn.
func RestoreFile(e *FileEntry) {
	if e == nil || e.Check == nil {
		return
	}
	e.Check.Set(ui.CheckOn)
	applyCheckStateToDiff(e)
}

func writableExecMode(m os.FileMode) os.FileMode {
	p := m.Perm()
	if p == 0 {
		return 0o644
	}
	return (p & 0o777) | 0o200
}

// ApplyToRightDir persists unchecked reverts and partial hunk edits back into
// st.OutputDir (or st.RightDir when OutputDir is empty) while leaving untouched
// files and CheckOn non-text files intact.
func (st *State) ApplyToRightDir() error {
	if st == nil {
		return fmt.Errorf("hunkpicker: nil state")
	}
	targetDir := st.OutputDir
	if strings.TrimSpace(targetDir) == "" {
		targetDir = st.RightDir
	}
	for _, e := range st.Files.Peek() {
		targetPath := filepath.Join(targetDir, filepath.FromSlash(e.Path))
		chk := e.Check.Peek()

		if chk == ui.CheckOff {
			_ = os.Chmod(targetPath, 0o600)
			if err := os.Remove(targetPath); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("remove %s: %w", e.Path, err)
			}
			if !e.LeftExists {
				continue
			}
			if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
				return fmt.Errorf("mkdir %s: %w", e.Path, err)
			}
			if e.LeftMode&os.ModeSymlink != 0 {
				if err := os.Symlink(e.LeftLink, targetPath); err != nil {
					return fmt.Errorf("symlink %s: %w", e.Path, err)
				}
				continue
			}
			mode := writableExecMode(e.LeftMode)
			if err := os.WriteFile(targetPath, e.LeftBytes, mode); err != nil {
				return fmt.Errorf("write reverted %s: %w", e.Path, err)
			}
			if runtime.GOOS != "windows" {
				if err := os.Chmod(targetPath, mode); err != nil {
					return fmt.Errorf("chmod %s: %w", e.Path, err)
				}
			}
			continue
		}

		// CheckOn or CheckMixed: non-text entries remain completely untouched in targetDir.
		if e.Kind != FileKindText || e.Diff == nil {
			continue
		}
		if !e.RightExists && chk == ui.CheckOn && !e.Dirty {
			_ = os.Chmod(targetPath, 0o600)
			if err := os.Remove(targetPath); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("remove %s: %w", e.Path, err)
			}
			continue
		}
		if !e.Dirty && e.Diff.New.String() == e.InitialNewStr {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
			return fmt.Errorf("mkdir %s: %w", e.Path, err)
		}
		_ = os.Chmod(targetPath, 0o600)
		if err := os.Remove(targetPath); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("replace %s: %w", e.Path, err)
		}
		f, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return fmt.Errorf("open %s: %w", e.Path, err)
		}
		_, writeErr := e.Diff.New.WriteTo(f)
		closeErr := f.Close()
		if writeErr != nil {
			return fmt.Errorf("write %s: %w", e.Path, writeErr)
		}
		if closeErr != nil {
			return fmt.Errorf("close %s: %w", e.Path, closeErr)
		}
		rawMode := e.RightMode
		if rawMode.Perm() == 0 {
			rawMode = e.LeftMode
		}
		mode := writableExecMode(rawMode)
		if runtime.GOOS != "windows" {
			if err := os.Chmod(targetPath, mode); err != nil {
				return fmt.Errorf("chmod %s: %w", e.Path, err)
			}
		}
	}
	return nil
}

// Confirm writes edits to RightDir, invokes OnApply, and closes the modal.
func (st *State) Confirm() {
	if st == nil || st.resolved {
		return
	}
	if err := st.ApplyToRightDir(); err != nil {
		st.ErrorMsg.Set(err.Error())
		return
	}
	st.resolved = true
	cb := st.OnApply
	st.OnApply = nil
	st.OnCancel = nil
	st.Open.Set(false)
	if cb != nil {
		if err := cb(); err != nil {
			st.ErrorMsg.Set(err.Error())
		}
	}
}

type diffMountKey struct {
	Version int
	Path    string
	Layout  editor.DiffLayout
	Locale  string
}

// View renders the Hunk Picker modal dialog.
func View(st *State) {
	if st == nil {
		return
	}

	ui.Watch(st.Open.Get, func(open, prev bool) {
		if prev && !open {
			st.triggerCancel()
		}
	})

	ui.Dialog(st.Open, func(panel ui.Element) {
		panel.Style(
			s.Width(960),
			s.MaxWidth(1120),
			s.Height(640),
			s.Padding(16),
			s.Gap(10),
			s.Background(s.Palette.Surface),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.BorderStrong),
			s.Radius(10),
		)

		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.Text(st.Title.Get).Style(s.FontSize(16), s.FontWeight(s.Bold))
				ui.Text(st.Subtitle.Get).Style(theme.MutedSmall)
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Button(func() string {
					if st.Layout.Get() == editor.DiffSplit {
						return i18n.T("common_viewSplit")
					}
					return i18n.T("common_viewUnified")
				}).Label("Toggle diff layout").Style(s.Padding(5, 10)).OnClick(func() {
					if st.Layout.Peek() == editor.DiffSplit {
						st.Layout.Set(editor.DiffUnified)
					} else {
						st.Layout.Set(editor.DiffSplit)
					}
				})
				ui.Button(func() string { return i18n.T("common_cancel") }).Style(s.Padding(5, 12)).OnClick(func() {
					st.triggerCancel()
				})
				ui.Button(func() string { return i18n.T("common_apply") }).Style(
					s.Padding(5, 14),
					s.Background(s.Palette.Accent),
					s.TextColor(s.Palette.AccentText),
				).OnClick(func() {
					st.Confirm()
				})
			})
		})

		ui.Dynamic(func() {
			msg := st.ErrorMsg.Get()
			if msg == "" {
				return
			}
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(6, 10),
				s.Background(theme.DangerBannerBG),
				s.BorderWidth(1),
				s.BorderColor(theme.DangerBannerBorder),
				s.Radius(6),
			).Children(func() {
				ui.Text(msg).Style(s.FontSize(12), s.TextColor(theme.DangerBannerText))
			})
		})

		ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.Gap(10)).Children(func() {
			// Left file checklist sidebar.
			ui.Column().Style(
				s.Width(270),
				s.Height(s.Fill),
				s.Overflow(s.Scroll),
				s.Gap(4),
				s.Padding(6),
				s.Background(s.Palette.Background),
				s.BorderWidth(1),
				s.BorderColor(s.Palette.Border),
				s.Radius(6),
			).Children(func() {
				ui.DynamicOn(func() string {
					return fmt.Sprintf("%d:%s", st.Version.Get(), i18n.Current())
				}, func(_ string) {
					files := st.Files.Peek()
					if len(files) == 0 {
						ui.Text(i18n.TPeek("hunkpicker_noFiles")).Style(theme.MutedSmall)
						return
					}
					for _, e := range files {
						entry := e
						ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Padding(3, 4)).Children(func() {
							ui.CheckboxState(entry.Check, "").
								Label("Include " + entry.Path).
								OnChange(func() {
									applyCheckStateToDiff(entry)
								})
							ui.Button(entry.Path).Style(
								s.Grow(1),
								s.Padding(2, 6),
								theme.MonoSmall,
								s.Dynamic(func() s.Attr {
									if st.SelectedPath.Get() == entry.Path {
										return s.Of(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))
									}
									return s.Attr{}
								}),
							).OnClick(func() {
								st.SelectedPath.Set(entry.Path)
							})
							tag := fileBadgeLabel(entry)
							ui.Text(tag).Style(theme.MutedSmall)
						})
					}
				})
			})

			// Right editable diff / metadata panel.
			ui.Column().Style(
				s.Grow(1),
				s.Height(s.Fill),
				s.Gap(6),
				s.Background(s.Palette.Background),
				s.BorderWidth(1),
				s.BorderColor(s.Palette.Border),
				s.Radius(6),
			).Children(func() {
				ui.DynamicOn(func() diffMountKey {
					return diffMountKey{
						Version: st.Version.Get(),
						Path:    st.SelectedPath.Get(),
						Layout:  st.Layout.Get(),
						Locale:  i18n.Current(),
					}
				}, func(k diffMountKey) {
					files := st.Files.Peek()
					if len(files) == 0 {
						ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Padding(16)).Children(func() {
							ui.Text(i18n.TPeek("hunkpicker_noDiff")).Style(theme.Muted)
						})
						return
					}
					var sel *FileEntry
					for _, f := range files {
						if f.Path == k.Path {
							sel = f
							break
						}
					}
					if sel == nil {
						sel = files[0]
					}

					if sel.Kind != FileKindText {
						renderNonTextCard(sel)
						return
					}

					ui.Row().Style(s.Width(s.Fill), s.Padding(6, 10), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(sel.Path).Style(theme.MonoSmall, s.Grow(1))
						ui.Button(i18n.TPeek("hunkpicker_revertLines")).Style(s.Padding(3, 8), s.FontSize(11)).OnClick(func() {
							RevertSelectedLines(sel)
						})
						ui.Button(i18n.TPeek("hunkpicker_revertFile")).Style(s.Padding(3, 8), s.FontSize(11)).OnClick(func() {
							RevertAllHunks(sel)
						})
						ui.Button(i18n.TPeek("hunkpicker_restoreFile")).Style(s.Padding(3, 8), s.FontSize(11)).OnClick(func() {
							RestoreFile(sel)
						})
					})

					sel.Diff.Layout = k.Layout
					editor.DiffView(sel.Diff).Style(s.Grow(1), s.Width(s.Fill))
				})
			})
		})
	})
}

func fileBadgeLabel(e *FileEntry) string {
	switch e.Kind {
	case FileKindSymlink:
		return "sym"
	case FileKindBinary:
		return "bin"
	case FileKindTooLarge:
		return ">1M"
	case FileKindModeOnly:
		return "+x"
	default:
		switch e.Status {
		case "added":
			return "A"
		case "removed":
			return "D"
		default:
			return "M"
		}
	}
}

func renderNonTextCard(e *FileEntry) {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
		ui.Column().Style(theme.CardStyle, s.Width(s.Fill)).Children(func() {
			title := i18n.TPeek("hunkpicker_nonText")
			switch e.Kind {
			case FileKindSymlink:
				title = i18n.TPeek("hunkpicker_symLink")
			case FileKindBinary:
				title = i18n.TPeek("diff_binaryTitle")
			case FileKindModeOnly:
				title = i18n.TPeek("hunkpicker_modePerm")
			case FileKindTooLarge:
				title = i18n.TPeek("diff_largeTitle")
			}
			ui.Text(title).Style(s.FontSize(15), s.FontWeight(s.Bold))
			ui.Text(e.Path).Style(theme.MonoSmall)
			ui.Text(e.Reason).Style(theme.Muted)
			if e.Kind == FileKindSymlink {
				ui.Text(i18n.TfPeek("hunkpicker_symlinkTarget", map[string]any{"left": e.LeftLink, "right": e.RightLink})).Style(theme.MonoSmall)
			}
		})
	})
}
