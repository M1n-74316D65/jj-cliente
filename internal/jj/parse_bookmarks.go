package jj

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// ParseBookmarks parses NDJSON output produced by BookmarkTemplate into BookmarkRef values.
func ParseBookmarks(out []byte) ([]BookmarkRef, error) {
	lines := splitLines(out)
	var refs []BookmarkRef
	for i, rawLine := range lines {
		trimmed := bytes.TrimSpace(rawLine)
		if len(trimmed) == 0 {
			continue
		}
		var ref BookmarkRef
		if err := json.Unmarshal(trimmed, &ref); err != nil {
			return nil, fmt.Errorf("jj: parse bookmark line %d: %w", i+1, err)
		}
		if ref.Name == "" {
			return nil, fmt.Errorf("jj: parse bookmark line %d: missing name", i+1)
		}
		refs = append(refs, ref)
	}
	return refs, nil
}
