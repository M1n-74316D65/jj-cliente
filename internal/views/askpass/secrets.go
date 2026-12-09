package askpass

import (
	"bytes"
	"errors"
	"strings"
	"sync"

	"github.com/egoist/mygo"
)

const keyringService = "jj-cliente"

// ErrSecretNotFound indicates no credential is saved for the requested key.
var ErrSecretNotFound = errors.New("askpass: secret not found")

// SecretStore persists credentials keyed by host and user.
type SecretStore interface {
	Get(key string) ([]byte, error)
	Set(key string, value []byte) error
	Delete(key string) error
}

// MyGoSecretStore delegates credential storage to the OS keyring via mygo.Secrets.
type MyGoSecretStore struct{}

func (MyGoSecretStore) Get(key string) ([]byte, error) {
	b, err := mygo.Secrets.Service(keyringService).Get(key)
	if err != nil {
		if errors.Is(err, mygo.ErrSecretNotFound) {
			return nil, ErrSecretNotFound
		}
		return nil, err
	}
	return b, nil
}

func (MyGoSecretStore) Set(key string, value []byte) error {
	return mygo.Secrets.Service(keyringService).Set(key, value)
}

func (MyGoSecretStore) Delete(key string) error {
	err := mygo.Secrets.Service(keyringService).Delete(key)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return nil
	}
	return err
}

// MemorySecretStore keeps credentials in memory for a single session.
type MemorySecretStore struct {
	mu   sync.Mutex
	data map[string][]byte
}

// NewMemorySecretStore creates an empty in-memory SecretStore.
func NewMemorySecretStore() *MemorySecretStore {
	return &MemorySecretStore{
		data: make(map[string][]byte),
	}
}

func (m *MemorySecretStore) Get(key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	val, ok := m.data[key]
	if !ok {
		return nil, ErrSecretNotFound
	}
	return bytes.Clone(val), nil
}

func (m *MemorySecretStore) Set(key string, value []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data == nil {
		m.data = make(map[string][]byte)
	}
	m.data[key] = bytes.Clone(value)
	return nil
}

func (m *MemorySecretStore) Delete(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
	return nil
}

// FallbackStore wraps primary and falls back to an in-memory session cache if
// primary returns errors.ErrUnsupported (such as Linux without Secret Service).
type FallbackStore struct {
	mu            sync.Mutex
	primary       SecretStore
	mem           *MemorySecretStore
	usingFallback bool
}

// NewFallbackStore creates a SecretStore backed by primary with session-memory fallback.
func NewFallbackStore(primary SecretStore) *FallbackStore {
	mem := NewMemorySecretStore()
	if primary == nil {
		return &FallbackStore{mem: mem, usingFallback: true}
	}
	if _, ok := primary.(*MemorySecretStore); ok {
		return &FallbackStore{primary: primary, mem: mem}
	}
	return &FallbackStore{
		primary: primary,
		mem:     mem,
	}
}

// UsingMemoryFallback reports whether OS keyring returned ErrUnsupported and
// credentials are currently stored in session memory only.
func (f *FallbackStore) UsingMemoryFallback() bool {
	if f == nil {
		return true
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.usingFallback || f.primary == nil
}

// FallbackNotice returns a user-facing warning when session memory fallback is active.
func (f *FallbackStore) FallbackNotice() string {
	if f.UsingMemoryFallback() {
		return "OS keyring unavailable — credentials cached for this session only"
	}
	return ""
}

func (f *FallbackStore) Get(key string) ([]byte, error) {
	if f == nil {
		return nil, ErrSecretNotFound
	}
	f.mu.Lock()
	if f.usingFallback || f.primary == nil {
		f.mu.Unlock()
		return f.mem.Get(key)
	}
	prim := f.primary
	f.mu.Unlock()

	val, err := prim.Get(key)
	if errors.Is(err, errors.ErrUnsupported) {
		f.mu.Lock()
		f.usingFallback = true
		f.mu.Unlock()
		return f.mem.Get(key)
	}
	return val, err
}

func (f *FallbackStore) Set(key string, value []byte) error {
	if f == nil {
		return nil
	}
	f.mu.Lock()
	if f.usingFallback || f.primary == nil {
		f.mu.Unlock()
		return f.mem.Set(key, value)
	}
	prim := f.primary
	f.mu.Unlock()

	err := prim.Set(key, value)
	if errors.Is(err, errors.ErrUnsupported) {
		f.mu.Lock()
		f.usingFallback = true
		f.mu.Unlock()
		return f.mem.Set(key, value)
	}
	return err
}

func (f *FallbackStore) Delete(key string) error {
	if f == nil {
		return nil
	}
	_ = f.mem.Delete(key)
	f.mu.Lock()
	if f.usingFallback || f.primary == nil {
		f.mu.Unlock()
		return nil
	}
	prim := f.primary
	f.mu.Unlock()

	err := prim.Delete(key)
	if errors.Is(err, errors.ErrUnsupported) {
		f.mu.Lock()
		f.usingFallback = true
		f.mu.Unlock()
		return nil
	}
	return err
}

// SecretKey returns a normalized per-host/per-user storage key.
func SecretKey(host, user string) string {
	h := normalizeHost(host)
	u := strings.TrimSpace(user)
	if u != "" {
		return "jj-cliente:pass:" + h + ":" + u
	}
	return "jj-cliente:pass:" + h
}

// UsernameKey returns a normalized per-host storage key for the last username.
func UsernameKey(host string) string {
	return "jj-cliente:user:" + normalizeHost(host)
}

func normalizeHost(host string) string {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" {
		return "default"
	}
	return h
}
