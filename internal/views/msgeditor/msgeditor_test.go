package msgeditor_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/views/msgeditor"
)

func TestParseAndSerializeDescriptionFile_RoundTripCRLFAndMultiSection(t *testing.T) {
	multiLF := strings.Join([]string{
		"JJ: Enter or edit commit descriptions after the `JJ: describe` lines.",
		"JJ: Warning:",
		"JJ: - The text you enter will be lost on a syntax error.",
		"JJ: - The syntax of the separator lines may change in the future.",
		"JJ:",
		"JJ: describe f42f394c609d -------",
		"JJ: Enter a description for the selected changes.",
		"original msg",
		"",
		"JJ: Change ID: onxxnpto",
		"JJ: This commit contains the following changes:",
		"JJ:     M a.txt",
		"JJ:",
		"JJ: describe 0872327f1bf4 -------",
		"JJ: Enter a description for the remaining changes.",
		"",
		"JJ: Change ID: trquyxpo",
		"JJ: This commit contains the following changes:",
		"JJ:     M b.txt",
		"JJ:",
		`JJ: Lines starting with "JJ:" (like this one) will be removed.`,
	}, "\n") + "\n"

	docLF := msgeditor.ParseDescriptionFile([]byte(multiLF))
	if !docLF.MultiSection || len(docLF.Sections) != 2 {
		t.Fatalf("expected 2-section doc, got MultiSection=%v len=%d", docLF.MultiSection, len(docLF.Sections))
	}
	if docLF.Sections[0].CommitHex != "f42f394c609d" || docLF.Sections[1].CommitHex != "0872327f1bf4" {
		t.Fatalf("unexpected commit hexes: %+v", docLF.Sections)
	}
	if docLF.Sections[0].Body != "original msg" || docLF.Sections[1].Body != "" {
		t.Fatalf("unexpected bodies: %+v", docLF.Sections)
	}
	if got := string(docLF.Serialize()); got != multiLF {
		t.Fatalf("LF multi-section round-trip mismatch:\ngot:\n%q\nwant:\n%q", got, multiLF)
	}

	multiCRLF := strings.ReplaceAll(multiLF, "\n", "\r\n")
	docCRLF := msgeditor.ParseDescriptionFile([]byte(multiCRLF))
	if docCRLF.EOL != "\r\n" {
		t.Fatalf("expected CRLF EOL, got %q", docCRLF.EOL)
	}
	if got := string(docCRLF.Serialize()); got != multiCRLF {
		t.Fatalf("CRLF multi-section round-trip mismatch:\ngot:\n%q\nwant:\n%q", got, multiCRLF)
	}

	singleCRLF := "first line\r\nsecond line\r\n\r\nJJ: Change ID: kkk\r\nJJ: Lines starting with \"JJ:\" will be removed.\r\n"
	docSingle := msgeditor.ParseDescriptionFile([]byte(singleCRLF))
	if docSingle.MultiSection || len(docSingle.Sections) != 1 {
		t.Fatalf("expected single section doc, got MultiSection=%v len=%d", docSingle.MultiSection, len(docSingle.Sections))
	}
	if got := string(docSingle.Serialize()); got != singleCRLF {
		t.Fatalf("single CRLF round-trip mismatch:\ngot:  %q\nwant: %q", got, singleCRLF)
	}
}

