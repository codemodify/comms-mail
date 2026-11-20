package mailcore

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	dns "goframework.io/networking-dns"
)

// What a sender's domain publishes about its mail, looked up in DNS when
// you ask — never by itself, as your DNS resolver sees which domain was
// looked up: its mail servers (MX), who may send for it (SPF), what to do
// with mail that fails (DMARC), whether mail to it must use TLS (MTA-STS,
// and DANE's TLSA records per mail server), where TLS failures are
// reported (TLS-RPT), its logo (BIMI), and whether your resolver checked
// the answers' signatures (DNSSEC). MTA-STS's policy itself is on the
// domain's own web server, which would see you fetch it: only its DNS
// record is read.

// DomainReport is what a domain publishes.
type DomainReport struct {
	Domain string    `json:"domain"`
	At     time.Time `json:"at"`
	// MX are its mail servers, by preference.
	MX []string `json:"mx,omitempty"`
	// SPF is its record; SPFAll how it ends: "-all" (refuse the rest),
	// "~all" (mark them), "?all" (no say), "+all" (anyone), "" (it
	// hands over to another's, or there is none).
	SPF    string `json:"spf,omitempty"`
	SPFAll string `json:"spfAll,omitempty"`
	// DMARC is its record — found at the domain, or at its organisation's
	// — Policy and SubPolicy what to do with failing mail (none,
	// quarantine, reject), Pct of how much, Reports that failures are
	// reported to it.
	DMARC     string `json:"dmarc,omitempty"`
	Policy    string `json:"policy,omitempty"`
	SubPolicy string `json:"subPolicy,omitempty"`
	Pct       int    `json:"pct,omitempty"`
	Reports   bool   `json:"reports,omitempty"`
	// MTASTS is its MTA-STS record's id ("" none); TLSRPT that it asks
	// for reports of TLS failures.
	MTASTS string `json:"mtaSts,omitempty"`
	TLSRPT bool   `json:"tlsRpt,omitempty"`
	// BIMI is its logo's address, BIMICert that a mark certificate
	// vouches for it.
	BIMI     string `json:"bimi,omitempty"`
	BIMICert bool   `json:"bimiCert,omitempty"`
	// DANE are its mail servers' TLSA records, how many each has.
	DANE []DANEHost `json:"dane,omitempty"`
	// DNSSEC: the resolver said it checked the answers' signatures.
	// Checked says the resolver was asked to (no resolver to ask: Go's
	// own lookups, which cannot say).
	DNSSEC  bool     `json:"dnssec,omitempty"`
	Checked bool     `json:"checked,omitempty"`
	Errors  []string `json:"errors,omitempty"`
}

// DANEHost is one mail server's TLSA records.
type DANEHost struct {
	Host    string `json:"host"`
	Records int    `json:"records"`
}

// domainCache keeps what was looked up for an hour.
var domainCache struct {
	mu sync.Mutex
	of map[string]DomainReport
}

// CachedDomain is what was looked up for domain within the hour.
func CachedDomain(domain string) (DomainReport, bool) {
	domainCache.mu.Lock()
	defer domainCache.mu.Unlock()
	r, ok := domainCache.of[strings.ToLower(domain)]
	if !ok || time.Since(r.At) > time.Hour {
		return DomainReport{}, false
	}
	return r, true
}

// systemAsker is the DNS asker for the checks and the discovery:
// COMMS_MAIL_DNS's server where it is set (host or host:port), else the
// system's resolvers (networking-dns's System: resolv.conf on Unix, the
// adapters' servers on Windows, asked in order; goframework R212), else
// none (Go's own lookups). A variable for tests.
var systemAsker = func() *dnsAsker {
	if v := strings.TrimSpace(os.Getenv(EnvDNS)); v != "" {
		if _, _, err := net.SplitHostPort(v); err != nil {
			v = net.JoinHostPort(v, "53")
		}
		return newDNSAsker(v)
	}
	// Timeout(0): the caller's context bounds every exchange.
	servers, err := dns.NewSystemClient(dns.Timeout(0))
	if err != nil {
		return &dnsAsker{}
	}
	return &dnsAsker{ex: servers, close: func() { servers.Close() }}
}

