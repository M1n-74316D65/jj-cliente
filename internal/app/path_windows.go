//go:build windows

package app

import (
	"os"
	"path/filepath"
	"strings"
)

func envKeyEqual(a, b string) bool {
	return strings.EqualFold(a, b)
}

func normalizePathKey(cleaned string) string {
	return strings.ToLower(cleaned)
}

func shouldPrependDiscovered([]string) bool {
	return false
}

func discoverUserPATH([]string) []string {
	return nil
}

func standardPATHDirs(baseEnv []string) []string {
	userProfile := resolveWindowsProfile(baseEnv)
	localAppData := resolveWindowsLocalAppData(baseEnv, userProfile)
	programFiles := resolveWindowsEnvOrOS(baseEnv, "ProgramFiles")

	var dirs []string
	if cargoHome, ok := lookupEnv(baseEnv, "CARGO_HOME"); ok && strings.TrimSpace(cargoHome) != "" {
		dirs = append(dirs, filepath.Join(cargoHome, "bin"))
	}
	if userProfile != "" {
		dirs = append(dirs, filepath.Join(userProfile, ".cargo", "bin"))
	}
	if scoopDir, ok := lookupEnv(baseEnv, "SCOOP"); ok && strings.TrimSpace(scoopDir) != "" {
		dirs = append(dirs, filepath.Join(scoopDir, "shims"))
	}
	if userProfile != "" {
		dirs = append(dirs, filepath.Join(userProfile, "scoop", "shims"))
	}
	if localAppData != "" {
		dirs = append(dirs,
			filepath.Join(localAppData, "Microsoft", "WinGet", "Links"),
			filepath.Join(localAppData, "Programs", "Jujutsu"),
			filepath.Join(localAppData, "Programs", "Git", "cmd"),
		)
	}
	if programFiles != "" {
		dirs = append(dirs,
			filepath.Join(programFiles, "WinGet", "Links"),
			filepath.Join(programFiles, "Jujutsu"),
			filepath.Join(programFiles, "jj"),
			filepath.Join(programFiles, "Git", "cmd"),
		)
	}
	if choco, ok := lookupEnv(baseEnv, "ChocolateyInstall"); ok && strings.TrimSpace(choco) != "" {
		dirs = append(dirs, filepath.Join(choco, "bin"))
	} else if programData := resolveWindowsEnvOrOS(baseEnv, "ProgramData"); programData != "" {
		dirs = append(dirs, filepath.Join(programData, "chocolatey", "bin"))
	}
	return dirs
}

func resolveWindowsProfile(baseEnv []string) string {
	if profile, ok := lookupEnv(baseEnv, "USERPROFILE"); ok {
		return strings.TrimSpace(profile)
	}
	if home, ok := lookupEnv(baseEnv, "HOME"); ok {
		return strings.TrimSpace(home)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

func resolveWindowsLocalAppData(baseEnv []string, userProfile string) string {
	if dir, ok := lookupEnv(baseEnv, "LOCALAPPDATA"); ok {
		return strings.TrimSpace(dir)
	}
	if userProfile != "" {
		return filepath.Join(userProfile, "AppData", "Local")
	}
	if _, hasProfile := lookupEnv(baseEnv, "USERPROFILE"); hasProfile {
		return ""
	}
	return strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
}

func resolveWindowsEnvOrOS(baseEnv []string, key string) string {
	if val, ok := lookupEnv(baseEnv, key); ok {
		return strings.TrimSpace(val)
	}
	return strings.TrimSpace(os.Getenv(key))
}
