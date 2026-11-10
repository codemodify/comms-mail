package mailcore

import (
	"net"
	"path/filepath"
	"testing"
)

// A socket pair in this process: both ends, the one accepted and the one
// dialled, name this process's user, so both pass the same-user check, on
// every system PeerOf covers (on the others the check fails closed, and this
// test says so).
func TestPeerAllowedOnASocketPairOfOurOwn(t *testing.T) {
	if ownUser() == "" {
		t.Fatal("this process's user cannot be read: every peer would be refused")
	}
	ln, err := net.Listen("unix", filepath.Join(t.TempDir(), "p.sock"))
	if err != nil {
		t.Skipf("no Unix sockets here: %v", err)
	}
	defer ln.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			close(accepted)
			return
		}
		accepted <- c
	}()
	dialled, err := net.Dial("unix", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer dialled.Close()
	server, ok := <-accepted
	if !ok {
		t.Fatal("accept failed")
	}
	defer server.Close()
	for name, c := range map[string]net.Conn{"accepted": server, "dialled": dialled} {
		ok, err := peerAllowed(c)
		if err != nil || !ok {
			t.Errorf("the %s end of our own socket pair: allowed %v, %v (own user %q)", name, ok, err, ownUser())
		}
	}

	// A pipe in memory is no socket: nothing to check, as before.
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	if ok, err := peerAllowed(a); err != nil || !ok {
		t.Errorf("a pipe: allowed %v, %v", ok, err)
	}
}
