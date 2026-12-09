package repo

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui/editor"

	"github.com/M1n-74316D65/jj-cliente/internal/bridge"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

// MaxInlineFileBytes caps automatic full-file loading into DiffState / Buffer
// so huge blobs degrade safely to an explicit pre-flight notice card.
const MaxInlineFileBytes = 1 << 20 // 1 MiB

// DiffDisplayKind determines how a changed file is rendered in the DiffView pane.
type DiffDisplayKind uint8

const (
	DiffKindFullText DiffDisplayKind = iota
	DiffKindPatchOnly
	DiffKindBinary
	DiffKindSymlink
	DiffKindModeOnly
	DiffKindTooLarge
	DiffKindEmpty
)

// FileDiff pairs a file's jj diff metadata with its parsed FilePatch and
// pre-flight classified render mode.
type FileDiff struct {
	Meta       jj.DiffFile
	Patch      *editor.FilePatch
	Kind       DiffDisplayKind
	OldText    string
	NewText    string
	OldBytes   int
	NewBytes   int
	SymlinkOld string
	SymlinkNew string
	Reason     string
}

// DisplayPath returns the path label to display for this entry.
func (f FileDiff) DisplayPath() string {
	if f.Meta.Path != "" {
		return f.Meta.Path
	}
	if f.Patch != nil {
		if f.Patch.NewName != "" {
			return f.Patch.NewName
		}
		return f.Patch.OldName
	}
	return ""
}

// RevisionBundle holds full details and pre-flight classified file diffs for
// a single commit.
type RevisionBundle struct {
	Details  jj.CommitDetails
	Files    []FileDiff
	RawPatch string
	IsMerge  bool
}

func loadRevisionUncached(
	ctx context.Context,
	runner jj.Runner,
	ver jj.Version,
	commitID string,
	loadMerge func(ctx context.Context, commitID string) ([]bridge.DiffEntry, error),
) (RevisionBundle, error) {
	detRes, err := runner.Read(ctx, jj.DetailsArgs(commitID, jj.DetailsTemplate(ver))...)
	if err != nil {
		return RevisionBundle{}, err
	}
	details, err := jj.ParseDetails(detRes.Stdout)
	if err != nil {
		return RevisionBundle{}, err
	}

	filesRes, err := runner.Read(ctx, jj.FilesArgs(commitID, jj.FilesTemplate(ver))...)
	if err != nil {
		return RevisionBundle{}, err
	}
	diffFiles, err := jj.ParseDiffFiles(filesRes.Stdout)
	if err != nil {
		return RevisionBundle{}, err
	}
	if details.Conflict {
		if cfRes, cfErr := runner.Read(ctx, jj.FilesArgs(commitID, jj.ConflictedFilesTemplate(ver))...); cfErr == nil {
			if cfFiles, perr := jj.ParseDiffFiles(cfRes.Stdout); perr == nil && len(cfFiles) > 0 {
				seen := make(map[string]struct{}, len(diffFiles))
				for _, df := range diffFiles {
					seen[df.Path] = struct{}{}
				}
				for _, cf := range cfFiles {
					if _, ok := seen[cf.Path]; !ok {
						seen[cf.Path] = struct{}{}
						diffFiles = append(diffFiles, cf)
					}
				}
			}
		}
	}

	diffRes, err := runner.Read(ctx, jj.DiffGitArgs(commitID)...)
	if err != nil {
		return RevisionBundle{}, err
	}
	rawPatch := string(diffRes.Stdout)
	patches, err := editor.ParsePatch(rawPatch)
	if err != nil {
		return RevisionBundle{}, fmt.Errorf("parse diff --git: %w", err)
	}

	isMerge := len(details.Parents) > 1
	var mergeEntries map[string]bridge.DiffEntry
	if isMerge && loadMerge != nil {
		if entries, merr := loadMerge(ctx, commitID); merr == nil && len(entries) > 0 {
			mergeEntries = make(map[string]bridge.DiffEntry, len(entries)*2)
			for _, e := range entries {
				mergeEntries[e.Path] = e
				mergeEntries[filepath.ToSlash(e.Path)] = e
			}
		}
	}
	fileDiffs := assembleFileDiffs(ctx, runner, details, diffFiles, patches, isMerge, mergeEntries)
	return RevisionBundle{
		Details:  details,
		Files:    fileDiffs,
		RawPatch: rawPatch,
		IsMerge:  isMerge,
	}, nil
}

