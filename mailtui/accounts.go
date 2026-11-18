package mailtui

import (
	"fmt"
	"strings"
	"time"

	"github.com/codemodify/comms-mail/mailcore"
	open "goframework.io/system-open"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
)

// Accounts (A): each account to edit or remove, and adding one, with a
// password (typed masked) or by signing in with Google or Microsoft
// (OAuth). Passwords and sign-ins are comms-maild's to keep: where (the
// desktop's keyring, an encrypted file, secretvault) is chosen the first
// time one is kept, and a store that is locked is unlocked first.

func (u *UI) showAccounts() {
	var items []widgets.MenuItem
	for _, a := range u.accounts {
		a := a
		items = append(items, widgets.MenuItem{
			Title: accountTitle(a), Subtitle: mailcore.ProtocolLabel(a),
			Submenu: []widgets.MenuItem{
				{Title: "&Edit…", Run: func() { u.editAccount(a) }},
				{Title: "&Remove…", Run: func() { u.removeAccount(a) }},
			},
		})
	}
	if len(items) > 0 {
		items = append(items, widgets.MenuItem{Separator: true})
	}
	items = append(items,
		widgets.MenuItem{Title: "&Add an account…", Run: func() { u.accountForm(nil) }},
		widgets.MenuItem{Title: "Sign in with &Google…", Run: func() { u.signIn("google") }},
		widgets.MenuItem{Title: "Sign in with &Microsoft…", Run: func() { u.signIn("microsoft") }},
		widgets.MenuItem{Separator: true},
		widgets.MenuItem{Title: "Where &passwords are kept…", Run: u.chooseStore},
	)
	widgets.ShowMenu(u.app, items, ui.Centered())
}

func (u *UI) editAccount(a mailcore.Account) {
	cfg, err := u.cli.AccountConfig(a.ID)
	if err != nil {
		u.fail("Account", err)
		return
	}
	u.accountForm(&cfg)
}

func (u *UI) removeAccount(a mailcore.Account) {
	widgets.Confirm(u.app, "Remove "+accountTitle(a),
		"comms-mail forgets this account and the mail it keeps of it. The mail on the server stays.",
		[]string{"Remove", "Keep it"}, func(i int) {
			if i != 0 {
				return
			}
			if err := u.cli.DeleteAccount(a.ID); err != nil {
				u.fail("Remove", err)
				return
			}
			u.say("Removed " + accountTitle(a))
			u.reloadAll()
		})
}

