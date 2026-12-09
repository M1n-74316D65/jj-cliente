package bridge

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

const (
	// EnvSock carries the bridge listener address to child tool processes.
	EnvSock = "JJ_CLIENTE_SOCK"
	// EnvToken carries the CSPRNG session token to child tool processes.
	EnvToken = "JJ_CLIENTE_TOKEN"
	// EnvRequestID carries the per-invocation correlation ID to child tool processes.
	EnvRequestID = "JJ_CLIENTE_REQ"

	maxBridgeMessageBytes = 1 << 20 // 1 MiB
	requestReadTimeout    = 5 * time.Second
	responseWriteTimeout  = 5 * time.Second
	handlerCancelGrace    = 50 * time.Millisecond
	closeDrainGrace       = 100 * time.Millisecond
)

// Request represents a single authenticated tool or askpass request sent over the bridge.
type Request struct {
	Token     string   `json:"token"`
	RequestID string   `json:"requestId"`
	RepoID    string   `json:"repoId"`
	Kind      string   `json:"kind"`
	Args      []string `json:"args"`
	PID       int      `json:"pid,omitempty"`
}

// Response represents the bridge server's reply to a tool or askpass request.
type Response struct {
	OK    bool   `json:"ok"`
	Value string `json:"value,omitempty"`
	Error string `json:"error,omitempty"`
}

// Server listens for authenticated tool and askpass requests over a private local socket.
type Server struct {
	Path  string
	Token string

	ln          net.Listener
	cleanupDir  string
	ctx         context.Context
	cancel      context.CancelFunc
	handle      func(context.Context, Request) Response
	acceptDone  chan struct{}
	watcherDone chan struct{}
	stoppedCh   chan struct{}

	closeLnOnce sync.Once
	lnCloseErr  error
	closeOnce   sync.Once
	closeErr    error

	mu     sync.Mutex
	conns  map[net.Conn]struct{}
	routes map[string]routeEntry
	wg     sync.WaitGroup
}

type routeEntry struct {
	ctx    context.Context
	cancel context.CancelFunc
	handle func(context.Context, Request) Response
}

// Register binds a per-request handler for reqID under a child context derived
// from the server context. Calling the returned unregister function removes the
// route and cancels that child context so any in-flight handler unblocks.
func (s *Server) Register(reqID string, handle func(context.Context, Request) Response) (unregister func()) {
	if s == nil || strings.TrimSpace(reqID) == "" || handle == nil {
		return func() {}
	}
	routeCtx, routeCancel := context.WithCancel(s.ctx)
	s.mu.Lock()
	if s.routes == nil {
		s.routes = make(map[string]routeEntry)
	}
	if prev, ok := s.routes[reqID]; ok && prev.cancel != nil {
		prev.cancel()
	}
	s.routes[reqID] = routeEntry{
		ctx:    routeCtx,
		cancel: routeCancel,
		handle: handle,
	}
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		if cur, ok := s.routes[reqID]; ok && cur.ctx == routeCtx {
			delete(s.routes, reqID)
		}
		s.mu.Unlock()
		routeCancel()
	}
}

// Listen starts a private token-authenticated bridge server using shortDir when its
// socket path stays strictly under 100 bytes on Unix, falling back automatically to
// shorter runtime/temp directories.
func Listen(ctx context.Context, shortDir string, handle func(context.Context, Request) Response) (*Server, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if handle == nil {
		handle = func(context.Context, Request) Response {
			return Response{OK: false, Error: "unknown request id"}
		}
	}

	token, err := randomHex(32)
	if err != nil {
		return nil, fmt.Errorf("bridge: generate token: %w", err)
	}

	ln, sockAddr, cleanupDir, err := listenBridge(shortDir)
	if err != nil {
		return nil, err
	}

	srvCtx, srvCancel := context.WithCancel(ctx)
	s := &Server{
		Path:        sockAddr,
		Token:       token,
		ln:          ln,
		cleanupDir:  cleanupDir,
		ctx:         srvCtx,
		cancel:      srvCancel,
		handle:      handle,
		acceptDone:  make(chan struct{}),
		watcherDone: make(chan struct{}),
		stoppedCh:   make(chan struct{}),
		conns:       make(map[net.Conn]struct{}),
	}

	go s.watchContext(ctx)
	go s.acceptLoop()

	return s, nil
}

