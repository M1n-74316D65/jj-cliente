//go:build !linux && !darwin && !windows

package bridge

import (
	"fmt"
	"net"
)

func verifyPeer(conn net.Conn) error {
	if _, ok := conn.(*net.UnixConn); !ok {
		return fmt.Errorf("bridge: unexpected connection type %T", conn)
	}
	// On other Unix platforms without portable SO_PEERCRED/LOCAL_PEERCRED,
	// access relies on the 0700 socket directory and constant-time CSPRNG token auth.
	return nil
}
