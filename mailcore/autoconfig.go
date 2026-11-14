package mailcore

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	dns "goframework.io/networking-dns"
)

// Finding an account's servers from its address, as Thunderbird does,
// when the person asks (Find settings): the domain is looked up, and the
// provider's web server is asked, so neither happens by itself. In order,
// the first that answers:
//
//  1. the providers comms-mail knows (gmail.com, outlook.com, ...): no
//     network at all;
//  2. Thunderbird's autoconfig: https://autoconfig.<domain>/mail/config-v1.1.xml,
//     then https://<domain>/.well-known/autoconfig/mail/config-v1.1.xml
//     (https only: a configuration fetched in the clear could send the
//     password anywhere);
//  3. RFC 6186's SRV records: _imaps._tcp, _imap._tcp, _pop3s._tcp,
//     _pop3._tcp, _submissions._tcp (RFC 8314), _submission._tcp;
//  4. the domain's MX: a mail host of a provider comms-mail knows (Google
//     Workspace, Microsoft 365, ...), else the common names (imap., mail.,
//     smtp. of the domain and of the MX's) tried on their TLS ports.
//
// Plaintext is never chosen: a server offered only without TLS is left
// out and the Discovery's notes say so; STARTTLS servers are kept, and
// comms-mail refuses them if the server does not upgrade. What is found is
// shown, and the person confirms or edits it.

// DiscoveredServer is one server found.
type DiscoveredServer struct {
	Protocol string `json:"protocol"`       // imap, pop3, smtp
	Host     string `json:"host"`           // host:port
	TLSMode  string `json:"tlsMode"`        // ssl, starttls
	Auth     string `json:"auth,omitempty"` // password, xoauth2
	User     string `json:"user,omitempty"` // the username, when it is not the address
}

// Discovery is what DiscoverAccount found.
type Discovery struct {
	Address string `json:"address"`
	// Source is where the servers came from: builtin, autoconfig,
	// well-known, srv, mx, guess; "" when nothing was found.
	Source string `json:"source,omitempty"`
	// From is the address or DNS name it was read from.
	From string `json:"from,omitempty"`
	// Provider is google, microsoft or another known provider: Google and
	// Microsoft sign in with OAuth.
	Provider string `json:"provider,omitempty"`
	// OAuth says this build can sign the address in with its provider.
	OAuth bool `json:"oauth,omitempty"`
	// Incoming and Outgoing are the servers, the preferred first.
	Incoming []DiscoveredServer `json:"incoming,omitempty"`
	Outgoing []DiscoveredServer `json:"outgoing,omitempty"`
	// Notes say what was left out and why (a plaintext server), and what
	// failed on the way.
	Notes []string `json:"notes,omitempty"`
}

// Found tells whether there is a server to receive and one to send with.
func (d Discovery) Found() bool { return len(d.Incoming) > 0 && len(d.Outgoing) > 0 }

// Summary is the Discovery in a line or two, for a form's note.
func (d Discovery) Summary() string {
	if !d.Found() {
		s := "No settings found for this address: type the servers."
		if len(d.Notes) > 0 {
			s += " " + strings.Join(d.Notes, " ")
		}
		return s
	}
	in, out := d.Incoming[0], d.Outgoing[0]
	s := fmt.Sprintf("Found (%s): %s %s (%s), sending %s (%s).", DiscoverySourceLabel(d.Source),
		strings.ToUpper(in.Protocol), in.Host, TLSModeLabel(in.TLSMode), out.Host, TLSModeLabel(out.TLSMode))
	if d.OAuth {
		s += " Sign in with " + providerTitle(d.Provider) + " works for this address."
	}
	if len(d.Notes) > 0 {
		s += " " + strings.Join(d.Notes, " ")
	}
	return s + " Check them, edit them if needed, then Test or Save."
}

