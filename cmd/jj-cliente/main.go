package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/bridge"
	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/jjdl"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
	"github.com/M1n-74316D65/jj-cliente/internal/views/crashreport"
)

const (
	appVersion       = "v0.1.0"
	jjVersionTimeout = 5 * time.Second
)

type guiLaunchConfig struct {
	Args      []string
	Env       []string
	UserPATH  string
	RepoPath  string
	JJBin     string
	JJVersion jj.Version
	JJOK      bool
	JJStatus  string
	GitBin    string
}

var startGUIFunc = runMyGoWindow

func main() {
	os.Exit(runCLI(os.Args[1:], os.Environ(), os.Stdout, os.Stderr))
}

// prepareGUIEnv returns a sanitized copy of env with leaked bridge and askpass
// variables removed so GUI mode never behaves as a subprocess tool shim.
func prepareGUIEnv(env []string) []string {
	return bridge.StripEnv(env)
}

func runCLI(args []string, env []string, stdout, stderr io.Writer) int {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}

	if isTool, kind, toolArgs, err := parseToolDispatch(args); isTool {
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "jj-cliente: %v\n", err)
			return 2
		}
		return dispatchJJTool(kind, toolArgs, stdout, stderr)
	}

	if len(args) > 0 && (args[0] == "--version" || args[0] == "-version") {
		cleanEnv := prepareGUIEnv(env)
		userPATH := app.ResolveUserPATH(cleanEnv)
		_, jjStatus := resolveJJStatus(userPATH)
		_, _ = fmt.Fprintf(stdout, "jj-cliente %s (%s)\n", appVersion, jjStatus)
		return 0
	}

	cleanEnv := prepareGUIEnv(env)
	userPATH := app.ResolveUserPATH(cleanEnv)
	jjBin, jjVer, jjOK, jjStatus := resolveJJEnv(userPATH)
	gitBin, _ := app.FindGitBinary(userPATH)

	var repoPath string
	for _, a := range args {
		if a != "" && !strings.HasPrefix(a, "-") {
			repoPath = a
			break
		}
	}

	return startGUIFunc(guiLaunchConfig{
		Args:      append([]string(nil), args...),
		Env:       cleanEnv,
		UserPATH:  userPATH,
		RepoPath:  repoPath,
		JJBin:     jjBin,
		JJVersion: jjVer,
		JJOK:      jjOK,
		JJStatus:  jjStatus,
		GitBin:    gitBin,
	}, stderr)
}

func parseToolDispatch(args []string) (isTool bool, kind string, toolArgs []string, err error) {
	if len(args) == 0 {
		return false, "", nil, nil
	}
	if args[0] == "--jj-tool" {
		if len(args) < 2 || strings.TrimSpace(args[1]) == "" {
			return true, "", nil, fmt.Errorf("--jj-tool requires a tool kind")
		}
		return true, args[1], args[2:], nil
	}
	if kindVal, ok := strings.CutPrefix(args[0], "--jj-tool="); ok {
		if strings.TrimSpace(kindVal) == "" {
			return true, "", nil, fmt.Errorf("--jj-tool requires a tool kind")
		}
		return true, kindVal, args[1:], nil
	}
	return false, "", nil, nil
}

func dispatchJJTool(kind string, toolArgs []string, stdout, stderr io.Writer) int {
	switch kind {
	case "diff-dump":
		if len(toolArgs) != 2 {
			_, _ = fmt.Fprintln(stderr, "bridge: diff-dump requires <left> <right> arguments")
			return 2
		}
		if err := bridge.RunDiffDump(toolArgs[0], toolArgs[1], stdout); err != nil {
			_, _ = fmt.Fprintf(stderr, "bridge: diff-dump: %v\n", err)
			return 1
		}
		return 0
	case "diffedit", "merge", "editor":
		return bridge.RunTool(kind, toolArgs)
	default:
		_, _ = fmt.Fprintf(stderr, "jj-cliente: unsupported --jj-tool kind %q\n", kind)
		return 2
	}
}

func resolveJJStatus(userPATH string) (jjBin string, status string) {
	jjBin, _, _, status = resolveJJEnv(userPATH)
	return jjBin, status
}

func resolveJJBinary(customPath, userPATH string) (jjBin string, ver jj.Version, ok bool, status string) {
	trimmed := strings.TrimSpace(customPath)
	if trimmed == "" {
		return resolveJJEnv(userPATH)
	}
	info, err := os.Stat(trimmed)
	if err != nil {
		return trimmed, jj.Version{}, false, fmt.Sprintf("jj unavailable: %v", err)
	}
	if info.IsDir() {
		return trimmed, jj.Version{}, false, "jj unavailable: path is a directory"
	}
	ctx, cancel := context.WithTimeout(context.Background(), jjVersionTimeout)
	defer cancel()

	ver, err = jj.CheckBinaryVersion(ctx, trimmed)
	if err != nil {
		return trimmed, jj.Version{}, false, fmt.Sprintf("jj unavailable: %v", err)
	}
	return trimmed, ver, true, "jj " + ver.String()
}

