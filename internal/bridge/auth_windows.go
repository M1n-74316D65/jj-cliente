//go:build windows

package bridge

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

const maxWindowsUnixSocketPathBytes = 99

func listenBridge(shortDir string) (ln net.Listener, sockAddr, cleanupDir string, err error) {
	candidates := []string{
		shortDir,
		os.TempDir(),
	}

	seen := make(map[string]struct{}, len(candidates))
	for _, base := range candidates {
		if base == "" {
			continue
		}
		clean, absErr := filepath.Abs(base)
		if absErr != nil {
			continue
		}
		if _, dup := seen[clean]; dup {
			continue
		}
		seen[clean] = struct{}{}

		if len(clean)+16 > maxWindowsUnixSocketPathBytes {
			continue
		}

		dir, mkErr := os.MkdirTemp(clean, "jjc-")
		if mkErr != nil {
			continue
		}
		if daclErr := restrictPathToCurrentUser(dir); daclErr != nil {
			_ = os.RemoveAll(dir)
			continue
		}

		sockPath := filepath.Join(dir, "b.sock")
		if len(sockPath) > maxWindowsUnixSocketPathBytes {
			sockPath = filepath.Join(dir, "s")
		}
		if len(sockPath) > maxWindowsUnixSocketPathBytes {
			_ = os.RemoveAll(dir)
			continue
		}

		l, listenErr := net.Listen("unix", sockPath)
		if listenErr != nil {
			_ = os.RemoveAll(dir)
			continue
		}
		_ = restrictPathToCurrentUser(sockPath)
		return l, sockPath, dir, nil
	}

	// Fallback to loopback TCP protected by CSPRNG token authentication.
	l, tcpErr := net.Listen("tcp", "127.0.0.1:0")
	if tcpErr != nil {
		return nil, "", "", fmt.Errorf("bridge: listen AF_UNIX and loopback TCP fallback failed: %w", tcpErr)
	}
	return l, "tcp://" + l.Addr().String(), "", nil
}

func dialBridge(sockAddr string) (net.Conn, error) {
	if strings.HasPrefix(sockAddr, "tcp://") {
		return net.DialTimeout("tcp", strings.TrimPrefix(sockAddr, "tcp://"), 5*time.Second)
	}
	return net.DialTimeout("unix", sockAddr, 5*time.Second)
}

func verifyPeer(conn net.Conn) error {
	switch c := conn.(type) {
	case *net.UnixConn:
		// Protected by current-user-only DACL on socket directory/file plus CSPRNG token auth.
		return nil
	case *net.TCPConn:
		addr, ok := c.RemoteAddr().(*net.TCPAddr)
		if !ok || !addr.IP.IsLoopback() {
			return fmt.Errorf("bridge: non-loopback TCP peer %v rejected", c.RemoteAddr())
		}
		return nil
	default:
		return fmt.Errorf("bridge: unexpected connection type %T", conn)
	}
}

func restrictPathToCurrentUser(path string) error {
	tu, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return fmt.Errorf("get token user: %w", err)
	}
	if tu == nil || tu.User.Sid == nil {
		return fmt.Errorf("empty token user SID")
	}
	sddl := fmt.Sprintf("D:P(A;OICI;GA;;;%s)", tu.User.Sid.String())
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return fmt.Errorf("parse security descriptor: %w", err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("extract DACL: %w", err)
	}
	err = windows.SetNamedSecurityInfo(
		path,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil,
		nil,
		dacl,
		nil,
	)
	runtime.KeepAlive(sd)
	if err != nil {
		return fmt.Errorf("set named security info: %w", err)
	}
	return nil
}