func compareRevisionsUncached(ctx context.Context, runner jj.Runner, fromRev, toRev string) ([]FileDiff, error) {
	res, err := runner.Read(ctx, jj.DiffRangeArgs(fromRev, toRev)...)
	if err != nil {
		return nil, err
	}
	return parsePatchFileDiffs(string(res.Stdout), "parse range diff --git")
}

func parsePatchFileDiffs(rawPatch, errLabel string) ([]FileDiff, error) {
	patches, err := editor.ParsePatch(rawPatch)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", errLabel, err)
	}
	out := make([]FileDiff, 0, len(patches))
	for i := range patches {
		p := patches[i]
		status := patchStatus(p)
		path := p.NewName
		if path == "" {
			path = p.OldName
		}
		meta := jj.DiffFile{
			Path:       path,
			Status:     status,
			SourcePath: p.OldName,
			FileType:   patchFileType(p),
			Executable: p.NewMode == "100755" || p.OldMode == "100755",
		}
		out = append(out, classifyPatchOnly(meta, &p))
	}
	return out, nil
}

func assembleFileDiffs(
	ctx context.Context,
	runner jj.Runner,
	details jj.CommitDetails,
	diffFiles []jj.DiffFile,
	patches []editor.FilePatch,
	isMerge bool,
	mergeEntries map[string]bridge.DiffEntry,
) []FileDiff {
	used := make([]bool, len(patches))
	matchPatch := func(df jj.DiffFile) *editor.FilePatch {
		for i, p := range patches {
			if used[i] {
				continue
			}
			if (p.NewName != "" && p.NewName == df.Path) || (df.Status == "removed" && p.OldName == df.Path) {
				used[i] = true
				cp := p
				return &cp
			}
		}
		for i, p := range patches {
			if used[i] {
				continue
			}
			if df.SourcePath != "" && p.OldName == df.SourcePath {
				used[i] = true
				cp := p
				return &cp
			}
		}
		return nil
	}

	out := make([]FileDiff, 0, len(diffFiles))
	for _, df := range diffFiles {
		p := matchPatch(df)
		fd := classifyDiffFile(ctx, runner, details, df, p, isMerge, mergeEntries)
		out = append(out, fd)
	}
	for i := range patches {
		if used[i] {
			continue
		}
		p := patches[i]
		path := p.NewName
		if path == "" {
			path = p.OldName
		}
		meta := jj.DiffFile{
			Path:       path,
			Status:     patchStatus(p),
			SourcePath: p.OldName,
			FileType:   patchFileType(p),
			Executable: p.NewMode == "100755" || p.OldMode == "100755",
		}
		out = append(out, classifyPatchOnly(meta, &p))
	}
	return out
}

