package mailcore

import (
	"net"
	"sync"

	connections "goframework.io/networking-connections"
	userx "goframework.io/xtend-user"
)

// ownUser is the user this process runs as, in the form PeerOf names a
// peer's (decimal on Unix, the SID on Windows); empty if it cannot be read,
// which lets nobody in.
var ownUser = sync.OnceValue(func() string {
	me, _ := userx.Current() // EffectiveID is set even when the groups fail
	return me.EffectiveID
})

// peerAllowed reports whether conn's peer runs as this process's user, as
// the system recorded it when the connection was made (connections.PeerOf:
// Linux, the BSDs, macOS, Windows). Root is allowed too (it can read the
// files anyway). A system that cannot say who is there lets nobody in.
func peerAllowed(conn net.Conn) (bool, error) {
	if _, ok := conn.(*net.UnixConn); !ok {
		// Not a unix socket (tests may use a pipe): nothing to check.
		return true, nil
	}
	peer, err := connections.PeerOf(conn)
	if err != nil {
		return false, err
	}
	return peerIsUser(peer), nil
}

// peerIsUser reports whether peer, as the system recorded it, runs as this
// process's user or as root.
func peerIsUser(peer connections.Peer) bool {
	me := ownUser()
	return peer.UID != "" && me != "" && (peer.UID == me || peer.UID == "0")
}
