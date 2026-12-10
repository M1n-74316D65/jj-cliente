package annotate_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/views/annotate"
)

func TestAnnotateView_VirtualizedHunksClickAndDisabledNotice(t *testing.T) {
	ref := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)
	if got := annotate.FormatCompactAge("2026-12-09T14:59:45Z", ref); got != "now" {
		t.Fatalf("age now = %q", got)
	}
	if got := annotate.FormatCompactAge("2026-12-09T14:40:00Z", ref); got != "20m" {
		t.Fatalf("age 20m = %q", got)
	}
	if got := annotate.FormatCompactAge("2026-12-09T12:00:00Z", ref); got != "3h" {
		t.Fatalf("age 3h = %q", got)
	}
	if got := annotate.FormatCompactAge("2026-12-07T15:00:00Z", ref); got != "2d" {
		t.Fatalf("age 2d = %q", got)
	}

	st := annotate.NewState()
	st.Now = func() time.Time { return ref }
	st.Files.Set([]repo.FileDiff{
		{Meta: jj.DiffFile{Path: "main.go"}},
		{Meta: jj.DiffFile{Path: "util.go"}},
	})

	lines := make([]jj.AnnotationLine, 0, 120)
	for i := 1; i <= 120; i++ {
		if i <= 3 {
			lines = append(lines, jj.AnnotationLine{
				CommitID:        "commit1111",
				ChangeID:        "vouokxly1111",
				ChangeShort:     jj.Shortest{Prefix: "v", Rest: "ouokxly"},
				Author:          jj.Signature{Name: "Alice", Timestamp: "2026-12-09T14:55:00Z"},
				LineNumber:      i,
				FirstLineInHunk: i == 1,
				HunkIndex:       0,
				Content:         fmt.Sprintf("alpha line %d", i),
			})
			continue
		}
		lines = append(lines, jj.AnnotationLine{
			CommitID:        "commit2222",
			ChangeID:        "qoqyqqut2222",
			ChangeShort:     jj.Shortest{Prefix: "q", Rest: "oqyqqut"},
			Author:          jj.Signature{Name: "Bob", Timestamp: "2026-12-09T12:00:00Z"},
			LineNumber:      i,
			FirstLineInHunk: i == 4,
			HunkIndex:       1,
			Content:         fmt.Sprintf("beta line %d", i),
		})
	}
	st.SetResult("commit2222", "main.go", lines, nil)

	var (
		selectedCommit string
		selectedFile   string
	)
	st.OnSelectCommit = func(cid string) { selectedCommit = cid }
	st.OnSelectFile = func(p string) { selectedFile = p }

	tt := ui.NewTester(func() { annotate.View(st) }, 820, 440)
	t.Cleanup(tt.Close)

	if !tt.HasText("Annotate: main.go (120 lines)") || !tt.HasText("Alice") || !tt.HasText("5m") || !tt.HasText("alpha line 1") {
		t.Fatalf("missing annotate content in texts: %v", tt.Texts())
	}

	if err := tt.Click("vouokxly"); err != nil {
		t.Fatalf("Click change-id vouokxly: %v", err)
	}
	if selectedCommit != "commit1111" {
		t.Fatalf("selectedCommit = %q, want commit1111", selectedCommit)
	}

	if err := tt.Click("qoqyqqut"); err != nil {
		t.Fatalf("Click change-id qoqyqqut: %v", err)
	}
	if selectedCommit != "commit2222" {
		t.Fatalf("selectedCommit = %q, want commit2222", selectedCommit)
	}

	if err := tt.Click("Annotate file util.go"); err != nil {
		t.Fatalf("Click file chip util.go: %v", err)
	}
	if selectedFile != "util.go" {
		t.Fatalf("selectedFile = %q, want util.go", selectedFile)
	}

	st.SetDisabled("commit2222", "blob.bin", "Annotate is disabled for binary files.")
	tt.Frame()
	if !tt.HasText("Annotate Unavailable") || !tt.HasText("Annotate is disabled for binary files.") {
		t.Fatalf("missing disabled notice in texts: %v", tt.Texts())
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked UI elements in annotate view: %v", u)
	}
}