func classifyDiffFile(
	ctx context.Context,
	runner jj.Runner,
	details jj.CommitDetails,
	df jj.DiffFile,
	patch *editor.FilePatch,
	isMerge bool,
	mergeEntries map[string]bridge.DiffEntry,
) FileDiff {
	fd := FileDiff{
		Meta:  df,
		Patch: patch,
	}

	if df.FileType == "symlink" || (patch != nil && (patch.OldMode == "120000" || patch.NewMode == "120000")) {
		fd.Kind = DiffKindSymlink
		fd.SymlinkOld, fd.SymlinkNew = extractSymlinkTargets(patch)
		fd.Reason = "Symbolic link (not dereferenced)"
		return fd
	}

	if patch != nil && patch.Binary {
		fd.Kind = DiffKindBinary
		fd.Reason = "Binary file (patch contains no text hunks)"
		return fd
	}

	if patch != nil && len(patch.Hunks) == 0 && patch.OldMode != "" && patch.NewMode != "" && patch.OldMode != patch.NewMode {
		fd.Kind = DiffKindModeOnly
		fd.Reason = fmt.Sprintf("File mode changed (%s → %s)", patch.OldMode, patch.NewMode)
		return fd
	}

	if isMerge || len(details.Parents) != 1 {
		if len(mergeEntries) > 0 {
			entry, ok := mergeEntries[df.Path]
			if !ok {
				entry, ok = mergeEntries[filepath.ToSlash(df.Path)]
			}
			if ok {
				if df.Status == "renamed" && len(entry.LeftData) == 0 && !entry.IsSymlink && df.SourcePath != "" {
					if srcEntry, hasSrc := mergeEntries[df.SourcePath]; hasSrc {
						entry.LeftData = srcEntry.LeftData
					} else if srcEntry, hasSrc := mergeEntries[filepath.ToSlash(df.SourcePath)]; hasSrc {
						entry.LeftData = srcEntry.LeftData
					}
				}
				if entry.IsSymlink {
					fd.Kind = DiffKindSymlink
					fd.SymlinkOld = entry.LeftLink
					fd.SymlinkNew = entry.RightLink
					fd.Reason = "Symbolic link (not dereferenced)"
					return fd
				}
				return classifyFullBytes(fd, df, patch, entry.LeftData, entry.RightData)
			}
		}
		if df.Conflict && patch == nil {
			if res, err := runner.Read(ctx, jj.FileShowArgs(details.CommitID, df.Path)...); err == nil {
				return classifyFullBytes(fd, df, patch, nil, res.Stdout)
			}
		}
		return classifyPatchOnly(df, patch)
	}

	// Single-parent revision: fetch full old/new contents safely gated on diff.files().status.
	parentID := details.Parents[0]
	var oldBytes, newBytes []byte
	var oldErr, newErr error

	switch df.Status {
	case "added":
		res, err := runner.Read(ctx, jj.FileShowArgs(details.CommitID, df.Path)...)
		newBytes, newErr = res.Stdout, err
	case "removed":
		srcPath := df.SourcePath
		if srcPath == "" {
			srcPath = df.Path
		}
		res, err := runner.Read(ctx, jj.FileShowArgs(parentID, srcPath)...)
		oldBytes, oldErr = res.Stdout, err
	default:
		srcPath := df.SourcePath
		if srcPath == "" {
			srcPath = df.Path
		}
		if res, err := runner.Read(ctx, jj.FileShowArgs(parentID, srcPath)...); err != nil {
			oldErr = err
		} else {
			oldBytes = res.Stdout
		}
		if res, err := runner.Read(ctx, jj.FileShowArgs(details.CommitID, df.Path)...); err != nil {
			newErr = err
		} else {
			newBytes = res.Stdout
		}
	}

	if df.Status == "conflict" && oldErr != nil && newErr == nil {
		return classifyFullBytes(fd, df, patch, nil, newBytes)
	}
	if oldErr != nil || newErr != nil {
		// Fall back safely to patch view if file show cannot retrieve one side.
		return classifyPatchOnly(df, patch)
	}

	return classifyFullBytes(fd, df, patch, oldBytes, newBytes)
}

func classifyFullBytes(fd FileDiff, df jj.DiffFile, patch *editor.FilePatch, oldBytes, newBytes []byte) FileDiff {
	fd.OldBytes = len(oldBytes)
	fd.NewBytes = len(newBytes)

	if len(oldBytes) > MaxInlineFileBytes || len(newBytes) > MaxInlineFileBytes {
		fd.Kind = DiffKindTooLarge
		fd.Reason = fmt.Sprintf("File exceeds 1 MiB inline limit (old %d B, new %d B)", len(oldBytes), len(newBytes))
		return fd
	}

	if isBinaryOrInvalidUTF8(oldBytes) || isBinaryOrInvalidUTF8(newBytes) {
		fd.Kind = DiffKindBinary
		fd.Reason = "Binary or non-UTF-8 content"
		return fd
	}

	fd.OldText = string(oldBytes)
	fd.NewText = string(newBytes)
	if len(oldBytes) == 0 && len(newBytes) == 0 && (patch == nil || len(patch.Hunks) == 0) {
		fd.Kind = DiffKindEmpty
		fd.Reason = "Empty file change"
		return fd
	}
	if fd.Patch == nil {
		srcPath := df.SourcePath
		if srcPath == "" {
			srcPath = df.Path
		}
		p := editor.DiffPatch(srcPath, df.Path, fd.OldText, fd.NewText)
		fd.Patch = &p
	}
	fd.Kind = DiffKindFullText
	return fd
}

