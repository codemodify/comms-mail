package mailcore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"goframework.io/vfs"
	disk "goframework.io/vfs-source-disk"
	userx "goframework.io/xtend-user"
)

// Socket hardening for comms-maild.
//
// The daemon exposes every account, every message and the send path over
// its socket, so the socket is the boundary:
//
//   - the folder holding it is made 0700 and, where it is this program's
//     own, checked to be the user's on every start;
//   - a lock file keeps a second daemon from taking the path from a
//     running one (vfs-source-disk's Lock: flock, LockFileEx), on every
//     system;
//   - the socket is made 0600, a socket left by a daemon that is gone
//     removed (app-spec's unix transport);
//   - every connection must come from the user (peerAllowed, peer.go,
//     through clienthost's Admit);
//   - the WebSocket, which every user of the machine reaches, wants the
//     token only the user may read (listen.go).

// socketLock is the lock held for the lifetime of a listener. The lock file
// stays when it is released: removing it would let two daemons lock two
// files.
type socketLock struct {
	lock *disk.Lock
}

func (l *socketLock) release() {
	if l == nil || l.lock == nil {
		return
	}
	_ = l.lock.Unlock()
	l.lock = nil
}

// lockSocket takes socket's lock file in folder. ErrDaemonRunning means
// another comms-maild serves that path.
func lockSocket(ctx context.Context, folder *disk.FS, socket string) (*socketLock, error) {
	held, err := folder.Lock(ctx, filepath.Base(socket)+".lock")
	if errors.Is(err, vfs.ErrLocked) {
		return nil, fmt.Errorf("comms-maild: another daemon is already serving %s: %w", socket, ErrDaemonRunning)
	}
	if err != nil {
		return nil, err
	}
	return &socketLock{lock: held.(*disk.Lock)}, nil
}

// prepareSocketDir makes sure the folder holding the socket exists and,
// where it is this program's own, is the user's and theirs alone. A folder
// another user owns would let them put a socket of theirs in its place.
func prepareSocketDir(ctx context.Context, socket string) (*disk.FS, error) {
	dir := filepath.Dir(socket)
	folder, err := disk.Create(dir, 0o700)
	if err != nil {
		return nil, err
	}
	if !isPrivateSocketDir(dir) || folder.Caps().Owner != vfs.Native {
		// A shared root (/tmp, $XDG_RUNTIME_DIR itself) is the system's or
		// the session's: tightening it would break every program using it.
		return folder, nil
	}
	entry, err := folder.Stat(ctx, ".")
	if err != nil {
		folder.Close()
		return nil, err
	}
	me, err := userx.Current()
	if err != nil {
		folder.Close()
		return nil, err
	}
	if entry.Owner != me.Name && entry.Owner != me.EffectiveID {
		folder.Close()
		return nil, fmt.Errorf("comms-maild: socket folder %s is owned by %s, not %s", dir, entry.Owner, me.Name)
	}
	if entry.Mode.Perm()&0o077 != 0 {
		_ = os.Chmod(dir, 0o700)
	}
	return folder, nil
}

// isPrivateSocketDir is true for a folder this program owns alone. Shared
// roots (/tmp, $XDG_RUNTIME_DIR itself) are never chmodded.
func isPrivateSocketDir(dir string) bool {
	clean := filepath.Clean(dir)
	for _, shared := range []string{filepath.Clean(os.TempDir()), "/", "/run", "/var/run"} {
		if clean == shared {
			return false
		}
	}
	if rt := os.Getenv("XDG_RUNTIME_DIR"); rt != "" && clean == filepath.Clean(rt) {
		return false
	}
	return true
}

// DaemonRunning reports whether a comms-maild holds socket's lock now.
func DaemonRunning(socket string) (bool, error) {
	ctx := context.Background()
	folder, err := prepareSocketDir(ctx, socket)
	if err != nil {
		return false, err
	}
	defer folder.Close()
	lock, err := lockSocket(ctx, folder, socket)
	if errors.Is(err, ErrDaemonRunning) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	lock.release()
	return false, nil
}
