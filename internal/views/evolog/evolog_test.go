package evolog_test

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/views/evolog"
)

func TestEvologView_VersionsNullOpAndInterDiffSelection(t *testing.T) {
	st := evolog.NewState(ui.NewSignal(editor.DiffUnified))
	var copied string
	st.OnCopyCommitID = func(id string) { copied = id }

	st.SetResult("cccc111122223333", []jj.EvologEntry{
		{
			Commit: jj.EvologCommit{
				CommitID:    "cccc111122223333",
				ChangeID:    "zzzzzzzzzzzzzzzz",
				Description: "rewritten msg\n",
			},
			Operation: &jj.OpEntry{
				ID:          "op2",
				Description: "describe commit",
			},
			Predecessors: []string{"bbbb111122223333"},
			InterDiff:    "",
		},
		{
			Commit: jj.EvologCommit{
				CommitID:    "bbbb111122223333",
				ChangeID:    "zzzzzzzzzzzzzzzz",
				Description: "initial imported\n",
			},
			Operation:    nil,
			Predecessors: []string{"aaaa111122223333"},
			InterDiff:    "diff --git a/main.go b/main.go\nindex 111..222 100644\n--- a/main.go\n+++ b/main.go\n@@ -1 +1 @@\n-oldLine\n+newLine\n",
		},
	}, nil)

	tt := ui.NewTester(func() { evolog.View(st) }, 900, 620)
	t.Cleanup(tt.Close)

	if !tt.HasText("Evolution of cccc1111 (2)") {
		t.Fatalf("expected header in evolog view, got %v", tt.Texts())
	}
	if !tt.HasText("imported") || !tt.HasText("inter-diff") {
		t.Fatalf("expected imported and inter-diff pills in %v", tt.Texts())
	}
	if !tt.HasText("No content inter-diff in this evolution step") {
		t.Fatalf("expected metadata-only message on version 0, got %v", tt.Texts())
	}

	if err := tt.Click("Evolog version bbbb1111"); err != nil {
		t.Fatalf("Click Evolog version bbbb1111: %v", err)
	}
	if st.SelectedIdx.Peek() != 1 {
		t.Fatalf("SelectedIdx = %d, want 1", st.SelectedIdx.Peek())
	}
	if !tt.HasText("@@ -1,1 +1,1 @@") {
		t.Fatalf("expected inter-diff hunk header rendered, texts=%v", tt.Texts())
	}
	if info, ok := tt.AccessNamed("New text"); !ok || info.Value == "" {
		t.Fatalf("expected New text DiffView editor in access tree, ok=%v info=%+v", ok, info)
	}

	if err := tt.Click("Copy Version Commit ID"); err != nil {
		t.Fatalf("Click Copy Version Commit ID: %v", err)
	}
	if copied != "bbbb111122223333" {
		t.Fatalf("copied commit ID = %q, want bbbb111122223333", copied)
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked elements in evolog view: %v", u)
	}
}
