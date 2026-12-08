package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/bridge"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

const (
	appVersion       = "v0.1.0"
	jjVersionTimeout = 5 * time.Second
)

type guiLaunchConfig struct {
	Args     []string
	Env      []string
	UserPATH string
	RepoPath string
	JJBin    string
	JJStatus string
}

var startGUIFunc = runMyGoWindow

var (
	smokePageStyle   = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(12), s.Padding(24))
	smokeTitleStyle  = s.Of(s.FontSize(24), s.FontWeight(s.Bold))
	smokeStatusStyle = s.TextColor(s.Palette.TextMuted)
)

func main() {
	os.Exit(runCLI(os.Args[1:], os.Environ(), os.Stdout, os.Stderr))
}

// prepareGUIEnv returns a sanitized copy of env with leaked bridge and askpass
// variables removed so GUI mode never behaves as a subprocess tool shim.
func prepareGUIEnv(env []string) []string {
	return bridge.StripEnv(env)
}

func smokeView(jjStatus string) func() {
	return func() {
		ui.Column().Style(smokePageStyle).Children(func() {
			ui.Text("jj-cliente").Style(smokeTitleStyle)
			ui.Text(jjStatus).Style(smokeStatusStyle)
		})
	}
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
	jjBin, jjStatus := resolveJJStatus(userPATH)

	var repoPath string
	for _, a := range args {
		if a != "" && !strings.HasPrefix(a, "-") {
			repoPath = a
			break
		}
	}

	return startGUIFunc(guiLaunchConfig{
		Args:     append([]string(nil), args...),
		Env:      cleanEnv,
		UserPATH: userPATH,
		RepoPath: repoPath,
		JJBin:    jjBin,
		JJStatus: jjStatus,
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
	jjBin, err := app.FindJJBinary(userPATH)
	if err != nil {
		return "", "jj not found"
	}
	ctx, cancel := context.WithTimeout(context.Background(), jjVersionTimeout)
	defer cancel()

	ver, err := jj.CheckBinaryVersion(ctx, jjBin)
	if err != nil {
		return jjBin, fmt.Sprintf("jj unavailable: %v", err)
	}
	return jjBin, "jj " + ver.String()
}

func sanitizeProcessEnvForGUI(userPATH string) {
	for _, key := range []string{
		bridge.EnvSock,
		bridge.EnvToken,
		bridge.EnvRequestID,
		"GIT_ASKPASS",
		"SSH_ASKPASS",
	} {
		_ = os.Unsetenv(key)
	}
	if userPATH != "" {
		_ = os.Setenv("PATH", userPATH)
	}
}

func runMyGoWindow(cfg guiLaunchConfig, stderr io.Writer) int {
	sanitizeProcessEnvForGUI(cfg.UserPATH)
	mygo.App.SetName("jj-cliente")
	mygo.App.SetVersion("0.1.0")
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:     "jj-cliente",
			Width:     640,
			Height:    420,
			MinWidth:  400,
			MinHeight: 280,
			Content:   ui.View(smokeView(cfg.JJStatus)),
		})
	})
	if err := mygo.App.Run(); err != nil {
		_, _ = fmt.Fprintf(stderr, "jj-cliente: %v\n", err)
		return 1
	}
	return 0
}
