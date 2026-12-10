// Package updater wraps MyGo's signed Ed25519/SHA-256 auto-updater with
// GitHub Releases feed resolution, 24-hour check throttling, and testable
// local N-1 -> N verification backends.
package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
)

const (
	// DefaultGitHubRepo holds releases & update-<target>.json manifests when enabled.
	DefaultGitHubRepo = "M1n-74316D65/jj-cliente"
	// CheckInterval rate-limits automatic startup update checks to at most 1/day.
	CheckInterval = 24 * time.Hour

	// MaxManifestSize bounds downloaded update manifests (1 MiB, matching MyGo).
	MaxManifestSize = 1 << 20
	// MaxArchiveSize bounds downloaded update archives (256 MiB).
	MaxArchiveSize = 256 << 20
)

var (
	// ErrInsecureURL indicates an HTTP (non-HTTPS) or unsafe redirect URL.
	ErrInsecureURL = errors.New("updater: refusing non-HTTPS update URL")
	// ErrInvalidSignature indicates Ed25519 verification failure on an update payload.
	ErrInvalidSignature = errors.New("updater: invalid Ed25519 update signature")
	// ErrUnsafeArchive indicates a tar archive attempted path traversal or unsafe file type.
	ErrUnsafeArchive = errors.New("updater: unsafe update archive entry")
)

// Manifest matches MyGo's signed update-<target>.json format.
type Manifest struct {
	Version   string  `json:"version"`
	Notes     string  `json:"notes,omitempty"`
	Date      string  `json:"date,omitempty"`
	URL       string  `json:"url"`
	Size      int64   `json:"size"`
	Signature string  `json:"signature"`
	Deltas    []Delta `json:"deltas,omitempty"`
}

// Delta describes a signed binary delta archive updating from a prior version.
type Delta struct {
	From      string `json:"from"`
	URL       string `json:"url"`
	Size      int64  `json:"size"`
	Signature string `json:"signature"`
}

// FindDelta returns the delta entry for from, if present.
func (m *Manifest) FindDelta(from string) *Delta {
	for i := range m.Deltas {
		if m.Deltas[i].From == from {
			return &m.Deltas[i]
		}
	}
	return nil
}

// SignDigest returns the base64-encoded Ed25519 signature over a SHA-256 digest.
func SignDigest(priv ed25519.PrivateKey, digest []byte) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(priv, digest))
}

// VerifyDigest verifies a base64-encoded Ed25519 signature over digest using pub.
func VerifyDigest(pub ed25519.PublicKey, digest []byte, sigBase64 string) error {
	if len(pub) != ed25519.PublicKeySize {
		return ErrInvalidSignature
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(sigBase64))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return ErrInvalidSignature
	}
	if !ed25519.Verify(pub, digest, sig) {
		return ErrInvalidSignature
	}
	return nil
}

// VerifyPayload hashes payload with SHA-256 and verifies sigBase64 under pub.
func VerifyPayload(pub ed25519.PublicKey, payload []byte, sigBase64 string) error {
	sum := sha256.Sum256(payload)
	return VerifyDigest(pub, sum[:], sigBase64)
}

// CompareVersions compares two semver strings (ignoring optional leading 'v').
// Returns -1 if a < b, 0 if a == b, and +1 if a > b.
func CompareVersions(a, b string) int {
	pa := parseSemver(a)
	pb := parseSemver(b)
	for i := 0; i < 3; i++ {
		if pa.nums[i] < pb.nums[i] {
			return -1
		}
		if pa.nums[i] > pb.nums[i] {
			return 1
		}
	}
	if pa.pre == pb.pre {
		return 0
	}
	if pa.pre == "" {
		return 1
	}
	if pb.pre == "" {
		return -1
	}
	return strings.Compare(pa.pre, pb.pre)
}

type semver struct {
	nums [3]int
	pre  string
}

func parseSemver(s string) semver {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "v"))
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	var out semver
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		out.pre = s[idx+1:]
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	for i := 0; i < 3 && i < len(parts); i++ {
		n, _ := strconv.Atoi(parts[i])
		out.nums[i] = n
	}
	return out
}

// GitHubReleaseSource resolves update-<goos>-<goarch>.json and asset streams
// from GitHub Releases (or a custom BaseURL in tests) enforcing HTTPS-only transfers.
type GitHubReleaseSource struct {
	Repo              string
	BaseURL           string
	GOOS              string
	GOARCH            string
	AllowLoopbackHTTP bool
	HTTPClient        *http.Client
}

func (s *GitHubReleaseSource) manifestFilename() string {
	goos := s.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	goarch := s.GOARCH
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	return "update-" + goos + "-" + goarch + ".json"
}

func (s *GitHubReleaseSource) manifestURL() string {
	name := s.manifestFilename()
	if strings.TrimSpace(s.BaseURL) != "" {
		return strings.TrimRight(s.BaseURL, "/") + "/" + url.PathEscape(name)
	}
	repo := strings.TrimSpace(s.Repo)
	if repo == "" {
		repo = DefaultGitHubRepo
	}
	return "https://github.com/" + repo + "/releases/latest/download/" + url.PathEscape(name)
}

