package mailcore

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	dns "goframework.io/networking-dns"
)

// Every server here is on 127.0.0.1: the autoconfig web servers are one
// HTTPS server (the names routed by Host), DNS is fakeResolver, and the
// guessed mail servers are listeners the test's dialer maps names to.

const acIMAPSSLAndPlainPOP = `<?xml version="1.0"?>
<clientConfig version="1.1">
  <emailProvider id="example.com">
    <domain>example.com</domain>
    <incomingServer type="pop3">
      <hostname>pop.example.com</hostname><port>110</port>
      <socketType>plain</socketType><authentication>password-cleartext</authentication>
      <username>%EMAILADDRESS%</username>
    </incomingServer>
    <incomingServer type="imap">
      <hostname>imap.%EMAILDOMAIN%</hostname><port>993</port>
      <socketType>SSL</socketType><authentication>password-cleartext</authentication>
      <username>%EMAILLOCALPART%</username>
    </incomingServer>
    <outgoingServer type="smtp">
      <hostname>smtp.example.com</hostname><port>587</port>
      <socketType>STARTTLS</socketType><authentication>password-encrypted</authentication>
      <username>%EMAILADDRESS%</username>
    </outgoingServer>
  </emailProvider>
</clientConfig>`

// webServers is an HTTPS server answering for every name: pages maps
// "host/path" to a handler.
func webServers(t *testing.T, pages map[string]http.HandlerFunc) (*http.Client, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Host + r.URL.Path
		mu.Lock()
		asked = append(asked, key)
		mu.Unlock()
		if h := pages[key]; h != nil {
			h(w, r)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	base := srv.Client().Transport.(*http.Transport).Clone()
	base.TLSClientConfig.ServerName = "example.com" // the test certificate's name
	base.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	base.DialTLSContext = nil
	client := newDiscoverer().http
	client.Transport = base
	return client, &asked
}

// testDiscoverer asks web, DNS at resolver, and connects to the names in
// open (each to a listener of its own); nothing else answers.
func testDiscoverer(t *testing.T, web *http.Client, resolver string, open ...string) *discoverer {
	t.Helper()
	listeners := map[string]string{}
	for _, name := range open {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ln.Close() })
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				c.Close()
			}
		}()
		listeners[name] = ln.Addr().String()
	}
	if web == nil {
		web, _ = webServers(t, nil)
	}
	return &discoverer{
		http: web,
		dns:  newDNSAsker(resolver),
		dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			if to, ok := listeners[address]; ok {
				return (&net.Dialer{}).DialContext(ctx, network, to)
			}
			return nil, &net.OpError{Op: "dial", Net: network, Err: net.UnknownNetworkError("refused by the test")}
		},
		probeTimeout: time.Second,
	}
}

func TestDiscoverAutoconfig(t *testing.T) {
	IsolateTestEnvTB(t)
	var gotAddress string
	web, asked := webServers(t, map[string]http.HandlerFunc{
		"autoconfig.example.com/mail/config-v1.1.xml": func(w http.ResponseWriter, r *http.Request) {
			gotAddress = r.URL.Query().Get("emailaddress")
			w.Header().Set("Content-Type", "text/xml")
			_, _ = w.Write([]byte(acIMAPSSLAndPlainPOP))
		},
	})
	d := testDiscoverer(t, web, fakeResolver(t, false, nil)).discover(context.Background(), "ada@example.com")
	if d.Source != "autoconfig" || !d.Found() || gotAddress != "ada@example.com" {
		t.Fatalf("%+v (asked %v)", d, *asked)
	}
	in, out := d.Incoming, d.Outgoing
	if len(in) != 1 || in[0] != (DiscoveredServer{Protocol: ProtoIMAP, Host: "imap.example.com:993", TLSMode: "ssl", Auth: "password", User: "ada"}) {
		t.Fatalf("incoming %+v", in)
	}
	if len(out) != 1 || out[0] != (DiscoveredServer{Protocol: "smtp", Host: "smtp.example.com:587", TLSMode: "starttls", Auth: "password"}) {
		t.Fatalf("outgoing %+v", out)
	}
	if !strings.Contains(strings.Join(d.Notes, " "), "pop.example.com:110 is offered without encryption") {
		t.Fatalf("the plaintext POP3 server was left out silently: %q", d.Notes)
	}
	if s := d.Summary(); !strings.Contains(s, "imap.example.com:993") || !strings.Contains(s, "without encryption") {
		t.Fatalf("summary %q", s)
	}
}

func TestDiscoverWellKnown(t *testing.T) {
	IsolateTestEnvTB(t)
	web, asked := webServers(t, map[string]http.HandlerFunc{
		"example.com/.well-known/autoconfig/mail/config-v1.1.xml": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(acIMAPSSLAndPlainPOP))
		},
	})
	d := testDiscoverer(t, web, fakeResolver(t, false, nil)).discover(context.Background(), "ada@example.com")
	if d.Source != "well-known" || !d.Found() {
		t.Fatalf("%+v", d)
	}
	if len(*asked) != 2 || (*asked)[0] != "autoconfig.example.com/mail/config-v1.1.xml" {
		t.Fatalf("asked %v: autoconfig.<domain> comes first", *asked)
	}
}

