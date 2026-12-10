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

// RootCommitID is the canonical all-zero commit ID of Jujutsu's root commit.
const RootCommitID = "0000000000000000000000000000000000000000"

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
	Root            bool          `json:"root"`
	ParentsConflict bool          `json:"parents_conflict"`
}

// IsRoot reports whether this commit is the synthetic Jujutsu root() revision.
func (n CommitNode) IsRoot() bool {
	return n.Root || n.CommitID == RootCommitID
}

// IsOriginConflict reports whether the commit has a conflict that did not already exist in any parent.
func (n CommitNode) IsOriginConflict() bool {
	return n.Conflict && !n.ParentsConflict
}

// IsInheritedConflict reports whether the commit's conflict was inherited from a conflicted parent.
func (n CommitNode) IsInheritedConflict() bool {
	return n.Conflict && n.ParentsConflict
}

// CryptoSignature holds lazily evaluated commit signature metadata.
type CryptoSignature struct {
	Status  string `json:"status"`
	Key     string `json:"key"`
	Display string `json:"display"`
}

// CommitDetails holds full commit inspection metadata decoded from DetailsTemplate.
type CommitDetails struct {
	CommitID        string           `json:"commit_id"`
	ChangeID        string           `json:"change_id"`
	ChangeOffset    *int             `json:"change_offset"`
	Parents         []string         `json:"parents"`
	Subject         string           `json:"subject"`
	Description     string           `json:"description"`
	Author          Signature        `json:"author"`
	Committer       Signature        `json:"committer"`
	Signature       *CryptoSignature `json:"signature"`
	ChangeShort     Shortest         `json:"change_short"`
	CommitShort     Shortest         `json:"commit_short"`
	LocalBookmarks  []BookmarkRef    `json:"local_bookmarks"`
	RemoteBookmarks []BookmarkRef    `json:"remote_bookmarks"`
	Tags            []TagRef         `json:"tags"`
	WorkingCopies   []string         `json:"working_copies"`
	Empty           bool             `json:"empty"`
	Conflict        bool             `json:"conflict"`
	Immutable       bool             `json:"immutable"`
	WC              bool             `json:"wc"`
	Divergent       bool             `json:"divergent"`
	Hidden          bool             `json:"hidden"`
	Root            bool             `json:"root"`
	ParentsConflict bool             `json:"parents_conflict"`
	Mine            bool             `json:"mine"`
}

// IsRoot reports whether this commit is the synthetic Jujutsu root() revision.
func (d CommitDetails) IsRoot() bool {
	return d.Root || d.CommitID == RootCommitID
}

// IsOriginConflict reports whether the commit has a conflict that did not already exist in any parent.
func (d CommitDetails) IsOriginConflict() bool {
	return d.Conflict && !d.ParentsConflict
}

// IsInheritedConflict reports whether the commit's conflict was inherited from a conflicted parent.
func (d CommitDetails) IsInheritedConflict() bool {
	return d.Conflict && d.ParentsConflict
}

// ParseDetails parses a single DetailsTemplate JSON output into CommitDetails.
func ParseDetails(out []byte) (CommitDetails, error) {
	for _, rawLine := range splitLines(out) {
		trimmed := bytes.TrimSpace(rawLine)
		if len(trimmed) == 0 {
			continue
		}
		var d CommitDetails
		if err := json.Unmarshal(trimmed, &d); err != nil {
			return CommitDetails{}, fmt.Errorf("jj: decode details JSON: %w", err)
		}
		if d.CommitID == "" {
			return CommitDetails{}, errors.New("jj: decoded details missing commit_id")
		}
		return d, nil
	}
	return CommitDetails{}, errors.New("jj: empty details output")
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
	if len(out) == 0 {
		return nil, nil
	}
	est := bytes.Count(out, []byte("\n")) + 1
	rows := make([]LogRow, 0, est)
	rest := out
	lineNum := 0
	for len(rest) > 0 {
		nl := bytes.IndexByte(rest, '\n')
		var rawLine []byte
		if nl >= 0 {
			rawLine = rest[:nl]
			rest = rest[nl+1:]
		} else {
			rawLine = rest
			rest = nil
		}
		rawLine = bytes.TrimSuffix(rawLine, []byte("\r"))
		lineNum++

		if len(bytes.TrimSpace(rawLine)) == 0 {
			continue
		}
		if bytes.IndexByte(rawLine, 0x1f) >= 0 || bytes.HasPrefix(bytes.TrimSpace(rawLine), []byte("{")) {
			rows = append(rows, LogRow{})
			if err := ParseLogLineInto(rawLine, &rows[len(rows)-1]); err != nil {
				return nil, fmt.Errorf("jj: parse log line %d: %w", lineNum, err)
			}
			continue
		}
		if len(rows) == 0 {
			return nil, fmt.Errorf("jj: parse log line %d: unexpected line before first commit: %q", lineNum, string(rawLine))
		}
		rows[len(rows)-1].Below = append(rows[len(rows)-1].Below, string(rawLine))
	}
	return rows, nil
}

// ParseLogLine parses a single `\x1f`-delimited graphed commit line or a pure
// `--no-graph` JSON object line into a LogRow.
func ParseLogLine(line []byte) (*LogRow, error) {
	var row LogRow
	if err := ParseLogLineInto(line, &row); err != nil {
		return nil, err
	}
	return &row, nil
}

// ParseLogLineInto decodes a single `\x1f`-delimited graphed commit line or pure
// JSON object line directly into dst without intermediate *LogRow heap allocation.
func ParseLogLineInto(line []byte, dst *LogRow) error {
	if dst == nil {
		return errors.New("jj: nil LogRow destination")
	}
	trimmed := trimLineEnding(line)
	if len(bytes.TrimSpace(trimmed)) == 0 {
		return errors.New("jj: empty log line")
	}

	var graph string
	var payload []byte
	if idx := bytes.IndexByte(trimmed, 0x1f); idx >= 0 {
		graph = string(trimmed[:idx])
		payload = trimmed[idx+1:]
	} else {
		clean := bytes.TrimSpace(trimmed)
		if len(clean) == 0 || clean[0] != '{' {
			return fmt.Errorf("jj: log line missing \\x1f delimiter or JSON object: %q", string(trimmed))
		}
		payload = clean
	}

	*dst = LogRow{Graph: graph}
	if err := json.Unmarshal(payload, &dst.CommitNode); err != nil {
		return fmt.Errorf("jj: decode log JSON: %w", err)
	}
	if dst.CommitID == "" {
		return errors.New("jj: decoded log commit missing commit_id")
	}
	return nil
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
