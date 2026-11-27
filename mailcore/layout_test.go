package mailcore

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The layout from before 2026-11-26 moves once: the daemon's log out of
// D/logs, the plain store's keys and tokens out of ~/.config into
// D/secrets, and mail.json's passwords into D/secrets/passwords.json,
// each 0600, mail.json keeping the rest; the passwords still reach the
// accounts; a second start moves nothing.
func TestTheOldLayoutMovesOnce(t *testing.T) {
	IsolateTestEnvTB(t)
	config := filepath.Join(t.TempDir(), "config")
	t.Setenv(EnvConfig, filepath.Join(config, "mail.json"))
	data := DataDir()
	write := func(path, text string, mode os.FileMode) {
		t.Helper()
		os.MkdirAll(filepath.Dir(path), 0o700)
		if err := os.WriteFile(path, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
		os.Chmod(path, mode)
	}
	write(ConfigPath(), `{"secretStore":"plain","accounts":[{"id":"ada","name":"Ada","address":"ada@example.com",`+
		`"imap":{"host":"imap.example.com:993","password":"imap-secret"},"smtp":{"host":"smtp.example.com:587","password":"smtp-secret"}}]}`, 0o600)
	write(filepath.Join(config, "keys.json"), `{"openpgp/k":"key"}`, 0o600)
	write(filepath.Join(config, "oauth-tokens.json"), `{"t":"token"}`, 0o600)
	write(filepath.Join(data, "logs", "comms-maild.log"), "a line\n", 0o640)
	var told []string
	MigrateLayout(func(line string) { told = append(told, line) })
	if len(told) != 4 {
		t.Fatalf("told %q", told)
	}
	for path, want := range map[string]string{
		filepath.Join(data, "comms-maild.log"):              "a line\n",
		filepath.Join(data, "secrets", "keys.json"):         `{"openpgp/k":"key"}`,
		filepath.Join(data, "secrets", "oauth-tokens.json"): `{"t":"token"}`,
	} {
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Errorf("%s: %q %v", path, got, err)
		}
	}
	for _, gone := range []string{filepath.Join(data, "logs"), filepath.Join(config, "keys.json"), filepath.Join(config, "oauth-tokens.json")} {
		if _, err := os.Lstat(gone); !os.IsNotExist(err) {
			t.Errorf("%s is still there", gone)
		}
	}
	if st, _ := os.Stat(filepath.Join(data, "comms-maild.log")); runtime.GOOS != "windows" && st.Mode().Perm() != 0o640 {
		t.Errorf("the log's mode %v, want 0640 kept", st.Mode().Perm())
	}
	raw, _ := os.ReadFile(ConfigPath())
	if strings.Contains(string(raw), "imap-secret") || strings.Contains(string(raw), "smtp-secret") || !strings.Contains(string(raw), "imap.example.com:993") || !strings.Contains(string(raw), `"secretStore": "plain"`) {
		t.Fatalf("mail.json reads %s", raw)
	}
	passwords := filepath.Join(data, "secrets", "passwords.json")
	if st, err := os.Stat(passwords); err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("passwords.json: %v %v", st, err)
	}
	cfg, err := LoadConfig()
	if err != nil || len(cfg.Accounts) != 1 || cfg.Accounts[0].IMAP.Pass != "imap-secret" || cfg.Accounts[0].SMTP.Pass != "smtp-secret" {
		t.Fatalf("the accounts read %+v, %v", cfg.Accounts, err)
	}
	if got, ok, _ := (plainStore{}).Get(passSecret("ada", "imap")); !ok || got != "imap-secret" {
		t.Fatalf("the plain store reads %q %v", got, ok)
	}
	told = nil
	MigrateLayout(func(line string) { told = append(told, line) })
	if len(told) != 0 {
		t.Fatalf("a second start told %q", told)
	}
	// The plain store's secrets leave with it: another store chosen,
	// mail.json saved without them, passwords.json goes.
	cfg.Accounts[0].IMAP.Pass, cfg.Accounts[0].SMTP.Pass = "", ""
	if err := SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(passwords); !os.IsNotExist(err) {
		t.Fatal("passwords.json is still there with no password to keep")
	}
}

// A file at the new place is never written over: the old one stays.
func TestTheLayoutNeverWritesOver(t *testing.T) {
	IsolateTestEnvTB(t)
	config := filepath.Join(t.TempDir(), "config")
	t.Setenv(EnvConfig, filepath.Join(config, "mail.json"))
	os.MkdirAll(config, 0o700)
	os.MkdirAll(SecretsDir(), 0o700)
	os.WriteFile(filepath.Join(config, "keys.json"), []byte("old"), 0o600)
	os.WriteFile(filepath.Join(SecretsDir(), "keys.json"), []byte("new"), 0o600)
	MigrateLayout(nil)
	if got, _ := os.ReadFile(filepath.Join(SecretsDir(), "keys.json")); string(got) != "new" {
		t.Fatalf("written over: %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(config, "keys.json")); string(got) != "old" {
		t.Fatalf("the old one: %q", got)
	}
}

// The daemon's socket is in comms-mail's own runtime folder, not at the
// top of XDG_RUNTIME_DIR; secretvault's by the rule secretvault documents.
func TestTheSocketsAreInTheirAppsRuntimeFolders(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		t.Skip("XDG_RUNTIME_DIR is Linux's and the BSDs'")
	}
	IsolateTestEnvTB(t)
	run := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", run)
	t.Setenv("SECRETVAULT_SOCK", "")
	if got, want := DefaultSocket(), filepath.Join(run, "comms-mail", "comms-maild.sock"); got != want {
		t.Errorf("comms-maild at %s, want %s", got, want)
	}
	if got, want := svSocket(), filepath.Join(run, "secretvault", "secretvaultd.sock"); got != want {
		t.Errorf("secretvaultd at %s, want %s", got, want)
	}
}
