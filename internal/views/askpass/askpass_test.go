package askpass_test

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/bridge"
	"github.com/M1n-74316D65/jj-cliente/internal/views/askpass"
)

type unsupportedStore struct{}

func (unsupportedStore) Get(string) ([]byte, error) { return nil, errors.ErrUnsupported }
func (unsupportedStore) Set(string, []byte) error   { return errors.ErrUnsupported }
func (unsupportedStore) Delete(string) error        { return errors.ErrUnsupported }

func TestClassifyPromptAndFallbackStore(t *testing.T) {
	cases := []struct {
		prompt   string
		wantKind askpass.PromptKind
		wantHost string
		wantUser string
	}{
		{
			prompt:   "Username for 'http://127.0.0.1:41234': ",
			wantKind: askpass.PromptUsername,
			wantHost: "127.0.0.1:41234",
		},
		{
			prompt:   "Password for 'https://alice@github.com': ",
			wantKind: askpass.PromptPassword,
			wantHost: "github.com",
			wantUser: "alice",
		},
		{
			prompt:   "Enter passphrase for key '/home/alice/.ssh/id_ed25519': ",
			wantKind: askpass.PromptPassword,
			wantHost: "/home/alice/.ssh/id_ed25519",
		},
		{
			prompt:   "The authenticity of host 'example.com (93.184.216.34)' can't be established.\nED25519 key fingerprint is SHA256:abc123.\nAre you sure you want to continue connecting (yes/no/[fingerprint])?",
			wantKind: askpass.PromptHostKeyYesNo,
			wantHost: "example.com",
		},
	}
	for _, tc := range cases {
		kind, host, user := askpass.ClassifyPrompt(tc.prompt)
		if kind != tc.wantKind || host != tc.wantHost || user != tc.wantUser {
			t.Fatalf("ClassifyPrompt(%q) = (%v, %q, %q), want (%v, %q, %q)",
				tc.prompt, kind, host, user, tc.wantKind, tc.wantHost, tc.wantUser)
		}
	}

	fs := askpass.NewFallbackStore(unsupportedStore{})
	if fs.UsingMemoryFallback() {
		t.Fatal("expected UsingMemoryFallback=false before ErrUnsupported")
	}
	key := askpass.SecretKey("github.com", "alice")
	if _, err := fs.Get(key); !askpass.IsNotFound(err) {
		t.Fatalf("expected ErrSecretNotFound after fallback from ErrUnsupported, got %v", err)
	}
	if !fs.UsingMemoryFallback() || fs.FallbackNotice() == "" {
		t.Fatal("expected fallback mode + notice after ErrUnsupported")
	}
	if err := fs.Set(key, []byte("tok-1")); err != nil {
		t.Fatalf("FallbackStore.Set: %v", err)
	}
	got, err := fs.Get(key)
	if err != nil || string(got) != "tok-1" {
		t.Fatalf("FallbackStore.Get = (%q, %v), want (tok-1, nil)", string(got), err)
	}
	// Host isolation check.
	if _, err := fs.Get(askpass.SecretKey("gitlab.com", "alice")); !askpass.IsNotFound(err) {
		t.Fatalf("expected secret isolation across hosts, got err=%v", err)
	}
}

