package repo_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/M1n-74316D65/jj-cliente/internal/bridge"
	"github.com/M1n-74316D65/jj-cliente/internal/fakejj"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
)

type envRecordingRunner struct {
	*fakejj.Runner
	mu   sync.Mutex
	envs [][]string
}

var _ jj.EnvWriter = (*envRecordingRunner)(nil)

func (r *envRecordingRunner) WriteEnv(ctx context.Context, stdin []byte, hasStdin bool, extraEnv []string, args ...string) (jj.Result, error) {
	cp := append([]string(nil), extraEnv...)
	r.mu.Lock()
	r.envs = append(r.envs, cp)
	r.mu.Unlock()
	return r.Runner.WriteEnv(ctx, stdin, hasStdin, extraEnv, args...)
}

func (r *envRecordingRunner) recordedEnvs() [][]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([][]string, len(r.envs))
	for i, env := range r.envs {
		out[i] = append([]string(nil), env...)
	}
	return out
}

func envLookup(env []string, key string) (string, bool) {
	prefix := key + "="
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			return strings.TrimPrefix(entry, prefix), true
		}
	}
	return "", false
}

func sendBridgeReq(t *testing.T, sock string, req bridge.Request) (bridge.Response, error) {
	t.Helper()
	network := "unix"
	if strings.Contains(sock, ":") && !strings.HasPrefix(sock, "/") {
		network = "tcp"
	}
	conn, err := net.DialTimeout(network, sock, 3*time.Second)
	if err != nil {
		return bridge.Response{}, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	payload, err := json.Marshal(req)
	if err != nil {
		return bridge.Response{}, err
	}
	payload = append(payload, '\n')
	if _, err := conn.Write(payload); err != nil {
		return bridge.Response{}, err
	}
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return bridge.Response{}, err
	}
	var resp bridge.Response
	if err := json.Unmarshal(line, &resp); err != nil {
		return bridge.Response{}, err
	}
	return resp, nil
}

