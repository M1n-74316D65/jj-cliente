package jj

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// OpEntry represents a single Jujutsu operation decoded from OpLogTemplate.
type OpEntry struct {
	ID      string   `json:"id"`
	Parents []string `json:"parents"`
	Time    struct {
		Start string
		End   string
	} `json:"time"`
	Description   string `json:"description"`
	Hostname      string `json:"hostname"`
	Username      string `json:"username"`
	WorkspaceName string `json:"workspace_name"`
	IsSnapshot    bool   `json:"is_snapshot"`
}

// ParseOpLog parses NDJSON output produced by OpLogTemplate into OpEntry values.
func ParseOpLog(out []byte) ([]OpEntry, error) {
	lines := splitLines(out)
	var ops []OpEntry
	for i, rawLine := range lines {
		trimmed := bytes.TrimSpace(rawLine)
		if len(trimmed) == 0 {
			continue
		}
		var entry OpEntry
		if err := json.Unmarshal(trimmed, &entry); err != nil {
			return nil, fmt.Errorf("jj: parse op log line %d: %w", i+1, err)
		}
		if entry.ID == "" {
			return nil, fmt.Errorf("jj: parse op log line %d: missing id", i+1)
		}
		ops = append(ops, entry)
	}
	return ops, nil
}
