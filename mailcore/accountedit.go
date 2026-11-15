package mailcore

import (
	"context"
	"fmt"
	"strings"
)

// AccountEdit is what an account form holds, the same in every front end:
// EditAccount makes it an account (a new one when ID is empty), so that
// the window, the terminal and the web page keep an account the same way.
type AccountEdit struct {
	// ID is the account edited; "" adds one.
	ID       string `json:"id,omitempty"`
	Name     string `json:"name"`
	Address  string `json:"address"`
	Protocol string `json:"protocol"` // ProtoIMAP or ProtoPOP3
	Incoming string `json:"incoming"` // host:port
	SMTP     string `json:"smtp"`     // host:port
	User     string `json:"user,omitempty"`
	// Password is the incoming login's (and sending's, when it shares the
	// user); empty keeps the one saved while the server and user are the
	// same.
	Password string `json:"password,omitempty"`
	// IncomingTLS and SMTPTLS are the servers' connection security (ssl,
	// starttls) when Find settings said it; "" lets the port say.
	IncomingTLS string `json:"incomingTls,omitempty"`
	SMTPTLS     string `json:"smtpTls,omitempty"`
}

// encryptedMode is mode when it is one with TLS, else "": a form never
// asks for a server without encryption this way.
func encryptedMode(mode string) string {
	if m := TLSMode(mode); m == TLSImplicit || m == TLSStartTLS {
		return mode
	}
	return ""
}

// NewAccountConfig is a new account of the form's fields.
func NewAccountConfig(e AccountEdit) AccountConfig {
	cfg := AccountConfig{
		Name: e.Name, Address: e.Address, Protocol: NormalizeProtocol(e.Protocol),
		SMTP: ServerConfig{Host: e.SMTP, User: e.User, Pass: e.Password, TLSMode: encryptedMode(e.SMTPTLS)},
	}
	in := ServerConfig{Host: e.Incoming, User: e.User, Pass: e.Password, TLSMode: encryptedMode(e.IncomingTLS)}
	if cfg.Protocol == ProtoPOP3 {
		cfg.POP = in
	} else {
		cfg.IMAP = in
	}
	return cfg
}

// EditedAccount is base with the form's edits. What the form does not show
// stays: connection security (unless the host changed, when its port says
// again), the sign-in method and the identities, whose name and address
// follow the account's. An empty password keeps the saved one, which the
// daemon puts back while the server and user are the same. Sending uses
// the incoming login's password and user when it used them before.
func EditedAccount(base AccountConfig, e AccountEdit) AccountConfig {
	cfg := base
	cfg.Name, cfg.Address, cfg.Protocol = e.Name, e.Address, NormalizeProtocol(e.Protocol)
	server := func(prev ServerConfig, host, user, pass, mode string) ServerConfig {
		next := prev
		if !strings.EqualFold(strings.TrimSpace(prev.Host), host) {
			next.TLSMode, next.TLS, next.StartTLS = "", nil, nil
		}
		if m := encryptedMode(mode); m != "" {
			next.TLSMode, next.TLS, next.StartTLS = m, nil, nil
		}
		next.Host, next.User, next.Pass = host, user, pass
		return next
	}
	oldIn := base.Incoming()
	if cfg.Protocol == ProtoPOP3 {
		cfg.POP = server(base.POP, e.Incoming, e.User, e.Password, e.IncomingTLS)
	} else {
		cfg.IMAP = server(base.IMAP, e.Incoming, e.User, e.Password, e.IncomingTLS)
	}
	smtpUser, smtpPass := base.SMTP.User, ""
	if base.SMTP.User == "" || strings.EqualFold(base.SMTP.User, oldIn.User) {
		smtpUser, smtpPass = e.User, e.Password
	}
	cfg.SMTP = server(base.SMTP, e.SMTP, smtpUser, smtpPass, e.SMTPTLS)
	cfg.Identities = append([]Identity(nil), base.Identities...)
	for i, id := range cfg.Identities {
		if strings.EqualFold(strings.TrimSpace(id.Address), strings.TrimSpace(base.Address)) {
			cfg.Identities[i].Address = e.Address
			if id.Name == base.Name {
				cfg.Identities[i].Name = e.Name
			}
		}
	}
	return cfg
}

func (s *Server) EditAccount(_ context.Context, edit AccountEdit) (Account, error) {
	cfg, err := s.editedConfig(edit)
	if err != nil {
		return Account{}, failed("EditAccount", err)
	}
	acct, err := s.Store.PutAccount(cfg)
	if err != nil {
		return Account{}, failed("EditAccount", err)
	}
	s.broadcast(EventChanged, EventData{Reason: "account"})
	return acct, nil
}

func (s *Server) Prepare(_ context.Context, request PrepareRequest) (Prepared, error) {
	m, ok := s.Store.GetMessage(request.ID)
	if !ok {
		return Prepared{}, failed("Prepare", fmt.Errorf("mail: no message %s", request.ID))
	}
	idents := s.Store.Identities(m.AccountID) // the message's account's first
	if len(idents) == 0 {
		idents = s.Store.Identities("")
	}
	out, err := PrepareMessage(request.Kind, fullMessage(m), idents)
	return out, failed("Prepare", err)
}

// editedConfig is the account EditAccount saves for edit: TestAccount
// tries the same.
func (s *Server) editedConfig(edit AccountEdit) (AccountConfig, error) {
	if edit.ID == "" {
		return NewAccountConfig(edit), nil
	}
	base, err := accountSettings(s.Store, edit.ID)
	if err != nil {
		return AccountConfig{}, err
	}
	return EditedAccount(base, edit), nil
}
