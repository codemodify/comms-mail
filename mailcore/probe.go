package mailcore

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"syscall"
	"time"
)

// ProbeRequest is accounts.test / hosts.probe.
type ProbeRequest struct {
	Address   string `json:"address"`
	User      string `json:"user,omitempty"`
	Password  string `json:"password,omitempty"`
	Protocol  string `json:"protocol,omitempty"` // imap, pop3, or empty (try both)
	Host      string `json:"host,omitempty"`
	// TLSMode is the connection security the account will use on Host
	// (AccountConfig.IncomingTLS of the form's settings): Host is tried
	// exactly so. "" resolves it as an account with none set does
	// (ServerConfig.Mode: the port's convention, else TLS).
	TLSMode   string `json:"tlsMode,omitempty"`
	// Account, when set, is the form's settings as EditAccount saves
	// them: the daemon makes the account from it the same way and sets
	// Protocol, Host and TLSMode from it.
	Account   *AccountEdit `json:"account,omitempty"`
	IMAP      string `json:"imap,omitempty"`
	POP       string `json:"pop,omitempty"`
	TimeoutMS int    `json:"timeoutMs,omitempty"`
	Auto      bool   `json:"auto,omitempty"` // try the other protocol if the preferred fails
}

// ProbeResult is what Test connection reports.
type ProbeResult struct {
	OK       bool   `json:"ok"`
	Protocol string `json:"protocol,omitempty"`
	Host     string `json:"host,omitempty"`
	TLSMode  string `json:"tlsMode,omitempty"` // ssl, starttls, plain
	Error    string `json:"error,omitempty"`
	Detail   string `json:"detail,omitempty"`
	// Tried is every server tried, in order, each with why it failed
	// (the last one empty when it answered).
	Tried []ProbeAttempt `json:"tried,omitempty"`
}

// ProbeAttempt is one server Test connection tried.
type ProbeAttempt struct {
	Protocol string `json:"protocol"`
	Host     string `json:"host"`
	TLSMode  string `json:"tlsMode"`
	Error    string `json:"error,omitempty"`
}

// Line is the attempt as one line: "IMAP host:993 (ssl): why".
func (t ProbeAttempt) Line() string {
	line := fmt.Sprintf("%s %s (%s)", strings.ToUpper(t.Protocol), t.Host, t.TLSMode)
	if t.Error != "" {
		line += ": " + t.Error
	}
	return line
}

type probeCand struct {
	Protocol string
	Host     string
	Mode     TLSMode
}

func (c probeCand) tlsMode() string { return string(c.Mode) }

// ProbeAccount dials IMAP and/or POP3 with the typed user/password.
// Overall time is capped (default 8s) so the Add Account UI stays usable.
func ProbeAccount(req ProbeRequest) ProbeResult {
	user := strings.TrimSpace(req.User)
	if user == "" {
		user = strings.TrimSpace(req.Address)
	}
	pass := req.Password
	cands := probeCandidates(req)
	if len(cands) == 0 {
		return ProbeResult{Error: "no host to probe — enter an email or incoming server"}
	}
	overall := 8 * time.Second
	if req.TimeoutMS > 0 {
		overall = time.Duration(req.TimeoutMS) * time.Millisecond
	}
	deadline := time.Now().Add(overall)
	var tried []ProbeAttempt
	var errs []error
	for _, c := range cands {
		if time.Now().After(deadline) {
			break
		}
		to := 2 * time.Second
		if rem := time.Until(deadline); rem < to {
			to = rem
		}
		if to < 200*time.Millisecond {
			break
		}
		err := probeOne(c, user, pass, to)
		at := ProbeAttempt{Protocol: c.Protocol, Host: c.Host, TLSMode: c.tlsMode()}
		if err == nil {
			tried = append(tried, at)
			detail := c.Protocol + " " + c.Host + " " + c.tlsMode()
			if pass == "" {
				detail += " (greeting only — no password)"
			}
			return ProbeResult{
				OK: true, Protocol: c.Protocol, Host: c.Host, TLSMode: c.tlsMode(),
				Detail: detail, Tried: tried,
			}
		}
		at.Error = err.Error()
		tried = append(tried, at)
		errs = append(errs, err)
	}
	if len(tried) == 0 {
		return ProbeResult{Error: "connection failed: no time left to try a server"}
	}
	// The error shown is the typed server's when there is one (it is
	// tried first), else the one that got furthest: a server that
	// answered and refused beats a name that does not resolve.
	best := 0
	if strings.TrimSpace(req.Host) == "" {
		for i := range errs {
			if probeReach(errs[i]) > probeReach(errs[best]) {
				best = i
			}
		}
	}
	lines := make([]string, len(tried))
	for i, t := range tried {
		lines[i] = t.Line()
	}
	return ProbeResult{
		Protocol: tried[best].Protocol, Host: tried[best].Host, TLSMode: tried[best].TLSMode,
		Error:  tried[best].Line(),
		Detail: fmt.Sprintf("tried %d server(s): %s", len(tried), strings.Join(lines, "; ")),
		Tried:  tried,
	}
}