// accountForm adds an account (base nil) or edits base: the hosts are
// guessed from the address, Find asks the provider and the domain's DNS
// (comms-maild's DiscoverHosts) and shows what it found to check or edit,
// Test tries them, Save keeps them; a password left empty keeps the one
// saved.
func (u *UI) accountForm(base *mailcore.AccountConfig) {
	editing := base != nil
	start := mailcore.AccountConfig{}
	if editing {
		start = *base
	}
	form := widgets.NewForm()
	name := widgets.NewTextField("Your name")
	name.SetText(start.Name)
	address := widgets.NewTextField("you@example.org")
	address.SetText(start.Address)
	protocol := widgets.NewChoiceField("IMAP", "POP3")
	protocol.SetValue("IMAP")
	if start.IsPOP3() {
		protocol.SetValue("POP3")
	}
	incoming := widgets.NewTextField("imap.example.org:993")
	incoming.SetText(start.Incoming().Host)
	smtp := widgets.NewTextField("smtp.example.org:587")
	smtp.SetText(start.SMTP.Host)
	user := widgets.NewTextField("the address, when empty")
	user.SetText(start.Incoming().User)
	hint := "Password or app password"
	if editing {
		hint = "Leave empty to keep the one saved"
	}
	password := widgets.NewPasswordField(hint)
	form.AddField("name", "Name", name)
	form.AddField("address", "Address", address).Required()
	form.AddField("protocol", "Incoming", protocol)
	form.AddField("incoming", "Server", incoming).Required()
	form.AddField("smtp", "Sending", smtp).Required()
	form.AddField("user", "Username", user)
	pass := form.AddField("password", "Password", password).Help("Ctrl+R shows it")
	if !editing {
		pass.Required()
	}
	note := form.AddText("")
	guess := func() {
		addr := strings.TrimSpace(address.Text())
		if editing || !strings.Contains(addr, "@") {
			return
		}
		g := mailcore.GuessMailHosts(addr)
		if protocol.Value() == "POP3" {
			incoming.SetText(g.POP)
		} else {
			incoming.SetText(g.IMAP)
		}
		smtp.SetText(g.SMTP)
		text := "Guessed from the address; Test tries them."
		if g.AuthHint != "" {
			text += " " + g.AuthHint
		}
		if g.Provider != "" {
			text += " (Sign in with " + providerName(g.Provider) + " from Accounts works too.)"
		}
		note.SetText(text)
	}
	// what Find found: its TLS modes go with the hosts left as found
	var found struct{ in, inMode, smtp, smtpMode string }
	foundMode := func(host, foundHost, mode string) string {
		if foundHost != "" && strings.EqualFold(strings.TrimSpace(host), foundHost) {
			return mode
		}
		return ""
	}
	address.OnFocusLost(func(string) { guess() })
	protocol.OnChange(func(any) { guess() })
	edits := func() mailcore.AccountEdit {
		proto := mailcore.ProtoIMAP
		if protocol.Value() == "POP3" {
			proto = mailcore.ProtoPOP3
		}
		e := mailcore.AccountEdit{
			Name: strings.TrimSpace(name.Text()), Address: strings.TrimSpace(address.Text()), Protocol: proto,
			Incoming: strings.TrimSpace(incoming.Text()), SMTP: strings.TrimSpace(smtp.Text()),
			User: strings.TrimSpace(user.Text()), Password: password.Text(),
			IncomingTLS: foundMode(incoming.Text(), found.in, found.inMode),
			SMTPTLS:     foundMode(smtp.Text(), found.smtp, found.smtpMode),
		}
		if editing {
			e.ID = base.ID
		}
		return e
	}
	form.AddButton("Find", func() {
		addr := strings.TrimSpace(address.Text())
		if !strings.Contains(addr, "@") {
			note.SetText("Type the address first.")
			return
		}
		note.SetText("Looking up the settings…")
		u.async(func() (any, error) { return u.cli.DiscoverHosts(addr) }, func(v any, err error) {
			if err != nil {
				note.SetText("Find: " + err.Error())
				return
			}
			d := v.(mailcore.Discovery)
			if d.Found() {
				in, out := d.Incoming[0], d.Outgoing[0]
				if in.Protocol == mailcore.ProtoPOP3 {
					protocol.SetValue("POP3")
				} else {
					protocol.SetValue("IMAP")
				}
				incoming.SetText(in.Host)
				smtp.SetText(out.Host)
				if in.User != "" {
					user.SetText(in.User)
				}
				found.in, found.inMode, found.smtp, found.smtpMode = in.Host, in.TLSMode, out.Host, out.TLSMode
			}
			note.SetText(d.Summary())
		})
	})
	form.AddButton("Test", func() {
		e := edits()
		note.SetText("Testing…")
		u.async(func() (any, error) {
			// the server and TLS mode as Save would keep them (Account)
			return u.cli.TestAccount(mailcore.ProbeRequest{Address: e.Address, User: e.User, Password: e.Password,
				Account: &e})
		}, func(v any, err error) {
			if err != nil {
				note.SetText("Test: " + err.Error())
				return
			}
			res := v.(mailcore.ProbeResult)
			if !res.OK {
				// as the window says it: the servers tried, each in order
				note.SetText(mailcore.ProbeFailure(res))
				return
			}
			note.SetText(fmt.Sprintf("It answers: %s %s (%s)", strings.ToUpper(res.Protocol), res.Host, res.TLSMode))
		})
	})
	form.SetButtons("Save", "Cancel")
	title := "Add an account"
	if editing {
		title = "Edit " + start.Address
	}
	var layer *ui.Layer
	form.OnSubmit(func(map[string]any) {
		e := edits()
		u.withVault(func() {
			acct, err := u.cli.EditAccount(e)
			if err != nil {
				note.SetText(err.Error())
				u.app.Bell()
				return
			}
			layer.Close()
			said := "Saved " + accountTitle(acct) + ": "
			if !editing && e.Password != "" {
				// where the password went, as the window's Account saved says
				if st, err := u.cli.SecretsStatus(); err == nil {
					said += mailcore.PasswordKeptNote(st) + " "
				}
			}
			u.say(said + "$ gets its mail")
			u.reloadAll()
		})
	})
	form.OnCancel(func() { layer.Close() })
	layer = widgets.ShowForm(u.app, title, form)
	if editing {
		password.Focus()
	} else {
		address.Focus()
	}
}

