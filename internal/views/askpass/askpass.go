// Package askpass implements Git/SSH askpass prompt classification, bounded retry
// handling, secret persistence with session-memory fallback, and modal UI.
package askpass

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/bridge"
	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
)

// PromptKind classifies an incoming GIT_ASKPASS or SSH_ASKPASS prompt string.
type PromptKind int

const (
	PromptPassword PromptKind = iota
	PromptUsername
	PromptHostKeyYesNo
	PromptGeneric
)

const defaultMaxAttempts = 3

var (
	singleQuotedRe = regexp.MustCompile(`'([^']+)'`)
	sshUserHostRe  = regexp.MustCompile(`^([^\s@:'"]+)@([^\s:'"]+)`)
	sshAuthHostRe  = regexp.MustCompile(`(?i)authenticity of host\s+'([^'\s]+)`)
)

// ClassifyPrompt extracts the prompt kind, normalized host, and optional username
// from Git and OpenSSH askpass prompts.
func ClassifyPrompt(prompt string) (kind PromptKind, host, user string) {
	trimmed := strings.TrimSpace(prompt)
	lower := strings.ToLower(trimmed)

	if strings.Contains(lower, "continue connecting") ||
		strings.Contains(lower, "(yes/no") ||
		strings.Contains(lower, "authenticity of host") {
		if m := sshAuthHostRe.FindStringSubmatch(trimmed); len(m) >= 2 {
			host = strings.TrimSpace(m[1])
		}
		return PromptHostKeyYesNo, host, ""
	}

	host, user = parseHostUserFromPrompt(trimmed)

	if strings.Contains(lower, "username") || strings.Contains(lower, "login") {
		return PromptUsername, host, user
	}
	if strings.Contains(lower, "password") ||
		strings.Contains(lower, "passphrase") ||
		strings.Contains(lower, "pin") ||
		strings.Contains(lower, "token") {
		return PromptPassword, host, user
	}
	return PromptGeneric, host, user
}

func parseHostUserFromPrompt(prompt string) (host, user string) {
	if matches := singleQuotedRe.FindAllStringSubmatch(prompt, -1); len(matches) > 0 {
		q := strings.TrimSpace(matches[len(matches)-1][1])
		if strings.Contains(q, "://") {
			if u, err := url.Parse(q); err == nil {
				if u.Host != "" {
					host = u.Host
				}
				if u.User != nil {
					user = u.User.Username()
				}
				if host != "" {
					return host, user
				}
			}
		}
		if m := sshUserHostRe.FindStringSubmatch(q); len(m) >= 3 {
			return m[2], m[1]
		}
		return q, ""
	}
	if m := sshUserHostRe.FindStringSubmatch(prompt); len(m) >= 3 {
		return m[2], m[1]
	}
	return "", ""
}

// State manages the modal Askpass UI and serializes incoming bridge requests.
type State struct {
	Open     *ui.Signal[bool]
	Prompt   *ui.Signal[string]
	Kind     *ui.Signal[PromptKind]
	Host     *ui.Signal[string]
	User     *ui.Signal[string]
	Value    *ui.Signal[string]
	Remember *ui.Signal[bool]
	Attempt  *ui.Signal[int]
	Notice   *ui.Signal[string]

	MaxAttempts    int
	OnSecretUsed   func(secret string)
	OnPromptOpened func(bridge.Request)

	storeMu sync.RWMutex
	store   *FallbackStore

	turnCh chan struct{}

	mu         sync.Mutex
	replyCh    chan bridge.Response
	onCancelOp func()
	closed     bool
}

// NewState creates an Askpass modal state backed by store (defaulting to MyGoSecretStore + memory fallback).
func NewState(store *FallbackStore) *State {
	if store == nil {
		store = NewFallbackStore(MyGoSecretStore{})
	}
	return &State{
		Open:        ui.NewSignal(false),
		Prompt:      ui.NewSignal(""),
		Kind:        ui.NewSignal(PromptPassword),
		Host:        ui.NewSignal(""),
		User:        ui.NewSignal(""),
		Value:       ui.NewSignal(""),
		Remember:    ui.NewSignal(true),
		Attempt:     ui.NewSignal(1),
		Notice:      ui.NewSignal(""),
		MaxAttempts: defaultMaxAttempts,
		store:       store,
		turnCh:      make(chan struct{}, 1),
	}
}

// Store returns the configured FallbackStore.
func (st *State) Store() *FallbackStore {
	if st == nil {
		return nil
	}
	st.storeMu.RLock()
	s := st.store
	st.storeMu.RUnlock()
	return s
}

