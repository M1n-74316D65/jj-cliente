package jjdl_test

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/jjdl"
)

func buildTestTarGz(t *testing.T, entries []struct {
	name     string
	typeflag byte
	body     []byte
	linkname string
	mode     int64
}) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		mode := e.mode
		if mode == 0 {
			mode = 0o644
		}
		hdr := &tar.Header{
			Name:     e.name,
			Mode:     mode,
			Size:     int64(len(e.body)),
			Typeflag: e.typeflag,
			Linkname: e.linkname,
		}
		if e.typeflag == tar.TypeDir {
			hdr.Size = 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if len(e.body) > 0 && e.typeflag == tar.TypeReg {
			if _, err := tw.Write(e.body); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:])
}

func buildTestZip(t *testing.T, entries []struct {
	name string
	body []byte
	mode os.FileMode
}) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		hdr := &zip.FileHeader{
			Name:   e.name,
			Method: zip.Deflate,
		}
		if e.mode != 0 {
			hdr.SetMode(e.mode)
		} else {
			hdr.SetMode(0o644)
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(e.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:])
}

func TestLookupPin_SupportedAndUnsupported(t *testing.T) {
	targets := [][2]string{
		{"darwin", "arm64"},
		{"darwin", "amd64"},
		{"linux", "amd64"},
		{"linux", "arm64"},
		{"windows", "amd64"},
		{"windows", "arm64"},
	}
	for _, tc := range targets {
		pin, err := jjdl.LookupPin(tc[0], tc[1])
		if err != nil {
			t.Fatalf("LookupPin(%q, %q) failed: %v", tc[0], tc[1], err)
		}
		if !strings.HasPrefix(pin.URL, "https://github.com/jj-vcs/jj/releases/download/v0.48.0/") {
			t.Fatalf("unexpected URL for %v: %q", tc, pin.URL)
		}
		if len(pin.SHA256) != 64 {
			t.Fatalf("unexpected SHA256 for %v: %q", tc, pin.SHA256)
		}
	}
	if _, err := jjdl.LookupPin("plan9", "386"); !errors.Is(err, jjdl.ErrUnsupportedPlatform) {
		t.Fatalf("expected ErrUnsupportedPlatform, got %v", err)
	}
}

