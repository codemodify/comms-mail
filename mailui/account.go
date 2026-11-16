package mailui

import (
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/codemodify/comms-mail/mailcore"
	"goframework.io/desktop-ui"
	"goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/widget"
)

// FirstRunPrompt is the empty-account modal copy (Yes / No).
const FirstRunPrompt = "There are no accounts, want to add one?"

// OpenAddAccount opens the IMAP/POP3 / SMTP / OAuth setup window.
func OpenAddAccount(a *ui.Application, cli *mailcore.Client, onSaved func()) (*ui.Window, error) {
	return openAccountForm(a, cli, nil, onSaved)
}

// OpenEditAccount opens the same window on an account's settings, as
// cli.AccountConfig gives them.
func OpenEditAccount(a *ui.Application, cli *mailcore.Client, base mailcore.AccountConfig, onSaved func()) (*ui.Window, error) {
	return openAccountForm(a, cli, &base, onSaved)
}

func openAccountForm(a *ui.Application, cli *mailcore.Client, base *mailcore.AccountConfig, onSaved func()) (*ui.Window, error) {
	win, err := newWindow(a, platform.WindowOptions{
		Title: accountFormTitle(base), Width: 600, Height: 720, MinWidth: 460, MinHeight: 520,
	})
	if err != nil {
		return nil, err
	}
	setContent(win, accountFormOn(a, win, cli, base, onSaved))
	return win, nil
}

func accountFormTitle(base *mailcore.AccountConfig) string {
	if base != nil {
		return "Edit account"
	}
	return "Add account"
}

// AddAccountApp is the first-run / File → Add Account form.
func AddAccountApp(win *ui.Window, cli *mailcore.Client, onSaved func()) widget.Component {
	return AddAccountAppOn(nil, win, cli, onSaved)
}

// AddAccountAppOn is AddAccountApp with the Application that owns win.
// Connection probes run on a background goroutine and their results touch
// widgets, so they are applied through a.Post; pass nil (tests, headless)
// to apply them inline.
func AddAccountAppOn(a *ui.Application, win *ui.Window, cli *mailcore.Client, onSaved func()) widget.Component {
	return accountFormOn(a, win, cli, nil, onSaved)
}

// EditAccountAppOn is the form on base, an account's settings: what it
// does not show (connection security, sign-in, identities) stays as it
// is, and so does a saved password while the password is left empty.
func EditAccountAppOn(a *ui.Application, win *ui.Window, cli *mailcore.Client, base mailcore.AccountConfig, onSaved func()) widget.Component {
	return accountFormOn(a, win, cli, &base, onSaved)
}

