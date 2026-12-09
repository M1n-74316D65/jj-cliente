package bridge_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/M1n-74316D65/jj-cliente/internal/bridge"
)

const bridgeHelperEnv = "JJ_CLIENTE_BRIDGE_TEST_HELPER"

func TestMain(m *testing.M) {
	if kind := os.Getenv(bridgeHelperEnv); kind != "" {
		var args []string
		if raw := os.Getenv("JJ_CLIENTE_BRIDGE_TEST_ARGS"); raw != "" {
			_ = json.Unmarshal([]byte(raw), &args)
		}
		os.Exit(bridge.RunTool(kind, args))
	}
	os.Exit(m.Run())
}

func dialBridgeTestConn(t *testing.T, addr string) net.Conn {
	t.Helper()
	network := "unix"
	target := addr
	if strings.HasPrefix(addr, "tcp://") {
		network = "tcp"
		target = strings.TrimPrefix(addr, "tcp://")
	}
	conn, err := net.DialTimeout(network, target, 2*time.Second)
	if err != nil {
		t.Fatalf("dial %s %q: %v", network, target, err)
	}
	return conn
}

func runToolSubprocess(t *testing.T, sock, token, reqID, kind string, args []string) (int, string, string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	rawArgs, err := json.Marshal(args)
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}
	cmd := exec.Command(exe)
	env := bridge.StripEnv(os.Environ())
	env = append(env,
		bridgeHelperEnv+"="+kind,
		"JJ_CLIENTE_BRIDGE_TEST_ARGS="+string(rawArgs),
	)
	if sock != "" {
		env = append(env, bridge.EnvSock+"="+sock)
	}
	if token != "" {
		env = append(env, bridge.EnvToken+"="+token)
	}
	if reqID != "" {
		env = append(env, bridge.EnvRequestID+"="+reqID)
	}
	cmd.Env = env

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	if err == nil {
		return 0, stdout.String(), stderr.String()
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), stdout.String(), stderr.String()
	}
	t.Fatalf("exec helper failed unexpectedly: %v", err)
	return -1, "", ""
}

