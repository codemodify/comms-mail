package mailcore

import (
	"os"
	"path/filepath"
)

// The suite's one layout (the owner, 2026-11-26), and the files an earlier
// comms-mail kept elsewhere:
//
//   - the daemon's log in the data folder, D/comms-maild.log (its rotated
//     .log.1 and the output a front end gives it, .out, beside it), not
//     in D/logs/;
//   - the plain secrets in D/secrets/, only the user may read them: the
//     account passwords (passwords.json, which mail.json names none of:
//     each is found by its account and server, as in every store), the
//     OAuth tokens (oauth-tokens.json) and comms-mail's own keys
//     (keys.json), none of them beside mail.json in ~/.config any more;
//   - the sockets in comms-mail's own runtime folder (DefaultSocket).
//
// MigrateLayout moves them there once, as the daemon starts.

// SecretsDir is the folder of the secrets comms-mail keeps itself:
// D/secrets, 0700.
func SecretsDir() string { return filepath.Join(DataDir(), "secrets") }

// MigrateLayout moves what an earlier comms-mail kept elsewhere to the
// suite's layout, each file once, only when its new place is empty, never
// over a file, its mode kept; mail.json's passwords out of it into
// D/secrets/passwords.json. log hears a line for each move. comms-maild
// runs it as it starts, before it reads anything; doing it again does
// nothing.
func MigrateLayout(log func(string)) {
	say := func(line string, err error) {
		if err != nil {
			line = err.Error()
		}
		if line != "" && log != nil {
			log(line)
		}
	}
	data, config := DataDir(), filepath.Dir(ConfigPath())
	logs := filepath.Join(data, "logs")
	for _, name := range []string{"comms-maild.log", "comms-maild.log.1", "comms-maild.out"} {
		say(MoveOnce(filepath.Join(logs, name), filepath.Join(data, name)))
	}
	_ = os.Remove(logs) // gone when empty; kept with anything else in it
	for _, name := range []string{"keys.json", "oauth-tokens.json"} {
		say(MoveOnce(filepath.Join(config, name), filepath.Join(SecretsDir(), name)))
	}
	say(movePasswords())
}

// movePasswords takes the passwords mail.json holds (as versions before
// 2026-11-26 kept them, for the plain store and before a store was
// chosen) into D/secrets/passwords.json, once: only while that file is not
// there. mail.json keeps every other setting.
func movePasswords() (string, error) {
	if _, err := os.Lstat(plainPasswordsPath()); err == nil {
		return "", nil
	}
	cfg, err := LoadConfig()
	if err != nil || len(passNames(cfg.Accounts)) == 0 {
		return "", nil // a mail.json that does not read is said where it is read
	}
	if err := SaveConfig(cfg); err != nil {
		return "", err
	}
	return "moved the passwords in " + ConfigPath() + " to " + plainPasswordsPath(), nil
}