func TestService_SubmitInteractive_BridgeConfigEnvStdinAndIsolation(t *testing.T) {
	var opSeq atomic.Int32
	newRunner := func() *envRecordingRunner {
		er := &envRecordingRunner{Runner: &fakejj.Runner{}}
		er.Runner.OnRead = func(_ context.Context, _ ...string) (jj.Result, error) {
			return jj.Result{Stdout: []byte(fmt.Sprintf("op-%d\n", opSeq.Load()))}, nil
		}
		handleToolCall := func(_ context.Context, _ ...string) (jj.Result, error) {
			envs := er.recordedEnvs()
			if len(envs) == 0 {
				return jj.Result{}, errors.New("missing extraEnv")
			}
			last := envs[len(envs)-1]
			sock, okSock := envLookup(last, bridge.EnvSock)
			tok, okTok := envLookup(last, bridge.EnvToken)
			reqID, okReq := envLookup(last, bridge.EnvRequestID)
			if !okSock || !okTok || !okReq {
				return jj.Result{}, fmt.Errorf("missing bridge env vars in %v", last)
			}
			resp, err := sendBridgeReq(t, sock, bridge.Request{
				Token:     tok,
				RequestID: reqID,
				Kind:      "diffedit",
				Args:      []string{"/left", "/right"},
			})
			if err != nil {
				return jj.Result{}, err
			}
			if !resp.OK {
				return jj.Result{Stderr: []byte(resp.Error)}, fmt.Errorf("tool failed: %s", resp.Error)
			}
			opSeq.Add(1)
			return jj.Result{}, nil
		}
		er.Runner.OnWrite = handleToolCall
		er.Runner.OnWriteStdin = func(ctx context.Context, _ []byte, args ...string) (jj.Result, error) {
			return handleToolCall(ctx, args...)
		}
		return er
	}

	toolBin := "/fake/bin/jj-cliente"
	r1 := newRunner()
	dir1 := t.TempDir()
	svc1 := repo.NewService(repo.ServiceOptions{
		Layout:     jj.WorkspaceLayout{WorkspaceRoot: dir1, RepoDir: filepath.Join(dir1, ".jj", "repo")},
		Version:    jj.Version{Major: 0, Minor: 48},
		Runner:     r1,
		ToolBinary: toolBin,
	})
	defer svc1.Close()

	r2 := newRunner()
	dir2 := t.TempDir()
	svc2 := repo.NewService(repo.ServiceOptions{
		Layout:     jj.WorkspaceLayout{WorkspaceRoot: dir2, RepoDir: filepath.Join(dir2, ".jj", "repo")},
		Version:    jj.Version{Major: 0, Minor: 48},
		Runner:     r2,
		ToolBinary: toolBin,
	})
	defer svc2.Close()

	if svc1.BridgeServer() != nil || svc2.BridgeServer() != nil {
		t.Fatal("expected lazy nil BridgeServer() before first SubmitInteractive")
	}

	var gotReq1 bridge.Request
	res1 := <-svc1.SubmitInteractive(t.Context(), repo.WriteOp{
		Label:    "Split",
		Args:     []string{"split", "-m", "part1"},
		Undoable: true,
	}, func(_ context.Context, req bridge.Request) bridge.Response {
		gotReq1 = req
		return bridge.Response{OK: true}
	})
	if res1.Err != nil {
		t.Fatalf("svc1 first SubmitInteractive failed: %v", res1.Err)
	}
	if gotReq1.Kind != "diffedit" {
		t.Fatalf("unexpected request passed to svc1 handler: %+v", gotReq1)
	}

	srv1 := svc1.BridgeServer()
	if srv1 == nil {
		t.Fatal("expected svc1 BridgeServer() to be started after SubmitInteractive")
	}

	// Second call on svc1 with HasStdin=true must reuse the same BridgeServer, allocate a new RequestID, and forward stdin.
	stdinPayload := []byte("selected-files-stdin\n")
	res1b := <-svc1.SubmitInteractive(t.Context(), repo.WriteOp{
		Label:    "EditStdin",
		Args:     []string{"describe", "--edit"},
		Stdin:    stdinPayload,
		HasStdin: true,
	}, func(_ context.Context, _ bridge.Request) bridge.Response {
		return bridge.Response{OK: true}
	})
	if res1b.Err != nil {
		t.Fatalf("svc1 second SubmitInteractive failed: %v", res1b.Err)
	}
	if svc1.BridgeServer() != srv1 {
		t.Fatal("expected svc1 to reuse its per-Service BridgeServer")
	}

	// Run interactive call on svc2; it must have an isolated socket path and distinct session token.
	res2 := <-svc2.SubmitInteractive(t.Context(), repo.WriteOp{
		Label: "Resolve",
		Args:  []string{"resolve", "conflict.txt"},
	}, func(_ context.Context, _ bridge.Request) bridge.Response {
		return bridge.Response{OK: true}
	})
	if res2.Err != nil {
		t.Fatalf("svc2 SubmitInteractive failed: %v", res2.Err)
	}
	srv2 := svc2.BridgeServer()
	if srv2 == nil {
		t.Fatal("expected svc2 BridgeServer() to be non-nil")
	}
	if srv1.Path == srv2.Path {
		t.Fatalf("expected isolated bridge socket paths per Service, both used %q", srv1.Path)
	}
	if srv1.Token == srv2.Token {
		t.Fatal("expected distinct CSPRNG bridge tokens per Service")
	}

	// Verify ToolConfig prefix was prepended and RequestIDs are unique across calls.
	wantPrefix := bridge.ToolConfig(toolBin)
	calls1 := r1.Runner.RecordedCalls()
	stdins1 := r1.Runner.RecordedCallStdins()
	writeIdx := 0
	for i, c := range calls1 {
		if len(c) > 0 && (c[0] == "--config" || c[0] == "split" || strings.HasPrefix(c[0], "--config")) {
			if len(c) < len(wantPrefix) || !reflect.DeepEqual(c[:len(wantPrefix)], wantPrefix) {
				t.Fatalf("call %d missing ToolConfig prefix %v: got %v", i, wantPrefix, c)
			}
			if writeIdx == 0 {
				if stdins1[i] != nil {
					t.Fatalf("expected nil stdin for HasStdin=false call, got %q", stdins1[i])
				}
			} else if writeIdx == 1 {
				if string(stdins1[i]) != string(stdinPayload) {
					t.Fatalf("expected stdin %q for HasStdin=true call, got %q", stdinPayload, stdins1[i])
				}
			}
			writeIdx++
		}
	}
	if writeIdx != 2 {
		t.Fatalf("expected 2 interactive write calls on svc1, saw %d (calls=%v)", writeIdx, calls1)
	}

	envs1 := r1.recordedEnvs()
	if len(envs1) != 2 {
		t.Fatalf("expected 2 recorded WriteEnv calls on svc1, got %d", len(envs1))
	}
	idA, _ := envLookup(envs1[0], bridge.EnvRequestID)
	idB, _ := envLookup(envs1[1], bridge.EnvRequestID)
	if idA == "" || idB == "" || idA == idB {
		t.Fatalf("expected distinct non-empty RequestIDs, got %q and %q", idA, idB)
	}

	// Closing svc1 must shut down its bridge server cleanly so dialing it fails.
	sockPath1 := srv1.Path
	svc1.Close()
	if svc1.BridgeServer() != nil {
		t.Fatal("expected BridgeServer() to be nil after Service.Close()")
	}
	if _, err := sendBridgeReq(t, sockPath1, bridge.Request{Token: srv1.Token, RequestID: "any"}); err == nil {
		t.Fatal("expected dialing closed svc1 bridge server to fail")
	}
}