func TestDownload_ValidTarGzAndZip(t *testing.T) {
	tarPayload, tarSum := buildTestTarGz(t, []struct {
		name     string
		typeflag byte
		body     []byte
		linkname string
		mode     int64
	}{
		{name: "jj-v0.48.0/jj", typeflag: tar.TypeReg, body: []byte("#!/bin/sh\necho jj 0.48.0\n"), mode: 0o644},
	})
	zipPayload, zipSum := buildTestZip(t, []struct {
		name string
		body []byte
		mode os.FileMode
	}{
		{name: "jj.exe", body: []byte("MZ-fake-jj"), mode: 0o644},
	})

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/jj.tar.gz":
			_, _ = w.Write(tarPayload)
		case "/jj.zip":
			_, _ = w.Write(zipPayload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// 1. Verified tar.gz over HTTPS.
	destUnix := filepath.Join(t.TempDir(), "unix-bin")
	var progressCount int
	resUnix, err := jjdl.Download(context.Background(), jjdl.Options{
		Pin: jjdl.AssetPin{
			GOOS:          "linux",
			GOARCH:        "amd64",
			Version:       jjdl.PinnedVersion,
			Filename:      "jj-linux.tar.gz",
			URL:           srv.URL + "/jj.tar.gz",
			SHA256:        tarSum,
			ArchiveFormat: "tar.gz",
		},
		InstallDir: destUnix,
		HTTPClient: srv.Client(),
		OnProgress: func(downloaded, _ int64) {
			if downloaded > 0 {
				progressCount++
			}
		},
	})
	if err != nil {
		t.Fatalf("Download(tar.gz) failed: %v", err)
	}
	if progressCount == 0 {
		t.Fatal("expected OnProgress callbacks during download")
	}
	gotBin, err := os.ReadFile(resUnix.BinaryPath)
	if err != nil || !strings.Contains(string(gotBin), "echo jj 0.48.0") {
		t.Fatalf("unexpected installed binary (%v): %q", err, gotBin)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(resUnix.BinaryPath)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o111 == 0 {
			t.Fatalf("expected executable bit set on %s, mode=%v", resUnix.BinaryPath, info.Mode())
		}
	}
	notice, err := os.ReadFile(resUnix.NoticePath)
	if err != nil || !strings.Contains(string(notice), "Apache License") || !strings.Contains(string(notice), tarSum) {
		t.Fatalf("unexpected NOTICE contents (%v): %q", err, notice)
	}

	// 2. Verified zip over HTTPS.
	destWin := filepath.Join(t.TempDir(), "win-bin")
	resWin, err := jjdl.Download(context.Background(), jjdl.Options{
		Pin: jjdl.AssetPin{
			GOOS:          "windows",
			GOARCH:        "amd64",
			Version:       jjdl.PinnedVersion,
			Filename:      "jj-win.zip",
			URL:           srv.URL + "/jj.zip",
			SHA256:        zipSum,
			ArchiveFormat: "zip",
		},
		InstallDir: destWin,
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("Download(zip) failed: %v", err)
	}
	if filepath.Base(resWin.BinaryPath) != "jj.exe" {
		t.Fatalf("expected jj.exe, got %s", resWin.BinaryPath)
	}
}

func TestDownload_RejectsChecksumMismatchHTTPAndRedirects(t *testing.T) {
	tarPayload, tarSum := buildTestTarGz(t, []struct {
		name     string
		typeflag byte
		body     []byte
		linkname string
		mode     int64
	}{
		{name: "jj", typeflag: tar.TypeReg, body: []byte("real"), mode: 0o755},
	})

	httpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(tarPayload)
	}))
	defer httpSrv.Close()

	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/archive.tar.gz":
			_, _ = w.Write(tarPayload)
		case "/redirect-to-http":
			http.Redirect(w, r, httpSrv.URL+"/archive.tar.gz", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer tlsSrv.Close()

	// 1. Wrong SHA-256 fails and places no binary in install dir.
	badDir := filepath.Join(t.TempDir(), "bad-sha")
	_, err := jjdl.Download(context.Background(), jjdl.Options{
		Pin: jjdl.AssetPin{
			GOOS:          "linux",
			Version:       jjdl.PinnedVersion,
			Filename:      "jj.tar.gz",
			URL:           tlsSrv.URL + "/archive.tar.gz",
			SHA256:        strings.Repeat("0", 64),
			ArchiveFormat: "tar.gz",
		},
		InstallDir: badDir,
		HTTPClient: tlsSrv.Client(),
	})
	if !errors.Is(err, jjdl.ErrChecksumMismatch) {
		t.Fatalf("expected ErrChecksumMismatch, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(badDir, "jj")); !os.IsNotExist(statErr) {
		t.Fatalf("expected no jj binary after checksum mismatch, statErr=%v", statErr)
	}

	// 2. Plain HTTP URL rejected when AllowLoopbackHTTP is false.
	_, err = jjdl.Download(context.Background(), jjdl.Options{
		Pin: jjdl.AssetPin{
			GOOS:          "linux",
			Version:       jjdl.PinnedVersion,
			Filename:      "jj.tar.gz",
			URL:           httpSrv.URL + "/archive.tar.gz",
			SHA256:        tarSum,
			ArchiveFormat: "tar.gz",
		},
		InstallDir: filepath.Join(t.TempDir(), "http-reject"),
	})
	if !errors.Is(err, jjdl.ErrInsecureURL) {
		t.Fatalf("expected ErrInsecureURL for HTTP URL, got %v", err)
	}

	// 3. HTTPS -> HTTP redirect rejected even when initial URL is HTTPS.
	_, err = jjdl.Download(context.Background(), jjdl.Options{
		Pin: jjdl.AssetPin{
			GOOS:          "linux",
			Version:       jjdl.PinnedVersion,
			Filename:      "jj.tar.gz",
			URL:           tlsSrv.URL + "/redirect-to-http",
			SHA256:        tarSum,
			ArchiveFormat: "tar.gz",
		},
		InstallDir: filepath.Join(t.TempDir(), "redir-reject"),
		HTTPClient: tlsSrv.Client(),
	})
	if !errors.Is(err, jjdl.ErrInsecureURL) {
		t.Fatalf("expected ErrInsecureURL on HTTPS->HTTP redirect, got %v", err)
	}
}

func TestDownload_RejectsMaliciousArchives(t *testing.T) {
	traversalTar, traversalTarSum := buildTestTarGz(t, []struct {
		name     string
		typeflag byte
		body     []byte
		linkname string
		mode     int64
	}{
		{name: "../escape/jj", typeflag: tar.TypeReg, body: []byte("pwned")},
	})
	absTar, absTarSum := buildTestTarGz(t, []struct {
		name     string
		typeflag byte
		body     []byte
		linkname string
		mode     int64
	}{
		{name: "/tmp/jj", typeflag: tar.TypeReg, body: []byte("pwned")},
	})
	symlinkTar, symlinkTarSum := buildTestTarGz(t, []struct {
		name     string
		typeflag byte
		body     []byte
		linkname string
		mode     int64
	}{
		{name: "jj", typeflag: tar.TypeSymlink, linkname: "/etc/passwd"},
	})
	traversalZip, traversalZipSum := buildTestZip(t, []struct {
		name string
		body []byte
		mode os.FileMode
	}{
		{name: "../../jj.exe", body: []byte("pwned")},
	})
	symlinkZip, symlinkZipSum := buildTestZip(t, []struct {
		name string
		body []byte
		mode os.FileMode
	}{
		{name: "jj.exe", body: []byte("/etc/passwd"), mode: os.ModeSymlink | 0o777},
	})

	cases := []struct {
		name   string
		path   string
		format string
		goos   string
		raw    []byte
		sum    string
	}{
		{"tar-traversal", "/t1.tar.gz", "tar.gz", "linux", traversalTar, traversalTarSum},
		{"tar-abs", "/t2.tar.gz", "tar.gz", "linux", absTar, absTarSum},
		{"tar-symlink", "/t3.tar.gz", "tar.gz", "linux", symlinkTar, symlinkTarSum},
		{"zip-traversal", "/z1.zip", "zip", "windows", traversalZip, traversalZipSum},
		{"zip-symlink", "/z2.zip", "zip", "windows", symlinkZip, symlinkZipSum},
	}

	payloadByPath := make(map[string][]byte, len(cases))
	for _, tc := range cases {
		payloadByPath[tc.path] = tc.raw
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if b, ok := payloadByPath[r.URL.Path]; ok {
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dest := filepath.Join(t.TempDir(), tc.name)
			_, err := jjdl.Download(context.Background(), jjdl.Options{
				Pin: jjdl.AssetPin{
					GOOS:          tc.goos,
					Version:       jjdl.PinnedVersion,
					Filename:      tc.name,
					URL:           srv.URL + tc.path,
					SHA256:        tc.sum,
					ArchiveFormat: tc.format,
				},
				InstallDir: dest,
				HTTPClient: srv.Client(),
			})
			if !errors.Is(err, jjdl.ErrUnsafeArchive) {
				t.Fatalf("%s: expected ErrUnsafeArchive, got %v", tc.name, err)
			}
		})
	}
}
