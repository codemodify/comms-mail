package mailcore

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"

	disk "goframework.io/vfs-source-disk"
)

// Env extras for the real client.
const (
	EnvConfig   = "COMMS_MAIL_CONFIG"
	EnvData     = "COMMS_MAIL_DATA"
	EnvSMTPHost = "COMMS_MAIL_SMTP"
	EnvPassEnv  = "COMMS_MAIL_PASS_ENV" // name of env var that holds the password
	EnvXOAuth   = "COMMS_MAIL_XOAUTH2"
	// EnvDNS is the DNS resolver a sender's domain is looked up with
	// (host:port), instead of /etc/resolv.conf's first.
	EnvDNS = "COMMS_MAIL_DNS"
	// legacyEnvPass is EnvPass's name before the variables took the
	// COMMS_MAIL_ prefix; a mail.json that names it means EnvPass.
	legacyEnvPass = "UITK_MAIL_PASS"
)

// Incoming protocols persisted on each account.
const (
	ProtoIMAP = "imap"
	ProtoPOP3 = "pop3"
)

// MailConfig is ~/.config/comms-mail/mail.json (mode 0600).
// IMAP/POP3/SMTP passwords may be stored in plaintext on each ServerConfig
// for now (temporary; a secret store comes later).
type MailConfig struct {
	Accounts []AccountConfig `json:"accounts"`
	// SecretStore is where passwords and tokens are kept (secrets.go):
	// keyring, secretvault, encrypted or plain; empty before a choice.
	SecretStore string `json:"secretStore,omitempty"`
	// SecretVault is the secretvault vault they are kept in, with the
	// secretvault store; empty for secretvault's default vault.
	SecretVault string `json:"secretVault,omitempty"`
	// OpenPGP and SMIME are who does each format's work, and where
	// comms-mail's own keys are kept (keychoice.go).
	OpenPGP *KeyChoice `json:"openpgp,omitempty"`
	SMIME   *KeyChoice `json:"smime,omitempty"`
}

// AccountConfig is one IMAP or POP3 login plus SMTP submission.
type AccountConfig struct {
	ID         string       `json:"id"`
	Name       string       `json:"name"`
	Address    string       `json:"address"`
	Protocol   string       `json:"protocol,omitempty"` // "imap" (default) or "pop3"
	IMAP       ServerConfig `json:"imap"`
	POP        ServerConfig `json:"pop,omitempty"`
	SMTP       ServerConfig `json:"smtp"`
	Identities []Identity   `json:"identities,omitempty"`
	Provider   string       `json:"provider,omitempty"` // google, microsoft, ""
}

// NormalizeProtocol maps pop/pop3 → pop3, everything else → imap.
func NormalizeProtocol(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "pop", "pop3":
		return ProtoPOP3
	default:
		return ProtoIMAP
	}
}

// IsPOP3 is true when the account retrieves via POP3.
func (a AccountConfig) IsPOP3() bool {
	return NormalizeProtocol(a.Protocol) == ProtoPOP3
}

// Incoming is the retrieve server (POP when protocol is pop3, else IMAP).
func (a AccountConfig) Incoming() ServerConfig {
	if a.IsPOP3() {
		if strings.TrimSpace(a.POP.Host) != "" {
			return a.POP
		}
	}
	return a.IMAP
}