func providerName(p string) string {
	switch p {
	case "google":
		return "Google"
	case "microsoft":
		return "Microsoft"
	}
	return p
}

// signIn adds an account by signing in with provider: in the browser
// where there is one (the loopback redirect to comms-maild), else, over
// ssh, with a code typed on any device (the device flow).
func (u *UI) signIn(provider string) {
	u.prompt("Sign in with "+providerName(provider)+": your address", "", func(address string) {
		u.withVault(func() {
			flow := "device"
			if open.Possible() {
				flow = "loopback"
			}
			st, err := u.cli.StartOAuth(provider, address, "", "", "", flow)
			if err != nil {
				u.fail("Sign in", err)
				return
			}
			var b strings.Builder
			b.WriteString(st.Message)
			if st.UserCode != "" {
				fmt.Fprintf(&b, "\n\nThe code: %s\nWhere to type it: %s", st.UserCode, st.VerificationURL)
			}
			if st.AuthURL != "" {
				fmt.Fprintf(&b, "\n\nThe sign-in page:\n%s", st.AuthURL)
				if flow == "loopback" {
					if err := open.URI(st.AuthURL, "https"); err == nil {
						b.WriteString("\n\nIt is open in your browser.")
					}
				}
			}
			b.WriteString("\n\nWaiting for the sign-in…")
			dialog := widgets.Alert(u.app, "Sign in with "+providerName(provider), b.String(), nil)
			cancelled := false
			dialog.OnClose(func() {
				if !cancelled {
					cancelled = true
					go u.cli.CancelOAuth(st.SessionID)
				}
			})
			deadline := u.app.Now().Add(5 * time.Minute)
			var poll *ui.Timer
			poll = u.app.Every(time.Second, func() {
				if cancelled || u.app.Now().After(deadline) {
					poll.Stop()
					return
				}
				res, err := u.cli.PollOAuth(st.SessionID)
				switch {
				case err != nil:
					poll.Stop()
					dialog.SetMessage("The sign-in failed: " + err.Error())
				case res.Pending:
				case res.Error != "":
					poll.Stop()
					dialog.SetMessage("The sign-in failed: " + res.Error)
				case res.Done:
					poll.Stop()
					cancelled = true
					dialog.Close()
					u.say("Signed in: " + accountTitle(res.Account))
					u.reloadAll()
				}
			})
		})
	})
}

// withVault runs then once secrets can be kept: the store chosen the first
// time, a locked one unlocked.
func (u *UI) withVault(then func()) {
	st, err := u.cli.SecretsStatus()
	switch {
	case err != nil || !st.Supported || st.Ready && st.Store != "":
		then()
	case st.Store == "":
		u.chooseStoreThen(st, then)
	case st.Locked:
		u.unlockSecrets(then)
	default:
		then() // not ready for another reason: the save says why
	}
}