// SetStore replaces the active credential store cleanly (useful in isolated tests).
func (st *State) SetStore(store *FallbackStore) {
	if st == nil || store == nil {
		return
	}
	st.storeMu.Lock()
	st.store = store
	st.storeMu.Unlock()
}

func (st *State) maxAttempts() int {
	if st == nil || st.MaxAttempts <= 0 {
		return defaultMaxAttempts
	}
	return st.MaxAttempts
}

// SubmitValue resolves the active askpass prompt with val on the UI thread.
func (st *State) SubmitValue(val string) {
	if st == nil {
		return
	}
	kind := st.Kind.Peek()
	host := st.Host.Peek()
	user := st.User.Peek()
	remember := st.Remember.Peek()

	if kind == PromptPassword || kind == PromptGeneric {
		if st.OnSecretUsed != nil {
			st.OnSecretUsed(val)
		}
	}
	if store := st.Store(); store != nil && remember {
		switch kind {
		case PromptUsername:
			if strings.TrimSpace(val) != "" {
				_ = store.Set(UsernameKey(host), []byte(val))
			}
		case PromptPassword, PromptGeneric:
			_ = store.Set(SecretKey(host, user), []byte(val))
		}
	}

	st.mu.Lock()
	ch := st.replyCh
	st.replyCh = nil
	st.onCancelOp = nil
	st.mu.Unlock()

	st.Value.Set("")
	st.Open.Set(false)

	if ch != nil {
		select {
		case ch <- bridge.Response{OK: true, Value: val}:
		default:
		}
	}
}

// CancelPrompt rejects the active askpass prompt and cancels its owning remote op.
func (st *State) CancelPrompt() {
	if st == nil {
		return
	}
	st.mu.Lock()
	ch := st.replyCh
	cancelOp := st.onCancelOp
	st.replyCh = nil
	st.onCancelOp = nil
	st.mu.Unlock()

	st.Value.Set("")
	st.Open.Set(false)

	if ch != nil {
		select {
		case ch <- bridge.Response{OK: false, Error: "cancelled by user"}:
		default:
		}
	}
	if cancelOp != nil {
		cancelOp()
	}
}

// Close closes the modal and rejects any pending prompt without leaking waiters.
func (st *State) Close() {
	if st == nil {
		return
	}
	st.mu.Lock()
	st.closed = true
	ch := st.replyCh
	cancelOp := st.onCancelOp
	st.replyCh = nil
	st.onCancelOp = nil
	st.mu.Unlock()

	st.Open.Set(false)
	if ch != nil {
		select {
		case ch <- bridge.Response{OK: false, Error: "window closed"}:
		default:
		}
	}
	if cancelOp != nil {
		cancelOp()
	}
}

func (st *State) clearReplyIfSame(target chan bridge.Response) {
	st.mu.Lock()
	if st.replyCh == target {
		st.replyCh = nil
		st.onCancelOp = nil
	}
	st.mu.Unlock()
}

// Session tracks per-operation credential retries and stale-cache eviction.
type Session struct {
	st       *State
	cancelOp func()

	mu           sync.Mutex
	triedCached  map[string]bool
	attempts     map[string]int
	lastUsername map[string]string
}

// NewSession constructs a per-operation Askpass handler bound to st and cancelOp.
func NewSession(st *State, cancelOp func()) *Session {
	return &Session{
		st:           st,
		cancelOp:     cancelOp,
		triedCached:  make(map[string]bool),
		attempts:     make(map[string]int),
		lastUsername: make(map[string]string),
	}
}

