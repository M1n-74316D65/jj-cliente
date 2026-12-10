// Package jjdl provides an HTTPS-only, SHA-256-verified downloader for official
// Jujutsu (`jj`) release binaries without any UI framework dependencies.
package jjdl

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// PinnedVersion is the default Jujutsu CLI version pinned for verified downloads.
const PinnedVersion = "0.48.0"

// AssetPin describes an official jj release archive and its pinned SHA-256 digest.
type AssetPin struct {
	GOOS          string
	GOARCH        string
	Version       string
	Filename      string
	URL           string
	SHA256        string
	ArchiveFormat string
}

var pinnedAssets = []AssetPin{
	{
		GOOS:          "darwin",
		GOARCH:        "arm64",
		Version:       PinnedVersion,
		Filename:      "jj-v0.48.0-aarch64-apple-darwin.tar.gz",
		URL:           "https://github.com/jj-vcs/jj/releases/download/v0.48.0/jj-v0.48.0-aarch64-apple-darwin.tar.gz",
		SHA256:        "b07c08bb399066b4997322f368a2b55c0cac904e20027a2cd8ba0dbbcca65ede",
		ArchiveFormat: "tar.gz",
	},
	{
		GOOS:          "darwin",
		GOARCH:        "amd64",
		Version:       PinnedVersion,
		Filename:      "jj-v0.48.0-x86_64-apple-darwin.tar.gz",
		URL:           "https://github.com/jj-vcs/jj/releases/download/v0.48.0/jj-v0.48.0-x86_64-apple-darwin.tar.gz",
		SHA256:        "1e7073ad1a591eec68cbdbe00706fcb2f1078505c5f687af3cb3b66e8a8d32f7",
		ArchiveFormat: "tar.gz",
	},
	{
		GOOS:          "linux",
		GOARCH:        "arm64",
		Version:       PinnedVersion,
		Filename:      "jj-v0.48.0-aarch64-unknown-linux-musl.tar.gz",
		URL:           "https://github.com/jj-vcs/jj/releases/download/v0.48.0/jj-v0.48.0-aarch64-unknown-linux-musl.tar.gz",
		SHA256:        "70e76772b37f5ef6bab8f896958b9bff9c9ace880b7219f7ca22a31887603dd9",
		ArchiveFormat: "tar.gz",
	},
	{
		GOOS:          "linux",
		GOARCH:        "amd64",
		Version:       PinnedVersion,
		Filename:      "jj-v0.48.0-x86_64-unknown-linux-musl.tar.gz",
		URL:           "https://github.com/jj-vcs/jj/releases/download/v0.48.0/jj-v0.48.0-x86_64-unknown-linux-musl.tar.gz",
		SHA256:        "8b9f6a597d9c06a6e12cc4462438ce0b19c8bf493344423f8d66a099601ffd2e",
		ArchiveFormat: "tar.gz",
	},
	{
		GOOS:          "windows",
		GOARCH:        "arm64",
		Version:       PinnedVersion,
		Filename:      "jj-v0.48.0-aarch64-pc-windows-msvc.zip",
		URL:           "https://github.com/jj-vcs/jj/releases/download/v0.48.0/jj-v0.48.0-aarch64-pc-windows-msvc.zip",
		SHA256:        "acfdedc29abb097c974c23e4cc964bf8d9a0467afdc2ffbe1bed88038c6a9bc4",
		ArchiveFormat: "zip",
	},
	{
		GOOS:          "windows",
		GOARCH:        "amd64",
		Version:       PinnedVersion,
		Filename:      "jj-v0.48.0-x86_64-pc-windows-msvc.zip",
		URL:           "https://github.com/jj-vcs/jj/releases/download/v0.48.0/jj-v0.48.0-x86_64-pc-windows-msvc.zip",
		SHA256:        "aa752a2ec0f9c71495b7f8a2aaf26c0f5569597a2dcd42b9172089e2da4ca6c5",
		ArchiveFormat: "zip",
	},
}

// SupportedPins returns a copy of all pinned jj release assets.
func SupportedPins() []AssetPin {
	out := make([]AssetPin, len(pinnedAssets))
	copy(out, pinnedAssets)
	return out
}

// LookupPin resolves the pinned jj release asset for goos/goarch.
func LookupPin(goos, goarch string) (AssetPin, error) {
	normOS := strings.ToLower(strings.TrimSpace(goos))
	normArch := strings.ToLower(strings.TrimSpace(goarch))
	for _, pin := range pinnedAssets {
		if pin.GOOS == normOS && pin.GOARCH == normArch {
			return pin, nil
		}
	}
	return AssetPin{}, fmt.Errorf("%w: %s/%s", ErrUnsupportedPlatform, goos, goarch)
}

// BinaryName returns the expected jj executable filename for goos.
func BinaryName(goos string) string {
	if strings.EqualFold(strings.TrimSpace(goos), "windows") {
		return "jj.exe"
	}
	return "jj"
}

// DefaultInstallDir returns the per-user application data directory for the downloaded jj runtime.
func DefaultInstallDir() (string, error) {
	if cfgDir, err := os.UserConfigDir(); err == nil && strings.TrimSpace(cfgDir) != "" {
		return filepath.Join(cfgDir, "jj-cliente", "tools", "jj", PinnedVersion), nil
	}
	if cacheDir, err := os.UserCacheDir(); err == nil && strings.TrimSpace(cacheDir) != "" {
		return filepath.Join(cacheDir, "jj-cliente", "tools", "jj", PinnedVersion), nil
	}
	return filepath.Join(os.TempDir(), "jj-cliente", "tools", "jj", PinnedVersion), nil
}

// DefaultBinaryPath returns the expected default path of the downloaded jj binary,
// or "" if the install directory cannot be determined.
func DefaultBinaryPath() string {
	dir, err := DefaultInstallDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return ""
	}
	return filepath.Join(dir, BinaryName(runtime.GOOS))
}

// NoticeText renders the Apache-2.0 attribution and pinned verification metadata
// stored alongside the downloaded jj executable as NOTICE.
func NoticeText(pin AssetPin) string {
	version := strings.TrimSpace(pin.Version)
	if version == "" {
		version = PinnedVersion
	}
	return fmt.Sprintf(`Jujutsu (jj) %s
Copyright The Jujutsu Authors

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at:

    https://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.

Upstream source: https://github.com/jj-vcs/jj
Downloaded asset: %s
Archive filename: %s
Verified SHA-256: %s

Verification note:
Upstream release jj-vcs/jj v%s does not publish standalone Sigstore
attestation bundle files alongside release archives; archive integrity is
verified before extraction against the SHA-256 digest pinned in jj-cliente over
HTTPS-only transport.
`, version, pin.URL, pin.Filename, strings.ToLower(strings.TrimSpace(pin.SHA256)), version)
}
