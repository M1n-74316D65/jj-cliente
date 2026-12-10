package jjdl

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// MaxArchiveBytes caps downloaded and extracted jj release archive sizes (128 MiB).
const MaxArchiveBytes int64 = 128 << 20

var (
	// ErrInsecureURL indicates an HTTP (non-HTTPS) or invalid URL/redirect.
	ErrInsecureURL = errors.New("jjdl: refusing non-HTTPS download URL")
	// ErrUnsupportedPlatform indicates no pinned jj asset exists for the target OS/arch.
	ErrUnsupportedPlatform = errors.New("jjdl: unsupported platform for jj download")
	// ErrChecksumMismatch indicates the downloaded archive failed pinned SHA-256 verification.
	ErrChecksumMismatch = errors.New("jjdl: SHA-256 checksum mismatch")
	// ErrUnsafeArchive indicates path traversal or unsafe file types inside an archive.
	ErrUnsafeArchive = errors.New("jjdl: unsafe archive entry")
	// ErrBinaryNotFound indicates the verified archive did not contain the jj executable.
	ErrBinaryNotFound = errors.New("jjdl: jj binary not found in archive")
)

// Options configures a verified jj runtime download.
type Options struct {
	Pin               AssetPin
	InstallDir        string
	AllowLoopbackHTTP bool
	HTTPClient        *http.Client
	OnProgress        func(downloaded, total int64)
}

// Result describes a verified installed jj binary and its NOTICE file.
type Result struct {
	BinaryPath string
	NoticePath string
	SHA256     string
	Version    string
}

// Download fetches opts.Pin over HTTPS, verifies its pinned SHA-256 checksum,
// safely extracts the jj binary, clears macOS quarantine if applicable, installs
// it atomically into opts.InstallDir, and writes an Apache-2.0 NOTICE file.
func Download(ctx context.Context, opts Options) (Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	pin := opts.Pin
	if strings.TrimSpace(pin.URL) == "" && strings.TrimSpace(pin.SHA256) == "" {
		resolved, err := LookupPin(runtime.GOOS, runtime.GOARCH)
		if err != nil {
			return Result{}, err
		}
		pin = resolved
	}
	targetOS := strings.TrimSpace(pin.GOOS)
	if targetOS == "" {
		targetOS = runtime.GOOS
	}
	wantHex := strings.ToLower(strings.TrimSpace(pin.SHA256))
	if len(wantHex) != sha256.Size*2 {
		return Result{}, fmt.Errorf("%w: invalid pinned digest length", ErrChecksumMismatch)
	}
	if _, err := hex.DecodeString(wantHex); err != nil {
		return Result{}, fmt.Errorf("%w: invalid pinned hex digest: %v", ErrChecksumMismatch, err)
	}

	installDir := strings.TrimSpace(opts.InstallDir)
	if installDir == "" {
		var err error
		installDir, err = DefaultInstallDir()
		if err != nil {
			return Result{}, err
		}
	}
	absDir, err := filepath.Abs(installDir)
	if err != nil {
		return Result{}, err
	}
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return Result{}, fmt.Errorf("jjdl: create install dir: %w", err)
	}

	if err := validateDownloadURL(pin.URL, opts.AllowLoopbackHTTP); err != nil {
		return Result{}, err
	}

	client := buildHTTPClient(opts.HTTPClient, opts.AllowLoopbackHTTP)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pin.URL, nil)
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("User-Agent", "jj-cliente-jjdl")

	resp, err := client.Do(req)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	if err := validateDownloadURL(resp.Request.URL.String(), opts.AllowLoopbackHTTP); err != nil {
		return Result{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Result{}, fmt.Errorf("jjdl: HTTP %d from %s", resp.StatusCode, pin.URL)
	}

	tmpFile, err := os.CreateTemp(absDir, ".jjdl-archive-*")
	if err != nil {
		return Result{}, err
	}
	tmpArchivePath := tmpFile.Name()
	defer os.Remove(tmpArchivePath)

	gotHex, err := copyWithSHA256(tmpFile, resp.Body, resp.ContentLength, MaxArchiveBytes, opts.OnProgress)
	if closeErr := tmpFile.Close(); err == nil && closeErr != nil {
		err = closeErr
	}
	if err != nil {
		return Result{}, err
	}
	if subtle.ConstantTimeCompare([]byte(gotHex), []byte(wantHex)) != 1 {
		return Result{}, fmt.Errorf("%w: got %s, want %s", ErrChecksumMismatch, gotHex, wantHex)
	}

	stageDir, err := os.MkdirTemp(absDir, ".jjdl-stage-*")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(stageDir)

	format := detectArchiveFormat(pin)
	binName := BinaryName(targetOS)
	var stagedBin string
	switch format {
	case "tar.gz":
		stagedBin, err = extractSafeTarGzFile(tmpArchivePath, stageDir, binName)
	case "zip":
		stagedBin, err = extractSafeZipFile(tmpArchivePath, stageDir, binName)
	default:
		return Result{}, fmt.Errorf("%w: unsupported archive format %q", ErrUnsafeArchive, format)
	}
	if err != nil {
		return Result{}, err
	}
	if stagedBin == "" {
		return Result{}, fmt.Errorf("%w: %s", ErrBinaryNotFound, binName)
	}

	if err := os.Chmod(stagedBin, 0o755); err != nil {
		return Result{}, fmt.Errorf("jjdl: chmod %s: %w", stagedBin, err)
	}
	if err := clearQuarantine(ctx, stagedBin); err != nil {
		return Result{}, err
	}

	finalBin := filepath.Join(absDir, binName)
	if runtime.GOOS == "windows" {
		_ = os.Remove(finalBin)
	}
	if err := os.Rename(stagedBin, finalBin); err != nil {
		return Result{}, fmt.Errorf("jjdl: install binary: %w", err)
	}

	noticePath := filepath.Join(absDir, "NOTICE")
	if err := os.WriteFile(noticePath, []byte(NoticeText(pin)), 0o644); err != nil {
		return Result{}, fmt.Errorf("jjdl: write NOTICE: %w", err)
	}

	version := strings.TrimSpace(pin.Version)
	if version == "" {
		version = PinnedVersion
	}
	return Result{
		BinaryPath: finalBin,
		NoticePath: noticePath,
		SHA256:     gotHex,
		Version:    version,
	}, nil
}

