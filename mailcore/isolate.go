package mailcore

import (
	"os"
	"path/filepath"
	"strings"
)

// IsolateTestEnv points mail config, cache, chrome prefs, and runtime
// sockets at dir and forces the in-memory backend.
//
// It never reads the user's ~/.config/comms-mail/mail.json (HOME and
// USERPROFILE are moved to dir/home) or connects to
// a live IMAP/POP3 account. Automated tests and uitest-driver MUST call
// this (or IsolateTestEnvTB) before constructing Mail UI.
func IsolateTestEnv(dir string) error {
	if dir == "" {
		return os.ErrInvalid
	}
	cfg := filepath.Join(dir, "config")
	data := filepath.Join(dir, "data")
	run := filepath.Join(dir, "run")
	home := filepath.Join(dir, "home")
	for _, p := range []string{cfg, data, run, home} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			return err
		}
	}
	// a home of its own: ConfigDir and DataDir follow HOME (USERPROFILE on
	// Windows) alone, as goframework's UserPlaces does; XDG_CONFIG_HOME
	// stays for desktop-ui's look.json
	_ = os.Setenv("HOME", home)
	_ = os.Setenv("USERPROFILE", home)
	_ = os.Setenv("XDG_CONFIG_HOME", cfg)
	_ = os.Setenv("XDG_DATA_HOME", data)
	_ = os.Setenv("XDG_RUNTIME_DIR", run)
	_ = os.Setenv(EnvConfig, filepath.Join(cfg, "no-user-mail.json"))
	_ = os.Setenv(EnvData, data)
	_ = os.Setenv(EnvMail, "memory")
	_ = os.Setenv("COMMS_MAIL_NO_OPEN", "1")
	_ = os.Setenv("COMMS_MAIL_NO_NOTIFY", "1")
	_ = os.Setenv(EnvDNS, "127.0.0.1:1") // never the real resolver
	_ = os.Unsetenv(EnvSock)
	_ = os.Unsetenv(EnvHost)
	_ = os.Unsetenv(EnvUser)
	_ = os.Unsetenv(EnvPass)
	_ = os.Unsetenv(EnvSMTPHost)
	_ = os.Unsetenv(EnvXOAuth)
	_ = os.Setenv("GOFRAMEWORK_SYSTEM_OPEN", "off") // no browser, ever
	for _, v := range oauthClientEnv {
		_ = os.Unsetenv(v) // a developer's own client ids stay out of tests
	}
	// The desktop session bus leads to the user's real keyring: tests get
	// a bus address that leads nowhere (a test that needs a keyring starts
	// a private bus with a fake one).
	_ = os.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+filepath.Join(run, "no-session-bus"))
	// And secretvault's socket to the user's real vault: nowhere, unless
	// a test starts a fake one.
	_ = os.Setenv("SECRETVAULT_SOCK", filepath.Join(run, "no-secretvault.sock"))
	vaultKDF = testVaultKDF
	return nil
}

// envTB is the testing.TB subset IsolateTestEnvTB needs.
type envTB interface {
	Helper()
	TempDir() string
	Setenv(key, value string)
	Fatal(args ...any)
}

// IsolateTestEnvTB isolates mail I/O for a Go test and restores env on cleanup.
func IsolateTestEnvTB(t envTB) {
	t.Helper()
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config")
	data := filepath.Join(dir, "data")
	run := filepath.Join(dir, "run")
	home := filepath.Join(dir, "home")
	for _, p := range []string{cfg, data, run, home} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home) // ConfigDir and DataDir follow HOME alone
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_RUNTIME_DIR", run)
	t.Setenv(EnvConfig, filepath.Join(cfg, "no-user-mail.json"))
	t.Setenv(EnvData, data)
	t.Setenv(EnvMail, "memory")
	t.Setenv("COMMS_MAIL_NO_OPEN", "1")
	t.Setenv("COMMS_MAIL_NO_NOTIFY", "1")
	t.Setenv(EnvDNS, "127.0.0.1:1") // never the real resolver
	t.Setenv(EnvSock, "")
	t.Setenv(EnvHost, "")
	t.Setenv(EnvUser, "")
	t.Setenv(EnvPass, "")
	t.Setenv(EnvSMTPHost, "")
	t.Setenv(EnvXOAuth, "")
	t.Setenv("GOFRAMEWORK_SYSTEM_OPEN", "off")
	for _, v := range oauthClientEnv {
		t.Setenv(v, "")
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+filepath.Join(run, "no-session-bus"))
	t.Setenv("SECRETVAULT_SOCK", filepath.Join(run, "no-secretvault.sock"))
	vaultKDF = testVaultKDF
}

// IsDisposableMailSocket reports whether socket was created by StartDemo /
// StartEmpty (temp dir named comms-maild-*). The user's default daemon
// socket (XDG_RUNTIME_DIR/comms-maild.sock or /tmp/comms-maild-<uid>.sock)
// is not disposable.
func IsDisposableMailSocket(socket string) bool {
	if socket == "" {
		return false
	}
	base := filepath.Base(filepath.Dir(socket))
	return strings.HasPrefix(base, "comms-maild-")
}

// AssertMemoryBackend refuses anything except the in-memory dogfood store.
func AssertMemoryBackend(backend string) error {
	switch strings.ToLower(strings.TrimSpace(backend)) {
	case "memory", "demo", "mem":
		return nil
	default:
		return errNotMemory(backend)
	}
}

type errNotMemory string

func (e errNotMemory) Error() string {
	return "mail test safety: backend " + string(e) + " is not the in-memory fixture (refusing live IMAP/POP3)"
}

// testVaultKDF is a cheap Argon2id cost for tests: a vault made in one
// opens in milliseconds, not the tenth of a second a real one takes.
var testVaultKDF = kdfParams{Time: 1, MemoryKiB: 1024, Threads: 1}

// oauthClientEnv are the variables naming OAuth clients and servers.
var oauthClientEnv = []string{EnvOAuthGoogleClient, EnvOAuthGoogleSecret, EnvOAuthMSClient, EnvOAuthMSSecret,
	EnvOAuthGoogleAuth, EnvOAuthGoogleToken, EnvOAuthGoogleDevice, EnvOAuthMSAuth, EnvOAuthMSToken, EnvOAuthMSDevice}
