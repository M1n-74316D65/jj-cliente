package repo

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

// LoadDivergentCopies asynchronously reads all visible CommitDetails sharing
// changeID via `jj log --no-graph -r change_id(<id>) -T <DetailsTemplate>`.
func (s *Service) LoadDivergentCopies(
	changeID string,
	onResult func(copies []jj.CommitDetails, err error),
) {
	if s.closed.Load() || s.runner == nil || strings.TrimSpace(changeID) == "" {
		return
	}
	args := s.applyAtOp([]string{
		"log",
		"--no-graph",
		"-r", "change_id(" + changeID + ")",
		"-T", jj.DetailsTemplate(s.Version()),
	})
	go func() {
		res, err := s.runner.Read(s.ctx, args...)
		if s.ctx.Err() != nil {
			return
		}
		if err != nil {
			if onResult != nil {
				onResult(nil, err)
			}
			return
		}
		var copies []jj.CommitDetails
		for _, line := range bytes.Split(res.Stdout, []byte("\n")) {
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) == 0 {
				continue
			}
			det, err := jj.ParseDetails(trimmed)
			if err != nil {
				if onResult != nil {
					onResult(nil, fmt.Errorf("parse divergent copy: %w", err))
				}
				return
			}
			copies = append(copies, det)
		}
		if onResult != nil {
			onResult(copies, nil)
		}
	}()
}

// LoadInterdiff asynchronously executes `jj interdiff --git --from fromRev --to toRev`
// and parses the resulting file patches into []FileDiff.
func (s *Service) LoadInterdiff(
	fromRev, toRev string,
	onResult func(files []FileDiff, err error),
) {
	if s.closed.Load() || s.runner == nil || strings.TrimSpace(fromRev) == "" || strings.TrimSpace(toRev) == "" {
		return
	}
	args := s.applyAtOp(jj.InterdiffArgs(fromRev, toRev))
	go func() {
		res, err := s.runner.Read(s.ctx, args...)
		if s.ctx.Err() != nil {
			return
		}
		if err != nil {
			if onResult != nil {
				onResult(nil, err)
			}
			return
		}
		files, err := parsePatchFileDiffs(string(res.Stdout), "parse interdiff --git")
		if onResult != nil {
			onResult(files, err)
		}
	}()
}

// ListBookmarks asynchronously loads local and remote bookmarks via
// `jj bookmark list --all-remotes -T <BookmarkTemplate>`.
func (s *Service) ListBookmarks(onResult func(bookmarks []jj.BookmarkRef, err error)) {
	if s.closed.Load() || s.runner == nil {
		return
	}
	args := s.applyAtOp(jj.BookmarkListArgs(jj.BookmarkTemplate(s.Version())))
	go func() {
		res, err := s.runner.Read(s.ctx, args...)
		if s.ctx.Err() != nil {
			return
		}
		if err != nil {
			if onResult != nil {
				onResult(nil, err)
			}
			return
		}
		bms, err := jj.ParseBookmarks(res.Stdout)
		if onResult != nil {
			onResult(bms, err)
		}
	}()
}

// CountRevset asynchronously counts matching revisions for revset via
// `jj log --no-graph -r <revset> -T 'commit_id ++ "\n"'`.
func (s *Service) CountRevset(revset string, onResult func(count int, err error)) {
	if s.closed.Load() || s.runner == nil || strings.TrimSpace(revset) == "" {
		return
	}
	args := s.applyAtOp([]string{
		"log",
		"--no-graph",
		"-r", revset,
		"-T", `commit_id ++ "\n"`,
	})
	go func() {
		res, err := s.runner.Read(s.ctx, args...)
		if s.ctx.Err() != nil {
			return
		}
		if err != nil {
			if onResult != nil {
				onResult(0, err)
			}
			return
		}
		count := 0
		for _, line := range bytes.Split(res.Stdout, []byte("\n")) {
			if len(bytes.TrimSpace(line)) > 0 {
				count++
			}
		}
		if onResult != nil {
			onResult(count, nil)
		}
	}()
}

// ListRemotes asynchronously loads configured Git remotes via `jj git remote list`.
func (s *Service) ListRemotes(onResult func(remotes []jj.GitRemote, err error)) {
	if s.closed.Load() || s.runner == nil {
		return
	}
	args := s.applyAtOp(jj.GitRemoteListArgs())
	go func() {
		res, err := s.runner.Read(s.ctx, args...)
		if s.ctx.Err() != nil {
			return
		}
		if err != nil {
			if onResult != nil {
				onResult(nil, err)
			}
			return
		}
		remotes, err := jj.ParseGitRemotes(res.Stdout)
		if onResult != nil {
			onResult(remotes, err)
		}
	}()
}