// ServerConfig is a host + how to get the password.
//
//	"password" a password typed here by hand: the next save moves it to
//	           D/secrets/passwords.json (0600), mail.json keeps none
//	"passEnv": "COMMS_MAIL_PASS"  reads os.Getenv when password is empty
//	"user" may differ from the From address
//
// Connection security is one enum — see TLSMode and ServerConfig.Mode:
//
//	"tlsMode": "ssl"       implicit TLS from the first byte (993 / 995 / 465)
//	"tlsMode": "starttls"  cleartext connect then a mandatory upgrade (143 / 110 / 587)
//	"tlsMode": "plain"     no TLS at all — opt-in, never a fallback
//
// The older "tls" / "starttls" booleans are still read (see Mode) and are
// mapped fail-closed: tls:true on a STARTTLS port now upgrades instead of
// silently producing a cleartext session.
type ServerConfig struct {
	Host     string `json:"host"`
	User     string `json:"user,omitempty"`
	Pass     string `json:"password,omitempty"`
	PassEnv  string `json:"passEnv,omitempty"`
	TLSMode  string `json:"tlsMode,omitempty"`  // ssl | starttls | plain
	TLS      *bool  `json:"tls,omitempty"`      // legacy: implicit TLS
	StartTLS *bool  `json:"starttls,omitempty"` // legacy: upgrade after connect
	Auth     string `json:"auth,omitempty"`     // plain (default), login, xoauth2
	tokenKey string // runtime; account id for the encrypted token store
	// locked (runtime) says the password is in the vault and the vault is
	// locked: nothing may connect with this config.
	locked bool
}

func (s ServerConfig) Username(fallback string) string {
	if strings.TrimSpace(s.User) != "" {
		return s.User
	}
	return fallback
}

func (s ServerConfig) Password() string {
	if p := s.Pass; p != "" {
		return p
	}
	name := strings.TrimSpace(s.PassEnv)
	if name == "" || name == legacyEnvPass {
		name = EnvPass
	}
	return os.Getenv(name)
}

// PlacesName is comms-mail's name among goframework's places
// (vfs-source-disk's UserPlaces): ~/.config/comms-mail, ~/.data/comms-mail.
const PlacesName = "comms-mail"

// ConfigDir holds the things a person edits or backs up: the account file
// (mail.json) and the window's own preferences (mailui.json):
// ~/.config/comms-mail on every system, goframework's UserPlaces Config
// (vfs-source-disk; the owner's rule, 2026-11-13: the home folder from
// HOME, USERPROFILE on Windows, alone; XDG_CONFIG_HOME moves nothing).
func ConfigDir() string {
	if places, err := disk.UserPlaces(PlacesName); err == nil {
		return places.Config
	}
	return filepath.Join(os.TempDir(), "comms-mail-config")
}

// ConfigPath is the account file, ConfigDir/mail.json. COMMS_MAIL_CONFIG
// overrides it with an exact path (test isolation, a second profile).
func ConfigPath() string {
	if p := os.Getenv(EnvConfig); p != "" {
		return p
	}
	return filepath.Join(ConfigDir(), "mail.json")
}

// DataDir is the on-disk cache root: the SQLite database, the raw .eml
// blobs, OAuth tokens and opened-attachment copies — everything a re-sync
// can rebuild. COMMS_MAIL_DATA overrides it; otherwise ~/.data/comms-mail
// on every system, UserPlaces' Data, a sibling of ConfigDir.
func DataDir() string {
	if p := os.Getenv(EnvData); p != "" {
		return p
	}
	if places, err := disk.UserPlaces(PlacesName); err == nil {
		return places.Data
	}
	return filepath.Join(os.TempDir(), "comms-mail-data")
}

// SaveConfig writes mail.json with mode 0600 (owner-only). The passwords
// cfg holds (the plain store's, and those from before a store was chosen)
// are not written into it: they go to D/secrets/passwords.json, 0600
// (plainPasswordsPath), which LoadConfig reads them from, so that
// ~/.config holds no secret (the owner, 2026-11-26). That file is written
// first, holding exactly cfg's passwords (removed when cfg has none), then
// mail.json.
func SaveConfig(cfg MailConfig) error {
	cfg.Accounts = slices.Clone(cfg.Accounts) // the caller's keep their passwords
	passwords := map[string]string{}
	for i := range cfg.Accounts {
		a, err := SanitizeAccountConfig(cfg.Accounts[i])
		if err != nil {
			return err
		}
		for _, which := range []string{"imap", "pop", "smtp"} {
			if sc := serverOf(&a, which); sc.Pass != "" {
				passwords[plainPasswordName(a, which)] = sc.Pass
				sc.Pass = ""
			}
		}
		cfg.Accounts[i] = a
	}
	if err := writePlainPasswords(passwords); err != nil {
		return err
	}
	path := ConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := WriteFileAtomic(path, b, 0o600); err != nil {
		return err
	}
	// A mail.json the user created by hand keeps its original mode through
	// a rename, so force owner-only every time we touch it.
	return os.Chmod(path, 0o600)
}