func accountFormOn(a *ui.Application, win *ui.Window, cli *mailcore.Client, base *mailcore.AccountConfig, onSaved func()) widget.Component {
	editing := base != nil
	title := accountFormTitle(base)
	start := mailcore.AccountConfig{IMAP: mailcore.ServerConfig{Host: "imap.example.com:993"},
		SMTP: mailcore.ServerConfig{Host: "smtp.example.com:587"}}
	passHint := "Password or app password"
	hintText := "Type an email, then Find settings: comms-mail asks the provider and the domain's DNS. Or type the servers."
	if editing {
		start = *base
		passHint = "Leave empty to keep the saved password"
		hintText = "Leave the password empty to keep the one saved."
	}
	name := widgets.NewTextField(start.Name, "Display name", nil)
	addr := widgets.NewTextField(start.Address, "you@example.com", nil)
	incoming := widgets.NewTextField(start.Incoming().Host, "imap.host:993 or pop.host:995", nil)
	smtpHost := widgets.NewTextField(start.SMTP.Host, "smtp.host:587", nil)
	user := widgets.NewTextField(start.Incoming().User, "Username (defaults to address)", nil)
	pass := widgets.NewPasswordField(passHint, nil)
	clientID := widgets.NewTextField("", "Leave empty to use comms-mail's", nil)
	clientSecret := widgets.NewPasswordField("Only with your own client id, if it has one", nil)
	inLabel := widgets.NewLabel("IMAP host")
	hint := widgets.NewLabel(hintText)
	oauthNote := widgets.NewLabel(
		"Passwords and sign-ins are kept where you choose on saving: an encrypted file, the keyring, secretvault or a plain file.\n" +
			"Sign in with Google or Microsoft opens your browser; nothing to type here.\n" +
			"Your own OAuth app instead: its client id above, redirect http://127.0.0.1/oauth/callback.\n" +
			"Optional: COMMS_MAIL_PASS / passEnv still works if the password field is empty.",
	)
	status := widgets.NewStatusBar("IMAP or POP3 · Test connection · typed password or OAuth", mailcore.ConfigPath(), mailcore.Version)

	var applyingProbe bool
	// what Find settings found: its TLS modes go with the hosts while
	// they are left as found
	var found struct{ in, inMode, smtp, smtpMode string }
	foundMode := func(host, foundHost, mode string) string {
		if foundHost != "" && strings.EqualFold(strings.TrimSpace(host), foundHost) {
			return mode
		}
		return ""
	}
	var detectGen atomic.Uint64
	var proto *widgets.RadioGroup

	selectedProto := func() string {
		if proto != nil && proto.Selected() == 1 {
			return mailcore.ProtoPOP3
		}
		return mailcore.ProtoIMAP
	}
	updateIncomingLabel := func() {
		if selectedProto() == mailcore.ProtoPOP3 {
			inLabel.SetText("POP3 host")
		} else {
			inLabel.SetText("IMAP host")
		}
	}
	applyGuess := func(email string) {
		g := mailcore.GuessMailHosts(email)
		if selectedProto() == mailcore.ProtoPOP3 {
			if g.POP != "" {
				incoming.SetText(g.POP)
			}
		} else if g.IMAP != "" {
			incoming.SetText(g.IMAP)
		}
		if g.SMTP != "" {
			smtpHost.SetText(g.SMTP)
		}
		msg := "Guessed IMAP " + g.IMAP + " · POP3 " + g.POP + " · SMTP " + g.SMTP
		if g.AuthHint != "" {
			msg += "\n" + g.AuthHint
		}
		if g.Provider != "" {
			msg += "  ·  provider " + g.Provider
		}
		hint.SetText(msg)
		if win != nil {
			win.RequestLayout()
		}
	}
	applyProbe := func(res mailcore.ProbeResult) {
		if !res.OK {
			hint.SetText(probeFailure(res))
			if res.Detail != "" {
				status.Set(0, res.Detail)
			} else {
				status.Set(0, res.Error)
			}
			if win != nil {
				win.RequestLayout()
			}
			return
		}
		applyingProbe = true
		if res.Protocol == mailcore.ProtoPOP3 {
			proto.Select(1)
		} else {
			proto.Select(0)
		}
		updateIncomingLabel()
		if res.Host != "" {
			incoming.SetText(res.Host)
		}
		applyingProbe = false
		line := fmt.Sprintf("Connected: %s %s (%s)", strings.ToUpper(res.Protocol), res.Host, res.TLSMode)
		hint.SetText(line)
		status.Set(0, line)
		if win != nil {
			win.RequestLayout()
		}
	}
	applyDiscovery := func(d mailcore.Discovery) {
		if d.Found() {
			in, out := d.Incoming[0], d.Outgoing[0]
			applyingProbe = true
			if in.Protocol == mailcore.ProtoPOP3 {
				proto.Select(1)
			} else {
				proto.Select(0)
			}
			applyingProbe = false
			updateIncomingLabel()
			incoming.SetText(in.Host)
			smtpHost.SetText(out.Host)
			if in.User != "" {
				user.SetText(in.User)
			}
			found.in, found.inMode, found.smtp, found.smtpMode = in.Host, in.TLSMode, out.Host, out.TLSMode
		}
		hint.SetText(d.Summary())
		status.Set(0, "Find settings: "+mailcore.DiscoverySourceLabel(d.Source))
		if win != nil {
			win.RequestLayout()
		}
	}
	findSettings := func() {
		email := strings.TrimSpace(addr.Text)
		if !strings.Contains(email, "@") {
			widgets.Warn(win.Content(), "Find settings", "Enter the email address first.", nil)
			return
		}
		status.Set(0, "Looking up the settings for "+email+"…")
		go func() {
			d, err := cli.DiscoverHosts(email)
			if err != nil {
				d = mailcore.Discovery{Address: email, Notes: []string{err.Error()}}
			}
			postUI(a, func() { applyDiscovery(d) })
		}()
	}
	var formConfig func() mailcore.AccountConfig
	// runProbe tests the form's server as the account saved would reach
	// it (its TLS mode from the same settings); auto, the address's
	// guessed servers after it (the autodetect as an address and a
	// password are typed).
	runProbe := func(auto bool, fromDetect uint64) {
		email := strings.TrimSpace(addr.Text)
		req := mailcore.ProbeRequest{
			Address:  email,
			User:     strings.TrimSpace(user.Text),
			Password: pass.Text,
			Protocol: selectedProto(),
			Host:     strings.TrimSpace(incoming.Text),
			TLSMode:  string(formConfig().IncomingTLS()),
			Auto:     auto,
		}
		if auto {
			req.IMAP = mailcore.GuessMailHosts(email).IMAP
			req.POP = mailcore.GuessMailHosts(email).POP
		}
		status.Set(0, "Testing connection…")
		go func() {
			res, err := cli.TestAccount(req)
			if fromDetect != 0 && detectGen.Load() != fromDetect {
				return
			}
			if err != nil {
				res = mailcore.ProbeResult{Error: err.Error()}
			}
			// applyProbe touches widgets: hand it to the UI goroutine.
			postUI(a, func() { applyProbe(res) })
		}()
	}
	maybeAutoDetect := func() {
		if editing {
			return // the hosts are known: Test connection checks them
		}
		email := strings.TrimSpace(addr.Text)
		if !strings.Contains(email, "@") || strings.TrimSpace(pass.Text) == "" {
			return
		}
		gen := detectGen.Add(1)
		time.AfterFunc(700*time.Millisecond, func() {
			if detectGen.Load() != gen {
				return
			}
			postUI(a, func() { runProbe(true, gen) })
		})
	}

	first := 0
	if start.IsPOP3() {
		first = 1
	}
	proto = widgets.NewRadioGroup([]string{"IMAP", "POP3"}, first, func(i int) {
		_ = i
		updateIncomingLabel()
		if applyingProbe {
			return
		}
		// Editing, the account's own server for that protocol, if it has one.
		if editing {
			known := base.IMAP.Host
			if selectedProto() == mailcore.ProtoPOP3 {
				known = base.POP.Host
			}
			if known != "" {
				incoming.SetText(known)
				return
			}
		}
		if strings.Contains(addr.Text, "@") {
			applyGuess(addr.Text)
		}
	})
	updateIncomingLabel()
	addr.OnChange = func(s string) {
		if strings.Contains(s, "@") && !editing {
			applyGuess(s)
			maybeAutoDetect()
		}
	}
	pass.OnChange = func(string) { maybeAutoDetect() }

	formConfig = func() mailcore.AccountConfig {
		if editing {
			return mailcore.EditedAccount(*base, mailcore.AccountEdit{
				Name:        strings.TrimSpace(name.Text),
				Address:     strings.TrimSpace(addr.Text),
				Protocol:    selectedProto(),
				Incoming:    strings.TrimSpace(incoming.Text),
				SMTP:        strings.TrimSpace(smtpHost.Text),
				User:        strings.TrimSpace(user.Text),
				Password:    pass.Text,
				IncomingTLS: foundMode(incoming.Text, found.in, found.inMode),
				SMTPTLS:     foundMode(smtpHost.Text, found.smtp, found.smtpMode),
			})
		}
		host := strings.TrimSpace(incoming.Text)
		cfg := mailcore.AccountConfig{
			Name:     strings.TrimSpace(name.Text),
			Address:  strings.TrimSpace(addr.Text),
			Protocol: selectedProto(),
			SMTP: mailcore.ServerConfig{
				Host:    strings.TrimSpace(smtpHost.Text),
				User:    strings.TrimSpace(user.Text),
				Pass:    pass.Text,
				TLSMode: foundMode(smtpHost.Text, found.smtp, found.smtpMode),
			},
		}
		in := mailcore.ServerConfig{
			Host:    host,
			User:    strings.TrimSpace(user.Text),
			Pass:    pass.Text,
			TLSMode: foundMode(host, found.in, found.inMode),
		}
		if cfg.Protocol == mailcore.ProtoPOP3 {
			cfg.POP = in
		} else {
			cfg.IMAP = in
		}
		return cfg
	}
	savePass := func() {
		cfg := formConfig()
		// The password is kept in the vault: a passphrase is set (or the
		// daemon unlocked) first.
		withVault(a, cli, win, accountIntro, func() {
			acct, err := cli.PutAccount(cfg)
			if err != nil {
				widgets.Warn(win.Content(), title, err.Error(), nil)
				return
			}
			if onSaved != nil {
				onSaved()
			}
			msg := fmt.Sprintf("%s <%s>\nProtocol: %s", acct.Name, acct.Address, mailcore.ProtocolLabel(acct))
			if !editing {
				msg += "\n\n"
				if cfg.Incoming().Pass != "" {
					if st, err := cli.SecretsStatus(); err == nil {
						msg += passwordKeptNote(st) + " "
					}
				}
				msg += "Fetch to connect."
			}
			widgets.Info(win.Content(), "Account saved", msg, func() { win.Close() })
		})
	}

	var startSignIn func(provider, flow, email string)
	runOAuth := func(provider, flow string) {
		email := strings.TrimSpace(addr.Text)
		if email == "" {
			widgets.Warn(win.Content(), "OAuth", "Enter the email address first.", nil)
			return
		}
		// The sign-in's tokens are kept in the vault: a passphrase is set
		// (or the daemon unlocked) first.
		withVault(a, cli, win, accountIntro, func() { startSignIn(provider, flow, email) })
	}
	startSignIn = func(provider, flow, email string) {
		st, err := cli.StartOAuth(provider, email, strings.TrimSpace(name.Text),
			strings.TrimSpace(clientID.Text), strings.TrimSpace(clientSecret.Text), flow)
		if err != nil {
			widgets.Warn(win.Content(), "OAuth", err.Error(), nil)
			return
		}
		hint.SetText(st.Message + "\n" + st.AuthURL)
		status.Set(0, "Waiting for "+provider+"…")
		go func() {
			deadline := time.Now().Add(3 * time.Minute)
			for time.Now().Before(deadline) {
				poll, err := cli.PollOAuth(st.SessionID)
				if err != nil {
					return
				}
				if poll.Pending {
					time.Sleep(800 * time.Millisecond)
					continue
				}
				if poll.Error != "" {
					return
				}
				if poll.Done {
					if onSaved != nil {
						onSaved()
					}
					return
				}
			}
		}()
		msg := st.Message
		if st.UserCode != "" {
			msg += "\nUser code: " + st.UserCode
		}
		widgets.Info(win.Content(), "Sign in with "+provider, msg+"\n\n"+st.AuthURL, func() {
			if onSaved != nil {
				onSaved()
			}
		})
	}

	google := newButton("Sign in with Google", func() { runOAuth("google", "loopback") })
	ms := newButton("Sign in with Microsoft", func() { runOAuth("microsoft", "loopback") })
	device := newButton("Device code…", func() {
		p := mailcore.ProviderForAddress(addr.Text)
		if p == "" {
			p = "google"
		}
		runOAuth(p, "device")
	})
	test := newButton("Test connection", func() {
		detectGen.Add(1) // an autodetect still running no longer reports
		runProbe(false, 0)
	})
	find := newButton("Find settings", findSettings)
	save := newButton("Save account", savePass)
	save.Primary = true
	cancel := newButton("Cancel", func() { win.Close() })

	form := widgets.NewColumn(
		widgets.NewTitle(title),
		labeled("Name", name),
		labeled("Email", addr),
		widgets.NewLabel("Incoming protocol"),
		proto,
		hint,
		widgets.NewColumn(inLabel, incoming).WithGap(2),
		labeled("SMTP host", smtpHost),
		labeled("Username", user),
		labeled("Password", pass),
		widgets.NewLabel("OAuth (Google / Microsoft): only to use an OAuth app of your own"),
		labeled("OAuth client id", clientID),
		labeled("OAuth client secret", clientSecret),
		oauthNote,
	).WithGap(6)
	// Three rows, so the narrowest window still shows every button: the
	// sign-in choices, device code and testing, then the dialog's own. The
	// form scrolls; the buttons stay put.
	signIn := foldRow(google, ms)
	box := widgets.NewButtonBox().AddButton(cancel, widgets.RoleReject).AddButton(save, widgets.RoleAccept)
	tools := widgets.NewPad(8, widgets.NewColumn(signIn, foldRow(find, device, test), box).WithGap(8))
	chrome := widgets.NewTitleBar(title, "IMAP or POP3 · Test connection · typed password or OAuth · mail.json 0600")
	scroll := widgets.NewScrollView(widgets.NewPad(12, form))
	root := widgets.NewColumn(chrome, scroll, tools, status).WithGap(0)
	root.AddFlex(scroll, 1)
	return root
}