// A configuration is fetched over https only: a redirect to http is not
// followed (it could send the password anywhere), and the next source is
// asked.
func TestDiscoverRefusesPlainHTTP(t *testing.T) {
	IsolateTestEnvTB(t)
	web, _ := webServers(t, map[string]http.HandlerFunc{
		"autoconfig.example.com/mail/config-v1.1.xml": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://autoconfig.example.com/elsewhere.xml", http.StatusFound)
		},
		"autoconfig.example.com/elsewhere.xml": func(w http.ResponseWriter, r *http.Request) {
			t.Error("an http redirect was followed")
		},
	})
	resolver := fakeResolver(t, false, map[string][]dns.Data{
		"_imaps._tcp.example.com/SRV":       {dns.SRV{Priority: 0, Weight: 1, Port: 993, Target: dns.MustName("mail.example.com.")}},
		"_submissions._tcp.example.com/SRV": {dns.SRV{Priority: 0, Weight: 1, Port: 465, Target: dns.MustName("mail.example.com.")}},
	})
	d := testDiscoverer(t, web, resolver).discover(context.Background(), "ada@example.com")
	if d.Source != "srv" {
		t.Fatalf("%+v", d)
	}
}

func TestDiscoverSRV(t *testing.T) {
	IsolateTestEnvTB(t)
	resolver := fakeResolver(t, false, map[string][]dns.Data{
		"_imap._tcp.example.com/SRV":       {dns.SRV{Priority: 0, Weight: 1, Port: 143, Target: dns.MustName("mail.example.com.")}},
		"_imaps._tcp.example.com/SRV":      {dns.SRV{Priority: 0, Weight: 1, Port: 993, Target: dns.MustName("mail.example.com.")}},
		"_pop3s._tcp.example.com/SRV":      {dns.SRV{Priority: 0, Weight: 0, Port: 0, Target: dns.MustName(".")}}, // not offered
		"_submission._tcp.example.com/SRV": {dns.SRV{Priority: 0, Weight: 1, Port: 587, Target: dns.MustName("smtp.example.com.")}},
	})
	d := testDiscoverer(t, nil, resolver).discover(context.Background(), "ada@example.com")
	if d.Source != "srv" || !d.Found() {
		t.Fatalf("%+v", d)
	}
	if len(d.Incoming) != 2 || d.Incoming[0].Host != "mail.example.com:993" || d.Incoming[0].TLSMode != "ssl" ||
		d.Incoming[1].Host != "mail.example.com:143" || d.Incoming[1].TLSMode != "starttls" {
		t.Fatalf("incoming %+v: implicit TLS first, no POP3", d.Incoming)
	}
	if len(d.Outgoing) != 1 || d.Outgoing[0].Host != "smtp.example.com:587" || d.Outgoing[0].TLSMode != "starttls" {
		t.Fatalf("outgoing %+v", d.Outgoing)
	}
}

// A domain whose mail Google or Microsoft handles (Workspace, 365): the
// provider's servers, and its OAuth sign-in when this build has a client.
func TestDiscoverMXProvider(t *testing.T) {
	IsolateTestEnvTB(t)
	oauthMicrosoftClientID = "build-ms"
	t.Cleanup(func() { oauthMicrosoftClientID = "" })
	resolver := fakeResolver(t, false, map[string][]dns.Data{
		"example.com/MX": {dns.MX{Preference: 0, Exchange: dns.MustName("example-com.mail.protection.outlook.com.")}},
	})
	d := testDiscoverer(t, nil, resolver).discover(context.Background(), "ada@example.com")
	if d.Source != "mx" || d.Provider != "microsoft" || !d.OAuth || d.Incoming[0].Host != "outlook.office365.com:993" {
		t.Fatalf("%+v", d)
	}
	if !strings.Contains(d.Summary(), "Sign in with Microsoft") {
		t.Fatalf("summary %q", d.Summary())
	}
}

// Nothing published: the common names of the domain and of its MX's,
// tried on their TLS ports, the first that answers taken.
func TestDiscoverGuess(t *testing.T) {
	IsolateTestEnvTB(t)
	resolver := fakeResolver(t, false, map[string][]dns.Data{
		"example.com/MX": {dns.MX{Preference: 10, Exchange: dns.MustName("mx1.example.net.")}},
	})
	d := testDiscoverer(t, nil, resolver, "imap.example.net:993", "mail.example.net:143", "smtp.example.com:587").
		discover(context.Background(), "ada@example.com")
	if d.Source != "guess" || !d.Found() {
		t.Fatalf("%+v", d)
	}
	if d.Incoming[0] != (DiscoveredServer{Protocol: ProtoIMAP, Host: "imap.example.net:993", TLSMode: "ssl", Auth: "password"}) {
		t.Fatalf("incoming %+v", d.Incoming)
	}
	if d.Outgoing[0] != (DiscoveredServer{Protocol: "smtp", Host: "smtp.example.com:587", TLSMode: "starttls", Auth: "password"}) {
		t.Fatalf("outgoing %+v", d.Outgoing)
	}
	for _, s := range append(d.Incoming, d.Outgoing...) {
		if s.TLSMode == string(TLSPlain) {
			t.Fatal("a plaintext server was guessed")
		}
	}
}

