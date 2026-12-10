package updater_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/updater"
)

func buildTestTarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for name, content := range files {
		hdr := &tar.Header{
			Name: name,
			Mode: 0o755,
			Size: int64(len(content)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestUpdater_DisabledInUnsignedDevBuild(t *testing.T) {
	if mygo.Updater.Enabled() {
		t.Fatalf("expected mygo.Updater.Enabled() == false in unsigned/dev build")
	}

	prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
	mgr := updater.NewManager(prefs, updater.NewMyGoBackend(nil))
	if mgr.Enabled() {
		t.Fatalf("expected Manager.Enabled() == false when release keys are absent")
	}
	if mgr.ShouldAutoCheck() {
		t.Fatalf("expected ShouldAutoCheck() == false when disabled")
	}
	if started := mgr.CheckAsync(t.Context(), false, nil); started {
		t.Fatalf("expected startup CheckAsync to be a no-op when disabled")
	}

	var gotErr error
	if started := mgr.CheckAsync(t.Context(), true, func(_ *updater.AvailableUpdate, err error) {
		gotErr = err
	}); started || !errors.Is(gotErr, mygo.ErrUpdatesDisabled) {
		t.Fatalf("expected manual check disabled error, started=%v err=%v", started, gotErr)
	}
}

func TestUpdater_LocalSignedUpgradeFlowTamperCheckAndThrottle(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, wrongPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	archiveV2 := buildTestTarGz(t, map[string]string{
		"jj-cliente": "binary-v0.2.0-signed",
	})
	sumV2 := sha256.Sum256(archiveV2)
	sigV2 := updater.SignDigest(priv, sumV2[:])
	badSig := updater.SignDigest(wrongPriv, sumV2[:])

	var serveTampered atomic.Bool
	var useBadKeySig atomic.Bool
	var manifestVer atomic.Value
	manifestVer.Store("0.2.0")

	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/archive-v0.2.0.tar.gz":
			if serveTampered.Load() {
				_, _ = w.Write([]byte("tampered-payload"))
				return
			}
			_, _ = w.Write(archiveV2)
		default:
			sig := sigV2
			if useBadKeySig.Load() {
				sig = badSig
			}
			m := updater.Manifest{
				Version:   manifestVer.Load().(string),
				Notes:     "- Improved speed",
				Date:      "2026-12-10T01:00:00Z",
				URL:       srv.URL + "/archive-v0.2.0.tar.gz",
				Size:      int64(len(archiveV2)),
				Signature: sig,
			}
			_ = json.NewEncoder(w).Encode(m)
		}
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	installDir := t.TempDir()
	src := &updater.GitHubReleaseSource{
		BaseURL:           srv.URL,
		AllowLoopbackHTTP: true,
	}
	backend := &updater.LocalVerifierBackend{
		IsEnabled:      true,
		CurrentVersion: "0.1.0",
		PublicKey:      pub,
		Source:         src,
		InstallDir:     installDir,
	}

	prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
	mgr := updater.NewManager(prefs, backend)
	now := time.Unix(1_700_000_000, 0)
	mgr.SetNow(func() time.Time { return now })

	if !mgr.ShouldAutoCheck() {
		t.Fatalf("expected ShouldAutoCheck() true on first run")
	}

	// 1. N-1 (0.1.0) -> N (0.2.0) signed install succeeds with progress callbacks.
	ch := make(chan *updater.AvailableUpdate, 1)
	errCh := make(chan error, 1)
	if started := mgr.CheckAsync(t.Context(), false, func(up *updater.AvailableUpdate, err error) {
		errCh <- err
		ch <- up
	}); !started {
		t.Fatalf("expected initial CheckAsync to start")
	}
	if checkErr := <-errCh; checkErr != nil {
		t.Fatalf("CheckAsync failed: %v", checkErr)
	}
	up := <-ch
	if up == nil || up.Version != "0.2.0" {
		t.Fatalf("expected update 0.2.0, got %+v", up)
	}

	var progCalls int
	if err := up.Install(t.Context(), func(dl, total int64) {
		if dl > 0 && total == int64(len(archiveV2)) {
			progCalls++
		}
	}); err != nil {
		t.Fatalf("signed Install failed: %v", err)
	}
	if progCalls == 0 {
		t.Fatalf("expected progress callback notifications during install")
	}
	gotBin, err := os.ReadFile(filepath.Join(installDir, "jj-cliente"))
	if err != nil || string(gotBin) != "binary-v0.2.0-signed" {
		t.Fatalf("installed payload mismatch: %q err=%v", string(gotBin), err)
	}

	mgr.Relaunch()
	if !backend.Relaunched.Load() {
		t.Fatalf("expected Relaunch() to invoke backend")
	}

	// 2. Verify 24h auto-check throttling.
	if mgr.ShouldAutoCheck() {
		t.Fatalf("expected ShouldAutoCheck() false immediately after check")
	}
	now = now.Add(23 * time.Hour)
	if mgr.ShouldAutoCheck() {
		t.Fatalf("expected ShouldAutoCheck() false after 23h")
	}
	now = now.Add(2 * time.Hour)
	if !mgr.ShouldAutoCheck() {
		t.Fatalf("expected ShouldAutoCheck() true after 25h")
	}

	// 3. Reject tampered archive bytes cleanly.
	serveTampered.Store(true)
	upBad, err := backend.Check(t.Context())
	if err != nil || upBad == nil {
		t.Fatalf("Check before tamper install failed: %v", err)
	}
	if err := upBad.Install(t.Context(), nil); !errors.Is(err, updater.ErrInvalidSignature) {
		t.Fatalf("expected ErrInvalidSignature on tampered archive, got %v", err)
	}
	serveTampered.Store(false)

	// 4. Reject signature produced by wrong Ed25519 private key.
	useBadKeySig.Store(true)
	upWrongKey, err := backend.Check(t.Context())
	if err != nil || upWrongKey == nil {
		t.Fatalf("Check before wrong-key install failed: %v", err)
	}
	if err := upWrongKey.Install(t.Context(), nil); !errors.Is(err, updater.ErrInvalidSignature) {
		t.Fatalf("expected ErrInvalidSignature for untrusted key, got %v", err)
	}
	useBadKeySig.Store(false)

	// 5. Same or older version yields nil update.
	manifestVer.Store("0.1.0")
	if sameUp, err := backend.Check(t.Context()); err != nil || sameUp != nil {
		t.Fatalf("expected nil update for same version 0.1.0, got %+v err=%v", sameUp, err)
	}

	// 6. Reject non-loopback HTTP manifest/archive URLs.
	httpsOnly := &updater.GitHubReleaseSource{BaseURL: "http://example.com/updates"}
	if _, err := httpsOnly.Manifest(context.Background(), false); !errors.Is(err, updater.ErrInsecureURL) {
		t.Fatalf("expected ErrInsecureURL for non-loopback http:// URL, got %v", err)
	}
}