func classifyPatchOnly(df jj.DiffFile, patch *editor.FilePatch) FileDiff {
	fd := FileDiff{
		Meta:  df,
		Patch: patch,
	}
	if df.FileType == "symlink" || (patch != nil && (patch.OldMode == "120000" || patch.NewMode == "120000")) {
		fd.Kind = DiffKindSymlink
		fd.SymlinkOld, fd.SymlinkNew = extractSymlinkTargets(patch)
		fd.Reason = "Symbolic link (not dereferenced)"
		return fd
	}
	if patch == nil {
		fd.Kind = DiffKindEmpty
		fd.Reason = "No diff hunks"
		return fd
	}
	if patch.Binary {
		fd.Kind = DiffKindBinary
		fd.Reason = "Binary file"
		return fd
	}
	if len(patch.Hunks) == 0 {
		if patch.OldMode != "" && patch.NewMode != "" && patch.OldMode != patch.NewMode {
			fd.Kind = DiffKindModeOnly
			fd.Reason = fmt.Sprintf("File mode changed (%s → %s)", patch.OldMode, patch.NewMode)
			return fd
		}
		fd.Kind = DiffKindEmpty
		fd.Reason = "Empty file change"
		return fd
	}

	patchText := patch.Format()
	if len(patchText) > MaxInlineFileBytes {
		fd.Kind = DiffKindTooLarge
		fd.NewBytes = len(patchText)
		fd.Reason = fmt.Sprintf("Patch exceeds 1 MiB inline limit (%d B)", len(patchText))
		return fd
	}
	if !utf8.ValidString(patchText) || strings.IndexByte(patchText, 0) >= 0 {
		fd.Kind = DiffKindBinary
		fd.Reason = "Binary or non-UTF-8 patch content"
		return fd
	}
	fd.Kind = DiffKindPatchOnly
	return fd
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

func extractSymlinkTargets(p *editor.FilePatch) (oldTarget, newTarget string) {
	if p == nil {
		return "", ""
	}
	for _, h := range p.Hunks {
		for _, line := range h.Lines {
			if strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---") {
				if oldTarget != "" {
					oldTarget += "\n"
				}
				oldTarget += strings.TrimPrefix(line, "-")
			} else if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
				if newTarget != "" {
					newTarget += "\n"
				}
				newTarget += strings.TrimPrefix(line, "+")
			} else if strings.HasPrefix(line, " ") {
				seg := strings.TrimPrefix(line, " ")
				if oldTarget != "" {
					oldTarget += "\n"
				}
				if newTarget != "" {
					newTarget += "\n"
				}
				oldTarget += seg
				newTarget += seg
			}
		}
	}
	return oldTarget, newTarget
}

func patchStatus(p editor.FilePatch) string {
	switch {
	case p.OldName == "" && p.NewName != "":
		return "added"
	case p.NewName == "" && p.OldName != "":
		return "removed"
	case p.OldName != p.NewName && p.OldName != "" && p.NewName != "":
		return "renamed"
	default:
		return "modified"
	}
}

func patchFileType(p editor.FilePatch) string {
	if p.OldMode == "120000" || p.NewMode == "120000" {
		return "symlink"
	}
	return "file"
}

func estimateBundleBytes(b RevisionBundle) int64 {
	var total int64
	total += int64(len(b.RawPatch))
	total += int64(len(b.Details.Description))
	for _, f := range b.Files {
		total += int64(len(f.OldText) + len(f.NewText) + len(f.SymlinkOld) + len(f.SymlinkNew) + 128)
	}
	return total
}

func estimateFileDiffsBytes(files []FileDiff) int64 {
	var total int64
	for _, f := range files {
		total += int64(len(f.OldText) + len(f.NewText) + 128)
		if f.Patch != nil {
			total += int64(len(f.Patch.Format()))
		}
	}
	return total
}
