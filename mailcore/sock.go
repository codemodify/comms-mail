package mailcore

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	disk "goframework.io/vfs-source-disk"
)

// Env vars for comms-maild / comms-mail.
const (
	EnvMail = "COMMS_MAIL"      // unset: empty LocalStore | memory | imap
	EnvSock = "COMMS_MAIL_SOCK" // Unix socket path
	EnvHost = "COMMS_MAIL_HOST"
	EnvUser = "COMMS_MAIL_USER"
	EnvPass = "COMMS_MAIL_PASS"
	EnvTLS  = "COMMS_MAIL_TLS"
	EnvName = "COMMS_MAIL_NAME"
)

// DefaultSocket is the comms-maild listen path: COMMS_MAIL_SOCK
// overrides; else comms-maild.sock in comms-mail's own runtime folder
// (vfs-source-disk's UserPlaces Runtime: $XDG_RUNTIME_DIR/comms-mail, else
// a per-uid folder in the temp folder), its token and the web UI's key
// beside it (RuntimeFile), never at the top of $XDG_RUNTIME_DIR (the
// owner, 2026-11-26); where its path would not fit a socket's, a short
// folder of the user's (disk.SocketFolder).
func DefaultSocket() string {
	if p := os.Getenv(EnvSock); p != "" {
		return p
	}
	if places, err := disk.UserPlaces(PlacesName); err == nil {
		// a folder where the socket's whole path fits (vfs-source-disk's
		// SocketFolder, R411: Windows' %TEMP% and macOS' $TMPDIR may be
		// too deep), the same for the daemon and every front end
		folder, err := disk.SocketFolder(places.Runtime, len("comms-maild.sock"))
		if err != nil {
			folder = places.Runtime // listening there says why
		}
		return filepath.Join(folder, "comms-maild.sock")
	}
	return filepath.Join(os.TempDir(), "comms-mail-"+strconv.Itoa(os.Getuid()), "comms-maild.sock")
}

// OpenStore selects the disk+IMAP/POP3 LocalStore, or MemoryStore when asked.
//
//	COMMS_MAIL=memory|demo|mem  — seeded in-memory dogfood (explicit only)
//	COMMS_MAIL=imap             — LocalStore from env and/or mail.json
//	unset + config file        — LocalStore (real accounts)
//	unset + no config          — empty LocalStore (no demo accounts)
func OpenStore() (Store, error) {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(EnvMail))) {
	case "memory", "demo", "mem":
		return NewDemoStore(), nil
	case "imap":
		cfg, err := ConfigFromEnv()
		if err != nil {
			if file, ferr := LoadConfig(); ferr == nil && len(file.Accounts) > 0 {
				cfg = file
				err = nil
			}
		}
		if err != nil {
			s := NewIMAPStoreFromEnv()
			return s, err
		}
		if file, ferr := LoadConfig(); ferr == nil && len(file.Accounts) > 0 {
			cfg.Accounts = append(file.Accounts, cfg.Accounts...)
		}
		return NewLocalStore(cfg)
	default:
		if cfg, err := LoadConfig(); err == nil && len(cfg.Accounts) > 0 {
			return NewLocalStore(cfg)
		}
		if os.Getenv(EnvMail) != "" {
			return nil, fmt.Errorf("COMMS_MAIL=%s: want memory or imap", os.Getenv(EnvMail))
		}
		return NewLocalStore(MailConfig{})
	}
}

// StartDemo runs comms-maild in-process on a temp socket with the seeded
// MemoryStore (screenshots / COMMS_MAIL=memory dogfood).
func StartDemo(ctx context.Context) (socket string, stop func(), err error) {
	return startStore(ctx, NewDemoStore())
}

// StartEmpty runs comms-maild with an empty MemoryStore (no demo accounts).
func StartEmpty(ctx context.Context) (socket string, stop func(), err error) {
	return startStore(ctx, NewMemoryStore(time.Time{}))
}

// StartStore runs comms-maild over store on a disposable socket, the way
// StartDemo does for the demo store: for tests that need a daemon which
// behaves a particular way (slow, failing) behind a real connection.
func StartStore(ctx context.Context, store Store) (socket string, stop func(), err error) {
	return startStore(ctx, store)
}

func startStore(ctx context.Context, store Store) (socket string, stop func(), err error) {
	dir, err := os.MkdirTemp("", "comms-maild-")
	if err != nil {
		return "", nil, err
	}
	socket = filepath.Join(dir, "comms-maild.sock")
	ctx, cancel := context.WithCancel(ctx)
	listener, err := Listen(ctx, socket, store, ListenOptions{})
	if err != nil {
		cancel()
		_ = os.RemoveAll(dir)
		return "", nil, err
	}
	done := make(chan error, 1)
	go func() { done <- listener.Serve(ctx) }()
	stop = func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
		_ = os.RemoveAll(dir)
	}
	return socket, stop, nil
}