// probeReach is how far a failed try got: 0 the name did not resolve,
// 1 nothing answered there, 2 something answered but not as the server
// (TLS, greeting), 3 the server answered and refused the sign-in or
// would not take the password in the clear.
func probeReach(err error) int {
	var dns *net.DNSError
	var no errProbeNoTLS
	msg := strings.ToLower(err.Error())
	switch {
	case errors.As(err, &no):
		return 3
	case strings.Contains(msg, "login") || strings.Contains(msg, "auth") || strings.Contains(msg, "-err"):
		return 3
	case errors.As(err, &dns):
		return 0
	case errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, os.ErrDeadlineExceeded) ||
		strings.Contains(msg, "connection refused") || strings.Contains(msg, "timeout"):
		return 1
	}
	return 2
}

func probeCandidates(req ProbeRequest) []probeCand {
	prefer := strings.ToLower(strings.TrimSpace(req.Protocol))
	if prefer == "pop" {
		prefer = ProtoPOP3
	}
	auto := req.Auto || prefer == "" || prefer == "auto"
	if prefer == "auto" {
		prefer = ""
	}

	var out []probeCand
	host := strings.TrimSpace(req.Host)
	imapHost := strings.TrimSpace(req.IMAP)
	popHost := strings.TrimSpace(req.POP)
	if host != "" {
		// The form's server, first and exactly as the account will
		// reach it.
		if prefer == ProtoPOP3 {
			out = append(out, accountCand(ProtoPOP3, host, req.TLSMode))
		} else if prefer == ProtoIMAP {
			out = append(out, accountCand(ProtoIMAP, host, req.TLSMode))
		} else {
			out = append(out, accountCand(ProtoIMAP, host, req.TLSMode))
			out = append(out, accountCand(ProtoPOP3, host, req.TLSMode))
		}
		if !auto {
			return dedupeProbeCands(out)
		}
	}
	if imapHost != "" && (auto || prefer != ProtoPOP3) {
		out = append(out, candsForHost(ProtoIMAP, imapHost)...)
	}
	if popHost != "" && (auto || prefer == ProtoPOP3 || prefer == "") {
		out = append(out, candsForHost(ProtoPOP3, popHost)...)
	}

	domain := domainOfAddress(req.Address)
	if domain != "" {
		g := GuessMailHosts(req.Address)
		if auto || prefer != ProtoPOP3 {
			out = append(out, candsForHost(ProtoIMAP, g.IMAP)...)
			out = append(out, imapCommonHosts(domain)...)
		}
		if auto || prefer == ProtoPOP3 || prefer == "" {
			out = append(out, candsForHost(ProtoPOP3, g.POP)...)
			out = append(out, popCommonHosts(domain)...)
		}
	}
	out = dedupeProbeCands(out)
	if prefer == ProtoPOP3 || prefer == ProtoIMAP {
		typed := 0
		if host != "" {
			typed = 1 // the form's server stays first
		}
		out = append(out[:typed:typed], sortProbeCands(out[typed:], prefer)...)
	}
	return out
}

// accountCand is host as an account of proto with that TLS mode reaches
// it: the same ServerConfig.Mode and HostPort as its connections.
func accountCand(proto, host, mode string) probeCand {
	proto = NormalizeProtocol(proto)
	s := ServerConfig{Host: strings.TrimSpace(host), TLSMode: mode}
	def := portsFor(proto)
	return probeCand{Protocol: proto, Host: s.HostPort(def), Mode: s.Mode(def)}
}

func candsForHost(proto, host string) []probeCand {
	host = strings.TrimSpace(host)
	if host == "" {
		return nil
	}
	proto = NormalizeProtocol(proto)
	if !strings.Contains(host, ":") {
		if proto == ProtoPOP3 {
			return []probeCand{
				{Protocol: ProtoPOP3, Host: host + ":995", Mode: TLSImplicit},
				{Protocol: ProtoPOP3, Host: host + ":110", Mode: TLSStartTLS},
			}
		}
		return []probeCand{
			{Protocol: ProtoIMAP, Host: host + ":993", Mode: TLSImplicit},
			{Protocol: ProtoIMAP, Host: host + ":143", Mode: TLSStartTLS},
		}
	}
	return []probeCand{accountCand(proto, host, "")}
}

func imapCommonHosts(domain string) []probeCand {
	return []probeCand{
		{Protocol: ProtoIMAP, Host: "imap." + domain + ":993", Mode: TLSImplicit},
		{Protocol: ProtoIMAP, Host: "mail." + domain + ":993", Mode: TLSImplicit},
		{Protocol: ProtoIMAP, Host: "imap." + domain + ":143", Mode: TLSStartTLS},
		{Protocol: ProtoIMAP, Host: "mail." + domain + ":143", Mode: TLSStartTLS},
	}
}

