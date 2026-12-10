package jj

import (
	"path/filepath"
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

// DescribeStdinArgs builds `jj describe -r <commitID> --stdin` arguments.
func DescribeStdinArgs(commitID string) []string {
	return []string{"describe", "-r", commitID, "--stdin"}
}

// CommitArgs builds `jj commit -m <msg>` arguments.
func CommitArgs(msg string) []string {
	return []string{"commit", "-m", msg}
}

// NewArgs builds `jj new` arguments with optional parents (-r), after (-A),
// before (-B), message (-m), and --no-edit.
func NewArgs(parents, after, before []string, msg string, noEdit bool) []string {
	args := []string{"new"}
	for _, p := range parents {
		args = append(args, "-r", p)
	}
	for _, a := range after {
		args = append(args, "-A", a)
	}
	for _, b := range before {
		args = append(args, "-B", b)
	}
	if msg != "" {
		args = append(args, "-m", msg)
	}
	if noEdit {
		args = append(args, "--no-edit")
	}
	return args
}

// EditArgs builds `jj edit -r <commitID>` arguments.
func EditArgs(commitID string) []string {
	return []string{"edit", "-r", commitID}
}

// AbandonArgs builds `jj abandon` with repeated `-r <id>` arguments.
func AbandonArgs(commitIDs ...string) []string {
	args := []string{"abandon"}
	for _, id := range commitIDs {
		args = append(args, "-r", id)
	}
	return args
}

// DuplicateArgs builds `jj duplicate` with repeated `-r`, `-o`, `-A`, and `-B`.
func DuplicateArgs(ids, onto, after, before []string) []string {
	args := []string{"duplicate"}
	for _, id := range ids {
		args = append(args, "-r", id)
	}
	for _, o := range onto {
		args = append(args, "-o", o)
	}
	for _, a := range after {
		args = append(args, "-A", a)
	}
	for _, b := range before {
		args = append(args, "-B", b)
	}
	return args
}

// RevertArgs builds `jj revert` with repeated `-r` and `-o`/`-A`/`-B`.
func RevertArgs(ids, onto, after, before []string) []string {
	args := []string{"revert"}
	for _, id := range ids {
		args = append(args, "-r", id)
	}
	for _, o := range onto {
		args = append(args, "-o", o)
	}
	for _, a := range after {
		args = append(args, "-A", a)
	}
	for _, b := range before {
		args = append(args, "-B", b)
	}
	return args
}

// RestoreArgs builds `jj restore [-f <from>] [-t <into>] [-- root-file:"..."]`.
func RestoreArgs(from, into string, paths ...string) []string {
	args := []string{"restore"}
	if from != "" {
		args = append(args, "-f", from)
	}
	if into != "" {
		args = append(args, "-t", into)
	}
	if len(paths) > 0 {
		args = append(args, "--")
		for _, p := range paths {
			args = append(args, FilesetRootFile(p))
		}
	}
	return args
}

// ParallelizeArgs builds `jj parallelize` with repeated `-r <id>`.
func ParallelizeArgs(ids ...string) []string {
	args := []string{"parallelize"}
	for _, id := range ids {
		args = append(args, "-r", id)
	}
	return args
}

// SimplifyParentsArgs builds `jj simplify-parents` with repeated `-r <id>`.
func SimplifyParentsArgs(ids ...string) []string {
	args := []string{"simplify-parents"}
	for _, id := range ids {
		args = append(args, "-r", id)
	}
	return args
}

// ConvergeArgs builds `jj converge -r change_id(<id>) --no-interactive`.
func ConvergeArgs(changeID string) []string {
	return []string{"converge", "-r", "change_id(" + changeID + ")", "--no-interactive"}
}

// SquashArgs builds `jj squash` arguments. When len(from)==1 and into=="" it
// uses `-r <from[0]>` (squash into parent); otherwise repeated `-f` and `-t`.
func SquashArgs(from []string, into, msg string, useDestMsg, keepEmptied bool) []string {
	args := []string{"squash"}
	if len(from) == 1 && into == "" {
		args = append(args, "-r", from[0])
	} else {
		for _, f := range from {
			args = append(args, "-f", f)
		}
		if into != "" {
			args = append(args, "-t", into)
		}
	}
	if useDestMsg {
		args = append(args, "-u")
	} else if msg != "" {
		args = append(args, "-m", msg)
	}
	if keepEmptied {
		args = append(args, "-k")
	}
	return args
}

// SplitArgs builds `jj split -r <commitID> --tool jj-cliente [-m <msg>] [-p]`.
func SplitArgs(commitID, msg string, parallel bool) []string {
	args := []string{"split", "-r", commitID, "--tool", "jj-cliente"}
	if msg != "" {
		args = append(args, "-m", msg)
	}
	if parallel {
		args = append(args, "-p")
	}
	return args
}

// SquashInteractiveArgs builds `jj squash` with `--tool jj-cliente`.
func SquashInteractiveArgs(from []string, into, msg string, useDestMsg, keepEmptied bool) []string {
	args := SquashArgs(from, into, msg, useDestMsg, keepEmptied)
	return append(args, "--tool", "jj-cliente")
}

// RestoreInteractiveArgs builds `jj restore ... --tool jj-cliente`.
func RestoreInteractiveArgs(from, into, changesIn string) []string {
	args := []string{"restore"}
	if changesIn != "" {
		args = append(args, "-c", changesIn)
	} else {
		if from != "" {
			args = append(args, "-f", from)
		}
		if into != "" {
			args = append(args, "-t", into)
		}
	}
	return append(args, "--tool", "jj-cliente")
}

// DiffEditArgs builds `jj diffedit -r <commitID> --tool jj-cliente`.
func DiffEditArgs(commitID string) []string {
	return []string{"diffedit", "-r", commitID, "--tool", "jj-cliente"}
}

// ResolveArgs builds `jj resolve [-r <rev>] [--tool <tool>] [-- root-file:"<path>"]`.
func ResolveArgs(rev, tool, path string) []string {
	args := []string{"resolve"}
	if rev != "" {
		args = append(args, "-r", rev)
	}
	if tool != "" {
		args = append(args, "--tool", tool)
	}
	if path != "" {
		args = append(args, "--", FilesetRootFile(path))
	}
	return args
}

// RebaseMode selects how source revisions are matched in `jj rebase`.
type RebaseMode string

const (
	RebaseRevision RebaseMode = "-r"
	RebaseSource   RebaseMode = "-s"
	RebaseBranch   RebaseMode = "-b"
)

// RebaseArgs builds `jj rebase` with repeated source flags (`-r`/`-s`/`-b`)
// and repeated destination flags (`-o`/`-A`/`-B`).
func RebaseArgs(mode RebaseMode, ids, onto, after, before []string, skipEmptied bool) []string {
	if mode == "" {
		mode = RebaseRevision
	}
	args := []string{"rebase"}
	for _, id := range ids {
		args = append(args, string(mode), id)
	}
	for _, o := range onto {
		args = append(args, "-o", o)
	}
	for _, a := range after {
		args = append(args, "-A", a)
	}
	for _, b := range before {
		args = append(args, "-B", b)
	}
	if skipEmptied {
		args = append(args, "--skip-emptied")
	}
	return args
}

// UndoArgs builds `jj undo`.
func UndoArgs() []string {
	return []string{"undo"}
}

// RedoArgs builds `jj redo`.
func RedoArgs() []string {
	return []string{"redo"}
}

// WorkspaceUpdateStaleArgs builds `jj workspace update-stale`.
func WorkspaceUpdateStaleArgs() []string {
	return []string{"workspace", "update-stale"}
}

// InterdiffArgs builds `jj interdiff --git --from <from> --to <to>`.
func InterdiffArgs(fromRev, toRev string) []string {
	return []string{"interdiff", "--git", "--from", fromRev, "--to", toRev}
}

// BookmarkListArgs builds `jj bookmark list --all-remotes [-T <template>]`.
func BookmarkListArgs(template string) []string {
	args := []string{"bookmark", "list", "--all-remotes"}
	if template != "" {
		args = append(args, "-T", template)
	}
	return args
}

// BookmarkCreateArgs builds `jj bookmark create -r <rev> -- <names...>`.
func BookmarkCreateArgs(rev string, names ...string) []string {
	args := []string{"bookmark", "create"}
	if rev != "" {
		args = append(args, "-r", rev)
	}
	args = append(args, "--")
	return append(args, names...)
}

// BookmarkSetArgs builds `jj bookmark set -r <rev> -- <names...>`.
func BookmarkSetArgs(rev string, names ...string) []string {
	args := []string{"bookmark", "set"}
	if rev != "" {
		args = append(args, "-r", rev)
	}
	args = append(args, "--")
	return append(args, names...)
}

// BookmarkMoveArgs builds `jj bookmark move [-f <fromRev>] -t <toRev> [-- <names...>]`.
func BookmarkMoveArgs(fromRev, toRev string, names ...string) []string {
	args := []string{"bookmark", "move"}
	if fromRev != "" {
		args = append(args, "-f", fromRev)
	}
	if toRev != "" {
		args = append(args, "-t", toRev)
	}
	if len(names) > 0 {
		args = append(args, "--")
		args = append(args, names...)
	}
	return args
}

// BookmarkRenameArgs builds `jj bookmark rename [--overwrite-existing] -- <old> <new>`.
func BookmarkRenameArgs(oldName, newName string, overwrite bool) []string {
	args := []string{"bookmark", "rename"}
	if overwrite {
		args = append(args, "--overwrite-existing")
	}
	return append(args, "--", oldName, newName)
}

// BookmarkDeleteArgs builds `jj bookmark delete -- <names...>`.
func BookmarkDeleteArgs(names ...string) []string {
	return append([]string{"bookmark", "delete", "--"}, names...)
}

// BookmarkForgetArgs builds `jj bookmark forget [--include-remotes] -- <names...>`.
func BookmarkForgetArgs(includeRemotes bool, names ...string) []string {
	args := []string{"bookmark", "forget"}
	if includeRemotes {
		args = append(args, "--include-remotes")
	}
	args = append(args, "--")
	return append(args, names...)
}

// BookmarkTrackArgs builds `jj bookmark track -- <targets...>`.
func BookmarkTrackArgs(targets ...string) []string {
	return append([]string{"bookmark", "track", "--"}, targets...)
}

// BookmarkUntrackArgs builds `jj bookmark untrack -- <targets...>`.
func BookmarkUntrackArgs(targets ...string) []string {
	return append([]string{"bookmark", "untrack", "--"}, targets...)
}

// GitRemoteListArgs builds `jj git remote list`.
func GitRemoteListArgs() []string {
	return []string{"git", "remote", "list"}
}

// GitFetchArgs builds `jj git fetch [--all-remotes | --remote <remote>] [--tracked] [-b <branch>...] [-t <tag>...]`.
func GitFetchArgs(remote string, allRemotes, tracked bool, branches, tags []string) []string {
	args := []string{"git", "fetch"}
	if allRemotes {
		args = append(args, "--all-remotes")
	} else if r := strings.TrimSpace(remote); r != "" {
		args = append(args, "--remote", r)
	}
	if tracked {
		args = append(args, "--tracked")
	}
	for _, b := range branches {
		if b = strings.TrimSpace(b); b != "" {
			args = append(args, "-b", b)
		}
	}
	for _, t := range tags {
		if t = strings.TrimSpace(t); t != "" {
			args = append(args, "-t", t)
		}
	}
	return args
}

// GitPushOpts configures `jj git push`. Note jj 0.48+ auto-tracks new `-b`/`--all`
// bookmarks without `--allow-new`.
type GitPushOpts struct {
	Remote                string
	Bookmarks             []string
	Tags                  []string
	Revisions             []string
	Changes               []string
	Named                 []string
	PushOptions           []string
	All                   bool
	Tracked               bool
	Deleted               bool
	AllowEmptyDescription bool
	AllowPrivate          bool
	AllowConflicts        bool
	DryRun                bool
}

// GitPushArgs builds `jj git push` from opts without emitting unsupported `--allow-new`.
func GitPushArgs(opts GitPushOpts) []string {
	args := []string{"git", "push"}
	if r := strings.TrimSpace(opts.Remote); r != "" {
		args = append(args, "--remote", r)
	}
	for _, b := range opts.Bookmarks {
		if b = strings.TrimSpace(b); b != "" {
			args = append(args, "--bookmark", b)
		}
	}
	for _, t := range opts.Tags {
		if t = strings.TrimSpace(t); t != "" {
			args = append(args, "--tag", t)
		}
	}
	if opts.All {
		args = append(args, "--all")
	}
	if opts.Tracked {
		args = append(args, "--tracked")
	}
	if opts.Deleted {
		args = append(args, "--deleted")
	}
	if opts.AllowEmptyDescription {
		args = append(args, "--allow-empty-description")
	}
	if opts.AllowPrivate {
		args = append(args, "--allow-private")
	}
	if opts.AllowConflicts {
		args = append(args, "--allow-conflicts")
	}
	for _, rev := range opts.Revisions {
		if rev = strings.TrimSpace(rev); rev != "" {
			args = append(args, "-r", rev)
		}
	}
	for _, ch := range opts.Changes {
		if ch = strings.TrimSpace(ch); ch != "" {
			args = append(args, "-c", ch)
		}
	}
	for _, n := range opts.Named {
		if n = strings.TrimSpace(n); n != "" {
			args = append(args, "--named", n)
		}
	}
	for _, opt := range opts.PushOptions {
		if opt = strings.TrimSpace(opt); opt != "" {
			args = append(args, "-o", opt)
		}
	}
	if opts.DryRun {
		args = append(args, "--dry-run")
	}
	return args
}

// OpLogArgs builds read-only `jj op log --no-graph [-n <limit>] [-T <template>]` arguments.
func OpLogArgs(limit int, template string) []string {
	args := []string{"op", "log", "--no-graph"}
	if limit > 0 {
		args = append(args, "-n", strconv.Itoa(limit))
	}
	if template != "" {
		args = append(args, "-T", template)
	}
	return args
}

// OpShowArgs builds read-only `jj op show --no-graph [-p] [<opID>]` arguments.
func OpShowArgs(opID string, patch bool) []string {
	args := []string{"op", "show", "--no-graph"}
	if patch {
		args = append(args, "-p")
	}
	if id := strings.TrimSpace(opID); id != "" {
		args = append(args, id)
	}
	return args
}

// OpDiffArgs builds read-only `jj op diff --no-graph [-p] [--from <fromOp>] [--to <toOp>]` arguments.
func OpDiffArgs(fromOp, toOp string, patch bool) []string {
	args := []string{"op", "diff", "--no-graph"}
	if patch {
		args = append(args, "-p")
	}
	if f := strings.TrimSpace(fromOp); f != "" {
		args = append(args, "--from", f)
	}
	if t := strings.TrimSpace(toOp); t != "" {
		args = append(args, "--to", t)
	}
	return args
}

// OpRestoreArgs builds `jj op restore <opID>` arguments.
func OpRestoreArgs(opID string) []string {
	return []string{"op", "restore", strings.TrimSpace(opID)}
}

// OpRevertArgs builds `jj op revert <opID>` arguments.
func OpRevertArgs(opID string) []string {
	return []string{"op", "revert", strings.TrimSpace(opID)}
}

// EvologArgs builds read-only `jj evolog --no-graph [-r <rev>] [-n <limit>] [-T <template>]` arguments.
func EvologArgs(rev string, limit int, template string) []string {
	args := []string{"evolog", "--no-graph"}
	if r := strings.TrimSpace(rev); r != "" {
		args = append(args, "-r", r)
	}
	if limit > 0 {
		args = append(args, "-n", strconv.Itoa(limit))
	}
	if template != "" {
		args = append(args, "-T", template)
	}
	return args
}

// GitCloneArgs builds `jj git clone (--colocate | --no-colocate) -- <url> [<dest>]` arguments.
func GitCloneArgs(url, dest string, colocate bool) []string {
	args := []string{"git", "clone"}
	if colocate {
		args = append(args, "--colocate")
	} else {
		args = append(args, "--no-colocate")
	}
	args = append(args, "--", strings.TrimSpace(url))
	if d := strings.TrimSpace(dest); d != "" {
		args = append(args, d)
	}
	return args
}

// GitInitArgs builds `jj git init (--colocate | --no-colocate) [-- <dest>]` arguments.
func GitInitArgs(dest string, colocate bool) []string {
	args := []string{"git", "init"}
	if colocate {
		args = append(args, "--colocate")
	} else {
		args = append(args, "--no-colocate")
	}
	if d := strings.TrimSpace(dest); d != "" {
		args = append(args, "--", d)
	}
	return args
}

// FileAnnotateArgs builds read-only `jj file annotate [-r <rev>] [-T <template>] -- <path>` arguments.
// Path is passed as a plain repo-relative slash path (never FilesetRootFile), resolved against Repo CWD.
func FileAnnotateArgs(rev, path, template string) []string {
	args := []string{"file", "annotate"}
	if r := strings.TrimSpace(rev); r != "" {
		args = append(args, "-r", r)
	}
	if template != "" {
		args = append(args, "-T", template)
	}
	args = append(args, "--", filepath.ToSlash(path))
	return args
}
