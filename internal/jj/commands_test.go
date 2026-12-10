package jj_test

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

func TestCommandBuilders(t *testing.T) {
	t.Run("LogArgs_omits_r_for_empty_and_default", func(t *testing.T) {
		for _, rev := range []string{"", "   ", "default", " default "} {
			got := jj.LogArgs(rev, 500, "TPL")
			want := []string{"log", "-n", "500", "-T", "TPL"}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("LogArgs(%q) = %v, want %v", rev, got, want)
			}
		}
	})

	t.Run("LogArgs_includes_r_for_explicit_revsets", func(t *testing.T) {
		for _, rev := range []string{"none()", "mine()", "::@", "all()"} {
			got := jj.LogArgs(rev, 0, "TPL")
			want := []string{"log", "-r", rev, "-T", "TPL"}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("LogArgs(%q, 0) = %v, want %v", rev, got, want)
			}
		}
	})

	t.Run("Details_Files_Diff_FileShow_and_SyncArgs", func(t *testing.T) {
		if got, want := jj.DetailsArgs("abc123", "DTPL"), []string{"log", "--no-graph", "-r", "abc123", "-T", "DTPL"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("DetailsArgs = %v, want %v", got, want)
		}
		if got, want := jj.FilesArgs("abc123", "FTPL"), []string{"log", "--no-graph", "-r", "abc123", "-T", "FTPL"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("FilesArgs = %v, want %v", got, want)
		}
		if got, want := jj.DiffGitArgs("abc123"), []string{"diff", "--git", "-r", "abc123"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("DiffGitArgs = %v, want %v", got, want)
		}
		if got, want := jj.DiffGitArgs("abc123", "dir/a.txt", "b.txt"), []string{"diff", "--git", "-r", "abc123", "--", jj.FilesetRootFile("dir/a.txt"), jj.FilesetRootFile("b.txt")}; !reflect.DeepEqual(got, want) {
			t.Fatalf("DiffGitArgs(paths) = %v, want %v", got, want)
		}
		if got, want := jj.DiffRangeArgs("aaa", "bbb", "x.go"), []string{"diff", "--git", "--from", "aaa", "--to", "bbb", "--", jj.FilesetRootFile("x.go")}; !reflect.DeepEqual(got, want) {
			t.Fatalf("DiffRangeArgs = %v, want %v", got, want)
		}
		if got, want := jj.FileShowArgs("abc", "-leading-dash.txt"), []string{"file", "show", "-r", "abc", "--", `root-file:"-leading-dash.txt"`}; !reflect.DeepEqual(got, want) {
			t.Fatalf("FileShowArgs = %v, want %v", got, want)
		}
		if got, want := jj.FilesetRootFile(`a"b\c.txt`), `root-file:"a\"b\\c.txt"`; got != want {
			t.Fatalf("FilesetRootFile escape = %q, want %q", got, want)
		}
		if got, want := jj.CurrentOpIDArgs(), []string{"op", "log", "--no-graph", "-n", "1", "-T", "id"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("CurrentOpIDArgs = %v, want %v", got, want)
		}
		if got, want := jj.GitImportArgs(), []string{"git", "import"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("GitImportArgs = %v, want %v", got, want)
		}
		if got, want := jj.SnapshotArgs(), []string{"util", "snapshot"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("SnapshotArgs = %v, want %v", got, want)
		}
	})

	t.Run("M2_mutation_and_inspection_builders", func(t *testing.T) {
		tests := []struct {
			name string
			got  []string
			want []string
		}{
			{
				name: "DescribeStdinArgs",
				got:  jj.DescribeStdinArgs("c1"),
				want: []string{"describe", "-r", "c1", "--stdin"},
			},
			{
				name: "CommitArgs",
				got:  jj.CommitArgs("msg body"),
				want: []string{"commit", "-m", "msg body"},
			},
			{
				name: "NewArgs_merge_noedit",
				got:  jj.NewArgs([]string{"p1", "p2"}, nil, nil, "merge", true),
				want: []string{"new", "-r", "p1", "-r", "p2", "-m", "merge", "--no-edit"},
			},
			{
				name: "NewArgs_after_before",
				got:  jj.NewArgs(nil, []string{"a1"}, []string{"b1"}, "", false),
				want: []string{"new", "-A", "a1", "-B", "b1"},
			},
			{
				name: "EditArgs",
				got:  jj.EditArgs("c2"),
				want: []string{"edit", "-r", "c2"},
			},
			{
				name: "AbandonArgs_repeated",
				got:  jj.AbandonArgs("c1", "c2"),
				want: []string{"abandon", "-r", "c1", "-r", "c2"},
			},
			{
				name: "DuplicateArgs",
				got:  jj.DuplicateArgs([]string{"c1", "c2"}, []string{"o1"}, []string{"a1"}, []string{"b1"}),
				want: []string{"duplicate", "-r", "c1", "-r", "c2", "-o", "o1", "-A", "a1", "-B", "b1"},
			},
			{
				name: "RevertArgs",
				got:  jj.RevertArgs([]string{"c1"}, []string{"o1"}, nil, nil),
				want: []string{"revert", "-r", "c1", "-o", "o1"},
			},
			{
				name: "RestoreArgs",
				got:  jj.RestoreArgs("fromRev", "intoRev", "a.txt", "-dash.txt"),
				want: []string{"restore", "-f", "fromRev", "-t", "intoRev", "--", `root-file:"a.txt"`, `root-file:"-dash.txt"`},
			},
			{
				name: "ParallelizeArgs_repeated",
				got:  jj.ParallelizeArgs("c1", "c2"),
				want: []string{"parallelize", "-r", "c1", "-r", "c2"},
			},
			{
				name: "SimplifyParentsArgs_repeated",
				got:  jj.SimplifyParentsArgs("c1", "c2"),
				want: []string{"simplify-parents", "-r", "c1", "-r", "c2"},
			},
			{
				name: "ConvergeArgs",
				got:  jj.ConvergeArgs("kmqwerty"),
				want: []string{"converge", "-r", "change_id(kmqwerty)", "--no-interactive"},
			},
			{
				name: "SquashArgs_single_parent",
				got:  jj.SquashArgs([]string{"c1"}, "", "combined", false, true),
				want: []string{"squash", "-r", "c1", "-m", "combined", "-k"},
			},
			{
				name: "SquashArgs_multi_into_useDestMsg",
				got:  jj.SquashArgs([]string{"c1", "c2"}, "dest", "ignored", true, false),
				want: []string{"squash", "-f", "c1", "-f", "c2", "-t", "dest", "-u"},
			},
			{
				name: "RebaseArgs",
				got:  jj.RebaseArgs(jj.RebaseSource, []string{"c1", "c2"}, nil, []string{"a1"}, nil, true),
				want: []string{"rebase", "-s", "c1", "-s", "c2", "-A", "a1", "--skip-emptied"},
			},
			{
				name: "UndoArgs",
				got:  jj.UndoArgs(),
				want: []string{"undo"},
			},
			{
				name: "RedoArgs",
				got:  jj.RedoArgs(),
				want: []string{"redo"},
			},
			{
				name: "WorkspaceUpdateStaleArgs",
				got:  jj.WorkspaceUpdateStaleArgs(),
				want: []string{"workspace", "update-stale"},
			},
			{
				name: "InterdiffArgs",
				got:  jj.InterdiffArgs("c1", "c2"),
				want: []string{"interdiff", "--git", "--from", "c1", "--to", "c2"},
			},
			{
				name: "BookmarkListArgs",
				got:  jj.BookmarkListArgs("BTPL"),
				want: []string{"bookmark", "list", "--all-remotes", "-T", "BTPL"},
			},
			{
				name: "BookmarkCreateArgs",
				got:  jj.BookmarkCreateArgs("c1", "feat", "-dash"),
				want: []string{"bookmark", "create", "-r", "c1", "--", "feat", "-dash"},
			},
			{
				name: "BookmarkSetArgs",
				got:  jj.BookmarkSetArgs("c1", "main"),
				want: []string{"bookmark", "set", "-r", "c1", "--", "main"},
			},
			{
				name: "BookmarkMoveArgs",
				got:  jj.BookmarkMoveArgs("c1", "c2", "main"),
				want: []string{"bookmark", "move", "-f", "c1", "-t", "c2", "--", "main"},
			},
			{
				name: "BookmarkRenameArgs",
				got:  jj.BookmarkRenameArgs("old", "new", true),
				want: []string{"bookmark", "rename", "--overwrite-existing", "--", "old", "new"},
			},
			{
				name: "BookmarkDeleteArgs",
				got:  jj.BookmarkDeleteArgs("b1", "b2"),
				want: []string{"bookmark", "delete", "--", "b1", "b2"},
			},
			{
				name: "BookmarkForgetArgs",
				got:  jj.BookmarkForgetArgs(true, "b1"),
				want: []string{"bookmark", "forget", "--include-remotes", "--", "b1"},
			},
			{
				name: "BookmarkTrackArgs",
				got:  jj.BookmarkTrackArgs("main@origin"),
				want: []string{"bookmark", "track", "--", "main@origin"},
			},
			{
				name: "BookmarkUntrackArgs",
				got:  jj.BookmarkUntrackArgs("main@origin"),
				want: []string{"bookmark", "untrack", "--", "main@origin"},
			},
			{
				name: "SplitArgs",
				got:  jj.SplitArgs("c1", "part one", true),
				want: []string{"split", "-r", "c1", "--tool", "jj-cliente", "-m", "part one", "-p"},
			},
			{
				name: "SplitArgs_no_msg",
				got:  jj.SplitArgs("c1", "", false),
				want: []string{"split", "-r", "c1", "--tool", "jj-cliente"},
			},
			{
				name: "SquashInteractiveArgs",
				got:  jj.SquashInteractiveArgs([]string{"c1"}, "", "", true, false),
				want: []string{"squash", "-r", "c1", "-u", "--tool", "jj-cliente"},
			},
			{
				name: "RestoreInteractiveArgs_changesIn",
				got:  jj.RestoreInteractiveArgs("", "", "c1"),
				want: []string{"restore", "-c", "c1", "--tool", "jj-cliente"},
			},
			{
				name: "RestoreInteractiveArgs_fromInto",
				got:  jj.RestoreInteractiveArgs("src", "dst", ""),
				want: []string{"restore", "-f", "src", "-t", "dst", "--tool", "jj-cliente"},
			},
			{
				name: "DiffEditArgs",
				got:  jj.DiffEditArgs("c1"),
				want: []string{"diffedit", "-r", "c1", "--tool", "jj-cliente"},
			},
			{
				name: "ResolveArgs_2way_tool",
				got:  jj.ResolveArgs("c1", "jj-cliente", "dir/a b.txt"),
				want: []string{"resolve", "-r", "c1", "--tool", "jj-cliente", "--", `root-file:"dir/a b.txt"`},
			},
			{
				name: "ResolveArgs_3way_editor",
				got:  jj.ResolveArgs("c1", ":editor", "conflict.txt"),
				want: []string{"resolve", "-r", "c1", "--tool", ":editor", "--", `root-file:"conflict.txt"`},
			},
			{
				name: "ResolveArgs_empty_rev",
				got:  jj.ResolveArgs("", ":editor", "c.txt"),
				want: []string{"resolve", "--tool", ":editor", "--", `root-file:"c.txt"`},
			},
			{
				name: "GitRemoteListArgs",
				got:  jj.GitRemoteListArgs(),
				want: []string{"git", "remote", "list"},
			},
			{
				name: "GitFetchArgs_single_remote_and_branches",
				got:  jj.GitFetchArgs("origin", false, true, []string{"main", "feat/*"}, []string{"v1.*"}),
				want: []string{"git", "fetch", "--remote", "origin", "--tracked", "-b", "main", "-b", "feat/*", "-t", "v1.*"},
			},
			{
				name: "GitFetchArgs_all_remotes_overrides_remote",
				got:  jj.GitFetchArgs("origin", true, false, nil, nil),
				want: []string{"git", "fetch", "--all-remotes"},
			},
			{
				name: "GitPushArgs_full",
				got: jj.GitPushArgs(jj.GitPushOpts{
					Remote:                "upstream",
					Bookmarks:             []string{"main"},
					Tags:                  []string{"v1.0"},
					Revisions:             []string{"@"},
					Changes:               []string{"@-"},
					Named:                 []string{"wip=@"},
					PushOptions:           []string{"ci.skip"},
					All:                   true,
					Tracked:               true,
					Deleted:               true,
					AllowEmptyDescription: true,
					AllowPrivate:          true,
					AllowConflicts:        true,
					DryRun:                true,
				}),
				want: []string{
					"git", "push",
					"--remote", "upstream",
					"--bookmark", "main",
					"--tag", "v1.0",
					"--all",
					"--tracked",
					"--deleted",
					"--allow-empty-description",
					"--allow-private",
					"--allow-conflicts",
					"-r", "@",
					"-c", "@-",
					"--named", "wip=@",
					"-o", "ci.skip",
					"--dry-run",
				},
			},
			{
				name: "OpLogArgs",
				got:  jj.OpLogArgs(50, jj.OpLogTemplate(jj.Version{})),
				want: []string{"op", "log", "--no-graph", "-n", "50", "-T", jj.OpLogTemplate(jj.Version{})},
			},
			{
				name: "OpShowArgs_with_patch",
				got:  jj.OpShowArgs("op123", true),
				want: []string{"op", "show", "--no-graph", "-p", "op123"},
			},
			{
				name: "OpDiffArgs_with_patch",
				got:  jj.OpDiffArgs("op1", "op2", true),
				want: []string{"op", "diff", "--no-graph", "-p", "--from", "op1", "--to", "op2"},
			},
			{
				name: "OpRestoreArgs",
				got:  jj.OpRestoreArgs("op1"),
				want: []string{"op", "restore", "op1"},
			},
			{
				name: "OpRevertArgs",
				got:  jj.OpRevertArgs("op2"),
				want: []string{"op", "revert", "op2"},
			},
			{
				name: "EvologArgs",
				got:  jj.EvologArgs("abc123", 100, jj.EvologTemplate(jj.Version{})),
				want: []string{"evolog", "--no-graph", "-r", "abc123", "-n", "100", "-T", jj.EvologTemplate(jj.Version{})},
			},
			{
				name: "GitCloneArgs_colocate",
				got:  jj.GitCloneArgs("https://example.com/repo.git", "/tmp/dest", true),
				want: []string{"git", "clone", "--colocate", "--", "https://example.com/repo.git", "/tmp/dest"},
			},
			{
				name: "GitCloneArgs_no_colocate_default_dest",
				got:  jj.GitCloneArgs("/tmp/bare.git", "", false),
				want: []string{"git", "clone", "--no-colocate", "--", "/tmp/bare.git"},
			},
			{
				name: "GitInitArgs_colocate",
				got:  jj.GitInitArgs("/tmp/existing-git", true),
				want: []string{"git", "init", "--colocate", "--", "/tmp/existing-git"},
			},
			{
				name: "GitInitArgs_no_colocate",
				got:  jj.GitInitArgs("/tmp/plain", false),
				want: []string{"git", "init", "--no-colocate", "--", "/tmp/plain"},
			},
			{
				name: "FileAnnotateArgs_plain_relative_path",
				got:  jj.FileAnnotateArgs("abc123", filepath.Join("sub", "hello.txt"), jj.AnnotateTemplate(jj.Version{})),
				want: []string{"file", "annotate", "-r", "abc123", "-T", jj.AnnotateTemplate(jj.Version{}), "--", "sub/hello.txt"},
			},
			{
				name: "FileAnnotateArgs_leading_dash_safe_after_doubledash",
				got:  jj.FileAnnotateArgs("@", "-dash.txt", "tpl"),
				want: []string{"file", "annotate", "-r", "@", "-T", "tpl", "--", "-dash.txt"},
			},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				if !reflect.DeepEqual(tc.got, tc.want) {
					t.Fatalf("%s = %#v, want %#v", tc.name, tc.got, tc.want)
				}
				for _, arg := range tc.got {
					if arg == "--allow-new" {
						t.Fatalf("%s emitted deprecated --allow-new flag: %#v", tc.name, tc.got)
					}
				}
			})
		}
	})
}