func TestBridge_SocketAuthShortPathAndCancelDeadlock(t *testing.T) {
	t.Run("short_path_under_100_bytes_even_when_shortDir_and_TMPDIR_long", func(t *testing.T) {
		longDir := filepath.Join(t.TempDir(), strings.Repeat("a", 120))
		if err := os.MkdirAll(longDir, 0o700); err != nil {
			t.Fatalf("mkdir longDir: %v", err)
		}
		t.Setenv("TMPDIR", longDir)
		t.Setenv("XDG_RUNTIME_DIR", longDir)

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		srv, err := bridge.Listen(ctx, longDir, func(context.Context, bridge.Request) bridge.Response {
			return bridge.Response{OK: true}
		})
		if err != nil {
			t.Fatalf("Listen with long dir: %v", err)
		}
		defer func() {
			if err := srv.Close(); err != nil {
				t.Fatalf("srv.Close: %v", err)
			}
		}()

		if srv.Token == "" || len(srv.Token) < 64 {
			t.Fatalf("expected >=64 char hex Token, got %q (len=%d)", srv.Token, len(srv.Token))
		}
		if runtime.GOOS != "windows" {
			if len(srv.Path) >= 100 {
				t.Fatalf("expected Unix socket path < 100 bytes, got len=%d (%q)", len(srv.Path), srv.Path)
			}
			sockDir := filepath.Dir(srv.Path)
			info, err := os.Stat(sockDir)
			if err != nil {
				t.Fatalf("stat socket dir %q: %v", sockDir, err)
			}
			if perm := info.Mode().Perm(); perm != 0o700 {
				t.Fatalf("socket dir perm = %04o, want 0700", perm)
			}
			sockInfo, err := os.Stat(srv.Path)
			if err != nil {
				t.Fatalf("stat socket %q: %v", srv.Path, err)
			}
			if perm := sockInfo.Mode().Perm(); perm != 0o600 {
				t.Fatalf("socket perm = %04o, want 0600", perm)
			}
		}

		sockPath := srv.Path
		if err := srv.Close(); err != nil {
			t.Fatalf("srv.Close: %v", err)
		}
		if !strings.HasPrefix(sockPath, "tcp://") {
			if _, err := os.Stat(sockPath); !os.IsNotExist(err) {
				t.Fatalf("expected socket path %q removed on Close, stat err = %v", sockPath, err)
			}
		}
	})

	t.Run("rejects_wrong_or_empty_token", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		var mu sync.Mutex
		var handled int
		srv, err := bridge.Listen(ctx, t.TempDir(), func(context.Context, bridge.Request) bridge.Response {
			mu.Lock()
			handled++
			mu.Unlock()
			return bridge.Response{OK: true}
		})
		if err != nil {
			t.Fatalf("Listen: %v", err)
		}
		defer srv.Close()

		for _, tc := range []struct {
			name  string
			token string
		}{
			{name: "empty_token", token: ""},
			{name: "wrong_token", token: strings.Repeat("0", len(srv.Token))},
			{name: "prefix_token", token: srv.Token[:8]},
		} {
			t.Run(tc.name, func(t *testing.T) {
				conn := dialBridgeTestConn(t, srv.Path)
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(2 * time.Second))

				if err := json.NewEncoder(conn).Encode(bridge.Request{
					Token:     tc.token,
					RequestID: "bad-" + tc.name,
					Kind:      "editor",
					Args:      []string{"msg.txt"},
				}); err != nil {
					t.Fatalf("encode request: %v", err)
				}

				var resp bridge.Response
				decErr := json.NewDecoder(conn).Decode(&resp)
				if decErr == nil && resp.OK {
					t.Fatalf("expected bad token %q to fail, got OK=true", tc.name)
				}
				if decErr != nil && !errors.Is(decErr, io.EOF) {
					t.Fatalf("unexpected decode error: %v", decErr)
				}
			})
		}

		// Also verify RunTool fails non-zero with wrong or missing token.
		if code, _, _ := runToolSubprocess(t, srv.Path, "invalid-token", "req-bad", "editor", []string{"a.txt"}); code == 0 {
			t.Fatalf("expected RunTool with invalid token to exit non-zero")
		}
		if code, _, _ := runToolSubprocess(t, srv.Path, "", "req-empty", "editor", []string{"a.txt"}); code == 0 {
			t.Fatalf("expected RunTool with empty token to exit non-zero")
		}

		mu.Lock()
		gotHandled := handled
		mu.Unlock()
		if gotHandled != 0 {
			t.Fatalf("handler must not be invoked for unauthenticated requests, got %d calls", gotHandled)
		}
	})

	t.Run("rejects_empty_request_id_or_kind", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		var mu sync.Mutex
		var handled int
		srv, err := bridge.Listen(ctx, t.TempDir(), func(context.Context, bridge.Request) bridge.Response {
			mu.Lock()
			handled++
			mu.Unlock()
			return bridge.Response{OK: true}
		})
		if err != nil {
			t.Fatalf("Listen: %v", err)
		}
		defer srv.Close()

		for _, tc := range []struct {
			name  string
			reqID string
			kind  string
		}{
			{name: "empty_request_id", reqID: "", kind: "editor"},
			{name: "whitespace_request_id", reqID: "   ", kind: "editor"},
			{name: "empty_kind", reqID: "req-1", kind: ""},
			{name: "whitespace_kind", reqID: "req-2", kind: " \t "},
		} {
			t.Run(tc.name, func(t *testing.T) {
				conn := dialBridgeTestConn(t, srv.Path)
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(2 * time.Second))

				if err := json.NewEncoder(conn).Encode(bridge.Request{
					Token:     srv.Token,
					RequestID: tc.reqID,
					Kind:      tc.kind,
					Args:      []string{"msg.txt"},
				}); err != nil {
					t.Fatalf("encode request: %v", err)
				}

				var resp bridge.Response
				if err := json.NewDecoder(conn).Decode(&resp); err != nil {
					t.Fatalf("decode response: %v", err)
				}
				if resp.OK {
					t.Fatalf("expected OK=false for %s, got %+v", tc.name, resp)
				}
				if resp.Error == "" {
					t.Fatalf("expected non-empty error for %s", tc.name)
				}
			})
		}

		mu.Lock()
		gotHandled := handled
		mu.Unlock()
		if gotHandled != 0 {
			t.Fatalf("handler must not be invoked for invalid requests, got %d calls", gotHandled)
		}
	})

	t.Run("concurrent_diffedit_and_editor_route_by_RequestID", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		req1Entered := make(chan struct{})
		releaseReq1 := make(chan struct{})

		var mu sync.Mutex
		seen := make(map[string]bridge.Request)

		srv, err := bridge.Listen(ctx, t.TempDir(), func(ctx context.Context, req bridge.Request) bridge.Response {
			mu.Lock()
			seen[req.RequestID] = req
			mu.Unlock()

			switch req.RequestID {
			case "req-diffedit-1":
				close(req1Entered)
				select {
				case <-releaseReq1:
					return bridge.Response{OK: true, Value: "done-diffedit-1"}
				case <-ctx.Done():
					return bridge.Response{OK: false, Error: ctx.Err().Error()}
				}
			case "req-editor-2":
				// Ensure overlapping concurrent execution while req-diffedit-1 is still open.
				<-req1Entered
				close(releaseReq1)
				return bridge.Response{OK: true, Value: "done-editor-2"}
			default:
				return bridge.Response{OK: false, Error: "unexpected request id: " + req.RequestID}
			}
		})
		if err != nil {
			t.Fatalf("Listen: %v", err)
		}
		defer srv.Close()

		type outcome struct {
			code   int
			stdout string
			stderr string
		}
		res1 := make(chan outcome, 1)
		res2 := make(chan outcome, 1)

		go func() {
			c, out, errOut := runToolSubprocess(t, srv.Path, srv.Token, "req-diffedit-1", "diffedit", []string{"left", "right", "output"})
			res1 <- outcome{c, out, errOut}
		}()
		go func() {
			c, out, errOut := runToolSubprocess(t, srv.Path, srv.Token, "req-editor-2", "editor", []string{"msg.jjdescription"})
			res2 <- outcome{c, out, errOut}
		}()

		select {
		case o := <-res1:
			if o.code != 0 {
				t.Fatalf("diffedit RunTool exit=%d stderr=%q", o.code, o.stderr)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for concurrent diffedit request")
		}

		select {
		case o := <-res2:
			if o.code != 0 {
				t.Fatalf("editor RunTool exit=%d stderr=%q", o.code, o.stderr)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for concurrent editor request")
		}

		mu.Lock()
		defer mu.Unlock()
		if len(seen) != 2 {
			t.Fatalf("expected 2 requests, got %d", len(seen))
		}
		if r := seen["req-diffedit-1"]; r.Kind != "diffedit" || !reflect.DeepEqual(r.Args, []string{"left", "right", "output"}) {
			t.Fatalf("unexpected req-diffedit-1 payload: %#v", r)
		}
		if r := seen["req-editor-2"]; r.Kind != "editor" || !reflect.DeepEqual(r.Args, []string{"msg.jjdescription"}) {
			t.Fatalf("unexpected req-editor-2 payload: %#v", r)
		}
	})

	t.Run("parent_ctx_cancel_unblocks_hanging_handler_without_deadlock", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())

		inHandler := make(chan struct{})
		handlerUnblocked := make(chan struct{})

		srv, err := bridge.Listen(ctx, t.TempDir(), func(reqCtx context.Context, req bridge.Request) bridge.Response {
			close(inHandler)
			<-reqCtx.Done()
			close(handlerUnblocked)
			return bridge.Response{OK: false, Error: "cancelled"}
		})
		if err != nil {
			t.Fatalf("Listen: %v", err)
		}
		defer srv.Close()

		toolDone := make(chan int, 1)
		go func() {
			code, _, _ := runToolSubprocess(t, srv.Path, srv.Token, "req-cancel", "diffedit", []string{"l", "r"})
			toolDone <- code
		}()

		select {
		case <-inHandler:
		case <-time.After(3 * time.Second):
			t.Fatal("handler never reached")
		}

		cancel()

		select {
		case <-handlerUnblocked:
		case <-time.After(1 * time.Second):
			t.Fatal("handler did not unblock promptly after ctx cancel")
		}

		select {
		case code := <-toolDone:
			if code == 0 {
				t.Fatalf("expected non-zero exit when ctx cancelled, got 0")
			}
		case <-time.After(1 * time.Second):
			t.Fatal("RunTool hung after ctx cancel (deadlock)")
		}
	})

	t.Run("server_close_unblocks_handler_even_if_handler_ignores_ctx", func(t *testing.T) {
		ctx := context.Background()
		inHandler := make(chan struct{})
		release := make(chan struct{})
		defer close(release)

		srv, err := bridge.Listen(ctx, t.TempDir(), func(context.Context, bridge.Request) bridge.Response {
			close(inHandler)
			<-release
			return bridge.Response{OK: true}
		})
		if err != nil {
			t.Fatalf("Listen: %v", err)
		}

		toolDone := make(chan int, 1)
		go func() {
			code, _, _ := runToolSubprocess(t, srv.Path, srv.Token, "req-stuck", "editor", []string{"f"})
			toolDone <- code
		}()

		select {
		case <-inHandler:
		case <-time.After(3 * time.Second):
			t.Fatal("handler never reached")
		}

		closeDone := make(chan error, 1)
		go func() {
			closeDone <- srv.Close()
		}()

		select {
		case err := <-closeDone:
			if err != nil {
				t.Fatalf("srv.Close error: %v", err)
			}
		case <-time.After(1 * time.Second):
			t.Fatal("srv.Close hung on non-cooperative handler")
		}

		select {
		case code := <-toolDone:
			if code == 0 {
				t.Fatalf("expected non-zero exit when server closed, got 0")
			}
		case <-time.After(1 * time.Second):
			t.Fatal("RunTool hung after srv.Close")
		}
	})

	t.Run("askpass_writes_secret_newline_and_handles_empty_error", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		var mode string
		var mu sync.Mutex

		srv, err := bridge.Listen(ctx, t.TempDir(), func(ctx context.Context, req bridge.Request) bridge.Response {
			mu.Lock()
			m := mode
			mu.Unlock()
			if req.Kind != "askpass" {
				return bridge.Response{OK: false, Error: "bad kind"}
			}
			if m == "ok" {
				return bridge.Response{OK: true, Value: "s3cr3t"}
			}
			return bridge.Response{OK: false}
		})
		if err != nil {
			t.Fatalf("Listen: %v", err)
		}
		defer srv.Close()

		mu.Lock()
		mode = "ok"
		mu.Unlock()

		code, stdout, stderr := runToolSubprocess(t, srv.Path, srv.Token, "ask-1", "askpass", []string{"Password for 'https://example.com':"})
		if code != 0 {
			t.Fatalf("askpass exit=%d stderr=%q", code, stderr)
		}
		if stdout != "s3cr3t\n" {
			t.Fatalf("askpass stdout = %q, want %q", stdout, "s3cr3t\\n")
		}
		if strings.Contains(stderr, "s3cr3t") {
			t.Fatalf("secret leaked to stderr: %q", stderr)
		}

		mu.Lock()
		mode = "reject-empty-err"
		mu.Unlock()

		code, stdout, _ = runToolSubprocess(t, srv.Path, srv.Token, "ask-2", "askpass", []string{"Password:"})
		if code == 0 {
			t.Fatalf("expected non-zero exit on rejected askpass")
		}
		if stdout != "" {
			t.Fatalf("expected empty stdout on rejected askpass, got %q", stdout)
		}
	})

	t.Run("tool_config_generates_valid_toml_and_escapes_windows_paths", func(t *testing.T) {
		winExe := `C:\Program Files\jj-cliente\jj-cliente.exe`
		args := bridge.ToolConfig(winExe)
		if len(args) < 4 || len(args)%2 != 0 {
			t.Fatalf("ToolConfig returned unexpected arg slice: %#v", args)
		}

		joined := strings.Join(args, "\n")
		for _, wantSub := range []string{
			`merge-tools.jj-cliente.program="C:\\Program Files\\jj-cliente\\jj-cliente.exe"`,
			`merge-tools.jj-cliente.diff-args=["--jj-tool","diff-dump","$left","$right"]`,
			`merge-tools.jj-cliente.edit-args=`,
			`merge-tools.jj-cliente.merge-args=`,
			`merge-tools.jj-cliente.merge-tool-edits-conflict-markers=true`,
			`ui.editor=["C:\\Program Files\\jj-cliente\\jj-cliente.exe","--jj-tool","editor"]`,
		} {
			if !strings.Contains(joined, wantSub) {
				t.Fatalf("ToolConfig missing %q in:\n%s", wantSub, joined)
			}
		}

		jjBin, err := exec.LookPath("jj")
		if err != nil {
			if os.Getenv("CI") == "true" {
				t.Fatalf("jj required in CI: %v", err)
			}
			t.Skipf("jj binary not found on PATH: %v", err)
		}

		emptyCfg := filepath.Join(t.TempDir(), "empty.toml")
		if err := os.WriteFile(emptyCfg, nil, 0o600); err != nil {
			t.Fatalf("write empty cfg: %v", err)
		}
		t.Setenv("JJ_CONFIG", emptyCfg)

		checkCmd := exec.Command(jjBin, append([]string{"config", "get", "merge-tools.jj-cliente.program"}, args...)...)
		out, err := checkCmd.CombinedOutput()
		if err != nil {
			t.Fatalf("jj config get program failed: %v\n%s", err, out)
		}
		if got := strings.TrimSuffix(string(out), "\n"); got != winExe {
			t.Fatalf("jj parsed program = %q, want %q", got, winExe)
		}

		markersCmd := exec.Command(jjBin, append([]string{"config", "get", "merge-tools.jj-cliente.merge-tool-edits-conflict-markers"}, args...)...)
		mOut, err := markersCmd.CombinedOutput()
		if err != nil || strings.TrimSpace(string(mOut)) != "true" {
			t.Fatalf("jj config get merge-tool-edits-conflict-markers = %q err=%v", mOut, err)
		}

		listCmd := exec.Command(jjBin, append([]string{"config", "list", "ui.editor"}, args...)...)
		listOut, err := listCmd.CombinedOutput()
		if err != nil {
			t.Fatalf("jj config list ui.editor failed: %v\n%s", err, listOut)
		}
		if strings.Contains(string(listOut), "TOML parse error") {
			t.Fatalf("TOML parse error in ToolConfig: %s", listOut)
		}
	})

	t.Run("strip_env_removes_bridge_and_askpass_vars", func(t *testing.T) {
		in := []string{
			"PATH=/usr/bin:/bin",
			"JJ_CLIENTE_SOCK=/tmp/jjc/b.sock",
			"JJ_CLIENTE_TOKEN=secret",
			"JJ_CLIENTE_REQ=req-1",
			"GIT_ASKPASS=/usr/bin/askpass",
			"SSH_ASKPASS=/usr/bin/ssh-askpass",
			"HOME=/home/alice",
			"EQ=a=b=c",
		}
		orig := append([]string(nil), in...)
		got := bridge.StripEnv(in)

		want := []string{
			"PATH=/usr/bin:/bin",
			"HOME=/home/alice",
			"EQ=a=b=c",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("StripEnv = %#v, want %#v", got, want)
		}
		if !reflect.DeepEqual(in, orig) {
			t.Fatalf("StripEnv mutated input slice")
		}
	})

	t.Run("missing_env_or_unreachable_socket_returns_nonzero", func(t *testing.T) {
		code, _, stderr := runToolSubprocess(t, "", "tok", "r1", "editor", []string{"file"})
		if code == 0 {
			t.Fatalf("expected non-zero exit when %s missing", bridge.EnvSock)
		}
		if strings.TrimSpace(stderr) == "" {
			t.Fatalf("expected descriptive stderr error, got empty")
		}

		deadSock := filepath.Join(t.TempDir(), fmt.Sprintf("missing-%d.sock", time.Now().UnixNano()))
		code, _, _ = runToolSubprocess(t, deadSock, "tok", "r1", "editor", []string{"file"})
		if code == 0 {
			t.Fatalf("expected non-zero exit when socket unreachable")
		}
	})

	t.Run("cancelled_ctx_at_listen_fails_without_leaking", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := bridge.Listen(ctx, t.TempDir(), nil); err == nil {
			t.Fatalf("expected Listen with cancelled ctx to fail")
		}
	})

	t.Run("relative_shortDir_resolves_abs_and_tool_resolves_existing_rel_paths", func(t *testing.T) {
		shortRelBase, err := os.MkdirTemp("", "jb-")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(shortRelBase)

		workDir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(workDir, "left"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(workDir, "right"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(workDir, "prompt.txt"), []byte("do not resolve"), 0o644); err != nil {
			t.Fatal(err)
		}

		t.Chdir(shortRelBase)

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		var mu sync.Mutex
		var gotReqs []bridge.Request
		srv, err := bridge.Listen(ctx, ".", func(ctx context.Context, req bridge.Request) bridge.Response {
			mu.Lock()
			gotReqs = append(gotReqs, req)
			mu.Unlock()
			if req.Kind == "askpass" {
				return bridge.Response{OK: true, Value: "pw"}
			}
			return bridge.Response{OK: true}
		})
		if err != nil {
			t.Fatalf("Listen with relative shortDir: %v", err)
		}
		defer srv.Close()

		if !strings.HasPrefix(srv.Path, "tcp://") && !filepath.IsAbs(srv.Path) {
			t.Fatalf("expected absolute socket path for relative shortDir, got %q", srv.Path)
		}
		if runtime.GOOS != "windows" {
			if len(srv.Path) >= 100 {
				t.Fatalf("expected Unix socket path < 100 bytes, got %d (%q)", len(srv.Path), srv.Path)
			}
			if len(shortRelBase)+16 <= 99 && !strings.HasPrefix(srv.Path, shortRelBase+string(filepath.Separator)) {
				t.Fatalf("expected socket path inside %q, got %q", shortRelBase, srv.Path)
			}
		}

		// Switch CWD to workDir before invoking RunTool and before srv.Close().
		t.Chdir(workDir)

		if code, _, stderr := runToolSubprocess(t, srv.Path, srv.Token, "rel-diff", "diffedit", []string{"left", "right"}); code != 0 {
			t.Fatalf("diffedit RunTool exit=%d stderr=%q", code, stderr)
		}
		if code, out, stderr := runToolSubprocess(t, srv.Path, srv.Token, "rel-ask", "askpass", []string{"prompt.txt"}); code != 0 || out != "pw\n" {
			t.Fatalf("askpass RunTool exit=%d out=%q stderr=%q", code, out, stderr)
		}

		mu.Lock()
		defer mu.Unlock()
		if len(gotReqs) != 2 {
			t.Fatalf("expected 2 requests, got %d", len(gotReqs))
		}
		wantLeft := filepath.Join(workDir, "left")
		wantRight := filepath.Join(workDir, "right")
		if !reflect.DeepEqual(gotReqs[0].Args, []string{wantLeft, wantRight}) {
			t.Fatalf("diffedit relative args = %#v, want [%q, %q]", gotReqs[0].Args, wantLeft, wantRight)
		}
		if !reflect.DeepEqual(gotReqs[1].Args, []string{"prompt.txt"}) {
			t.Fatalf("askpass arg must remain verbatim prompt, got %#v", gotReqs[1].Args)
		}
	})
}