func (s *Server) watchContext(parent context.Context) {
	defer close(s.watcherDone)
	select {
	case <-parent.Done():
		s.cancel()
		_ = s.closeListener()
	case <-s.stoppedCh:
	}
}

func (s *Server) closeListener() error {
	s.closeLnOnce.Do(func() {
		if s.ln != nil {
			err := s.ln.Close()
			if err != nil && !errors.Is(err, net.ErrClosed) {
				s.lnCloseErr = err
			}
		}
	})
	return s.lnCloseErr
}

func (s *Server) acceptLoop() {
	defer close(s.acceptDone)
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.trackConn(conn, true)
		s.wg.Add(1)
		go s.handleConn(conn)
	}
}

func (s *Server) trackConn(conn net.Conn, add bool) {
	s.mu.Lock()
	if add {
		s.conns[conn] = struct{}{}
	} else {
		delete(s.conns, conn)
	}
	s.mu.Unlock()
}

func (s *Server) closeActiveConns() {
	s.mu.Lock()
	conns := make([]net.Conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
}

func (s *Server) handleConn(conn net.Conn) {
	defer s.wg.Done()
	defer func() {
		s.trackConn(conn, false)
		_ = conn.Close()
	}()

	if err := verifyPeer(conn); err != nil {
		writeJSONResponse(conn, Response{OK: false, Error: "unauthorized peer"})
		return
	}

	_ = conn.SetReadDeadline(time.Now().Add(requestReadTimeout))
	var req Request
	dec := json.NewDecoder(io.LimitReader(conn, maxBridgeMessageBytes))
	if err := dec.Decode(&req); err != nil {
		writeJSONResponse(conn, Response{OK: false, Error: "invalid request"})
		return
	}
	_ = conn.SetReadDeadline(time.Time{})

	if !tokensEqual(req.Token, s.Token) {
		writeJSONResponse(conn, Response{OK: false, Error: "unauthorized"})
		return
	}
	// Do not pass the secret token into application handlers.
	req.Token = ""

	if strings.TrimSpace(req.RequestID) == "" || strings.TrimSpace(req.Kind) == "" {
		writeJSONResponse(conn, Response{OK: false, Error: "invalid request: missing requestId or kind"})
		return
	}

	if err := s.ctx.Err(); err != nil {
		writeJSONResponse(conn, Response{OK: false, Error: err.Error()})
		return
	}

	handlerCtx := s.ctx
	handlerFn := s.handle
	s.mu.Lock()
	if entry, ok := s.routes[req.RequestID]; ok {
		handlerCtx = entry.ctx
		handlerFn = entry.handle
	}
	s.mu.Unlock()

	if err := handlerCtx.Err(); err != nil {
		writeJSONResponse(conn, Response{OK: false, Error: "bridge cancelled"})
		return
	}

	respCh := make(chan Response, 1)
	go func() {
		respCh <- handlerFn(handlerCtx, req)
	}()

	var resp Response
	select {
	case resp = <-respCh:
	case <-handlerCtx.Done():
		timer := time.NewTimer(handlerCancelGrace)
		select {
		case resp = <-respCh:
			timer.Stop()
		case <-timer.C:
			resp = Response{OK: false, Error: "bridge cancelled"}
		}
	}

	writeJSONResponse(conn, resp)
}

func writeJSONResponse(conn net.Conn, resp Response) {
	_ = conn.SetWriteDeadline(time.Now().Add(responseWriteTimeout))
	_ = json.NewEncoder(conn).Encode(resp)
	_ = conn.SetWriteDeadline(time.Time{})
}

// Close stops accepting new connections, cancels active handlers, waits briefly for
// in-flight responses to flush without deadlocking, and removes socket artifacts.
func (s *Server) Close() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		s.cancel()
		close(s.stoppedCh)
		if err := s.closeListener(); err != nil {
			s.closeErr = err
		}
		<-s.acceptDone
		<-s.watcherDone

		connsDone := make(chan struct{})
		go func() {
			s.wg.Wait()
			close(connsDone)
		}()

		timer := time.NewTimer(closeDrainGrace)
		select {
		case <-connsDone:
			timer.Stop()
		case <-timer.C:
			s.closeActiveConns()
			<-connsDone
		}

		if s.cleanupDir != "" {
			if s.Path != "" && !strings.HasPrefix(s.Path, "tcp://") {
				_ = os.Remove(s.Path)
			}
			if err := os.RemoveAll(s.cleanupDir); err != nil && s.closeErr == nil {
				s.closeErr = err
			}
		}
	})
	return s.closeErr
}

