package jj

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// AnnotationLine holds a single blame line parsed from `jj file annotate` NDJSON output.
type AnnotationLine struct {
	CommitID           string    `json:"commit_id"`
	ChangeID           string    `json:"change_id"`
	ChangeShort        Shortest  `json:"change_short"`
	Author             Signature `json:"author"`
	LineNumber         int       `json:"line_number"`
	OriginalLineNumber int       `json:"original_line_number"`
	FirstLineInHunk    bool      `json:"first_line_in_hunk"`
	HunkIndex          int       `json:"hunk_index"`
	Content            string    `json:"content"`
}

// ParseAnnotate decodes NDJSON lines emitted by AnnotateTemplate into AnnotationLine values
// and strips trailing LF/CRLF line endings from Content.
func ParseAnnotate(out []byte) ([]AnnotationLine, error) {
	rawLines := bytes.Split(out, []byte("\n"))
	lines := make([]AnnotationLine, 0, len(rawLines))
	for i, raw := range rawLines {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 {
			continue
		}
		var item AnnotationLine
		if err := json.Unmarshal(trimmed, &item); err != nil {
			return nil, fmt.Errorf("jj: parse annotate line %d: %w", i+1, err)
		}
		item.Content = strings.TrimSuffix(strings.TrimSuffix(item.Content, "\n"), "\r")
		lines = append(lines, item)
	}
	return lines, nil
}
