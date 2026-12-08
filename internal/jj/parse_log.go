package jj

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// Signature represents a commit author or committer identity and timestamp.
type Signature struct {
	Name      string `json:"name"`
	Email     string `json:"email"`
	Timestamp string `json:"timestamp"`
}

// Shortest represents a jj shortest unique ID prefix split into unique prefix
// and remaining short characters.
type Shortest struct {
	Prefix string `json:"prefix"`
	Rest   string `json:"rest"`
}

// BookmarkRef represents a local or remote bookmark returned by jj templates.
// Target and TrackingTarget preserve nil elements for absent conflict sides.
type BookmarkRef struct {
	Name           string    `json:"name"`
	Remote         string    `json:"remote"`
	Target         []*string `json:"target"`
	TrackingTarget []*string `json:"tracking_target"`
	Conflict       bool      `json:"conflict"`
	Present        bool      `json:"present"`
	Tracked        bool      `json:"tracked"`
	Synced         bool      `json:"synced"`
	AheadCount     *int      `json:"ahead_count"`
}

// TagRef represents a tag pointing to one or more commit IDs.
type TagRef struct {
	Name   string    `json:"name"`
	Target []*string `json:"target"`
}

// CommitNode holds structured revision fields parsed from ListTemplate output.
type CommitNode struct {
	CommitID        string        `json:"commit_id"`
	ChangeID        string        `json:"change_id"`
	ChangeOffset    *int          `json:"change_offset"`
	Parents         []string      `json:"parents"`
	Subject         string        `json:"subject"`
	Author          Signature     `json:"author"`
	ChangeShort     Shortest      `json:"change_short"`
	CommitShort     Shortest      `json:"commit_short"`
	LocalBookmarks  []BookmarkRef `json:"local_bookmarks"`
	RemoteBookmarks []BookmarkRef `json:"remote_bookmarks"`
	Tags            []TagRef      `json:"tags"`
	WorkingCopies   []string      `json:"working_copies"`
	Empty           bool          `json:"empty"`
	Conflict        bool          `json:"conflict"`
	Immutable       bool          `json:"immutable"`
	WC              bool          `json:"wc"`
	Divergent       bool          `json:"divergent"`
	Hidden          bool          `json:"hidden"`
}

// LogRow pairs a CommitNode with its graph prefix and any trailing continuation
// lines (such as elided-revision indicators or branch connectors).
type LogRow struct {
	Graph string
	Below []string
	CommitNode
}

// Key returns the row's stable commit identifier.
func (r LogRow) Key() string {
	return r.CommitID
}

// ParseLog parses graphed (`\x1f`-delimited) or `--no-graph` NDJSON output from
// `jj log -T ListTemplate(...)`, attaching non-commit continuation lines to the
// preceding row's Below slice.
func ParseLog(out []byte) ([]LogRow, error) {
	lines := splitLines(out)
	var rows []LogRow
	for i, rawLine := range lines {
		if len(bytes.TrimSpace(rawLine)) == 0 {
			continue
		}
		if bytes.IndexByte(rawLine, 0x1f) >= 0 || bytes.HasPrefix(bytes.TrimSpace(rawLine), []byte("{")) {
			row, err := ParseLogLine(rawLine)
			if err != nil {
				return nil, fmt.Errorf("jj: parse log line %d: %w", i+1, err)
			}
			rows = append(rows, *row)
			continue
		}
		if len(rows) == 0 {
			return nil, fmt.Errorf("jj: parse log line %d: unexpected line before first commit: %q", i+1, string(rawLine))
		}
		rows[len(rows)-1].Below = append(rows[len(rows)-1].Below, string(rawLine))
	}
	return rows, nil
}

// ParseLogLine parses a single `\x1f`-delimited graphed commit line or a pure
// `--no-graph` JSON object line into a LogRow.
func ParseLogLine(line []byte) (*LogRow, error) {
	trimmed := trimLineEnding(line)
	if len(bytes.TrimSpace(trimmed)) == 0 {
		return nil, errors.New("jj: empty log line")
	}

	var graph string
	var payload []byte
	if idx := bytes.IndexByte(trimmed, 0x1f); idx >= 0 {
		graph = string(trimmed[:idx])
		payload = trimmed[idx+1:]
	} else {
		clean := bytes.TrimSpace(trimmed)
		if len(clean) == 0 || clean[0] != '{' {
			return nil, fmt.Errorf("jj: log line missing \\x1f delimiter or JSON object: %q", string(trimmed))
		}
		payload = clean
	}

	var node CommitNode
	if err := json.Unmarshal(payload, &node); err != nil {
		return nil, fmt.Errorf("jj: decode log JSON: %w", err)
	}
	if node.CommitID == "" {
		return nil, errors.New("jj: decoded log commit missing commit_id")
	}
	return &LogRow{
		Graph:      graph,
		CommitNode: node,
	}, nil
}

func splitLines(out []byte) [][]byte {
	if len(out) == 0 {
		return nil
	}
	lines := bytes.Split(out, []byte("\n"))
	if len(lines) > 0 && len(lines[len(lines)-1]) == 0 {
		lines = lines[:len(lines)-1]
	}
	for i := range lines {
		lines[i] = bytes.TrimSuffix(lines[i], []byte("\r"))
	}
	return lines
}