func TestBridge_MultiplexedRoutesAndPerRequestCancel(t *testing.T) {
	srv, err := bridge.Listen(t.Context(), t.TempDir(), nil)
	if err != nil {
		t.Fatalf("bridge.Listen failed: %v", err)
	}
	defer srv.Close()

	// 1. Unregistered RequestID must fail immediately without crashing the server.
	code, _, stderr := runToolSubprocess(t, srv.Path, srv.Token, "unregistered-id", "diffedit", []string{"/tmp/a", "/tmp/b"})
	if code == 0 {
		t.Fatalf("expected non-zero exit for unregistered RequestID, got 0 (stderr=%q)", stderr)
	}
	if !strings.Contains(stderr, "unknown request id") {
		t.Fatalf("expected 'unknown request id' in stderr, got %q", stderr)
	}

	// 2. Wrong Token on a registered RequestID must be rejected without invoking the handler.
	var wrongMu sync.Mutex
	wrongInvoked := false
	unregWrong := srv.Register("req-wrong-tok", func(_ context.Context, _ bridge.Request) bridge.Response {
		wrongMu.Lock()
		wrongInvoked = true
		wrongMu.Unlock()
		return bridge.Response{OK: true}
	})
	defer unregWrong()

	code, _, stderr = runToolSubprocess(t, srv.Path, "wrong-token", "req-wrong-tok", "diffedit", []string{"/tmp/a", "/tmp/b"})
	if code == 0 {
		t.Fatalf("expected non-zero exit for wrong token, got 0 (stderr=%q)", stderr)
	}
	if !strings.Contains(stderr, "unauthorized") {
		t.Fatalf("expected 'unauthorized' in stderr, got %q", stderr)
	}
	wrongMu.Lock()
	wasWrongInvoked := wrongInvoked
	wrongMu.Unlock()
	if wasWrongInvoked {
		t.Fatal("wrong token unexpectedly invoked registered handler")
	}
	unregWrong()

	// 3. Two concurrent routes must run independently without cross-talk, and cancelling
	// one via unregister() must unblock only its caller cleanly while keeping srv alive.
	reqAEntered := make(chan struct{})
	var reqAOnce sync.Once
	unregA := srv.Register("reqA", func(ctx context.Context, _ bridge.Request) bridge.Response {
		reqAOnce.Do(func() { close(reqAEntered) })
		<-ctx.Done()
		return bridge.Response{OK: false, Error: "bridge cancelled"}
	})
	var unregAOnce sync.Once
	defer unregAOnce.Do(unregA)

	type subRes struct {
		code   int
		stdout string
		stderr string
	}
	reqACh := make(chan subRes, 1)
	go func() {
		c, out, errOut := runToolSubprocess(t, srv.Path, srv.Token, "reqA", "diffedit", []string{"/tmp/a1", "/tmp/a2"})
		reqACh <- subRes{code: c, stdout: out, stderr: errOut}
	}()

	select {
	case <-reqAEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for reqA handler to start")
	}

	var reqBMu sync.Mutex
	var reqBGot bridge.Request
	unregB := srv.Register("reqB", func(_ context.Context, req bridge.Request) bridge.Response {
		reqBMu.Lock()
		reqBGot = req
		reqBMu.Unlock()
		return bridge.Response{OK: true}
	})
	defer unregB()

	cB, _, errB := runToolSubprocess(t, srv.Path, srv.Token, "reqB", "diffedit", []string{"/tmp/b1", "/tmp/b2"})
	if cB != 0 {
		t.Fatalf("reqB failed while reqA was blocked: exit=%d stderr=%q", cB, errB)
	}
	reqBMu.Lock()
	gotB := reqBGot
	reqBMu.Unlock()
	if gotB.RequestID != "reqB" || gotB.Kind != "diffedit" {
		t.Fatalf("reqB handler received unexpected request: %+v", gotB)
	}

	// Cancel reqA via unregister() while it is still blocked in-flight.
	unregAOnce.Do(unregA)
	select {
	case resA := <-reqACh:
		if resA.code == 0 {
			t.Fatalf("expected non-zero exit for cancelled reqA, got 0 (stdout=%q stderr=%q)", resA.stdout, resA.stderr)
		}
		if !strings.Contains(resA.stderr, "bridge cancelled") {
			t.Fatalf("expected 'bridge cancelled' in reqA stderr, got %q", resA.stderr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for cancelled reqA subprocess to exit")
	}

	// Verify server remains healthy for subsequent routes after reqA cancellation.
	unregC := srv.Register("reqC", func(_ context.Context, _ bridge.Request) bridge.Response {
		return bridge.Response{OK: true}
	})
	defer unregC()

	cC, _, errC := runToolSubprocess(t, srv.Path, srv.Token, "reqC", "diffedit", []string{"/tmp/c1", "/tmp/c2"})
	if cC != 0 {
		t.Fatalf("reqC failed after reqA cancellation: exit=%d stderr=%q", cC, errC)
	}
}

func TestAskpassEnvAndRoundTripPID(t *testing.T) {
	askEnv := bridge.AskpassEnv("/tmp/bin/jj-cliente-askpass", []string{"PATH=/usr/bin"})
	joined := strings.Join(askEnv, "\n")
	for _, want := range []string{
		"GIT_TERMINAL_PROMPT=0",
		"GIT_ASKPASS=/tmp/bin/jj-cliente-askpass",
		"SSH_ASKPASS=/tmp/bin/jj-cliente-askpass",
		"SSH_ASKPASS_REQUIRE=force",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("AskpassEnv missing %q in %v", want, askEnv)
		}
	}
	if runtime.GOOS != "windows" && !strings.Contains(joined, "DISPLAY=:0") {
		t.Fatalf("expected DISPLAY=:0 fallback on Unix, got %v", askEnv)
	}
	stripped := bridge.StripEnv([]string{
		"PATH=/usr/bin",
		"GIT_ASKPASS=/a",
		"SSH_ASKPASS=/b",
		"SSH_ASKPASS_REQUIRE=force",
	})
	if !reflect.DeepEqual(stripped, []string{"PATH=/usr/bin"}) {
		t.Fatalf("StripEnv did not clear askpass env vars: %v", stripped)
	}

	srv, err := bridge.Listen(t.Context(), "", nil)
	if err != nil {
		t.Fatalf("bridge.Listen: %v", err)
	}
	defer srv.Close()

	var gotReq bridge.Request
	unreg := srv.Register("reqAsk", func(_ context.Context, req bridge.Request) bridge.Response {
		gotReq = req
		return bridge.Response{OK: true, Value: "yes"}
	})
	defer unreg()

	code, stdout, stderr := runToolSubprocess(t, srv.Path, srv.Token, "reqAsk", "askpass", []string{"Continue connecting (yes/no)?"})
	if code != 0 {
		t.Fatalf("askpass subprocess failed: exit=%d stderr=%q", code, stderr)
	}
	if stdout != "yes\n" {
		t.Fatalf("askpass stdout = %q, want %q", stdout, "yes\n")
	}
	if gotReq.PID <= 0 || gotReq.Kind != "askpass" {
		t.Fatalf("unexpected bridge request: %+v", gotReq)
	}
}
