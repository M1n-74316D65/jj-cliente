//go:build darwin

package bridge

import (
	"fmt"
	"net"
	"os"

	"golang.org/x/sys/unix"
)

func verifyPeer(conn net.Conn) error {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return fmt.Errorf("bridge: unexpected connection type %T", conn)
	}
	sc, err := uc.SyscallConn()
	if err != nil {
		return fmt.Errorf("bridge: syscall conn: %w", err)
	}
	var cred *unix.Xucred
	var sockErr error
	if err := sc.Control(func(fd uintptr) {
		cred, sockErr = unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
	}); err != nil {
		return fmt.Errorf("bridge: control unix conn: %w", err)
	}
	if sockErr != nil {
		return fmt.Errorf("bridge: LOCAL_PEERCRED: %w", sockErr)
	}
	uid := os.Getuid()
	euid := os.Geteuid()
	if int(cred.Uid) != uid && int(cred.Uid) != euid {
		return fmt.Errorf("bridge: peer uid %d does not match process uid %d/%d", cred.Uid, uid, euid)
	}
	return nil
}
