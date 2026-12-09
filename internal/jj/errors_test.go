package jj_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

func TestClassifyError(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		code     int
		stderr   string
		wantKind jj.ErrorKind
	}{
		{
			name:     "stale_working_copy_bare",
			args:     []string{"status"},
			code:     1,
			stderr:   "The working copy is stale",
			wantKind: jj.ErrStaleWorkingCopy,
		},
		{
			name:     "stale_working_copy_full",
			args:     []string{"log"},
			code:     1,
			stderr:   "Error: The working copy is stale (not updated since operation abc123)\nHint: Run `jj workspace update-stale` to update it.",
			wantKind: jj.ErrStaleWorkingCopy,
		},
		{
			name:     "immutable_commit",
			args:     []string{"abandon", "dc32ac0f6e26"},
			code:     1,
			stderr:   "Error: Commit dc32ac0f6e26 is immutable\nHint: Immutable commits are used to protect shared history.",
			wantKind: jj.ErrImmutable,
		},
		{
			name:     "immutable_root_commit",
			args:     []string{"abandon", "root()"},
			code:     1,
			stderr:   "Error: The root commit 000000000000 is immutable",
			wantKind: jj.ErrImmutable,
		},
		{
			name:     "revset_revision_does_not_exist",
			args:     []string{"log", "-r", "nosuch"},
			code:     1,
			stderr:   "Error: Revision `nosuch` doesn't exist",
			wantKind: jj.ErrRevset,
		},
		{
			name:     "revset_resolved_to_no_revisions",
			args:     []string{"edit", "none()"},
			code:     1,
			stderr:   "Error: Revset `none()` didn't resolve to any revisions",
			wantKind: jj.ErrRevset,
		},
		{
			name:     "revset_parse_syntax_error",
			args:     []string{"log", "-r", "((("},
			code:     1,
			stderr:   "Error: Failed to parse revset: Syntax error\nCaused by:  --> 1:4\n  |\n1 | (((\n  |    ^---\n",
			wantKind: jj.ErrRevset,
		},
		{
			name:     "revset_resolved_to_more_than_one",
			args:     []string{"edit", "all()"},
			code:     1,
			stderr:   "Error: Revset `all()` resolved to more than one revision\nHint: The revset `all()` resolved to these revisions:",
			wantKind: jj.ErrRevset,
		},
		{
			name:     "divergent_change_id",
			args:     []string{"log", "-r", "qmqxpmozzkzv"},
			code:     1,
			stderr:   "Concurrent modification detected, resolving automatically.\nError: Change ID `qmqxpmozzkzv` is divergent\nHint: Use change offset to select single revision: qmqxpmozzkzv/0, qmqxpmozzkzv/1",
			wantKind: jj.ErrDivergent,
		},
		{
			name:     "empty_description_push",
			args:     []string{"git", "push", "--bookmark", "main"},
			code:     1,
			stderr:   "Error: Won't push commit dc32ac0f6e26 since it has no description\nHint: Rejected commit: tzsokrxm dc32ac0f main | (no description set)",
			wantKind: jj.ErrEmptyDescriptionPush,
		},
		{
			name:     "empty_author_push_is_not_empty_description",
			args:     []string{"git", "push", "--bookmark", "main"},
			code:     1,
			stderr:   "Error: Won't push commit 5d837099b3fd since it has no author and/or committer set",
			wantKind: jj.ErrUnknown,
		},
		{
			name:     "partial_resolve_cancel",
			args:     []string{"resolve"},
			code:     1,
			stderr:   "Stopped due to error after resolving 1 conflicts",
			wantKind: jj.ErrPartialResolveCancel,
		},
		{
			name:     "unchanged_resolve_output",
			args:     []string{"resolve", "--tool", ":editor"},
			code:     1,
			stderr:   "Error: The output file is either unchanged or empty after the editor quit",
			wantKind: jj.ErrUnchangedResolveOutput,
		},
		{
			name:     "auth_required_git_terminal_prompt",
			args:     []string{"git", "fetch"},
			code:     1,
			stderr:   "Error: could not read Username for 'https://github.com': terminal prompts disabled",
			wantKind: jj.ErrAuthRequired,
		},
		{
			name:     "auth_required_ssh_publickey",
			args:     []string{"git", "push"},
			code:     1,
			stderr:   "git@github.com: Permission denied (publickey).\nfatal: Could not read from remote repository.",
			wantKind: jj.ErrAuthRequired,
		},
		{
			name:     "auth_required_authentication_failed",
			args:     []string{"git", "fetch"},
			code:     1,
			stderr:   "Error: Authentication failed for 'https://example.com/repo.git/'",
			wantKind: jj.ErrAuthRequired,
		},
		{
			name:     "unknown_error",
			args:     []string{"status"},
			code:     2,
			stderr:   "Error: unexpected internal failure",
			wantKind: jj.ErrUnknown,
		},
		{
			name:     "hint_line_description_not_misclassified",
			args:     []string{"git", "push"},
			code:     1,
			stderr:   "Error: Won't push commit 5d837099b3fd since it has no author and/or committer set\nHint: Rejected commit: abcdef 5d837099 main | commit is immutable and is divergent",
			wantKind: jj.ErrUnknown,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			argsCopy := append([]string(nil), tc.args...)
			got := jj.ClassifyError(argsCopy, tc.code, tc.stderr)
			if got == nil {
				t.Fatal("ClassifyError returned nil")
			}
			if got.Kind != tc.wantKind {
				t.Fatalf("ClassifyError(%q).Kind = %v, want %v", tc.stderr, got.Kind, tc.wantKind)
			}
			if got.ExitCode != tc.code {
				t.Fatalf("ExitCode = %d, want %d", got.ExitCode, tc.code)
			}
			if got.Stderr != tc.stderr {
				t.Fatalf("Stderr = %q, want %q", got.Stderr, tc.stderr)
			}
			if !reflect.DeepEqual(got.Args, tc.args) {
				t.Fatalf("Args = %#v, want %#v", got.Args, tc.args)
			}
			// Mutating caller slice must not alias CLIError.Args.
			if len(argsCopy) > 0 {
				argsCopy[0] = "mutated"
				if got.Args[0] == "mutated" {
					t.Fatal("CLIError.Args aliased caller slice")
				}
			}
			if got.Error() == "" {
				t.Fatal("CLIError.Error() must be non-empty")
			}
		})
	}

	t.Run("nil_and_readonly_error_string", func(t *testing.T) {
		var nilErr *jj.CLIError
		if nilErr.Error() != "" {
			t.Fatalf("(*CLIError)(nil).Error() = %q, want empty", nilErr.Error())
		}
		ro := &jj.CLIError{Kind: jj.ErrReadOnlyAtOp, Args: []string{"describe"}}
		if !strings.Contains(ro.Error(), "ErrReadOnlyAtOp") && !strings.Contains(strings.ToLower(ro.Error()), "read-only") {
			t.Fatalf("unexpected ErrReadOnlyAtOp Error() string: %q", ro.Error())
		}
	})
}