func TestService_SubmitInteractive_CancelAndCloseUnblockInflight(t *testing.T) {
	runCancelCase := func(t *testing.T, cancelViaClose bool) {
		t.Helper()
		er := &envRecordingRunner{Runner: &fakejj.Runner{}}
		er.Runner.OnRead = func(_ context.Context, _ ...string) (jj.Result, error) {
			return jj.Result{Stdout: []byte("op-stable\n")}, nil
		}
		er.Runner.OnWrite = func(_ context.Context, _ ...string) (jj.Result, error) {
			envs := er.recordedEnvs()
			last := envs[len(envs)-1]
			sock, _ := envLookup(last, bridge.EnvSock)
			tok, _ := envLookup(last, bridge.EnvToken)
			reqID, _ := envLookup(last, bridge.EnvRequestID)
			resp, err := sendBridgeReq(t, sock, bridge.Request{
				Token:     tok,
				RequestID: reqID,
				Kind:      "diffedit",
				Args:      []string{"/left", "/right"},
			})
			if err != nil {
				return jj.Result{}, err
			}
			if !resp.OK {
				return jj.Result{Stderr: []byte(resp.Error)}, fmt.Errorf("tool aborted: %s", resp.Error)
			}
			return jj.Result{}, nil
		}

		dir := t.TempDir()
		svc := repo.NewService(repo.ServiceOptions{
			Layout:     jj.WorkspaceLayout{WorkspaceRoot: dir, RepoDir: filepath.Join(dir, ".jj", "repo")},
			Version:    jj.Version{Major: 0, Minor: 48},
			Runner:     er,
			ToolBinary: "/fake/jj-cliente",
		})
		defer svc.Close()

		entered := make(chan struct{})
		unblocked := make(chan struct{})
		callCtx, cancelCall := context.WithCancel(t.Context())
		defer cancelCall()

		resCh := svc.SubmitInteractive(callCtx, repo.WriteOp{
			Label: "InteractiveCancel",
			Args:  []string{"split"},
		}, func(hctx context.Context, _ bridge.Request) bridge.Response {
			close(entered)
			<-hctx.Done()
			close(unblocked)
			return bridge.Response{OK: false, Error: "bridge cancelled"}
		})

		select {
		case <-entered:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for interactive handler entry")
		}

		if cancelViaClose {
			doneClose := make(chan struct{})
			go func() {
				svc.Close()
				close(doneClose)
			}()
			select {
			case <-doneClose:
			case <-time.After(5 * time.Second):
				t.Fatal("Service.Close() deadlocked on in-flight interactive call")
			}
		} else {
			cancelCall()
		}

		select {
		case <-unblocked:
		case <-time.After(5 * time.Second):
			t.Fatal("handler context did not cancel promptly")
		}

		select {
		case res := <-resCh:
			if res.Err == nil {
				t.Fatalf("expected WriteResult error after cancel/close, got nil: %+v", res)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("SubmitInteractive result channel blocked after cancel/close")
		}
	}

	t.Run("context_cancel", func(t *testing.T) {
		runCancelCase(t, false)
	})
	t.Run("service_close", func(t *testing.T) {
		runCancelCase(t, true)
	})
}