func resolveJJEnv(userPATH string) (jjBin string, ver jj.Version, ok bool, status string) {
	jjBin, err := app.FindJJBinary(userPATH)
	if err != nil {
		return "", jj.Version{}, false, "jj not found"
	}
	ctx, cancel := context.WithTimeout(context.Background(), jjVersionTimeout)
	defer cancel()

	ver, err = jj.CheckBinaryVersion(ctx, jjBin)
	if err != nil {
		return jjBin, jj.Version{}, false, fmt.Sprintf("jj unavailable: %v", err)
	}
	return jjBin, ver, true, "jj " + ver.String()
}

func sanitizeProcessEnvForGUI(userPATH string) {
	for _, key := range []string{
		bridge.EnvSock,
		bridge.EnvToken,
		bridge.EnvRequestID,
		"GIT_ASKPASS",
		"SSH_ASKPASS",
		"SSH_ASKPASS_REQUIRE",
	} {
		_ = os.Unsetenv(key)
	}
	if userPATH != "" {
		_ = os.Setenv("PATH", userPATH)
	}
}

func runMyGoWindow(cfg guiLaunchConfig, stderr io.Writer) (exitCode int) {
	defer func() {
		if r := recover(); r != nil {
			msg := fmt.Sprintf("jj-cliente panic: %v\n\n%s", r, debug.Stack())
			redacted := app.RedactCrashOutput(msg)
			_ = app.WriteCrashLog(app.DefaultCrashLogPath(), msg)
			_, _ = fmt.Fprint(stderr, redacted)
			exitCode = 1
		}
	}()
	sanitizeProcessEnvForGUI(cfg.UserPATH)
	mygo.App.SetName("jj-cliente")
	mygo.App.SetVersion("0.1.0")
	if !mygo.App.RequestSingleInstanceLock() {
		return 0
	}

	prefs := app.NewAppPrefs(app.MyGoPrefsStore{})
	theme.ApplyStartup(prefs.Theme())
	i18n.SetLocale(prefs.Language())
	if customJJ := strings.TrimSpace(prefs.JJPath()); customJJ != "" {
		if jjBin, jjVer, jjOK, jjStatus := resolveJJBinary(customJJ, cfg.UserPATH); jjOK {
			cfg.JJBin = jjBin
			cfg.JJVersion = jjVer
			cfg.JJOK = true
			cfg.JJStatus = jjStatus
		}
	} else if !cfg.JJOK {
		if dlBin := jjdl.DefaultBinaryPath(); dlBin != "" {
			if jjBin, jjVer, jjOK, jjStatus := resolveJJBinary(dlBin, cfg.UserPATH); jjOK {
				cfg.JJBin = jjBin
				cfg.JJVersion = jjVer
				cfg.JJOK = true
				cfg.JJStatus = jjStatus
			}
		}
	}
	userCfgRoot := jj.DefaultUserConfigRoot(cfg.Env)
	crashPath := app.DefaultCrashLogPath()
	var crashState *crashreport.State
	if pendingCrash, err := app.ReadPendingCrashLog(crashPath); err == nil && pendingCrash != "" {
		crashState = crashreport.NewState(crashPath, pendingCrash, appVersion)
	}
	host := newMyGoHost(cfg, userCfgRoot, crashState)
	mgr := app.NewWindowManager(app.WindowManagerConfig{
		Prefs:          prefs,
		Host:           host,
		UserConfigRoot: userCfgRoot,
	})

	mygo.App.OnSecondInstance(func(args []string, workingDir string) {
		dec := mgr.HandleSecondInstance(args, workingDir)
		if dec.NeedsTrust {
			host.ShowTrustPrompt(mgr, dec.Report)
		} else if dec.Err != nil {
			host.ShowStartError(mgr, dec.Err.Error())
		}
	})

	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		mgr.SetQuitting(true)
	})

	mygo.App.WhenReady(func() {
		if cfg.RepoPath != "" {
			host.RequestOpenRepo(mgr, cfg.RepoPath)
		} else {
			mgr.OpenStartScreen()
		}
	})

	if err := mygo.App.Run(); err != nil {
		redacted := app.RedactCrashOutput(err.Error())
		_ = app.WriteCrashLog(app.DefaultCrashLogPath(), err.Error()+"\n")
		_, _ = fmt.Fprintf(stderr, "jj-cliente: %s\n", redacted)
		return 1
	}
	return 0
}