func TestClassifyWarnings(t *testing.T) {
	tests := []struct {
		name   string
		stderr string
		want   []jj.WarningKind
	}{
		{
			name:   "empty",
			stderr: "",
			want:   nil,
		},
		{
			name:   "unrelated_output",
			stderr: "Dry-run requested, not pushing.\n",
			want:   nil,
		},
		{
			name:   "concurrent_op",
			stderr: "Concurrent modification detected, resolving automatically.\n",
			want:   []jj.WarningKind{jj.WarnConcurrentOp},
		},
		{
			name:   "snapshot_refused_size",
			stderr: "Warning: Refused to snapshot some files:\n  big.bin: 2.0MiB (2097152 bytes); the maximum size allowed is 1.0KiB\n",
			want:   []jj.WarningKind{jj.WarnSnapshotRefusedSize},
		},
		{
			name:   "bookmark_conflict",
			stderr: "Hint: Some bookmarks have conflicts. Run `jj bookmark list` to inspect them.\n",
			want:   []jj.WarningKind{jj.WarnBookmarkConflict},
		},
		{
			name:   "nothing_to_describe",
			stderr: "No revisions to describe.\n",
			want:   []jj.WarningKind{jj.WarnNothingToDescribe},
		},
		{
			name:   "bookmark_backwards",
			stderr: "Warning: Moving bookmarks backwards or sideways: main\n",
			want:   []jj.WarningKind{jj.WarnBookmarkBackwards},
		},
		{
			name: "multiple_deduplicated",
			stderr: strings.Join([]string{
				"Concurrent modification detected, resolving automatically.",
				"Warning: Refused to snapshot some files:",
				"Concurrent modification detected, resolving automatically.",
				"Hint: Some bookmarks have conflicts.",
				"No revisions to describe.",
			}, "\n"),
			want: []jj.WarningKind{
				jj.WarnConcurrentOp,
				jj.WarnSnapshotRefusedSize,
				jj.WarnBookmarkConflict,
				jj.WarnNothingToDescribe,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := jj.ClassifyWarnings(tc.stderr)
			if len(got) == 0 && len(tc.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ClassifyWarnings(%q) = %v, want %v", tc.stderr, got, tc.want)
			}
		})
	}
}