func popCommonHosts(domain string) []probeCand {
	return []probeCand{
		{Protocol: ProtoPOP3, Host: "pop." + domain + ":995", Mode: TLSImplicit},
		{Protocol: ProtoPOP3, Host: "mail." + domain + ":995", Mode: TLSImplicit},
		{Protocol: ProtoPOP3, Host: "pop." + domain + ":110", Mode: TLSStartTLS},
		{Protocol: ProtoPOP3, Host: "mail." + domain + ":110", Mode: TLSStartTLS},
	}
}

func dedupeProbeCands(in []probeCand) []probeCand {
	seen := map[string]bool{}
	var out []probeCand
	for _, c := range in {
		key := c.Protocol + "|" + c.Host + "|" + c.tlsMode()
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, c)
	}
	return out
}

func sortProbeCands(in []probeCand, prefer string) []probeCand {
	if prefer == "" {
		return in
	}
	var first, rest []probeCand
	for _, c := range in {
		if c.Protocol == prefer {
			first = append(first, c)
		} else {
			rest = append(rest, c)
		}
	}
	return append(first, rest...)
}

func probeOne(c probeCand, user, pass string, timeout time.Duration) error {
	if c.Protocol == ProtoPOP3 {
		return probePOP3(c, user, pass, timeout)
	}
	return probeIMAP(c, user, pass, timeout)
}

func probeIMAP(c probeCand, user, pass string, timeout time.Duration) error {
	conn, err := dialMode(c.Host, c.Mode, timeout)
	if err != nil {
		return fmt.Errorf("imap %s: %w", c.Host, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))
	r := bufio.NewReaderSize(conn, 64*1024)
	greet, err := readCRLF(r)
	if err != nil {
		return fmt.Errorf("imap %s greeting: %w", c.Host, err)
	}
	if !strings.Contains(strings.ToUpper(greet), "OK") && !strings.Contains(strings.ToUpper(greet), "PREAUTH") {
		return fmt.Errorf("imap %s: unexpected greeting %q", c.Host, greet)
	}
	if c.Mode == TLSStartTLS {
		if err := writeCRLF(conn, "a1 STARTTLS"); err != nil {
			return err
		}
		ln, err := readCRLF(r)
		if err != nil {
			return fmt.Errorf("imap STARTTLS: %w", err)
		}
		if !strings.Contains(strings.ToUpper(ln), "OK") {
			return errNoSTARTTLS("imap", c.Host)
		}
		up, err := upgradeToTLS(conn, c.Host)
		if err != nil {
			return fmt.Errorf("imap STARTTLS handshake: %w", err)
		}
		conn = up
		_ = conn.SetDeadline(time.Now().Add(timeout))
		r = bufio.NewReaderSize(conn, 64*1024)
	}
	if strings.TrimSpace(pass) == "" {
		return nil
	}
	if !c.Mode.Encrypted() && !isLoopbackHost(c.Host) {
		// Reachable when the user typed a custom port: report the server as
		// reachable rather than leaking the password to test it.
		return errProbeNoTLS{host: c.Host}
	}
	if err := writeCRLF(conn, fmt.Sprintf("a2 LOGIN %s %s", imapQuote(user), imapQuote(pass))); err != nil {
		return err
	}
	for {
		ln, err := readCRLF(r)
		if err != nil {
			return fmt.Errorf("imap LOGIN: %w", err)
		}
		up := strings.ToUpper(ln)
		if strings.HasPrefix(up, "A2 ") {
			if strings.Contains(up, " OK") {
				_ = writeCRLF(conn, "a3 LOGOUT")
				return nil
			}
			return fmt.Errorf("imap LOGIN: %s", ln)
		}
	}
}

// errProbeNoTLS marks "server answered, but we would not authenticate in
// the clear" so Test connection can say so instead of claiming failure.
type errProbeNoTLS struct{ host string }

func (e errProbeNoTLS) Error() string {
	return "reachable, but " + e.host + " offers no TLS — not sending the password (set a 993/995 or 143/110 port)"
}

func probePOP3(c probeCand, user, pass string, timeout time.Duration) error {
	if strings.TrimSpace(pass) != "" && !c.Mode.Encrypted() && !isLoopbackHost(c.Host) {
		pass = ""
	}
	cli := &pop3Client{cfg: ServerConfig{
		Host: c.Host, User: user, Pass: pass, TLSMode: string(c.Mode),
	}, user: user, timeout: timeout}
	if err := cli.connect(); err != nil {
		return err
	}
	cli.close()
	return nil
}

func readCRLF(r *bufio.Reader) (string, error) {
	ln, err := r.ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimRight(ln, "\r\n"), nil
}

func writeCRLF(c net.Conn, s string) error {
	_, err := c.Write([]byte(s + "\r\n"))
	return err
}
