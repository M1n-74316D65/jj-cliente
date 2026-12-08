package jj

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// DiffFile describes a changed file entry decoded from FilesTemplate.
type DiffFile struct {
	Path          string `json:"path"`
	Status        string `json:"status"`
	SourcePath    string `json:"source_path"`
	Conflict      bool   `json:"conflict"`
	ConflictSides int    `json:"conflict_side_count"`
	FileType      string `json:"file_type"`
	Executable    bool   `json:"executable"`
}

// ParseDiffFiles parses NDJSON output produced by FilesTemplate into DiffFile values.
func ParseDiffFiles(out []byte) ([]DiffFile, error) {
	lines := splitLines(out)
	var files []DiffFile
	for i, rawLine := range lines {
		trimmed := bytes.TrimSpace(rawLine)
		if len(trimmed) == 0 {
			continue
		}
		var df DiffFile
		if err := json.Unmarshal(trimmed, &df); err != nil {
			return nil, fmt.Errorf("jj: parse diff file line %d: %w", i+1, err)
		}
		if df.Path == "" {
			return nil, fmt.Errorf("jj: parse diff file line %d: missing path", i+1)
		}
		files = append(files, df)
	}
	return files, nil
}
