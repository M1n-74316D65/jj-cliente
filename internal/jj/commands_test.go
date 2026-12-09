package jj_test

import (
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
}