// CheckDomain looks domain up, and keeps what it found for an hour.
func CheckDomain(domain string) DomainReport {
	domain = strings.ToLower(strings.Trim(strings.TrimSpace(domain), "."))
	r := DomainReport{Domain: domain, At: time.Now(), Pct: 100}
	if domain == "" || !strings.Contains(domain, ".") {
		r.Errors = append(r.Errors, "no domain to look up")
		return r
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	q := systemAsker()
	defer q.Close()
	r.Checked = q.ex != nil
	secure := true
	note := func(what string, err error) {
		if err != nil && !errors.Is(err, errNoRecord) {
			r.Errors = append(r.Errors, what+": "+err.Error())
		}
	}
	mx, ad, err := q.mx(ctx, domain)
	note("MX", err)
	r.MX, secure = mx, secure && ad
	txt := func(name string) ([]string, error) {
		recs, ad, err := q.txt(ctx, name)
		secure = secure && ad
		return recs, err
	}
	recs, err := txt(domain)
	note("SPF", err)
	for _, t := range recs {
		if strings.HasPrefix(strings.ToLower(t), "v=spf1") {
			r.SPF = t
			r.SPFAll = spfAll(t)
		}
	}
	for _, at := range []string{domain, registrableDomain(domain)} {
		recs, err := txt("_dmarc." + at)
		note("DMARC", err)
		for _, t := range recs {
			if strings.HasPrefix(strings.ToLower(t), "v=dmarc1") {
				r.DMARC = t
				readDMARC(&r, t)
			}
		}
		if r.DMARC != "" || at == registrableDomain(domain) {
			break
		}
	}
	recs, err = txt("_mta-sts." + domain)
	note("MTA-STS", err)
	for _, t := range recs {
		if tags := dkimTags(t); strings.EqualFold(tags["v"], "STSv1") {
			r.MTASTS = tags["id"]
			if r.MTASTS == "" {
				r.MTASTS = "?"
			}
		}
	}
	recs, err = txt("_smtp._tls." + domain)
	note("TLS-RPT", err)
	for _, t := range recs {
		if strings.HasPrefix(strings.ToLower(t), "v=tlsrptv1") {
			r.TLSRPT = true
		}
	}
	recs, err = txt("default._bimi." + domain)
	note("BIMI", err)
	for _, t := range recs {
		if tags := dkimTags(t); strings.EqualFold(tags["v"], "BIMI1") {
			r.BIMI, r.BIMICert = tags["l"], tags["a"] != ""
		}
	}
	if q.ex != nil {
		for i, host := range r.MX {
			if i == 3 {
				break
			}
			n, err := q.tlsa(ctx, "_25._tcp."+host)
			note("DANE "+host, err)
			r.DANE = append(r.DANE, DANEHost{Host: host, Records: n})
		}
	}
	r.DNSSEC = r.Checked && secure && len(r.Errors) == 0
	domainCache.mu.Lock()
	if domainCache.of == nil {
		domainCache.of = map[string]DomainReport{}
	}
	domainCache.of[domain] = r
	domainCache.mu.Unlock()
	return r
}

// spfAll is how an SPF record ends: its "all" with its qualifier.
func spfAll(rec string) string {
	for _, f := range strings.Fields(strings.ToLower(rec)) {
		switch f {
		case "all", "+all":
			return "+all"
		case "-all", "~all", "?all":
			return f
		}
	}
	return ""
}

// readDMARC reads a DMARC record's policy, its subdomains', how much it
// covers, and whether failures are reported.
func readDMARC(r *DomainReport, rec string) {
	tags := dkimTags(rec)
	r.Policy, r.SubPolicy = strings.ToLower(tags["p"]), strings.ToLower(tags["sp"])
	if n, err := strconv.Atoi(tags["pct"]); err == nil {
		r.Pct = n
	}
	r.Reports = tags["rua"] != ""
}

// errNoRecord: the name has none of what was asked.
var errNoRecord = errors.New("no record")

// dnsAsker asks its resolvers (an Exchanger of networking-dns: one
// server, or the system's in order), over UDP and — for a long answer —
// TCP, with the DNSSEC flag set; or, with none, Go's own lookups.
type dnsAsker struct {
	ex    dns.Exchanger
	close func()
}

// newDNSAsker asks the one server at host:port ("" none).
func newDNSAsker(server string) *dnsAsker {
	if server == "" {
		return &dnsAsker{}
	}
	// Timeout(0): the caller's context bounds the exchange, as it did.
	client, err := dns.NewClient("udp://"+server, dns.Timeout(0))
	if err != nil {
		return &dnsAsker{}
	}
	return &dnsAsker{ex: client, close: func() { client.Close() }}
}

// Close lets its resolvers' connections go.
func (q *dnsAsker) Close() {
	if q != nil && q.close != nil {
		q.close()
	}
}

func (q *dnsAsker) txt(ctx context.Context, name string) ([]string, bool, error) {
	if q.ex == nil {
		recs, err := net.DefaultResolver.LookupTXT(ctx, name)
		return recs, false, notFound(err)
	}
	m, err := q.ask(ctx, name, dns.TypeTXT)
	if err != nil {
		return nil, false, err
	}
	var out []string
	for _, t := range dns.DataOf[dns.TXT](m.Answers) {
		out = append(out, strings.Join(t.Strings, ""))
	}
	return out, m.AuthenticData, nil
}

func (q *dnsAsker) mx(ctx context.Context, name string) ([]string, bool, error) {
	if q.ex == nil {
		mxs, err := net.DefaultResolver.LookupMX(ctx, name)
		var out []string
		for _, m := range mxs {
			out = append(out, strings.TrimSuffix(m.Host, "."))
		}
		return out, false, notFound(err)
	}
	m, err := q.ask(ctx, name, dns.TypeMX)
	if err != nil {
		return nil, false, err
	}
	type pref struct {
		host string
		p    uint16
	}
	var all []pref
	for _, mx := range dns.DataOf[dns.MX](m.Answers) {
		all = append(all, pref{strings.TrimSuffix(mx.Exchange.String(), "."), mx.Preference})
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].p < all[j].p })
	var out []string
	for _, p := range all {
		out = append(out, p.host)
	}
	return out, m.AuthenticData, nil
}