func TestMsgEditor_MultiTabSavePreservesJJLinesAndCancelUntouched(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "split.jjdescription")
	raw := strings.Join([]string{
		"JJ: Enter or edit commit descriptions after the `JJ: describe` lines.",
		"JJ: describe f42f394c609d -------",
		"JJ: Enter a description for the selected changes.",
		"orig",
		"",
		"JJ: Change ID: onxxnpto",
		"JJ: This commit contains the following changes:",
		"JJ:     M a.txt",
		"JJ:",
		"JJ: describe 0872327f1bf4 -------",
		"JJ: Enter a description for the remaining changes.",
		"orig",
		"",
		"JJ: Change ID: trquyxpo",
		"JJ: This commit contains the following changes:",
		"JJ:     M b.txt",
		"JJ:",
		`JJ: Lines starting with "JJ:" (like this one) will be removed.`,
	}, "\r\n") + "\r\n"

	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}

	st := msgeditor.NewState()
	saved := false
	cancelled := false
	st.OnSave = func() error {
		saved = true
		return nil
	}
	st.OnCancel = func() {
		cancelled = true
	}
	if err := st.Load("Split Messages", "Edit both commits", path); err != nil {
		t.Fatalf("Load: %v", err)
	}

	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(900), s.Height(680)).Children(func() {
			msgeditor.View(st)
		})
	}, 940, 720)
	defer tt.Close()
	tt.Frame()

	// Dimmed JJ: metadata lines for tab 0 should be visible.
	if !tt.HasText("JJ: Change ID: onxxnpto") || !tt.HasText("JJ:     M a.txt") {
		t.Fatalf("expected JJ: context lines in tab 0, texts=%v", tt.Texts())
	}

	// Edit first commit multiline message.
	st.Editors[0].Buffer.Reset("part one title\n\npart one body")
	tt.Frame()

	// Switch to second tab via UI click.
	if err := tt.Click("Commit 2 (0872327f1bf4)"); err != nil {
		t.Fatalf("click second tab: %v", err)
	}
	tt.Frame()
	if !tt.HasText("JJ: Change ID: trquyxpo") || !tt.HasText("JJ:     M b.txt") {
		t.Fatalf("expected JJ: context lines in tab 1, texts=%v", tt.Texts())
	}
	st.Editors[1].Buffer.Reset("part two title\n\npart two body")
	tt.Frame()

	if err := tt.Click("Save"); err != nil {
		t.Fatalf("click Save: %v", err)
	}
	if !saved || cancelled || st.Open.Peek() {
		t.Fatalf("unexpected Save state: saved=%v cancelled=%v open=%v", saved, cancelled, st.Open.Peek())
	}

	gotBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	gotStr := string(gotBytes)
	if !bytes.Contains(gotBytes, []byte("\r\n")) {
		t.Fatalf("expected CRLF preserved on save, got %q", gotStr)
	}
	for _, want := range []string{
		"JJ: describe f42f394c609d -------\r\nJJ: Enter a description for the selected changes.\r\npart one title\r\n\r\npart one body\r\n\r\nJJ: Change ID: onxxnpto",
		"JJ: describe 0872327f1bf4 -------\r\nJJ: Enter a description for the remaining changes.\r\npart two title\r\n\r\npart two body\r\n\r\nJJ: Change ID: trquyxpo",
		`JJ: Lines starting with "JJ:" (like this one) will be removed.`,
	} {
		if !strings.Contains(gotStr, want) {
			t.Fatalf("saved file missing %q:\n%s", want, gotStr)
		}
	}

	// Now test Cancel leaves file untouched on disk.
	rawBytesBeforeCancel := bytes.Clone(gotBytes)
	saved = false
	cancelled = false
	if err := st.Load("Split Messages", "Cancel check", path); err != nil {
		t.Fatalf("Load second time: %v", err)
	}
	st.OnCancel = func() {
		cancelled = true
	}
	tt.Frame()
	st.Editors[0].Buffer.Reset("discarded edit")
	if err := tt.Click("Cancel"); err != nil {
		t.Fatalf("click Cancel: %v", err)
	}
	if !cancelled || saved || st.Open.Peek() {
		t.Fatalf("unexpected Cancel state: cancelled=%v saved=%v open=%v", cancelled, saved, st.Open.Peek())
	}
	afterCancel, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(afterCancel, rawBytesBeforeCancel) {
		t.Fatalf("Cancel modified description file on disk!")
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked UI elements in msgeditor: %v", u)
	}
}