// SanitizeAccountConfig fills defaults. Inline passwords are kept; passEnv
// that is not a valid environment variable name is ignored.
func SanitizeAccountConfig(a AccountConfig) (AccountConfig, error) {
	a.Protocol = NormalizeProtocol(a.Protocol)
	a.Address = strings.TrimSpace(a.Address)
	a.Name = strings.TrimSpace(a.Name)
	a.IMAP.Host = strings.TrimSpace(a.IMAP.Host)
	a.POP.Host = strings.TrimSpace(a.POP.Host)
	a.SMTP.Host = strings.TrimSpace(a.SMTP.Host)
	a.IMAP.User = strings.TrimSpace(a.IMAP.User)
	a.POP.User = strings.TrimSpace(a.POP.User)
	a.SMTP.User = strings.TrimSpace(a.SMTP.User)
	if a.IsPOP3() && a.POP.Host == "" && a.IMAP.Host != "" {
		a.POP = a.IMAP
		a.POP.Host = strings.TrimSpace(a.IMAP.Host)
	}
	in := a.Incoming()
	if a.Address == "" && in.User == "" {
		return a, fmt.Errorf("mail: address or incoming user required")
	}
	if a.IsPOP3() {
		if a.POP.Host == "" {
			return a, fmt.Errorf("mail: POP3 host required")
		}
	} else if a.IMAP.Host == "" {
		return a, fmt.Errorf("mail: IMAP host required")
	}
	if a.Address == "" {
		a.Address = in.User
	}
	if a.IsPOP3() {
		if a.POP.User == "" {
			a.POP.User = a.Address
		}
		if a.POP.Pass == "" && a.IMAP.Pass != "" {
			a.POP.Pass = a.IMAP.Pass
		}
		sanitizeServerSecret(&a.POP)
	} else if a.IMAP.User == "" {
		a.IMAP.User = a.Address
	}
	if a.Name == "" {
		a.Name = DisplayName(a.Address)
	}
	// The account id reaches the filesystem (raw/<id>/…, meta/…): it must
	// never contain a separator or a dot-dot segment.
	if strings.TrimSpace(a.ID) == "" {
		a.ID = slug(a.Address)
	}
	a.ID = safeID(a.ID)
	sanitizeServerSecret(&a.IMAP)
	in = a.Incoming()
	if a.SMTP.Host == "" {
		a.SMTP.Host = guessSMTP(in.Host)
	}
	if a.SMTP.User == "" {
		a.SMTP.User = in.User
	}
	if a.SMTP.Pass == "" && in.Pass != "" {
		a.SMTP.Pass = in.Pass
	}
	sanitizeServerSecret(&a.SMTP)
	if a.SMTP.PassEnv == "" && in.PassEnv != "" {
		a.SMTP.PassEnv = in.PassEnv
	}
	if len(a.Identities) == 0 {
		a.Identities = []Identity{{
			ID: a.ID + "-default", AccountID: a.ID, Name: a.Name, Address: a.Address, Default: true,
		}}
	}
	for i := range a.Identities {
		if a.Identities[i].AccountID == "" {
			a.Identities[i].AccountID = a.ID
		}
	}
	return a, nil
}

func sanitizeServerSecret(s *ServerConfig) {
	if s == nil {
		return
	}
	if s.Pass != "" {
		if s.PassEnv == "" || s.PassEnv == EnvPass {
			s.PassEnv = ""
			return
		}
		s.PassEnv = envVarName(s.PassEnv)
		if s.PassEnv == EnvPass {
			s.PassEnv = ""
		}
		return
	}
	s.PassEnv = envVarName(s.PassEnv)
}