// DiscoverySourceLabel names a Discovery's source for the person.
func DiscoverySourceLabel(source string) string {
	switch source {
	case "builtin":
		return "a provider comms-mail knows"
	case "autoconfig", "well-known":
		return "the provider's configuration"
	case "srv":
		return "the domain's SRV records"
	case "mx":
		return "the domain's mail servers"
	case "guess":
		return "common server names that answered"
	}
	return source
}

// TLSModeLabel names a TLS mode for the person.
func TLSModeLabel(mode string) string {
	switch TLSMode(mode) {
	case TLSImplicit:
		return "TLS"
	case TLSStartTLS:
		return "STARTTLS"
	case TLSPlain:
		return "no encryption"
	}
	return mode
}

// discoverer holds what DiscoverAccount reaches the network with, so a
// test points it at servers of its own.
type discoverer struct {
	http *http.Client
	dns  *dnsAsker
	dial func(ctx context.Context, network, address string) (net.Conn, error)
	// probeTimeout bounds each guessed server's TCP connect.
	probeTimeout time.Duration
}

// autoconfigLimit is the most of a configuration document read.
const autoconfigLimit = 256 << 10

func newDiscoverer() *discoverer {
	d := &net.Dialer{Timeout: 5 * time.Second}
	return &discoverer{
		http: &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if req.URL.Scheme != "https" {
					return fmt.Errorf("autoconfig: refusing a redirect to %s", req.URL.Scheme)
				}
				if len(via) >= 3 {
					return fmt.Errorf("autoconfig: too many redirects")
				}
				return nil
			},
		},
		dns:          newDNSAsker(resolverAddr()),
		dial:         d.DialContext,
		probeTimeout: 3 * time.Second,
	}
}

// DiscoverAccount finds address's servers (above), within ctx.
func DiscoverAccount(ctx context.Context, address string) Discovery {
	return discovererFor().discover(ctx, address)
}

// discovererFor makes DiscoverAccount's discoverer: a test's own servers
// in its place.
var discovererFor = newDiscoverer