// RunTool executes a non-interactive diff-dump or an authenticated bridge tool/askpass
// invocation and returns the process exit code.
func RunTool(kind string, args []string) int {
	return runToolIO(kind, args, os.Stdout, os.Stderr)
}

func runToolIO(kind string, args []string, stdout, stderr io.Writer) int {
	if kind == "diff-dump" {
		if len(args) != 2 {
			_, _ = fmt.Fprintln(stderr, "bridge: diff-dump requires <left> <right> arguments")
			return 2
		}
		if err := RunDiffDump(args[0], args[1], stdout); err != nil {
			_, _ = fmt.Fprintf(stderr, "bridge: diff-dump: %v\n", err)
			return 1
		}
		return 0
	}

	sock := os.Getenv(EnvSock)
	token := os.Getenv(EnvToken)
	reqID := os.Getenv(EnvRequestID)
	if sock == "" || token == "" {
		_, _ = fmt.Fprintf(stderr, "bridge: missing %s or %s\n", EnvSock, EnvToken)
		return 1
	}
	if reqID == "" {
		var err error
		reqID, err = randomHex(16)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "bridge: generate request id: %v\n", err)
			return 1
		}
	}

	sendArgs := normalizeToolArgs(kind, args)
	conn, err := dialBridge(sock)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "bridge: connect failed: %v\n", err)
		return 1
	}
	defer conn.Close()

	_ = conn.SetWriteDeadline(time.Now().Add(requestReadTimeout))
	encErr := json.NewEncoder(conn).Encode(Request{
		Token:     token,
		RequestID: reqID,
		Kind:      kind,
		Args:      sendArgs,
		PID:       os.Getpid(),
	})
	_ = conn.SetWriteDeadline(time.Time{})
	if encErr != nil {
		_, _ = fmt.Fprintf(stderr, "bridge: send request failed: %v\n", encErr)
		return 1
	}

	var resp Response
	if err := json.NewDecoder(io.LimitReader(conn, maxBridgeMessageBytes)).Decode(&resp); err != nil {
		_, _ = fmt.Fprintf(stderr, "bridge: read response failed: %v\n", err)
		return 1
	}
	if !resp.OK {
		if resp.Error != "" {
			_, _ = fmt.Fprintln(stderr, resp.Error)
		} else {
			_, _ = fmt.Fprintln(stderr, "bridge: tool request rejected")
		}
		return 1
	}

	if kind == "askpass" {
		val := resp.Value
		if !strings.HasSuffix(val, "\n") {
			val += "\n"
		}
		if _, err := io.WriteString(stdout, val); err != nil {
			return 1
		}
	}
	return 0
}

