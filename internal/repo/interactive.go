package repo

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/M1n-74316D65/jj-cliente/internal/bridge"
)

// LoadMergeFullDiff runs `jj diff --tool jj-cliente -r <commitID>` using the
// non-interactive diff-dump mode (without starting the socket bridge) and
// decodes full left/right file pairs for merge commits.
func (s *Service) LoadMergeFullDiff(ctx context.Context, commitID string) ([]bridge.DiffEntry, error) {
	commitID = strings.TrimSpace(commitID)
	if s == nil || s.runner == nil || commitID == "" {
		return nil, fmt.Errorf("repo: missing runner or commit id")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	cfg := bridge.ToolConfig(s.toolBinary())
	args := make([]string, 0, len(cfg)+4)
	args = append(args, cfg...)
	args = append(args, "diff", "--tool", "jj-cliente", "-r", commitID)
	res, err := s.runner.Read(ctx, s.applyAtOp(args)...)
	if err != nil {
		return nil, err
	}
	return bridge.DecodeDiffDump(bytes.NewReader(res.Stdout))
}

func (s *Service) toolBinary() string {
	if s == nil {
		return ""
	}
	if bin := strings.TrimSpace(s.opts.ToolBinary); bin != "" {
		return bin
	}
	if exe, err := os.Executable(); err == nil && strings.TrimSpace(exe) != "" {
		return exe
	}
	return "jj-cliente"
}

func (s *Service) askpassBinary() string {
	if s == nil {
		return ""
	}
	if bin := strings.TrimSpace(s.opts.AskpassBinary); bin != "" {
		return bin
	}
	name := "jj-cliente-askpass"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if tool := s.toolBinary(); tool != "" {
		toolDir := filepath.Dir(tool)
		for _, candidate := range []string{
			filepath.Join(toolDir, name),
			filepath.Join(toolDir, "..", "Resources", name),
		} {
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				return candidate
			}
		}
	}
	if found, err := exec.LookPath("jj-cliente-askpass"); err == nil {
		return found
	}
	return ""
}

func (s *Service) ensureBridge() (*bridge.Server, error) {
	if s == nil {
		return nil, fmt.Errorf("repo: nil Service")
	}
	if s.closed.Load() {
		return nil, context.Canceled
	}
	s.bridgeMu.Lock()
	defer s.bridgeMu.Unlock()
	if s.bridgeSrv != nil {
		return s.bridgeSrv, nil
	}
	srv, err := bridge.Listen(s.ctx, "", nil)
	if err != nil {
		return nil, err
	}
	s.bridgeSrv = srv
	return srv, nil
}

func (s *Service) closeBridge() {
	if s == nil {
		return
	}
	s.bridgeMu.Lock()
	srv := s.bridgeSrv
	s.bridgeSrv = nil
	s.bridgeMu.Unlock()
	if srv != nil {
		_ = srv.Close()
	}
}

// BridgeServer returns the active per-Service bridge server if initialized
// (nil until the first interactive operation starts it).
func (s *Service) BridgeServer() *bridge.Server {
	if s == nil {
		return nil
	}
	s.bridgeMu.Lock()
	srv := s.bridgeSrv
	s.bridgeMu.Unlock()
	return srv
}

// SubmitInteractive lazily starts the per-Service isolated bridge server,
// registers a unique RequestID route for handler, injects jj tool config and
// bridge auth environment variables, and enqueues op onto the write queue.
// Cancelling ctx or closing the Service unblocks any in-flight bridge tool call
// with a cancellation response so jj aborts with zero operations recorded.
func (s *Service) SubmitInteractive(
	ctx context.Context,
	op WriteOp,
	handler func(context.Context, bridge.Request) bridge.Response,
) <-chan WriteResult {
	outCh := make(chan WriteResult, 1)
	if s == nil || s.writeQ == nil {
		outCh <- WriteResult{Label: op.Label, Err: fmt.Errorf("repo: nil Service"), Undoable: op.Undoable}
		close(outCh)
		return outCh
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		outCh <- WriteResult{Label: op.Label, Err: err, Undoable: op.Undoable}
		close(outCh)
		return outCh
	}

	srv, err := s.ensureBridge()
	if err != nil {
		outCh <- WriteResult{Label: op.Label, Err: err, Undoable: op.Undoable}
		close(outCh)
		return outCh
	}

	reqID, err := newBridgeRequestID()
	if err != nil {
		outCh <- WriteResult{Label: op.Label, Err: err, Undoable: op.Undoable}
		close(outCh)
		return outCh
	}

	unregister := srv.Register(reqID, func(reqCtx context.Context, req bridge.Request) bridge.Response {
		if handler == nil {
			return bridge.Response{OK: false, Error: "interactive handler missing"}
		}
		return handler(reqCtx, req)
	})

	var cfgArgs []string
	if !op.SkipToolConfig {
		cfgArgs = bridge.ToolConfig(s.toolBinary())
	}
	intOp := op
	intOp.Args = make([]string, 0, len(cfgArgs)+len(op.Args))
	intOp.Args = append(intOp.Args, cfgArgs...)
	intOp.Args = append(intOp.Args, op.Args...)

	var askEnv []string
	if op.EnableAskpass {
		askEnv = bridge.AskpassEnv(s.askpassBinary(), os.Environ())
	}
	intOp.Env = make([]string, 0, 3+len(askEnv)+len(op.Env))
	intOp.Env = append(intOp.Env,
		bridge.EnvSock+"="+srv.Path,
		bridge.EnvToken+"="+srv.Token,
		bridge.EnvRequestID+"="+reqID,
	)
	intOp.Env = append(intOp.Env, askEnv...)
	intOp.Env = append(intOp.Env, op.Env...)

	doneCh := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			unregister()
		case <-doneCh:
		}
	}()

	rawCh := s.writeQ.submit(ctx, intOp)
	go func() {
		defer close(outCh)
		defer unregister()
		defer close(doneCh)
		res := <-rawCh
		outCh <- res
	}()

	return outCh
}

func newBridgeRequestID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("repo: generate request id: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}