func (s *GitHubReleaseSource) validateURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return fmt.Errorf("%w: %q", ErrInsecureURL, raw)
	}
	if strings.EqualFold(u.Scheme, "https") {
		return nil
	}
	if s.AllowLoopbackHTTP && strings.EqualFold(u.Scheme, "http") && isLoopbackHost(u.Hostname()) {
		return nil
	}
	return fmt.Errorf("%w: %q", ErrInsecureURL, raw)
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *GitHubReleaseSource) client() *http.Client {
	var base http.Client
	if s.HTTPClient != nil {
		base = *s.HTTPClient
	}
	prevRedirect := base.CheckRedirect
	base.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if err := s.validateURL(req.URL.String()); err != nil {
			return err
		}
		if len(via) >= 10 {
			return errors.New("updater: too many redirects")
		}
		if prevRedirect != nil {
			return prevRedirect(req, via)
		}
		return nil
	}
	return &base
}

// Manifest downloads the platform update manifest.
func (s *GitHubReleaseSource) Manifest(ctx context.Context, _ bool) (io.ReadCloser, error) {
	return s.Open(ctx, s.manifestURL())
}

// Open downloads the update file at rawURL with HTTPS-only enforcement.
func (s *GitHubReleaseSource) Open(ctx context.Context, rawURL string) (io.ReadCloser, error) {
	if err := s.validateURL(rawURL); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "mygo-updater")
	resp, err := s.client().Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("updater: HTTP %d from %s", resp.StatusCode, rawURL)
	}
	return resp.Body, nil
}

// AvailableUpdate describes a verified pending update ready to install.
type AvailableUpdate struct {
	Version string
	Notes   string
	Date    time.Time
	Install func(ctx context.Context, progress func(downloaded, total int64)) error
}

// Backend abstracts update checking and installation (production MyGo vs local test verifier).
type Backend interface {
	Enabled() bool
	Check(ctx context.Context) (*AvailableUpdate, error)
	Relaunch()
}

// MyGoBackend delegates directly to mygo.Updater and mygo.App.
type MyGoBackend struct {
	source mygo.UpdateSource
}

// NewMyGoBackend returns a production Backend backed by mygo.Updater.
// Note: when built without release keys in mygo.json, Enabled() returns false.
func NewMyGoBackend(src mygo.UpdateSource) *MyGoBackend {
	if src != nil {
		mygo.Updater.SetSource(src)
	}
	return &MyGoBackend{source: src}
}

// Enabled reports whether the running binary was built with release keys and is writable.
func (b *MyGoBackend) Enabled() bool {
	return mygo.Updater.Enabled()
}

// Check queries mygo.Updater.Check for a newer signed release.
func (b *MyGoBackend) Check(ctx context.Context) (*AvailableUpdate, error) {
	if b.source != nil {
		mygo.Updater.SetSource(b.source)
	}
	up, err := mygo.Updater.Check(ctx)
	if err != nil || up == nil {
		return nil, err
	}
	return &AvailableUpdate{
		Version: up.Version,
		Notes:   up.Notes,
		Date:    up.Date,
		Install: up.Install,
	}, nil
}

// Relaunch restarts the application after an update install completes.
func (b *MyGoBackend) Relaunch() {
	mygo.App.Relaunch()
}

// LocalVerifierBackend verifies signed Ed25519 manifests and .tar.gz archives
// against an UpdateSource (used for offline N-1 -> N integration tests).
type LocalVerifierBackend struct {
	IsEnabled      bool
	CurrentVersion string
	PublicKey      ed25519.PublicKey
	Source         mygo.UpdateSource
	InstallDir     string
	Relaunched     atomic.Bool
}

// Enabled reports IsEnabled.
func (b *LocalVerifierBackend) Enabled() bool {
	return b != nil && b.IsEnabled
}

