package jj

import (
	"strconv"
	"strings"
)

// LogArgs builds read-only graphed `jj log` arguments for Stream/Read.
// Empty revsets and the literal "default" omit -r because `jj log -r default`
// fails when no "default" symbol exists.
func LogArgs(revset string, limit int, template string) []string {
	args := []string{"log"}
	trimmed := strings.TrimSpace(revset)
	if trimmed != "" && trimmed != "default" {
		args = append(args, "-r", trimmed)
	}
	if limit > 0 {
		args = append(args, "-n", strconv.Itoa(limit))
	}
	if template != "" {
		args = append(args, "-T", template)
	}
	return args
}

// DetailsArgs builds read-only `jj log --no-graph` arguments to inspect a single
// revision using DetailsTemplate.
func DetailsArgs(commitID, template string) []string {
	args := []string{"log", "--no-graph", "-r", commitID}
	if template != "" {
		args = append(args, "-T", template)
	}
	return args
}

// FilesArgs builds read-only `jj log --no-graph` arguments to list per-file diff
// metadata for commitID using FilesTemplate.
func FilesArgs(commitID, template string) []string {
	args := []string{"log", "--no-graph", "-r", commitID}
	if template != "" {
		args = append(args, "-T", template)
	}
	return args
}

// FilesetRootFile formats a repo-relative path as a jj fileset expression
// (`root-file:"..."`) so paths with colons, leading dashes, spaces, or quotes
// are unambiguously anchored to the repository root regardless of CWD.
func FilesetRootFile(path string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return `root-file:"` + replacer.Replace(path) + `"`
}

// DiffGitArgs builds `jj diff --git -r <commitID>` arguments, optionally scoped to paths.
func DiffGitArgs(commitID string, paths ...string) []string {
	args := []string{"diff", "--git", "-r", commitID}
	if len(paths) > 0 {
		args = append(args, "--")
		for _, p := range paths {
			args = append(args, FilesetRootFile(p))
		}
	}
	return args
}

// DiffRangeArgs builds `jj diff --git --from <fromRev> --to <toRev>` arguments,
// optionally scoped to paths.
func DiffRangeArgs(fromRev, toRev string, paths ...string) []string {
	args := []string{"diff", "--git", "--from", fromRev, "--to", toRev}
	if len(paths) > 0 {
		args = append(args, "--")
		for _, p := range paths {
			args = append(args, FilesetRootFile(p))
		}
	}
	return args
}

// FileShowArgs builds `jj file show -r <rev> -- root-file:"<path>"` arguments.
func FileShowArgs(rev, path string) []string {
	return []string{"file", "show", "-r", rev, "--", FilesetRootFile(path)}
}

// CurrentOpIDArgs builds `jj op log --no-graph -n 1 -T id` arguments.
func CurrentOpIDArgs() []string {
	return []string{"op", "log", "--no-graph", "-n", "1", "-T", "id"}
}

// GitImportArgs builds `jj git import` arguments.
func GitImportArgs() []string {
	return []string{"git", "import"}
}

// SnapshotArgs builds `jj util snapshot` arguments.
func SnapshotArgs() []string {
	return []string{"util", "snapshot"}
}
