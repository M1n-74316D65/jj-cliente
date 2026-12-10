package jj

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// EvologCommit holds the serialized historical Commit snapshot inside EvologTemplate.
type EvologCommit struct {
	CommitID    string    `json:"commit_id"`
	ChangeID    string    `json:"change_id"`
	Parents     []string  `json:"parents"`
	Description string    `json:"description"`
	Author      Signature `json:"author"`
	Committer   Signature `json:"committer"`
}

// FirstLineSubject returns the trimmed first line of the historical commit description.
func (c EvologCommit) FirstLineSubject() string {
	line, _, _ := strings.Cut(strings.ReplaceAll(c.Description, "\r\n", "\n"), "\n")
	return strings.TrimSpace(line)
}

// EvologEntry represents a single commit evolution record decoded from EvologTemplate.
// Operation may be nil for commits imported from external Git history.
type EvologEntry struct {
	Commit       EvologCommit `json:"commit"`
	Operation    *OpEntry     `json:"operation"`
	Predecessors []string     `json:"predecessors"`
	InterDiff    string       `json:"inter_diff"`
}

// ParseEvolog parses NDJSON output produced by EvologTemplate into EvologEntry values.
func ParseEvolog(out []byte) ([]EvologEntry, error) {
	lines := splitLines(out)
	var entries []EvologEntry
	for i, rawLine := range lines {
		trimmed := bytes.TrimSpace(rawLine)
		if len(trimmed) == 0 {
			continue
		}
		var entry EvologEntry
		if err := json.Unmarshal(trimmed, &entry); err != nil {
			return nil, fmt.Errorf("jj: parse evolog line %d: %w", i+1, err)
		}
		if entry.Commit.CommitID == "" {
			return nil, fmt.Errorf("jj: parse evolog line %d: missing commit.commit_id", i+1)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}
