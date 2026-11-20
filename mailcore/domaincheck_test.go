package mailcore

import (
	"encoding/binary"
	"io"
	"net"
	"strings"
	"testing"

	dns "goframework.io/networking-dns"
)

// fakeResolver answers DNS questions over UDP from answers (name and
// type → the records), with the DNSSEC flag set when signed; a name it
// has nothing for does not exist. Each query it takes is checked for what
// ask sends: recursion, the AD and DO bits, EDNS of 4096 bytes. With
// truncate, it answers over UDP with TC set and no records, and the whole
// answer over TCP on the same port.
func fakeResolver(t *testing.T, signed bool, answers map[string][]dns.Data, truncate ...bool) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	answer := func(packet []byte, viaTCP bool) []byte {
		var q dns.Message
		if q.Unpack(packet) != nil || len(q.Questions) != 1 {
			return nil
		}
		if !q.RecursionDesired || !q.AuthenticData || q.EDNS == nil || !q.EDNS.DNSSECOK || q.EDNS.UDPSize != 4096 {
			t.Errorf("the query is not what ask sends: %+v %+v", q, q.EDNS)
		}
		qq := q.Questions[0]
		key := strings.TrimSuffix(qq.Name.String(), ".") + "/" + qq.Type.String()
		datas := answers[key]
		reply := dns.Message{ID: q.ID, Response: true, RecursionAvailable: true, AuthenticData: signed, Questions: q.Questions}
		if datas == nil {
			reply.RCode = dns.RCodeNXDomain
		}
		if len(truncate) > 0 && truncate[0] && !viaTCP {
			reply.Truncated = true
		} else {
			for _, data := range datas {
				reply.Answers = append(reply.Answers, dns.Record{Name: qq.Name, Class: dns.ClassINET, TTL: 60, Data: data})
			}
		}
		out, err := reply.Pack()
		if err != nil {
			t.Error(err)
			return nil
		}
		return out
	}
	go func() {
		buf := make([]byte, 4096)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			if out := answer(buf[:n], false); out != nil {
				_, _ = pc.WriteTo(out, from)
			}
		}
	}()
	if len(truncate) > 0 && truncate[0] {
		ln, err := net.Listen("tcp", pc.LocalAddr().String())
		if err != nil {
			t.Skipf("TCP on the UDP port: %v", err)
		}
		t.Cleanup(func() { ln.Close() })
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				go func() {
					defer c.Close()
					for {
						var l [2]byte
						if _, err := io.ReadFull(c, l[:]); err != nil {
							return
						}
						packet := make([]byte, binary.BigEndian.Uint16(l[:]))
						if _, err := io.ReadFull(c, packet); err != nil {
							return
						}
						out := answer(packet, true)
						if out == nil {
							return
						}
						msg := binary.BigEndian.AppendUint16(nil, uint16(len(out)))
						if _, err := c.Write(append(msg, out...)); err != nil {
							return
						}
					}
				}()
			}
		}()
	}
	return pc.LocalAddr().String()
}

func txtRec(s string) dns.Data { return dns.TXT{Strings: []string{s}} }

// A domain that publishes everything: its mail servers by preference,
// SPF that refuses the rest, DMARC that rejects (found at the
// organisation for a subdomain), MTA-STS, TLS-RPT, a BIMI logo with its
// certificate, DANE for its first mail server — signed, as the resolver
// says.
func TestCheckDomain(t *testing.T) { checkDomainFully(t, false) }

// The same when every answer comes truncated over UDP: asked again over
// TCP.
func TestCheckDomainOverTCP(t *testing.T) { checkDomainFully(t, true) }

