package mailcore

import "fmt"

// The words every front end says the same (the window's, which the owner
// signed off on 2026-11-17; the terminal says them as they are, the web
// page has its own copy in mailwui/web/src).

// PasswordKeptNote says where an account's password was just kept: the
// store chosen, as it is.
func PasswordKeptNote(st SecretsStatus) string {
	switch st.Store {
	case StoreEncrypted:
		return "Its password is in the encrypted file, locked with your passphrase."
	case StoreKeyring:
		name := st.KeyringName
		if name == "" {
			name = "the desktop keyring"
		}
		return "Its password is in " + name + "."
	case StoreSecretVault:
		return "Its password is in secretvault."
	case StorePlain:
		return "Its password is in a plain file, not encrypted: anyone who can read your files can read it."
	}
	if !st.Supported {
		return "Its password is kept for this run only."
	}
	return "Its password is in a plain file, readable: no place for passwords is chosen yet."
}

// ProbeFailure is a failed Test connection: the form's server (or, with
// none, the one that got furthest) and why it failed, and with more than
// one tried, each in order.
func ProbeFailure(res ProbeResult) string {
	msg := "Test failed: " + res.Error
	if len(res.Tried) > 1 {
		msg += fmt.Sprintf("\nTried %d servers, none answered:", len(res.Tried))
		for _, t := range res.Tried {
			msg += "\n· " + t.Line()
		}
	}
	return msg
}