func TestAskpass_CacheHitStaleEvictRetryLimitAndModalUI(t *testing.T) {
	mem := askpass.NewMemorySecretStore()
	fs := askpass.NewFallbackStore(mem)
	st := askpass.NewState(fs)
	defer st.Close()

	var (
		mu          sync.Mutex
		usedSecrets []string
		canceled    atomic.Int32
	)
	st.OnSecretUsed = func(sec string) {
		mu.Lock()
		usedSecrets = append(usedSecrets, sec)
		mu.Unlock()
	}

	uiCh := make(chan func(), 32)
	postUI := func(fn func()) {
		if fn != nil {
			uiCh <- fn
		}
	}
	drainUI := func() {
		for {
			select {
			case fn := <-uiCh:
				fn()
			default:
				return
			}
		}
	}

	tt := ui.NewTester(func() { askpass.View(st) }, 800, 600)
	t.Cleanup(tt.Close)
	pumpUntil := func(desc string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			drainUI()
			tt.Frame()
			if cond() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		drainUI()
		tt.Frame()
		if !cond() {
			t.Fatalf("timed out waiting for %s (texts=%v)", desc, tt.Texts())
		}
	}

	// Pre-seed cached secret; 1st call in session returns cached value silently,
	// 2nd call for same host/user evicts stale secret and opens UI prompt.
	_ = fs.Set(askpass.SecretKey("127.0.0.1:9000", "alice"), []byte("stale-pass"))
	sess := askpass.NewSession(st, func() { canceled.Add(1) })

	resp1 := sess.Handle(t.Context(), bridge.Request{
		Kind: "askpass",
		Args: []string{"Password for 'http://alice@127.0.0.1:9000': "},
	}, postUI)
	if !resp1.OK || resp1.Value != "stale-pass" {
		t.Fatalf("expected silent cache hit, got %+v", resp1)
	}
	if st.Open.Peek() {
		t.Fatal("cache hit should not open modal dialog")
	}

	respCh2 := make(chan bridge.Response, 1)
	go func() {
		respCh2 <- sess.Handle(t.Context(), bridge.Request{
			Kind: "askpass",
			Args: []string{"Password for 'http://alice@127.0.0.1:9000': "},
		}, postUI)
	}()

	pumpUntil("stale eviction reopens modal", func() bool {
		return st.Open.Peek() && tt.HasText("Previous credential was rejected")
	})

	if _, err := fs.Get(askpass.SecretKey("127.0.0.1:9000", "alice")); !askpass.IsNotFound(err) {
		t.Fatalf("expected stale credential deleted on retry, got err=%v", err)
	}
	if err := tt.Focus("Askpass password input"); err != nil {
		t.Fatalf("Focus password input: %v", err)
	}
	tt.Type("fresh-pass-99")
	if err := tt.Click("Submit"); err != nil {
		t.Fatalf("Click Submit: %v", err)
	}
	pumpUntil("modal closes on Submit", func() bool {
		return !st.Open.Peek()
	})
	resp2 := <-respCh2
	if !resp2.OK || resp2.Value != "fresh-pass-99" {
		t.Fatalf("expected submitted password, got %+v", resp2)
	}
	mu.Lock()
	gotSecrets := append([]string(nil), usedSecrets...)
	mu.Unlock()
	if len(gotSecrets) < 2 || gotSecrets[len(gotSecrets)-1] != "fresh-pass-99" {
		t.Fatalf("expected OnSecretUsed called with fresh-pass-99, got %v", gotSecrets)
	}

	// Attempt 2 and Attempt 3 succeed interactively; the 4th interactive attempt past MaxAttempts (3) rejects & cancels.
	for _, pass := range []string{"second-bad", "third-bad"} {
		ch := make(chan bridge.Response, 1)
		go func() {
			ch <- sess.Handle(t.Context(), bridge.Request{
				Kind: "askpass",
				Args: []string{"Password for 'http://alice@127.0.0.1:9000': "},
			}, postUI)
		}()
		pumpUntil("retry modal opens for "+pass, func() bool { return st.Open.Peek() })
		if err := tt.Focus("Askpass password input"); err != nil {
			t.Fatalf("Focus password input (%s): %v", pass, err)
		}
		tt.Type(pass)
		if err := tt.Click("Submit"); err != nil {
			t.Fatalf("Click Submit (%s): %v", pass, err)
		}
		pumpUntil("retry modal closes ("+pass+")", func() bool { return !st.Open.Peek() })
		select {
		case r := <-ch:
			if !r.OK || r.Value != pass {
				t.Fatalf("retry %s resp = %+v, want OK Value=%q", pass, r, pass)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for retry response (%s)", pass)
		}
	}

	limitCh := make(chan bridge.Response, 1)
	go func() {
		limitCh <- sess.Handle(t.Context(), bridge.Request{
			Kind: "askpass",
			Args: []string{"Password for 'http://alice@127.0.0.1:9000': "},
		}, postUI)
	}()
	select {
	case respLimit := <-limitCh:
		if respLimit.OK || canceled.Load() == 0 {
			t.Fatalf("expected 4th attempt to fail retry limit and cancel op, resp=%+v canceled=%d", respLimit, canceled.Load())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for retry limit rejection")
	}

	// Host-key yes/no + Cancel Auth flow.
	sessSSH := askpass.NewSession(st, func() { canceled.Add(1) })
	sshCh := make(chan bridge.Response, 1)
	go func() {
		sshCh <- sessSSH.Handle(t.Context(), bridge.Request{
			Kind: "askpass",
			Args: []string{"The authenticity of host 'ssh.example.com' can't be established.\nED25519 key fingerprint is SHA256:testfp.\nAre you sure you want to continue connecting (yes/no/[fingerprint])?"},
		}, postUI)
	}()
	pumpUntil("SSH yes/no modal opens", func() bool {
		return st.Open.Peek() && tt.HasText("Trust & Continue (yes)")
	})
	if err := tt.Click("Trust & Continue (yes)"); err != nil {
		t.Fatalf("Click Trust & Continue (yes): %v", err)
	}
	tt.Frame()
	if r := <-sshCh; !r.OK || r.Value != "yes" {
		t.Fatalf("expected yes response, got %+v", r)
	}

	beforeCancel := canceled.Load()
	cancelCh := make(chan bridge.Response, 1)
	go func() {
		cancelCh <- sessSSH.Handle(t.Context(), bridge.Request{
			Kind: "askpass",
			Args: []string{"Username for 'https://git.example.com': "},
		}, postUI)
	}()
	pumpUntil("Cancel Auth test opens", func() bool {
		return st.Open.Peek() && tt.HasText("Cancel Auth")
	})
	if err := tt.Click("Cancel Auth"); err != nil {
		t.Fatalf("Click Cancel Auth: %v", err)
	}
	tt.Frame()
	rCancel := <-cancelCh
	if rCancel.OK || canceled.Load() != beforeCancel+1 {
		t.Fatalf("expected Cancel Auth to reject and invoke cancelOp, resp=%+v", rCancel)
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked elements in askpass view: %v", u)
	}
}