func normalizeToolArgs(kind string, args []string) []string {
	if len(args) == 0 {
		return nil
	}
	out := make([]string, len(args))
	copy(out, args)
	if kind != "diffedit" && kind != "merge" && kind != "editor" {
		return out
	}
	for i, a := range out {
		if a == "" || strings.HasPrefix(a, "-") || filepath.IsAbs(a) {
			continue
		}
		if _, err := os.Lstat(a); err == nil {
			if abs, absErr := filepath.Abs(a); absErr == nil {
				out[i] = abs
			}
		}
	}
	return out
}

// ToolConfig returns jj --config arguments configuring merge-tools.jj-cliente.* and ui.editor
// with strict TOML escaping for executable paths (including Windows backslashes and spaces).
func ToolConfig(exe string) []string {
	args := make([]string, 0, 12)
	args = append(args, jj.ConfigStringArgs("merge-tools.jj-cliente.program", exe)...)
	args = append(args, jj.ConfigArrayArgs("merge-tools.jj-cliente.diff-args", []string{"--jj-tool", "diff-dump", "$left", "$right"})...)
	args = append(args, jj.ConfigArrayArgs("merge-tools.jj-cliente.edit-args", []string{"--jj-tool", "diffedit", "$left", "$right", "$output"})...)
	args = append(args, jj.ConfigArrayArgs("merge-tools.jj-cliente.merge-args", []string{"--jj-tool", "merge", "$base", "$left", "$right", "$output"})...)
	args = append(args, "--config", "merge-tools.jj-cliente.merge-tool-edits-conflict-markers=true")
	args = append(args, jj.ConfigArrayArgs("ui.editor", []string{exe, "--jj-tool", "editor"})...)
	return args
}

// AskpassEnv returns child environment overrides routing Git/SSH password and
// host-key prompts through askpassBin without falling back to terminal TTY prompts.
func AskpassEnv(askpassBin string, baseEnv []string) []string {
	env := []string{"GIT_TERMINAL_PROMPT=0"}
	if bin := strings.TrimSpace(askpassBin); bin != "" {
		env = append(env,
			"GIT_ASKPASS="+bin,
			"SSH_ASKPASS="+bin,
			"SSH_ASKPASS_REQUIRE=force",
		)
	}
	if runtime.GOOS != "windows" && !hasNonEmptyEnv(baseEnv, "DISPLAY") {
		env = append(env, "DISPLAY=:0")
	}
	return env
}

func hasNonEmptyEnv(env []string, key string) bool {
	for _, entry := range env {
		k, v, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if runtime.GOOS == "windows" {
			if strings.EqualFold(k, key) && strings.TrimSpace(v) != "" {
				return true
			}
		} else if k == key && strings.TrimSpace(v) != "" {
			return true
		}
	}
	return false
}

// StripEnv returns a copy of env with leaked bridge and askpass variables removed.
func StripEnv(env []string) []string {
	if len(env) == 0 {
		return nil
	}
	out := make([]string, 0, len(env))
	for _, entry := range env {
		key, _, hasEq := strings.Cut(entry, "=")
		if hasEq && isStrippedEnvKey(key) {
			continue
		}
		out = append(out, entry)
	}
	return out
}

func isStrippedEnvKey(key string) bool {
	if runtime.GOOS == "windows" {
		switch {
		case strings.EqualFold(key, EnvSock),
			strings.EqualFold(key, EnvToken),
			strings.EqualFold(key, EnvRequestID),
			strings.EqualFold(key, "GIT_ASKPASS"),
			strings.EqualFold(key, "SSH_ASKPASS"),
			strings.EqualFold(key, "SSH_ASKPASS_REQUIRE"):
			return true
		default:
			return false
		}
	}
	switch key {
	case EnvSock, EnvToken, EnvRequestID, "GIT_ASKPASS", "SSH_ASKPASS", "SSH_ASKPASS_REQUIRE":
		return true
	default:
		return false
	}
}

func tokensEqual(provided, expected string) bool {
	if expected == "" || len(provided) != len(expected) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) == 1
}

func randomHex(numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
