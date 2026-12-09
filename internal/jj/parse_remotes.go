package jj

import (
	"bytes"
	"strings"
)

// GitRemote describes a Git remote entry from `jj git remote list`.
type GitRemote struct {
	Name string
	URL  string
}

// ParseGitRemotes parses output from `jj git remote list` (`<name> <url>` per line).
func ParseGitRemotes(out []byte) ([]GitRemote, error) {
	lines := splitLines(out)
	var remotes []GitRemote
	for _, rawLine := range lines {
		line := strings.TrimSpace(string(bytes.TrimSuffix(rawLine, []byte("\r"))))
		if line == "" {
			continue
		}
		idx := strings.IndexAny(line, " \t")
		if idx < 0 {
			remotes = append(remotes, GitRemote{Name: line})
			continue
		}
		name := strings.TrimSpace(line[:idx])
		url := strings.TrimSpace(line[idx+1:])
		if name == "" {
			continue
		}
		remotes = append(remotes, GitRemote{
			Name: name,
			URL:  url,
		})
	}
	return remotes, nil
}