// Handle processes a single `{Kind: "askpass"}` bridge request, returning cached
// credentials silently on first attempt or prompting the user via dispatch.
func (sess *Session) Handle(
	hctx context.Context,
	req bridge.Request,
	dispatch func(func()),
) bridge.Response {
	if sess == nil || sess.st == nil {
		return bridge.Response{OK: false, Error: "askpass unavailable"}
	}
	if hctx == nil {
		hctx = context.Background()
	}
	if err := hctx.Err(); err != nil {
		return bridge.Response{OK: false, Error: "bridge cancelled"}
	}

	prompt := strings.TrimSpace(strings.Join(req.Args, " "))
	kind, host, user := ClassifyPrompt(prompt)
	st := sess.st
	store := st.Store()

	sess.mu.Lock()
	if user == "" {
		if prevUser, ok := sess.lastUsername[normalizeHost(host)]; ok {
			user = prevUser
		}
	} else {
		sess.lastUsername[normalizeHost(host)] = user
	}

	var notice string
	maxAtt := st.maxAttempts()

	switch kind {
	case PromptUsername:
		uKey := UsernameKey(host)
		if !sess.triedCached[uKey] {
			sess.triedCached[uKey] = true
			if store != nil {
				if raw, err := store.Get(uKey); err == nil && len(raw) > 0 {
					uVal := string(raw)
					sess.lastUsername[normalizeHost(host)] = uVal
					sess.mu.Unlock()
					return bridge.Response{OK: true, Value: uVal}
				}
			}
		} else {
			if store != nil {
				_ = store.Delete(uKey)
			}
			notice = i18n.TPeek("askpass_retryUsername")
		}

	case PromptPassword, PromptGeneric:
		if kind == PromptPassword {
			sKey := SecretKey(host, user)
			if !sess.triedCached[sKey] {
				sess.triedCached[sKey] = true
				if store != nil {
					if raw, err := store.Get(sKey); err == nil {
						sec := string(raw)
						if st.OnSecretUsed != nil {
							st.OnSecretUsed(sec)
						}
						sess.mu.Unlock()
						return bridge.Response{OK: true, Value: sec}
					}
				}
			} else {
				if store != nil {
					_ = store.Delete(sKey)
				}
				notice = i18n.TPeek("askpass_retryCredential")
			}
		}
	}

	attKey := fmt.Sprintf("%d:%s:%s", kind, normalizeHost(host), user)
	sess.attempts[attKey]++
	attemptNum := sess.attempts[attKey]
	if attemptNum > maxAtt {
		sess.mu.Unlock()
		if sess.cancelOp != nil {
			sess.cancelOp()
		}
		return bridge.Response{
			OK:    false,
			Error: fmt.Sprintf("authentication retry limit (%d) exceeded", maxAtt),
		}
	}
	sess.mu.Unlock()

	if notice == "" && store != nil {
		notice = store.FallbackNotice()
	}

	// Acquire single-dialog turn without holding mu across blocking wait.
	select {
	case st.turnCh <- struct{}{}:
		defer func() { <-st.turnCh }()
	case <-hctx.Done():
		return bridge.Response{OK: false, Error: "bridge cancelled"}
	}

	replyCh := make(chan bridge.Response, 1)
	st.mu.Lock()
	if st.closed {
		st.mu.Unlock()
		return bridge.Response{OK: false, Error: "window closed"}
	}
	st.replyCh = replyCh
	st.onCancelOp = sess.cancelOp
	st.mu.Unlock()

	runUI := dispatch
	if runUI == nil {
		runUI = func(fn func()) { fn() }
	}
	runUI(func() {
		if hctx.Err() != nil {
			st.clearReplyIfSame(replyCh)
			select {
			case replyCh <- bridge.Response{OK: false, Error: "bridge cancelled"}:
			default:
			}
			return
		}
		st.Prompt.Set(prompt)
		st.Kind.Set(kind)
		st.Host.Set(host)
		st.User.Set(user)
		st.Value.Set("")
		st.Remember.Set(kind != PromptHostKeyYesNo)
		st.Attempt.Set(attemptNum)
		st.Notice.Set(notice)
		st.Open.Set(true)
		if st.OnPromptOpened != nil {
			st.OnPromptOpened(req)
		}
	})

	select {
	case resp := <-replyCh:
		if resp.OK && kind == PromptUsername && strings.TrimSpace(resp.Value) != "" {
			sess.mu.Lock()
			sess.lastUsername[normalizeHost(host)] = strings.TrimSpace(resp.Value)
			sess.mu.Unlock()
		}
		return resp
	case <-hctx.Done():
		runUI(func() {
			st.clearReplyIfSame(replyCh)
			st.Value.Set("")
			st.Open.Set(false)
		})
		return bridge.Response{OK: false, Error: "bridge cancelled"}
	}
}

// IsNotFound reports whether err represents a missing credential entry.
func IsNotFound(err error) bool {
	return errors.Is(err, ErrSecretNotFound)
}