func (q *dnsAsker) tlsa(ctx context.Context, name string) (int, error) {
	// DANE's records (RFC 6698), counted.
	m, err := q.ask(ctx, name, dns.TypeTLSA)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, a := range m.Answers {
		if a.Type() == dns.TypeTLSA {
			n++
		}
	}
	return n, nil
}

func notFound(err error) error {
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
		return errNoRecord
	}
	return err
}

// ask sends one question and reads the answer, through networking-dns's
// client: over UDP, again over TCP when the answer comes truncated, the
// answer taken only with the query's ID and question. The query asks for
// recursion and DNSSEC (AD and DO set, EDNS of 4096 bytes); a name that
// does not exist is an empty answer.
func (q *dnsAsker) ask(ctx context.Context, name string, t dns.Type) (*dns.Message, error) {
	fqdn, err := dns.ParseName(strings.TrimSuffix(name, ".") + ".")
	if err != nil {
		return nil, err
	}
	if q.ex == nil {
		return nil, errors.New("no DNS resolver to ask")
	}
	m, err := q.ex.Exchange(ctx, &dns.Message{
		RecursionDesired: true,
		AuthenticData:    true,
		Questions:        []dns.Question{{Name: fqdn, Type: t, Class: dns.ClassINET}},
		EDNS:             &dns.EDNS{UDPSize: 4096, DNSSECOK: true},
	})
	if err != nil {
		return nil, err
	}
	switch m.RCode {
	case dns.RCodeNoError:
		return m, nil
	case dns.RCodeNXDomain:
		return &dns.Message{AuthenticData: m.AuthenticData}, nil
	}
	return nil, fmt.Errorf("the resolver answered %v", m.RCode)
}