func detectArchiveFormat(pin AssetPin) string {
	if fmtName := strings.ToLower(strings.TrimSpace(pin.ArchiveFormat)); fmtName != "" {
		return fmtName
	}
	lowerName := strings.ToLower(pin.Filename + " " + pin.URL)
	if strings.Contains(lowerName, ".zip") {
		return "zip"
	}
	return "tar.gz"
}

func validateDownloadURL(raw string, allowLoopbackHTTP bool) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return fmt.Errorf("%w: %q", ErrInsecureURL, raw)
	}
	if strings.EqualFold(u.Scheme, "https") {
		return nil
	}
	if allowLoopbackHTTP && strings.EqualFold(u.Scheme, "http") && isLoopbackHost(u.Hostname()) {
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

func buildHTTPClient(base *http.Client, allowLoopbackHTTP bool) *http.Client {
	var c http.Client
	if base != nil {
		c = *base
	}
	prevRedirect := c.CheckRedirect
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if err := validateDownloadURL(req.URL.String(), allowLoopbackHTTP); err != nil {
			return err
		}
		if len(via) >= 10 {
			return errors.New("jjdl: too many redirects")
		}
		if prevRedirect != nil {
			return prevRedirect(req, via)
		}
		return nil
	}
	return &c
}

func copyWithSHA256(dst io.Writer, src io.Reader, expectedTotal, maxBytes int64, onProgress func(downloaded, total int64)) (string, error) {
	hasher := sha256.New()
	buf := make([]byte, 32*1024)
	var total int64
	for {
		n, err := src.Read(buf)
		if n > 0 {
			total += int64(n)
			if total > maxBytes {
				return "", fmt.Errorf("jjdl: download exceeds %d byte limit", maxBytes)
			}
			chunk := buf[:n]
			if _, wErr := hasher.Write(chunk); wErr != nil {
				return "", wErr
			}
			if _, wErr := dst.Write(chunk); wErr != nil {
				return "", wErr
			}
			if onProgress != nil {
				onProgress(total, expectedTotal)
			}
		}
		if err == io.EOF {
			return hex.EncodeToString(hasher.Sum(nil)), nil
		}
		if err != nil {
			return "", err
		}
	}
}