// passwordKeptNote says where the account's password was just kept: the
// store chosen, as it is (the pre-try gate, 2026-11-15: it said "locked
// with your passphrase" whatever the choice).
func passwordKeptNote(st mailcore.SecretsStatus) string {
	switch st.Store {
	case mailcore.StoreEncrypted:
		return "Its password is in the encrypted file, locked with your passphrase."
	case mailcore.StoreKeyring:
		name := st.KeyringName
		if name == "" {
			name = "the desktop keyring"
		}
		return "Its password is in " + name + "."
	case mailcore.StoreSecretVault:
		return "Its password is in secretvault."
	case mailcore.StorePlain:
		return "Its password is in a plain file, not encrypted: anyone who can read your files can read it."
	}
	if !st.Supported {
		return "Its password is kept for this run only."
	}
	return "Its password is in mail.json, readable: no place for passwords is chosen yet."
}

// probeFailure is a failed Test connection as the form says it: the
// form's server (or, with none, the one that got furthest) and why it
// failed, and with more than one tried, each in order.
func probeFailure(res mailcore.ProbeResult) string {
	msg := "Test failed: " + res.Error
	if len(res.Tried) > 1 {
		msg += fmt.Sprintf("\nTried %d servers, none answered:", len(res.Tried))
		for _, t := range res.Tried {
			msg += "\n· " + t.Line()
		}
	}
	return msg
}

func labeled(title string, field widget.Component) widget.Component {
	return widgets.NewColumn(widgets.NewLabel(title), field).WithGap(2)
}

func confirmRemoveAccount(from widget.Component, acct mailcore.Account, do func()) {
	if from == nil || acct.ID == "" {
		return
	}
	widgets.Confirm(from, "Remove account?",
		fmt.Sprintf("Remove %s <%s> (%s)?\n\nThis deletes the account from mail.json and the local cache. Messages on the server are not deleted.",
			acct.Name, acct.Address, mailcore.ProtocolLabel(acct)),
		func(yes bool) {
			if yes && do != nil {
				do()
			}
		})
}