func envVarName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || s == legacyEnvPass {
		return EnvPass
	}
	for i, c := range s {
		ok := c == '_' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (i > 0 && c >= '0' && c <= '9')
		if !ok {
			return EnvPass
		}
	}
	return s
}

// KeepExistingSecrets copies the passwords of the stored config into a,
// so a save that omits them does not erase them — but a password only
// stays with the server and user it was saved for. A save that points a
// server elsewhere must bring that server's password (LeftBehind says
// which), so no request can send a saved password to a host of its
// choosing.
func KeepExistingSecrets(a AccountConfig, existing []AccountConfig) AccountConfig {
	for _, old := range existing {
		if old.ID != a.ID {
			continue
		}
		keep := func(next *ServerConfig, prev ServerConfig) {
			if next.Pass == "" && sameLogin(*next, prev) {
				next.Pass = prev.Pass
			}
		}
		keep(&a.IMAP, old.IMAP)
		keep(&a.POP, old.POP)
		keep(&a.SMTP, old.SMTP)
		if a.Protocol == "" {
			a.Protocol = old.Protocol
		}
		break
	}
	return a
}

// accountSettings is account id's settings as st keeps them, without
// their passwords: what Settings › Accounts › Edit starts from.
func accountSettings(st Store, id string) (AccountConfig, error) {
	cs, ok := st.(interface {
		AccountConfig(id string) (AccountConfig, bool)
	})
	if !ok {
		return AccountConfig{}, fmt.Errorf("mail: accounts cannot be edited here")
	}
	id = strings.TrimSpace(id)
	a, found := cs.AccountConfig(id)
	if !found && id != LocalAccountID {
		return AccountConfig{}, fmt.Errorf("mail: no account %s", id)
	}
	if !found || a.IsLocal() {
		return AccountConfig{}, fmt.Errorf("%s has no server settings to edit", LocalAccountName)
	}
	a.IMAP.Pass, a.POP.Pass, a.SMTP.Pass = "", "", ""
	a.Identities = append([]Identity(nil), a.Identities...)
	return a, nil
}

// LeftBehind names the servers of a whose saved password was not carried
// over because the server or user changed: they need the password again.
func LeftBehind(a AccountConfig, existing []AccountConfig) []string {
	var out []string
	for _, old := range existing {
		if old.ID != a.ID {
			continue
		}
		for _, pair := range [][2]ServerConfig{{a.IMAP, old.IMAP}, {a.POP, old.POP}, {a.SMTP, old.SMTP}} {
			next, prev := pair[0], pair[1]
			if next.Pass == "" && prev.Pass != "" && next.Host != "" && !sameLogin(next, prev) {
				out = append(out, serverHostOnly(next.Host))
			}
		}
	}
	return out
}

// sameLogin reports whether two server settings are the same login: the
// same host (whatever the port) and user.
func sameLogin(a, b ServerConfig) bool {
	return strings.EqualFold(serverHostOnly(a.Host), serverHostOnly(b.Host)) &&
		strings.EqualFold(strings.TrimSpace(a.User), strings.TrimSpace(b.User))
}

// serverHostOnly is "host" of "host:port" (and of "[v6]:port").
func serverHostOnly(hp string) string {
	hp = strings.TrimSpace(hp)
	if h, _, err := net.SplitHostPort(hp); err == nil {
		return h
	}
	return strings.Trim(hp, "[]")
}

func upsertAccountConfig(list []AccountConfig, a AccountConfig) []AccountConfig {
	for i, x := range list {
		if x.ID == a.ID {
			list[i] = a
			return list
		}
	}
	return append(list, a)
}

func dropAccountConfig(list []AccountConfig, id string) []AccountConfig {
	out := list[:0]
	for _, x := range list {
		if x.ID == id || (id != "" && slug(x.Address) == id) {
			continue
		}
		out = append(out, x)
	}
	return out
}