// View renders the modal authentication/confirmation Askpass dialog inside ui.Dialog.
func View(st *State) {
	if st == nil {
		return
	}

	ui.Watch(st.Open.Get, func(open, prev bool) {
		if prev && !open {
			st.CancelPrompt()
		}
	})

	ui.Dialog(st.Open, func(panel ui.Element) {
		panel.Style(
			s.Width(520),
			s.MaxWidth(600),
			s.Padding(16),
			s.Gap(10),
			s.Background(s.Palette.Surface),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.BorderStrong),
			s.Radius(10),
		)

		ui.DynamicOn(i18n.Locale.Get, func(string) {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text(func() string {
						switch st.Kind.Get() {
						case PromptHostKeyYesNo:
							return i18n.T("askpass_hostKeyTitle")
						case PromptUsername:
							return i18n.T("askpass_usernameTitle")
						case PromptPassword:
							return i18n.T("askpass_passwordTitle")
						default:
							return i18n.T("askpass_genericTitle")
						}
					}).Style(s.FontSize(16), s.FontWeight(s.Bold))
					ui.Text(func() string {
						host := st.Host.Get()
						att := st.Attempt.Get()
						max := st.maxAttempts()
						if host != "" {
							return i18n.Tf("askpass_hostAttempt", map[string]any{"host": host, "att": att, "max": max})
						}
						return i18n.Tf("askpass_attempt", map[string]any{"att": att, "max": max})
					}).Style(theme.MutedSmall)
				})
				ui.Button(i18n.TPeek("askpass_cancel")).Style(s.Padding(4, 10)).OnClick(st.CancelPrompt)
			})

			ui.Column().Style(
				s.Width(s.Fill),
				s.MaxHeight(120),
				s.Overflow(s.Scroll),
				s.Padding(8, 10),
				s.Background(s.Palette.Background),
				s.BorderWidth(1),
				s.BorderColor(s.Palette.Border),
				s.Radius(6),
			).Children(func() {
				ui.Text(st.Prompt.Get).Style(theme.MonoSmall)
			})

			ui.Show(func() bool { return st.Notice.Get() != "" }, func() {
				ui.Row().Style(
					s.Width(s.Fill),
					s.Padding(6, 10),
					s.Background(theme.WarnBannerBG),
					s.BorderWidth(1),
					s.BorderColor(theme.WarnBannerBorder),
					s.Radius(6),
				).Children(func() {
					ui.Text(st.Notice.Get).Style(s.FontSize(12), s.TextColor(theme.WarnBannerText))
				})
			})

			ui.Show(func() bool { return st.Kind.Get() == PromptPassword }, func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Text(i18n.TPeek("askpass_passwordLabel")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
					ui.TextInput(st.Value).
						Password(true).
						Placeholder(i18n.TPeek("askpass_passwordPlaceholder")).
						OnSubmit(func() {
							st.SubmitValue(st.Value.Peek())
						}).
						Label("Askpass password input").
						Style(s.Width(s.Fill))
				})
			})

			ui.Show(func() bool {
				k := st.Kind.Get()
				return k == PromptUsername || k == PromptGeneric
			}, func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Text(func() string {
						if st.Kind.Get() == PromptUsername {
							return i18n.T("askpass_username")
						}
						return i18n.T("askpass_response")
					}).Style(s.FontSize(12), s.FontWeight(s.Semibold))
					ui.TextInput(st.Value).
						Placeholder(i18n.TPeek("askpass_valuePlaceholder")).
						OnSubmit(func() {
							st.SubmitValue(st.Value.Peek())
						}).
						Label("Askpass text input").
						Style(s.Width(s.Fill))
				})
			})

			ui.Show(func() bool { return st.Kind.Get() != PromptHostKeyYesNo }, func() {
				ui.Checkbox(st.Remember, i18n.TPeek("askpass_remember"))
			})

			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				ui.Show(func() bool { return st.Kind.Get() == PromptHostKeyYesNo }, func() {
					ui.Row().Style(s.Gap(8)).Children(func() {
						ui.Button(i18n.TPeek("askpass_rejectNo")).Style(s.Padding(4, 12)).OnClick(func() {
							st.SubmitValue("no")
						})
						ui.Button(i18n.TPeek("askpass_trustYes")).Style(
							s.Padding(4, 14),
							s.Background(s.Palette.Accent),
							s.TextColor(s.Palette.AccentText),
							s.Radius(5),
						).OnClick(func() {
							st.SubmitValue("yes")
						})
					})
				})
				ui.Show(func() bool { return st.Kind.Get() != PromptHostKeyYesNo }, func() {
					ui.Row().Style(s.Gap(8)).Children(func() {
						ui.Button(i18n.TPeek("askpass_submit")).Style(
							s.Padding(4, 14),
							s.Background(s.Palette.Accent),
							s.TextColor(s.Palette.AccentText),
							s.Radius(5),
						).OnClick(func() {
							st.SubmitValue(st.Value.Peek())
						})
					})
				})
			})
		})
	})
}