// Check downloads and parses the manifest, returning an AvailableUpdate if a newer version exists.
func (b *LocalVerifierBackend) Check(ctx context.Context) (*AvailableUpdate, error) {
	if !b.Enabled() {
		return nil, mygo.ErrUpdatesDisabled
	}
	if b.Source == nil {
		return nil, errors.New("updater: missing update source")
	}
	rc, err := b.Source.Manifest(ctx, false)
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	data, err := io.ReadAll(io.LimitReader(rc, MaxManifestSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxManifestSize {
		return nil, errors.New("updater: manifest exceeds size limit")
	}

	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("updater: decode manifest: %w", err)
	}
	if m.Version == "" || m.URL == "" || m.Signature == "" {
		return nil, errors.New("updater: incomplete manifest")
	}
	if CompareVersions(m.Version, b.CurrentVersion) <= 0 {
		return nil, nil
	}

	dlURL, dlSize, dlSig := m.URL, m.Size, m.Signature
	if d := m.FindDelta(b.CurrentVersion); d != nil && d.URL != "" && d.Signature != "" {
		dlURL, dlSize, dlSig = d.URL, d.Size, d.Signature
	}

	parsedDate, _ := time.Parse(time.RFC3339, m.Date)
	return &AvailableUpdate{
		Version: m.Version,
		Notes:   m.Notes,
		Date:    parsedDate,
		Install: func(installCtx context.Context, progress func(downloaded, total int64)) error {
			stream, err := b.Source.Open(installCtx, dlURL)
			if err != nil {
				return err
			}
			defer stream.Close()

			payload, err := readWithProgress(stream, dlSize, MaxArchiveSize, progress)
			if err != nil {
				return err
			}
			if err := VerifyPayload(b.PublicKey, payload, dlSig); err != nil {
				return err
			}
			return extractSafeTarGz(payload, b.InstallDir)
		},
	}, nil
}

// Relaunch marks Relaunched true for verification in tests.
func (b *LocalVerifierBackend) Relaunch() {
	b.Relaunched.Store(true)
}

func readWithProgress(r io.Reader, expectedTotal, maxBytes int64, progress func(downloaded, total int64)) ([]byte, error) {
	var buf bytes.Buffer
	chunk := make([]byte, 32*1024)
	var totalRead int64
	for {
		n, err := r.Read(chunk)
		if n > 0 {
			totalRead += int64(n)
			if totalRead > maxBytes {
				return nil, errors.New("updater: archive exceeds size limit")
			}
			buf.Write(chunk[:n])
			if progress != nil {
				progress(totalRead, expectedTotal)
			}
		}
		if err == io.EOF {
			return buf.Bytes(), nil
		}
		if err != nil {
			return nil, err
		}
	}
}

func extractSafeTarGz(payload []byte, destDir string) error {
	if strings.TrimSpace(destDir) == "" {
		return errors.New("updater: missing install dir")
	}
	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}
	gz, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("updater: open gzip: %w", err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("updater: read tar: %w", err)
		}
		clean := filepath.Clean(filepath.FromSlash(hdr.Name))
		if clean == "." {
			continue
		}
		if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") || strings.ContainsRune(clean, ':') {
			return fmt.Errorf("%w: %q", ErrUnsafeArchive, hdr.Name)
		}
		target := filepath.Join(absDest, clean)
		rel, err := filepath.Rel(absDest, target)
		if err != nil || strings.HasPrefix(rel, "..") {
			return fmt.Errorf("%w: %q", ErrUnsafeArchive, hdr.Name)
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode) & 0o777
			if mode == 0 {
				mode = 0o755
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			if _, err := io.Copy(f, io.LimitReader(tr, MaxArchiveSize)); err != nil {
				_ = f.Close()
				return err
			}
			if err := f.Close(); err != nil {
				return err
			}
		default:
			return fmt.Errorf("%w: unsupported entry type %d (%q)", ErrUnsafeArchive, hdr.Typeflag, hdr.Name)
		}
	}
}

// Manager coordinates update availability, 24h startup check throttling, and relaunch.
type Manager struct {
	prefs   *app.AppPrefs
	backend Backend
	now     func() time.Time
}

// NewManager creates an update Manager backed by backend and persisting check timestamps in prefs.
func NewManager(prefs *app.AppPrefs, backend Backend) *Manager {
	if prefs == nil {
		prefs = app.NewAppPrefs(app.NewMemoryPrefsStore())
	}
	if backend == nil {
		backend = NewMyGoBackend(&GitHubReleaseSource{})
	}
	return &Manager{
		prefs:   prefs,
		backend: backend,
		now:     time.Now,
	}
}

// Enabled reports whether auto-updates are active for this build/environment.
func (m *Manager) Enabled() bool {
	return m != nil && m.backend != nil && m.backend.Enabled()
}

// SetNow overrides the clock function (primarily for unit tests).
func (m *Manager) SetNow(fn func() time.Time) {
	if m != nil && fn != nil {
		m.now = fn
	}
}

// ShouldAutoCheck reports whether at least CheckInterval has elapsed since LastUpdateCheck.
func (m *Manager) ShouldAutoCheck() bool {
	if !m.Enabled() {
		return false
	}
	last := m.prefs.LastUpdateCheck()
	if last <= 0 {
		return true
	}
	return m.now().Unix()-last >= int64(CheckInterval.Seconds())
}

// CheckAsync checks for updates if Enabled() (and if manual or ShouldAutoCheck()),
// recording LastUpdateCheck and invoking onDone when complete.
func (m *Manager) CheckAsync(ctx context.Context, manual bool, onDone func(*AvailableUpdate, error)) bool {
	if !m.Enabled() {
		if onDone != nil && manual {
			onDone(nil, mygo.ErrUpdatesDisabled)
		}
		return false
	}
	if !manual && !m.ShouldAutoCheck() {
		return false
	}
	_ = m.prefs.SetLastUpdateCheck(m.now().Unix())
	if ctx == nil {
		ctx = context.Background()
	}
	go func() {
		up, err := m.backend.Check(ctx)
		if onDone != nil {
			onDone(up, err)
		}
	}()
	return true
}

// Relaunch restarts the application via the configured backend.
func (m *Manager) Relaunch() {
	if m != nil && m.backend != nil {
		m.backend.Relaunch()
	}
}