func (dc *discoverer) discover(ctx context.Context, address string) Discovery {
	address = strings.TrimSpace(address)
	out := Discovery{Address: address}
	domain := domainOfAddress(address)
	if domain == "" || !strings.Contains(domain, ".") || strings.ContainsAny(domain, "/?#@ \t") {
		out.Notes = append(out.Notes, "That is not an address with a domain.")
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	if g := GuessMailHosts(address); g.Provider != "" {
		return dc.finish(fromGuess(out, g, "builtin", domain))
	}
	for _, try := range []struct{ source, url string }{
		{"autoconfig", "https://autoconfig." + domain + "/mail/config-v1.1.xml?emailaddress=" + url.QueryEscape(address)},
		{"well-known", "https://" + domain + "/.well-known/autoconfig/mail/config-v1.1.xml?emailaddress=" + url.QueryEscape(address)},
	} {
		got, err := dc.autoconfig(ctx, try.url, address)
		if err != nil {
			continue // most domains publish none: not worth a note
		}
		got.Source, got.From = try.source, try.url
		got.Notes = append(out.Notes, got.Notes...)
		if got.Found() {
			return dc.finish(got)
		}
		out.Notes = got.Notes
	}
	if got := dc.srv(ctx, address, domain); got.Found() {
		got.Notes = append(out.Notes, got.Notes...)
		return dc.finish(got)
	} else {
		out.Notes = append(out.Notes, got.Notes...)
	}
	got := dc.mx(ctx, address, domain)
	got.Notes = append(out.Notes, got.Notes...)
	return dc.finish(got)
}

// finish names the provider from the servers when nothing did, and says
// whether this build signs it in.
func (dc *discoverer) finish(d Discovery) Discovery {
	if d.Provider == "" && len(d.Incoming) > 0 {
		d.Provider = providerForHost(d.Incoming[0].Host)
	}
	if d.Provider == "google" || d.Provider == "microsoft" {
		d.OAuth = OAuthConfigured(d.Provider)
	}
	return d
}

// fromGuess is a GuessedHosts as a Discovery.
func fromGuess(d Discovery, g GuessedHosts, source, from string) Discovery {
	d.Source, d.From, d.Provider = source, from, g.Provider
	if g.IMAP != "" {
		d.Incoming = append(d.Incoming, DiscoveredServer{Protocol: ProtoIMAP, Host: g.IMAP, TLSMode: string(tlsModeForHost(g.IMAP)), Auth: "password"})
	}
	if g.POP != "" {
		d.Incoming = append(d.Incoming, DiscoveredServer{Protocol: ProtoPOP3, Host: g.POP, TLSMode: string(tlsModeForHost(g.POP)), Auth: "password"})
	}
	if g.SMTP != "" {
		d.Outgoing = append(d.Outgoing, DiscoveredServer{Protocol: "smtp", Host: g.SMTP, TLSMode: string(smtpModeForHost(g.SMTP)), Auth: "password"})
	}
	return d
}

func smtpModeForHost(host string) TLSMode {
	if portOf(host) == "465" {
		return TLSImplicit
	}
	return TLSStartTLS
}

// providerForHost is the provider a mail server belongs to.
func providerForHost(host string) string {
	h, _, err := net.SplitHostPort(host)
	if err != nil {
		h = host
	}
	h = strings.ToLower(strings.TrimSuffix(h, "."))
	for _, p := range mxProviders {
		for _, suffix := range p.suffixes {
			if h == strings.TrimPrefix(suffix, ".") || strings.HasSuffix(h, suffix) {
				return p.provider
			}
		}
	}
	switch {
	case h == "imap.gmail.com" || h == "smtp.gmail.com":
		return "google"
	case h == "outlook.office365.com" || h == "smtp.office365.com" || h == "smtp-mail.outlook.com":
		return "microsoft"
	}
	return ""
}

// ---------------------------------------------------------------------
// autoconfig (Thunderbird's config-v1.1.xml)

type acConfig struct {
	XMLName  xml.Name   `xml:"clientConfig"`
	Provider acProvider `xml:"emailProvider"`
}

type acProvider struct {
	ID       string     `xml:"id,attr"`
	Domains  []string   `xml:"domain"`
	Incoming []acServer `xml:"incomingServer"`
	Outgoing []acServer `xml:"outgoingServer"`
}

type acServer struct {
	Type           string   `xml:"type,attr"`
	Hostname       string   `xml:"hostname"`
	Port           string   `xml:"port"`
	SocketType     string   `xml:"socketType"`
	Authentication []string `xml:"authentication"`
	Username       string   `xml:"username"`
}

func (dc *discoverer) autoconfig(ctx context.Context, u, address string) (Discovery, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return Discovery{}, err
	}
	req.Header.Set("Accept", "application/xml, text/xml")
	resp, err := dc.http.Do(req)
	if err != nil {
		return Discovery{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Discovery{}, fmt.Errorf("autoconfig: %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, autoconfigLimit+1))
	if err != nil {
		return Discovery{}, err
	}
	if len(body) > autoconfigLimit {
		return Discovery{}, errors.New("autoconfig: the document is too long")
	}
	return parseAutoconfig(body, address)
}

// parseAutoconfig reads a config-v1.1.xml for address.
func parseAutoconfig(body []byte, address string) (Discovery, error) {
	var c acConfig
	dec := xml.NewDecoder(strings.NewReader(string(body)))
	dec.Strict = true
	if err := dec.Decode(&c); err != nil {
		return Discovery{}, fmt.Errorf("autoconfig: %w", err)
	}
	d := Discovery{Address: address}
	local, domain, _ := strings.Cut(canonAddr(address), "@")
	subst := func(s string) string {
		s = strings.TrimSpace(s)
		s = strings.ReplaceAll(s, "%EMAILADDRESS%", address)
		s = strings.ReplaceAll(s, "%EMAILLOCALPART%", local)
		return strings.ReplaceAll(s, "%EMAILDOMAIN%", domain)
	}
	add := func(list *[]DiscoveredServer, s acServer, proto string) {
		host := strings.ToLower(subst(s.Hostname))
		port, err := strconv.Atoi(strings.TrimSpace(s.Port))
		if !validHostname(host) || err != nil || port < 1 || port > 65535 {
			d.Notes = append(d.Notes, fmt.Sprintf("A %s server with a host or port that is not one was left out.", strings.ToUpper(proto)))
			return
		}
		hostport := net.JoinHostPort(host, strconv.Itoa(port))
		var mode TLSMode
		switch strings.ToUpper(strings.TrimSpace(s.SocketType)) {
		case "SSL", "TLS":
			mode = TLSImplicit
		case "STARTTLS":
			mode = TLSStartTLS
		default:
			d.Notes = append(d.Notes, fmt.Sprintf("%s %s is offered without encryption: left out.", strings.ToUpper(proto), hostport))
			return
		}
		auth := ""
		for _, a := range s.Authentication {
			switch strings.TrimSpace(a) {
			case "password-cleartext", "password-encrypted":
				if auth == "" {
					auth = "password"
				}
			case "OAuth2":
				if p := providerForHost(hostport); p == "google" || p == "microsoft" {
					auth = "xoauth2"
				}
			}
		}
		if auth == "" && len(s.Authentication) > 0 {
			d.Notes = append(d.Notes, fmt.Sprintf("%s %s asks for a sign-in comms-mail does not do (%s): left out.",
				strings.ToUpper(proto), hostport, strings.Join(s.Authentication, ", ")))
			return
		}
		if auth == "" {
			auth = "password"
		}
		user := subst(s.Username)
		if strings.EqualFold(user, address) {
			user = ""
		}
		*list = append(*list, DiscoveredServer{Protocol: proto, Host: hostport, TLSMode: string(mode), Auth: auth, User: user})
	}
	for _, s := range c.Provider.Incoming {
		switch strings.ToLower(s.Type) {
		case "imap":
			add(&d.Incoming, s, ProtoIMAP)
		case "pop3":
			add(&d.Incoming, s, ProtoPOP3)
		}
	}
	for _, s := range c.Provider.Outgoing {
		if strings.ToLower(s.Type) == "smtp" {
			add(&d.Outgoing, s, "smtp")
		}
	}
	d.Incoming = preferTLS(d.Incoming)
	d.Outgoing = preferTLS(d.Outgoing)
	return d, nil
}

// preferTLS keeps each protocol's order but puts IMAP before POP3 and
// implicit TLS before STARTTLS (RFC 8314).
func preferTLS(in []DiscoveredServer) []DiscoveredServer {
	rank := func(s DiscoveredServer) int {
		r := 0
		if s.Protocol == ProtoPOP3 {
			r += 2
		}
		if s.TLSMode == string(TLSStartTLS) {
			r++
		}
		return r
	}
	out := make([]DiscoveredServer, 0, len(in))
	for r := 0; r < 4; r++ {
		for _, s := range in {
			if rank(s) == r {
				out = append(out, s)
			}
		}
	}
	return out
}

// validHostname: letters, digits, hyphens and dots, a dot inside.
func validHostname(h string) bool {
	if len(h) == 0 || len(h) > 253 || !strings.Contains(strings.Trim(h, "."), ".") {
		return false
	}
	for _, r := range h {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.' || r == '_') {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------------
// RFC 6186 SRV records

var srvServices = []struct {
	name, proto string
	mode        TLSMode
}{
	{"_imaps._tcp.", ProtoIMAP, TLSImplicit},
	{"_imap._tcp.", ProtoIMAP, TLSStartTLS},
	{"_pop3s._tcp.", ProtoPOP3, TLSImplicit},
	{"_pop3._tcp.", ProtoPOP3, TLSStartTLS},
	{"_submissions._tcp.", "smtp", TLSImplicit},
	{"_submission._tcp.", "smtp", TLSStartTLS},
}

func (dc *discoverer) srv(ctx context.Context, address, domain string) Discovery {
	d := Discovery{Address: address, Source: "srv", From: "_imaps._tcp." + domain}
	type answer struct {
		recs []dns.SRV
		err  error
	}
	answers := make([]answer, len(srvServices))
	var wg sync.WaitGroup
	for i, svc := range srvServices {
		wg.Add(1)
		go func() {
			defer wg.Done()
			recs, err := dc.dns.srv(ctx, svc.name+domain)
			answers[i] = answer{recs, err}
		}()
	}
	wg.Wait()
	failed := 0
	for i, svc := range srvServices {
		a := answers[i]
		if a.err != nil {
			if !errors.Is(a.err, errNoRecord) {
				failed++
			}
			continue
		}
		for _, r := range dns.OrderSRV(a.recs) {
			target := strings.ToLower(strings.TrimSuffix(r.Target.String(), "."))
			if target == "" || r.Port == 0 {
				continue // "." : the service is not offered here (RFC 2782)
			}
			if !validHostname(target) {
				continue
			}
			s := DiscoveredServer{Protocol: svc.proto, Host: net.JoinHostPort(target, strconv.Itoa(int(r.Port))),
				TLSMode: string(svc.mode), Auth: "password"}
			if svc.proto == "smtp" {
				d.Outgoing = append(d.Outgoing, s)
			} else {
				d.Incoming = append(d.Incoming, s)
			}
		}
	}
	if failed == len(srvServices) {
		d.Notes = append(d.Notes, "The DNS lookups failed.")
	}
	d.Incoming, d.Outgoing = preferTLS(d.Incoming), preferTLS(d.Outgoing)
	return d
}

// ---------------------------------------------------------------------
// MX, then common names

// mxProviders are mail hosts of providers comms-mail knows, by the end of
// their MX names, and their servers.
var mxProviders = []struct {
	provider string
	suffixes []string
	guess    GuessedHosts
}{
	{"google", []string{".google.com", ".googlemail.com"}, GuessedHosts{IMAP: "imap.gmail.com:993", POP: "pop.gmail.com:995", SMTP: "smtp.gmail.com:465"}},
	{"microsoft", []string{".protection.outlook.com", ".outlook.com"}, GuessedHosts{IMAP: "outlook.office365.com:993", POP: "outlook.office365.com:995", SMTP: "smtp.office365.com:587"}},
	{"yahoo", []string{".yahoodns.net"}, GuessedHosts{IMAP: "imap.mail.yahoo.com:993", POP: "pop.mail.yahoo.com:995", SMTP: "smtp.mail.yahoo.com:465"}},
	{"fastmail", []string{".messagingengine.com"}, GuessedHosts{IMAP: "imap.fastmail.com:993", POP: "pop.fastmail.com:995", SMTP: "smtp.fastmail.com:465"}},
	{"icloud", []string{".mail.icloud.com"}, GuessedHosts{IMAP: "imap.mail.me.com:993", SMTP: "smtp.mail.me.com:587"}},
	{"zoho", []string{".zoho.com", ".zoho.eu"}, GuessedHosts{IMAP: "imap.zoho.com:993", POP: "pop.zoho.com:995", SMTP: "smtp.zoho.com:465"}},
}

func (dc *discoverer) mx(ctx context.Context, address, domain string) Discovery {
	d := Discovery{Address: address}
	mxs, _, err := dc.dns.mx(ctx, domain)
	if err != nil && !errors.Is(err, errNoRecord) {
		d.Notes = append(d.Notes, "The domain's mail servers could not be looked up.")
	}
	mxs = cleanMX(mxs)
	if len(mxs) > 0 {
		host := strings.ToLower(mxs[0])
		for _, p := range mxProviders {
			for _, suffix := range p.suffixes {
				if strings.HasSuffix(host, suffix) {
					g := p.guess
					g.Provider = p.provider
					return fromGuess(d, g, "mx", host)
				}
			}
		}
	}
	// the common names, of the domain and of its first mail server's
	bases := []string{domain}
	if len(mxs) > 0 {
		if _, parent, ok := strings.Cut(strings.ToLower(mxs[0]), "."); ok && strings.Contains(parent, ".") && parent != domain {
			bases = append(bases, parent)
		}
	}
	var incoming, outgoing []DiscoveredServer
	for _, b := range bases {
		for _, n := range []string{"imap.", "mail."} {
			incoming = append(incoming,
				DiscoveredServer{Protocol: ProtoIMAP, Host: n + b + ":993", TLSMode: string(TLSImplicit), Auth: "password"},
				DiscoveredServer{Protocol: ProtoIMAP, Host: n + b + ":143", TLSMode: string(TLSStartTLS), Auth: "password"})
		}
		for _, n := range []string{"pop.", "pop3."} {
			incoming = append(incoming, DiscoveredServer{Protocol: ProtoPOP3, Host: n + b + ":995", TLSMode: string(TLSImplicit), Auth: "password"})
		}
		for _, n := range []string{"smtp.", "mail."} {
			outgoing = append(outgoing,
				DiscoveredServer{Protocol: "smtp", Host: n + b + ":465", TLSMode: string(TLSImplicit), Auth: "password"},
				DiscoveredServer{Protocol: "smtp", Host: n + b + ":587", TLSMode: string(TLSStartTLS), Auth: "password"})
		}
	}
	in, out := dc.firstAnswering(ctx, incoming), dc.firstAnswering(ctx, outgoing)
	if in == nil || out == nil {
		d.Notes = append(d.Notes, "No server answered at the common names.")
		return d
	}
	d.Source, d.From = "guess", domain
	if len(mxs) > 0 {
		d.From = mxs[0]
	}
	d.Incoming, d.Outgoing = []DiscoveredServer{*in}, []DiscoveredServer{*out}
	d.Notes = append(d.Notes, "These are guesses that answered: Test connection checks them.")
	return d
}

func cleanMX(in []string) []string {
	var out []string
	for _, h := range in {
		h = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(h), "."))
		if validHostname(h) {
			out = append(out, h)
		}
	}
	return out
}

// firstAnswering connects to every candidate at once and returns the
// first in the list's order that took the connection.
func (dc *discoverer) firstAnswering(ctx context.Context, cands []DiscoveredServer) *DiscoveredServer {
	ok := make([]bool, len(cands))
	var wg sync.WaitGroup
	for i, c := range cands {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, dc.probeTimeout)
			defer cancel()
			conn, err := dc.dial(cctx, "tcp", c.Host)
			if err == nil {
				ok[i] = true
				_ = conn.Close()
			}
		}()
	}
	wg.Wait()
	for i := range cands {
		if ok[i] {
			return &cands[i]
		}
	}
	return nil
}

// srv is name's SRV records, through networking-dns's client (or Go's
// lookups where there is no resolver to ask).
func (q *dnsAsker) srv(ctx context.Context, name string) ([]dns.SRV, error) {
	if q.server == "" {
		_, recs, err := net.DefaultResolver.LookupSRV(ctx, "", "", name)
		if err != nil {
			return nil, notFound(err)
		}
		var out []dns.SRV
		for _, r := range recs {
			target, err := dns.ParseName(r.Target)
			if err != nil {
				continue
			}
			out = append(out, dns.SRV{Priority: r.Priority, Weight: r.Weight, Port: r.Port, Target: target})
		}
		return out, nil
	}
	m, err := q.ask(ctx, name, dns.TypeSRV)
	if err != nil {
		return nil, err
	}
	recs := dns.DataOf[dns.SRV](m.Answers)
	if len(recs) == 0 {
		return nil, errNoRecord
	}
	return recs, nil
}
