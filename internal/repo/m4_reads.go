package repo

import (
	"context"
	"strings"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

// ListOps asynchronously loads operation log entries via `jj op log --no-graph`.
// It intentionally omits --at-op so the full operation timeline stays browsable
// while inspecting the repository at an earlier operation.
func (s *Service) ListOps(limit int, cb func([]jj.OpEntry, error)) context.CancelFunc {
	if s.closed.Load() || s.runner == nil {
		return func() {}
	}
	if limit <= 0 {
		limit = 200
	}
	ctx, cancel := context.WithCancel(s.ctx)
	args := jj.OpLogArgs(limit, jj.OpLogTemplate(s.Version()))
	go func() {
		res, err := s.runner.Read(ctx, args...)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if cb != nil {
				cb(nil, err)
			}
			return
		}
		ops, err := jj.ParseOpLog(res.Stdout)
		if cb != nil {
			cb(ops, err)
		}
	}()
	return cancel
}

// OpShow asynchronously runs `jj op show --no-graph [-p] [<opID>]`.
// It intentionally omits --at-op so operation summaries reflect the operation itself.
func (s *Service) OpShow(opID string, patch bool, cb func(string, error)) context.CancelFunc {
	if s.closed.Load() || s.runner == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(s.ctx)
	args := jj.OpShowArgs(opID, patch)
	go func() {
		res, err := s.runner.Read(ctx, args...)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if cb != nil {
				cb("", err)
			}
			return
		}
		if cb != nil {
			cb(strings.TrimRight(string(res.Stdout), "\r\n"), nil)
		}
	}()
	return cancel
}

// OpDiff asynchronously runs `jj op diff --no-graph [-p] --from <fromOp> --to <toOp>`.
// It intentionally omits --at-op so two operations in history can always be compared.
func (s *Service) OpDiff(fromOp, toOp string, patch bool, cb func(string, error)) context.CancelFunc {
	if s.closed.Load() || s.runner == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(s.ctx)
	args := jj.OpDiffArgs(fromOp, toOp, patch)
	go func() {
		res, err := s.runner.Read(ctx, args...)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if cb != nil {
				cb("", err)
			}
			return
		}
		if cb != nil {
			cb(strings.TrimRight(string(res.Stdout), "\r\n"), nil)
		}
	}()
	return cancel
}

// LoadEvolog asynchronously loads the evolution history of commitID via
// `jj evolog --no-graph -r <commitID> -T <EvologTemplate>` respecting --at-op.
func (s *Service) LoadEvolog(commitID string, limit int, cb func([]jj.EvologEntry, error)) context.CancelFunc {
	if s.closed.Load() || s.runner == nil || strings.TrimSpace(commitID) == "" {
		return func() {}
	}
	if limit <= 0 {
		limit = 200
	}
	ctx, cancel := context.WithCancel(s.ctx)
	args := s.applyAtOp(jj.EvologArgs(commitID, limit, jj.EvologTemplate(s.Version())))
	go func() {
		res, err := s.runner.Read(ctx, args...)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if cb != nil {
				cb(nil, err)
			}
			return
		}
		entries, err := jj.ParseEvolog(res.Stdout)
		if cb != nil {
			cb(entries, err)
		}
	}()
	return cancel
}

// LoadAnnotate asynchronously runs `jj file annotate -r <commitID> -T <AnnotateTemplate> -- <path>`
// respecting --at-op and passes decoded AnnotationLine slices to cb.
func (s *Service) LoadAnnotate(commitID, path string, cb func([]jj.AnnotationLine, error)) context.CancelFunc {
	if s.closed.Load() || s.runner == nil || strings.TrimSpace(commitID) == "" || strings.TrimSpace(path) == "" {
		return func() {}
	}
	ctx, cancel := context.WithCancel(s.ctx)
	args := s.applyAtOp(jj.FileAnnotateArgs(commitID, path, jj.AnnotateTemplate(s.Version())))
	go func() {
		res, err := s.runner.Read(ctx, args...)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if cb != nil {
				cb(nil, err)
			}
			return
		}
		lines, err := jj.ParseAnnotate(res.Stdout)
		if cb != nil {
			cb(lines, err)
		}
	}()
	return cancel
}
