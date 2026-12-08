//go:build windows

package app_test

import (
	"path/filepath"
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
)

func TestResolveUserPATH_WindowsStandardDirs(t *testing.T) {
	root := t.TempDir()
	userProfile := filepath.Join(root, "Users", "alice")
	localAppData := filepath.Join(userProfile, "AppData", "Local")
	programFiles := filepath.Join(root, "Program Files")

	cargoBin := filepath.Join(userProfile, ".cargo", "bin")
	scoopShims := filepath.Join(userProfile, "scoop", "shims")
	wingetLinks := filepath.Join(localAppData, "Microsoft", "WinGet", "Links")
	jujutsuPF := filepath.Join(programFiles, "Jujutsu")

	wantJJ := writeFakeExecutable(t, wingetLinks, "jj")

	got := app.ResolveUserPATH([]string{
		`Path=C:\Windows\System32;c:\windows\system32`,
		"USERPROFILE=" + userProfile,
		"LOCALAPPDATA=" + localAppData,
		"ProgramFiles=" + programFiles,
		"ProgramData=" + filepath.Join(root, "ProgramData"),
	})
	assertNoEmptyOrDuplicateEntries(t, got)

	for _, dir := range []string{cargoBin, scoopShims, wingetLinks, jujutsuPF} {
		if !containsCleanPath(got, dir) {
			t.Fatalf("resolved PATH %q missing Windows standard dir %q", got, dir)
		}
	}

	bin, err := app.FindJJBinary(got)
	if err != nil {
		t.Fatalf("FindJJBinary(%q) failed: %v", got, err)
	}
	if filepath.Clean(bin) != filepath.Clean(wantJJ) {
		t.Fatalf("FindJJBinary = %q, want %q", bin, wantJJ)
	}
}