func TestDiscoverNothing(t *testing.T) {
	IsolateTestEnvTB(t)
	d := testDiscoverer(t, nil, fakeResolver(t, false, nil)).discover(context.Background(), "ada@example.com")
	if d.Found() || d.Source != "" || !strings.Contains(d.Summary(), "type the servers") {
		t.Fatalf("%+v %q", d, d.Summary())
	}
	if d := testDiscoverer(t, nil, "").discover(context.Background(), "not an address"); d.Found() || len(d.Notes) == 0 {
		t.Fatalf("%+v", d)
	}
}

// The known providers are answered without the network.
func TestDiscoverKnownProviderOffline(t *testing.T) {
	IsolateTestEnvTB(t)
	dc := testDiscoverer(t, nil, "127.0.0.1:1")
	dc.http.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Error("the network was asked for a known provider")
		return nil, http.ErrHandlerTimeout
	})
	d := dc.discover(context.Background(), "ada@outlook.com")
	if d.Source != "builtin" || d.Provider != "microsoft" || d.Outgoing[0].TLSMode != "starttls" || d.Incoming[0].TLSMode != "ssl" {
		t.Fatalf("%+v", d)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Through comms-maild's API, as the front ends ask.
func TestDiscoverHostsOverTheAPI(t *testing.T) {
	IsolateTestEnvTB(t)
	resolver := fakeResolver(t, false, map[string][]dns.Data{
		"_imaps._tcp.example.com/SRV":       {dns.SRV{Port: 993, Weight: 1, Target: dns.MustName("mail.example.com.")}},
		"_submissions._tcp.example.com/SRV": {dns.SRV{Port: 465, Weight: 1, Target: dns.MustName("mail.example.com.")}},
	})
	dc := testDiscoverer(t, nil, resolver)
	discovererFor = func() *discoverer { return dc }
	t.Cleanup(func() { discovererFor = newDiscoverer })
	sock, stop, err := StartDemo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	cli, err := DialWait(sock, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	d, err := cli.DiscoverHosts("ada@example.com")
	if err != nil || d.Source != "srv" || d.Incoming[0].Host != "mail.example.com:993" || d.Outgoing[0].Host != "mail.example.com:465" {
		t.Fatalf("%+v %v", d, err)
	}
}

func TestParseAutoconfigRefusesOddHosts(t *testing.T) {
	doc := strings.Replace(acIMAPSSLAndPlainPOP, "imap.%EMAILDOMAIN%", "imap.example.com/evil path", 1)
	d, err := parseAutoconfig([]byte(doc), "ada@example.com")
	if err != nil || len(d.Incoming) != 0 {
		t.Fatalf("%+v %v", d, err)
	}
	if _, err := parseAutoconfig([]byte("<clientConfig><emailProvider>"), "ada@example.com"); err == nil {
		t.Fatal("a broken document was read")
	}
}

func FuzzParseAutoconfig(f *testing.F) {
	f.Add([]byte(acIMAPSSLAndPlainPOP))
	f.Add([]byte(`<clientConfig><emailProvider><incomingServer type="imap"><hostname>%EMAILLOCALPART%</hostname><port>-1</port></incomingServer></emailProvider></clientConfig>`))
	f.Fuzz(func(t *testing.T, doc []byte) {
		d, err := parseAutoconfig(doc, "ada@example.com")
		if err != nil {
			return
		}
		for _, s := range append(d.Incoming, d.Outgoing...) {
			if s.TLSMode != string(TLSImplicit) && s.TLSMode != string(TLSStartTLS) {
				t.Fatalf("a server without TLS: %+v", s)
			}
			if _, _, err := net.SplitHostPort(s.Host); err != nil {
				t.Fatalf("not host:port: %+v", s)
			}
		}
	})
}

// What Find settings found keeps its TLS mode in the account, on a port
// that does not say it; "plain" is never taken from a form this way.
func TestAccountEditKeepsFoundTLS(t *testing.T) {
	e := AccountEdit{Address: "ada@example.com", Protocol: ProtoIMAP, Incoming: "mail.example.com:2993", SMTP: "mail.example.com:2465",
		IncomingTLS: "ssl", SMTPTLS: "plain"}
	cfg := NewAccountConfig(e)
	if cfg.IMAP.TLSMode != "ssl" || cfg.SMTP.TLSMode != "" {
		t.Fatalf("new: %+v %+v", cfg.IMAP, cfg.SMTP)
	}
	e.SMTPTLS = "starttls"
	cfg = EditedAccount(cfg, e)
	if cfg.IMAP.TLSMode != "ssl" || cfg.SMTP.TLSMode != "starttls" {
		t.Fatalf("edited: %+v %+v", cfg.IMAP, cfg.SMTP)
	}
}