// LoadConfig reads the JSON file. Missing file is not an error (empty config).
func LoadConfig() (MailConfig, error) {
	path := ConfigPath()
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return MailConfig{}, nil
		}
		return MailConfig{}, err
	}
	var cfg MailConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return MailConfig{}, fmt.Errorf("mail config %s: %w", path, err)
	}
	// The passwords kept apart (SaveConfig): a password typed into
	// mail.json by hand is taken over them, and moves there at the next
	// save.
	passwords, err := readPlainPasswords()
	if err != nil {
		return cfg, err
	}
	for i := range cfg.Accounts {
		a := &cfg.Accounts[i]
		for _, which := range []string{"imap", "pop", "smtp"} {
			if sc := serverOf(a, which); sc.Pass == "" {
				sc.Pass = passwords[plainPasswordName(*a, which)]
			}
		}
	}
	return cfg, nil
}

// plainPasswordName is a server's password's name in passwords.json: its
// account's id as SaveConfig writes it (SanitizeAccountConfig's), so that
// the name read is the name written.
func plainPasswordName(a AccountConfig, which string) string {
	return passSecret(safeID(accountKeyID(a)), which)
}

// plainPasswordsPath is the plain file of the account passwords,
// D/secrets/passwords.json (0600): their names are passSecret's.
func plainPasswordsPath() string { return filepath.Join(SecretsDir(), "passwords.json") }

func readPlainPasswords() (map[string]string, error) {
	out := map[string]string{}
	b, err := os.ReadFile(plainPasswordsPath())
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("%s: %w", plainPasswordsPath(), err)
	}
	return out, nil
}

// writePlainPasswords writes the passwords' file, 0600 in a 0700 folder,
// or removes it when there are none.
func writePlainPasswords(m map[string]string) error {
	if len(m) == 0 {
		if err := os.Remove(plainPasswordsPath()); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(SecretsDir(), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(plainPasswordsPath(), b, 0o600)
}

// ConfigFromEnv builds a single-account config from COMMS_MAIL_* (no file).
func ConfigFromEnv() (MailConfig, error) {
	host := strings.TrimSpace(os.Getenv(EnvHost))
	user := strings.TrimSpace(os.Getenv(EnvUser))
	if host == "" || user == "" {
		return MailConfig{}, fmt.Errorf("imap: set COMMS_MAIL_HOST and COMMS_MAIL_USER (or a config file)")
	}
	name := strings.TrimSpace(os.Getenv(EnvName))
	if name == "" {
		name = DisplayName(user)
	}
	smtpHost := strings.TrimSpace(os.Getenv(EnvSMTPHost))
	if smtpHost == "" {
		smtpHost = guessSMTP(host)
	}
	passEnv := strings.TrimSpace(os.Getenv(EnvPassEnv))
	if passEnv == "" {
		passEnv = EnvPass
	}
	id := "imap"
	acc := AccountConfig{
		ID: id, Name: name, Address: user, Protocol: ProtoIMAP,
		IMAP: ServerConfig{Host: host, User: user, PassEnv: passEnv},
		SMTP: ServerConfig{Host: smtpHost, User: user, PassEnv: passEnv},
		Identities: []Identity{{
			ID: id + "-default", AccountID: id, Name: name, Address: user, Default: true,
		}},
	}
	return MailConfig{Accounts: []AccountConfig{acc}}, nil
}

func guessSMTP(incoming string) string {
	host, _, _ := strings.Cut(incoming, ":")
	stripped := host
	for _, p := range []string{"imap.", "pop.", "pop3."} {
		stripped = strings.TrimPrefix(stripped, p)
	}
	if stripped == host || stripped == "" {
		base := strings.TrimPrefix(strings.TrimPrefix(incoming, "imap."), "pop.")
		return "smtp." + base
	}
	return "smtp." + stripped + ":587"
}

func accountFromConfig(a AccountConfig, transport string) Account {
	proto := NormalizeProtocol(a.Protocol)
	if transport == "" || transport == ProtoIMAP {
		transport = proto
	}
	return Account{ID: a.ID, Name: a.Name, Address: a.Address, Transport: transport, Protocol: proto}
}

func boolPtrVal(v bool) *bool { return &v }