func checkDomainFully(t *testing.T, truncate bool) {
	mx := func(host string, pref uint16) dns.Data {
		return dns.MX{Preference: pref, Exchange: dns.MustName(host + ".")}
	}
	domainCache.mu.Lock()
	clear(domainCache.of)
	domainCache.mu.Unlock()
	addr := fakeResolver(t, true, map[string][]dns.Data{
		"mail.example.com/MX":                {mx("mx2.example.com", 20), mx("mx1.example.com", 10)},
		"mail.example.com/TXT":               {txtRec("google-site-verification=x"), txtRec("v=spf1 include:_spf.example.com -all")},
		"_dmarc.example.com/TXT":             {txtRec("v=DMARC1; p=reject; sp=quarantine; pct=50; rua=mailto:d@example.com")},
		"_mta-sts.mail.example.com/TXT":      {txtRec("v=STSv1; id=20261005")},
		"_smtp._tls.mail.example.com/TXT":    {txtRec("v=TLSRPTv1; rua=mailto:tls@example.com")},
		"default._bimi.mail.example.com/TXT": {txtRec("v=BIMI1; l=https://example.com/logo.svg; a=https://example.com/vmc.pem")},
		"_25._tcp.mx1.example.com/TLSA": {dns.TLSA{Usage: 3, Selector: 1, MatchingType: 1, Data: []byte{0xAB}},
			dns.TLSA{Usage: 3, Selector: 1, MatchingType: 1, Data: []byte{0xCD}}},
		"_25._tcp.mx2.example.com/TLSA": {},
	}, truncate)
	was := systemAsker
	systemAsker = func() *dnsAsker { return newDNSAsker(addr) }
	t.Cleanup(func() { systemAsker = was })

	r := CheckDomain("mail.example.com")
	if len(r.Errors) > 0 {
		t.Fatalf("errors %v", r.Errors)
	}
	if strings.Join(r.MX, ",") != "mx1.example.com,mx2.example.com" || r.SPFAll != "-all" {
		t.Fatalf("mx %v spf %q", r.MX, r.SPFAll)
	}
	if r.Policy != "reject" || r.SubPolicy != "quarantine" || r.Pct != 50 || !r.Reports {
		t.Fatalf("dmarc %+v", r)
	}
	if r.MTASTS != "20261005" || !r.TLSRPT || r.BIMI != "https://example.com/logo.svg" || !r.BIMICert {
		t.Fatalf("mta-sts %q tls-rpt %v bimi %q %v", r.MTASTS, r.TLSRPT, r.BIMI, r.BIMICert)
	}
	if len(r.DANE) != 2 || r.DANE[0].Records != 2 || r.DANE[1].Records != 0 {
		t.Fatalf("dane %+v", r.DANE)
	}
	if !r.Checked || !r.DNSSEC {
		t.Fatalf("dnssec %v checked %v", r.DNSSEC, r.Checked)
	}
	if c, ok := CachedDomain("MAIL.example.com"); !ok || c.Policy != "reject" {
		t.Fatalf("cache %+v %v", c, ok)
	}
}

// A domain that publishes nothing, unsigned: none of it, and no DNSSEC.
func TestCheckDomainWithNothing(t *testing.T) {
	addr := fakeResolver(t, false, map[string][]dns.Data{})
	was := systemAsker
	systemAsker = func() *dnsAsker { return newDNSAsker(addr) }
	t.Cleanup(func() { systemAsker = was })
	r := CheckDomain("bare.example")
	if len(r.MX) != 0 || r.SPF != "" || r.DMARC != "" || r.MTASTS != "" || r.BIMI != "" || r.DNSSEC || len(r.Errors) != 0 {
		t.Fatalf("bare %+v", r)
	}
}

// How an SPF record ends.
func TestSPFAll(t *testing.T) {
	for rec, want := range map[string]string{"v=spf1 mx -all": "-all", "v=spf1 ~all": "~all", "v=spf1 +all": "+all",
		"v=spf1 all": "+all", "v=spf1 redirect=_spf.example.com": "", "v=spf1 ?all": "?all"} {
		if got := spfAll(rec); got != want {
			t.Errorf("%q: %q, want %q", rec, got, want)
		}
	}
}

// COMMS_MAIL_DNS names the one server to ask (host:port, or a host at
// 53); without it the system's resolvers are asked (networking-dns's
// System, goframework R212), and where there are none Go's own lookups.
func TestCheckDomainAsksCOMMS_MAIL_DNS(t *testing.T) {
	addr := fakeResolver(t, true, map[string][]dns.Data{
		"env.example/MX": {dns.MX{Preference: 10, Exchange: dns.MustName("mx.env.example.")}},
	})
	t.Setenv(EnvDNS, addr)
	r := CheckDomain("env.example")
	if strings.Join(r.MX, ",") != "mx.env.example" || !r.Checked {
		t.Fatalf("through COMMS_MAIL_DNS: %+v", r)
	}
	if q := systemAsker(); q == nil {
		t.Fatal("no asker")
	} else {
		q.Close()
	}
}