// chooseStore asks where passwords are kept from now on.
func (u *UI) chooseStore() {
	st, err := u.cli.SecretsStatus()
	if err != nil {
		u.fail("Passwords", err)
		return
	}
	if !st.Supported {
		u.say("This comms-maild keeps no passwords (the demo)")
		return
	}
	u.chooseStoreThen(st, func() { u.say("Passwords are kept in " + mailcore.StoreLabel(u.storeNow())) })
}

func (u *UI) storeNow() string {
	st, _ := u.cli.SecretsStatus()
	return st.Store
}

func (u *UI) chooseStoreThen(st mailcore.SecretsStatus, then func()) {
	var items []widgets.MenuItem
	items = append(items, widgets.MenuItem{Title: "Where passwords and sign-ins are kept", Heading: true})
	if st.KeyringAvailable {
		items = append(items, widgets.MenuItem{Title: mailcore.StoreLabel(mailcore.StoreKeyring), Subtitle: "unlocked with your session",
			Run: func() { u.useStore(mailcore.StoreKeyring, "", then) }})
	}
	if st.SecretVaultAvailable {
		items = append(items, widgets.MenuItem{Title: mailcore.StoreLabel(mailcore.StoreSecretVault), Subtitle: "it asks before comms-maild reads",
			Run: func() { u.useStore(mailcore.StoreSecretVault, "", then) }})
	}
	items = append(items, widgets.MenuItem{Title: mailcore.StoreLabel(mailcore.StoreEncrypted), Subtitle: "locked with a passphrase of yours",
		Run: func() {
			u.askPassphrase("A passphrase for the passwords", true, func(passphrase string) {
				u.useStore(mailcore.StoreEncrypted, passphrase, then)
			})
		}})
	widgets.ShowMenu(u.app, items, ui.Centered())
}

func (u *UI) useStore(store, passphrase string, then func()) {
	u.async(func() (any, error) { return nil, u.cli.UseStore(store, passphrase) }, func(_ any, err error) {
		if err != nil {
			u.fail("Passwords", err)
			return
		}
		if then != nil {
			then()
		}
	})
}

// unlockSecrets asks for the passphrase of the encrypted file (or has the
// keyring or secretvault ask), then runs then.
func (u *UI) unlockSecrets(then func()) {
	st, err := u.cli.SecretsStatus()
	if err != nil || !st.Locked {
		if then != nil {
			then()
		}
		return
	}
	if st.Store != mailcore.StoreEncrypted {
		u.say("Unlocking " + mailcore.StoreLabel(st.Store) + "…")
		u.async(func() (any, error) { return nil, u.cli.UnlockSecrets("") }, func(_ any, err error) {
			if err != nil {
				u.fail("Unlock", err)
				return
			}
			u.say("Unlocked")
			if then != nil {
				then()
			}
		})
		return
	}
	u.askPassphrase("The passphrase of your passwords", false, func(passphrase string) {
		u.async(func() (any, error) { return nil, u.cli.UnlockSecrets(passphrase) }, func(_ any, err error) {
			if err != nil {
				u.fail("Unlock", err)
				return
			}
			u.say("Unlocked")
			u.reloadAll()
			if then != nil {
				then()
			}
		})
	})
}

// askPassphrase asks for a passphrase, masked; twice when it is a new one.
func (u *UI) askPassphrase(title string, twice bool, done func(string)) {
	form := widgets.NewForm()
	first := widgets.NewPasswordField("")
	form.AddField("passphrase", "Passphrase", first).Required()
	var again *widgets.PasswordField
	if twice {
		again = widgets.NewPasswordField("")
		form.AddField("again", "Once more", again).Required()
	}
	form.OnValidate(func(map[string]any) error {
		if twice && first.Text() != again.Text() {
			return widgets.FieldError("again", fmt.Errorf("not the same"))
		}
		return nil
	})
	form.SetButtons("OK", "Cancel")
	var layer *ui.Layer
	form.OnSubmit(func(map[string]any) {
		layer.Close()
		done(first.Text())
	})
	form.OnCancel(func() { layer.Close() })
	layer = widgets.ShowForm(u.app, title, form)
	first.Focus()
}