func validateArchiveEntryPath(rawName, absRoot string) (string, error) {
	if strings.TrimSpace(rawName) == "" {
		return "", fmt.Errorf("%w: empty entry path", ErrUnsafeArchive)
	}
	if strings.HasPrefix(rawName, "/") || strings.HasPrefix(rawName, `\`) {
		return "", fmt.Errorf("%w: %q", ErrUnsafeArchive, rawName)
	}
	clean := filepath.Clean(filepath.FromSlash(strings.ReplaceAll(rawName, `\`, "/")))
	if clean == "." {
		return absRoot, nil
	}
	if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || strings.ContainsRune(clean, ':') {
		return "", fmt.Errorf("%w: %q", ErrUnsafeArchive, rawName)
	}
	target := filepath.Join(absRoot, clean)
	rel, err := filepath.Rel(absRoot, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: %q", ErrUnsafeArchive, rawName)
	}
	return target, nil
}

func extractSafeTarGzFile(archivePath, stageDir, targetBinName string) (string, error) {
	absStage, err := filepath.Abs(stageDir)
	if err != nil {
		return "", err
	}
	f, err := os.Open(archivePath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return "", fmt.Errorf("jjdl: open gzip: %w", err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	var foundBin string
	var totalExtracted int64
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return foundBin, nil
		}
		if err != nil {
			return "", fmt.Errorf("jjdl: read tar: %w", err)
		}
		if hdr.Typeflag == tar.TypeXHeader || hdr.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		target, err := validateArchiveEntryPath(hdr.Name, absStage)
		if err != nil {
			return "", err
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if target != absStage {
				if err := os.MkdirAll(target, 0o755); err != nil {
					return "", err
				}
			}
		case tar.TypeReg:
			if target == absStage {
				return "", fmt.Errorf("%w: %q", ErrUnsafeArchive, hdr.Name)
			}
			if hdr.Size < 0 || hdr.Size > MaxArchiveBytes {
				return "", fmt.Errorf("%w: oversized entry %q", ErrUnsafeArchive, hdr.Name)
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return "", err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
			if err != nil {
				return "", err
			}
			n, copyErr := io.Copy(out, io.LimitReader(tr, MaxArchiveBytes-totalExtracted+1))
			closeErr := out.Close()
			if copyErr != nil {
				return "", copyErr
			}
			if closeErr != nil {
				return "", closeErr
			}
			totalExtracted += n
			if totalExtracted > MaxArchiveBytes {
				return "", fmt.Errorf("%w: extracted contents exceed limit", ErrUnsafeArchive)
			}
			if filepath.Base(target) == targetBinName && foundBin == "" {
				foundBin = target
			}
		default:
			return "", fmt.Errorf("%w: unsupported tar entry type %d (%q)", ErrUnsafeArchive, hdr.Typeflag, hdr.Name)
		}
	}
}

func extractSafeZipFile(archivePath, stageDir, targetBinName string) (string, error) {
	absStage, err := filepath.Abs(stageDir)
	if err != nil {
		return "", err
	}
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return "", fmt.Errorf("jjdl: open zip: %w", err)
	}
	defer zr.Close()

	var foundBin string
	var totalExtracted int64
	for _, zf := range zr.File {
		target, err := validateArchiveEntryPath(zf.Name, absStage)
		if err != nil {
			return "", err
		}
		mode := zf.Mode()
		if mode&os.ModeSymlink != 0 || mode&(os.ModeDevice|os.ModeNamedPipe|os.ModeSocket|os.ModeCharDevice) != 0 {
			return "", fmt.Errorf("%w: unsupported zip mode %v (%q)", ErrUnsafeArchive, mode, zf.Name)
		}
		if zf.FileInfo().IsDir() {
			if target != absStage {
				if err := os.MkdirAll(target, 0o755); err != nil {
					return "", err
				}
			}
			continue
		}
		if target == absStage {
			return "", fmt.Errorf("%w: %q", ErrUnsafeArchive, zf.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", err
		}
		rc, err := zf.Open()
		if err != nil {
			return "", err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			_ = rc.Close()
			return "", err
		}
		n, copyErr := io.Copy(out, io.LimitReader(rc, MaxArchiveBytes-totalExtracted+1))
		closeOutErr := out.Close()
		closeInErr := rc.Close()
		if copyErr != nil {
			return "", copyErr
		}
		if closeOutErr != nil {
			return "", closeOutErr
		}
		if closeInErr != nil {
			return "", closeInErr
		}
		totalExtracted += n
		if totalExtracted > MaxArchiveBytes {
			return "", fmt.Errorf("%w: extracted contents exceed limit", ErrUnsafeArchive)
		}
		if filepath.Base(target) == targetBinName && foundBin == "" {
			foundBin = target
		}
	}
	return foundBin, nil
}
