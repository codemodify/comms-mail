// Package educate is what Settings › Security › Educate says, as the
// window draws it and the terminal and the web page say it: email
// security step by step, as a message goes from YOU to TARGET — each step's
// points and the standards it uses, what goes wrong with what a road
// leaves out, and email's ports and how they came to be.
package educate

// Step is one of the picture's numbered steps. tags are the standards it
// uses, each named in its points, in groups: a group of more than one is
// alternatives, either one doing the job — drawn across the Step's line in
// the picture, and joined by "or" under it.
type Step struct {
	Title  string
	Points []Point
	Tags   [][]string
}

// Point is one of a Step's points, a few words of what does what, and its
// sub-points: the detail that clears up what it could be taken to mean.
type Point struct {
	Text string
	Sub  []string
}

// pt is a Point, and its sub-points.
func Pt(text string, sub ...string) Point { return Point{text, sub} }

// alt is a group of alternatives; one is a group of one.
func Alt(names ...string) []string { return names }

func One(names ...string) [][]string {
	out := make([][]string, len(names))
	for i, n := range names {
		out[i] = []string{n}
	}
	return out
}

// E2ETags are the standards from YOU to TARGET, past every server: for
// signing, and for encrypting.
var E2ETags = [][]string{Alt("OpenPGP", "S/MIME")}

// What YOU do, by what is done: sign, encrypt, and what either brings.
var (
	signPoints = []Point{
		Pt("Your private key signs it",
			"A hash of the message, signed with that key",
			"Anyone checks it with your public key",
			"Any change after signing breaks it"),
	}
	encryptPoints = []Point{
		Pt("A fresh session key encrypts it",
			"A random AES key, for this message only",
			"Not derived from any public key",
			"Encrypts the whole message once: fast"),
		Pt("The session key is encrypted with TARGET's public key",
			"Only TARGET's private key can decrypt it",
			"A second copy, with your public key: for Sent",
			"Both copies travel with the message"),
		Pt("How, depends on the kind of TARGET's key",
			"Public keys are RSA, or elliptic curve",
			"Keys comms-mail makes for OpenPGP: elliptic curve (X25519)",
			"Most S/MIME certificates: RSA",
			"RSA: encrypts the session key directly",
			"Elliptic curve: a shared secret instead (ECDH)",
			"A one-time key pair is made for this",
			"One-time private key with TARGET's public key: shared secret",
			"A key from that secret encrypts the session key",
			"The one-time public key travels with the message",
			"TARGET rebuilds the secret with its private key"),
	}
	keyPoints = []Point{
		Pt("OpenPGP: your own keys, trusted by fingerprint",
			"Fingerprint: a hash of the public key",
			"Compare it with the owner another way"),
		Pt("S/MIME: certificates from an authority",
			"The authority vouches the key is the address's"),
	}
	hiddenPoints = []Point{
		Pt("The subject is encrypted too; outside shows \"...\""),
		Pt("Still visible: sender, recipients, date, size"),
		Pt("No forward secrecy: a stolen key decrypts old mail",
			"TARGET's key is long-term; TLS keys are thrown away"),
	}
)

// Lesson is the message and the road Educate explains: what YOU do to
// the message, whether its connections use TLS, and what the domains on
// the way publish and do.
type Lesson struct {
	Signed, Encrypted, TLS bool
	MX, SPF, DKIM, DMARC   bool
	MTASTS, DANE           bool
}

// firstLesson is the one shown first: nothing done to the message, no
// TLS, and the domains doing all they can — turned off one by one to see
// what each is for.
var FirstLesson = Lesson{MX: true, SPF: true, DKIM: true, DMARC: true, MTASTS: true, DANE: true}

// Steps are the eight steps of l's message: what is done, and
// what follows from what is not. A protocol's tag has what it runs over,
// and its default Port: SMTP:TCP:25, SMTP:TLS:TCP:465,
// SMTP:STARTTLS:TCP:587, DNS:UDP:53.
func Steps(l Lesson) []Step {
	return []Step{YouStep(l.Signed, l.Encrypted), SubmitStep(l.TLS), DomainStep(l), RelayStep(l),
		CheckStep(l), FetchStep(l.TLS), TargetStep(l.Signed, l.Encrypted), ThroughStep(l)}
}

// DomainStep is 3: YOUR SERVER signs it, with DKIM, and finds TARGET
// SERVER, by its MX record.
func DomainStep(l Lesson) Step {
	title := "YOUR SERVER finds TARGET SERVER"
	points := []Point{Pt("It asks DNS over UDP, Port 53",
		"Big answers, such as DNSSEC's, over TCP")}
	tags := [][]string{Alt(DNSName)}
	if l.DKIM {
		title = "YOUR SERVER signs it and finds TARGET SERVER"
		points = append(points,
			Pt("DKIM signs body and headers, for your domain",
				"With the domain's key, kept on the server",
				"Not your personal key: it proves the domain"),
			Pt("Its public key is in your domain's DNS",
				"At selector._domainkey.yourdomain"))
		tags = append(tags, Alt("DKIM"))
	} else {
		points = append(points, Pt("No DKIM: your server adds no domain signature",
			"Nothing proves it left your domain unchanged"))
	}
	if l.MX {
		points = append(points, Pt("The MX record in DNS names TARGET SERVER"))
		tags = append(tags, Alt("MX"))
	} else {
		points = append(points, Pt("No MX record: the domain's own address is used",
			"Its A or AAAA record in DNS",
			"Neither there: the mail cannot be delivered"))
	}
	return Step{title, points, tags}
}

// ThroughStep is 8: what gets through anyway, and what catches it.
func ThroughStep(l Lesson) Step {
	points := []Point{
		Pt("acrne.com, posing as your acme.com",
			"\"rn\" reads as \"m\""),
		Pt("Its own SPF, DKIM and DMARC: all pass",
			"The attacker owns that domain",
			"They prove the domain, not the person"),
		Pt("A real account, broken into: passes too"),
	}
	if !l.DMARC {
		points = append(points, Pt("Without DMARC: your exact domain, forged",
			"From: you@yourdomain, sent by anyone"))
	}
	// What catches it.
	sign := Pt("Your OpenPGP or S/MIME signature proves you",
		"Verified with a key TARGET knows is yours",
		"A look-alike has no such key",
		"Nor a broken-into mailbox: your key is not there")
	if l.Signed {
		sign.Sub = append(sign.Sub, "Yours are signed: an unsigned one stands out")
	} else {
		sign.Sub = append(sign.Sub, "Yours are not signed: nothing tells them apart")
	}
	points = append(points, sign,
		Pt("comms-mail warns of a look-alike domain",
			"One close to a domain you write to",
			"Or in letters of another alphabet"),
		Pt("BIMI: a brand's verified logo by its mail",
			"Only with DMARC enforced and a mark certificate",
			"A look-alike gets none; not all apps show it"),
		Pt("Confirm payment changes another way",
			"A number you already have, not the mail's"),
		Pt("Distrust attachments and links you did not expect"))
	return Step{"What gets through, and what catches it", points,
		[][]string{Alt("SPF"), Alt("DKIM"), Alt("DMARC"), Alt("OpenPGP", "S/MIME"), Alt("BIMI")}}
}

// SubmitStep is 2: comms-mail hands it to YOUR SERVER.
func SubmitStep(tls bool) Step {
	if !tls {
		return Step{"comms-mail hands it to YOUR SERVER", []Point{
			Pt("First, DNS gives YOUR SERVER's address",
				"A forged answer leads elsewhere, unnoticed"),
			Pt("SMTP in the clear: TCP Port 587, or 25"),
			Pt("Anyone on the network can read and change it"),
			Pt("Signs in: password, or OAuth token",
				"In the clear: anyone on the network sees it"),
			Pt("comms-mail does this only when set up to"),
			Pt("SMTP hands the message over",
				"First who from and who to, then the message"),
		}, [][]string{Alt("SMTP:TCP:587", "SMTP:TCP:25"), Alt("Password", "OAuth")}}
	}
	return Step{"comms-mail hands it to YOUR SERVER", []Point{
		Pt("First, DNS gives YOUR SERVER's address",
			"A forged answer fails the certificate check"),
		Pt("SMTP inside TLS from the start: TCP Port 465"),
		Pt("Or SMTP with STARTTLS: TCP Port 587",
			"Starts plain, then upgrades to TLS",
			"No upgrade offered: comms-mail does not send"),
		Pt("The server's certificate is checked",
			"Issued by an authority, for that server's name"),
		Pt("Signs in: password, or OAuth token"),
		Pt("OAuth: scoped, revocable, no password",
			"You sign in on the provider's own page",
			"comms-mail gets a token for mail only"),
		Pt("SMTP hands the message over",
			"First who from and who to, then the message"),
	}, [][]string{Alt("SMTP:TLS:TCP:465", "SMTP:STARTTLS:TCP:587"), Alt("Password", "OAuth")}}
}

// FetchStep is 6: TARGET fetches it.
func FetchStep(tls bool) Step {
	if !tls {
		return Step{"TARGET fetches it", []Point{
			Pt("First, DNS gives TARGET SERVER's address",
				"A forged answer leads elsewhere, unnoticed"),
			Pt("IMAP (TCP 143): stays on the server, synced"),
			Pt("POP3 (TCP 110): downloaded to one device"),
			Pt("In the clear: the sign-in and the message",
				"Anyone on the network can read them"),
		}, [][]string{Alt("IMAP:TCP:143", "POP3:TCP:110")}}
	}
	return Step{"TARGET fetches it", []Point{
		Pt("First, DNS gives TARGET SERVER's address",
			"A forged answer fails the certificate check"),
		Pt("Signs in, over TLS"),
		Pt("IMAP (TCP 993): stays on the server, synced"),
		Pt("POP3 (TCP 995): downloaded to one device"),
		Pt("Or STARTTLS: IMAP on TCP 143, POP3 on 110",
			"Starts plain, then upgrades to TLS"),
	}, [][]string{Alt("IMAP:TLS:TCP:993", "IMAP:STARTTLS:TCP:143", "POP3:TLS:TCP:995", "POP3:STARTTLS:TCP:110")}}
}

// YouStep is 1: what YOU do to it.
func YouStep(signed, encrypted bool) Step {
	var points []Point
	title := "YOU send it as written"
	switch {
	case signed && encrypted:
		title = "YOU sign and encrypt it"
	case signed:
		title = "YOU sign it"
	case encrypted:
		title = "YOU encrypt it"
	}
	if signed {
		points = append(points, signPoints...)
	}
	if encrypted {
		points = append(points, encryptPoints...)
	}
	if signed || encrypted {
		points = append(points, keyPoints...)
	}
	if encrypted {
		points = append(points, hiddenPoints...)
	} else {
		points = append(points, Pt("Every server it passes can read it"))
	}
	if !signed && !encrypted {
		return Step{title, append([]Point{Pt("Headers, body and attachments, as written")}, points...), nil}
	}
	return Step{title, points, E2ETags}
}

// RelayStep is 4: server to server — encrypted with STARTTLS when the
// servers use TLS, and that a must with MTA-STS or DANE.
func RelayStep(l Lesson) Step {
	last := Pt("Each server reads the message")
	if l.TLS {
		last.Sub = []string{"TLS encrypts the connection, not the stored mail"}
	}
	if l.Encrypted {
		last = Pt("Each server has the message, still encrypted",
			"Step 1's encryption keeps what it says hidden")
		if l.TLS {
			last.Sub = append([]string{"TLS encrypts the connection, not the stored mail"}, last.Sub...)
		}
	}
	if !l.TLS {
		return Step{"Server to server", []Point{
			Pt("SMTP, on TCP Port 25"),
			Pt("In the clear: anyone on the way reads it"),
			last,
		}, [][]string{Alt("SMTP:TCP:25")}}
	}
	points := []Point{
		Pt("SMTP, on TCP Port 25"),
		Pt("STARTTLS encrypts, if both offer it",
			"Often without checking the certificate"),
	}
	var must []string
	if l.MTASTS || l.DANE {
		points = append(points, Pt("An attacker stripping the offer stops the mail",
			"It does not go on unencrypted"))
	} else {
		points = append(points, Pt("An attacker in between can strip the offer",
			"The mail then goes on unencrypted",
			"Nothing here makes TLS a must"))
	}
	if l.MTASTS {
		points = append(points, Pt("MTA-STS: a policy over HTTPS makes TLS a must",
			"Published at mta-sts.domain, kept by senders"))
		must = append(must, "MTA-STS")
	}
	if l.DANE {
		dane := Pt("DANE: the certificate pinned in DNSSEC",
			"TLSA records, in signed DNS")
		if l.MTASTS {
			dane.Sub = append(dane.Sub, "With both, a sender that knows DANE uses it")
		}
		points = append(points, dane)
		must = append(must, "DANE")
	}
	tags := [][]string{Alt("SMTP:STARTTLS:TCP:25")}
	if len(must) > 0 {
		tags = append(tags, must)
	}
	return Step{"Server to server", append(points, last), tags}
}

// CheckStep is 5: TARGET SERVER checks the sender — with what your
// domain publishes — and keeps the message.
func CheckStep(l Lesson) Step {
	var points []Point
	var tags [][]string
	if l.SPF {
		points = append(points, Pt("SPF: is the sending server on the domain's list?",
			"Checks the bounce address, not the visible From",
			"Fails when mail is forwarded"))
		tags = append(tags, Alt("SPF"))
	} else {
		points = append(points, Pt("No SPF: no list of your domain's servers",
			"The check finds none: it proves nothing"))
	}
	if l.DKIM {
		points = append(points, Pt("DKIM: does the signature verify, unchanged?",
			"Survives forwarding; mailing lists can break it"))
		tags = append(tags, Alt("DKIM"))
	} else {
		points = append(points, Pt("No DKIM signature to check",
			"Nothing shows the message arrived unchanged"))
	}
	switch {
	case l.DMARC && !l.SPF && !l.DKIM:
		points = append(points, Pt("DMARC, with neither SPF nor DKIM: all fails",
			"Even your own mail fails it",
			"Quarantine or reject: none of it arrives"))
		tags = append(tags, Alt("DMARC"))
	case l.DMARC:
		pass := Pt("DMARC: does one pass for the visible From?",
			"Aligned: the domain that passed is From's")
		if !l.DKIM {
			pass.Sub = append(pass.Sub, "Only SPF can pass it: forwarding breaks that")
		}
		if !l.SPF {
			pass.Sub = append(pass.Sub, "Only DKIM can pass it")
		}
		points = append(points, pass, Pt("DMARC, failing: none, quarantine or reject",
			"The domain's owner chooses, in its DNS"))
		tags = append(tags, Alt("DMARC"))
	default:
		points = append(points, Pt("No DMARC: nothing ties SPF, DKIM to From",
			"A forged From with your domain may pass",
			"TARGET SERVER falls back to its own guesses"))
	}
	stored := "As it came: readable by TARGET's provider"
	if l.Encrypted {
		stored = "As it came: what it says stays encrypted"
	}
	points = append(points,
		Pt("ARC: keeps results through forwarders"),
		Pt("The verdict goes into Authentication-Results"),
		Pt("Spam and malware filtered, then stored", stored))
	return Step{"TARGET SERVER checks the sender", points, append(tags, Alt("ARC"))}
}

// TargetStep is 7: what TARGET's app does with it.
func TargetStep(signed, encrypted bool) Step {
	title := "TARGET opens it"
	switch {
	case signed && encrypted:
		title = "TARGET decrypts, verifies and opens it"
	case signed:
		title = "TARGET verifies and opens it"
	case encrypted:
		title = "TARGET decrypts and opens it"
	}
	points := []Point{
		Pt("Trusts only its own provider's verdict",
			"The topmost Authentication-Results",
			"Senders can forge the ones under it"),
		Pt("Warns when a check failed"),
	}
	if encrypted {
		decrypt := Pt("TARGET's private OpenPGP or S/MIME key decrypts it",
			"It decrypts the session key; that decrypts the message")
		if !signed {
			decrypt.Sub = append(decrypt.Sub, "Shows it was for TARGET; not who sent it")
		}
		points = append(points, decrypt)
	}
	if signed {
		points = append(points,
			Pt("Verifies the OpenPGP or S/MIME signature",
				"With the sender's public key"),
			Pt("The signer must be the From address",
				"Else anyone's valid signature would pass"))
	}
	points = append(points,
		Pt("comms-mail flags look-alikes and false names"),
		Pt("Remote images blocked: they report opens",
			"Loading one tells when, from where, with what"))
	var tags [][]string
	if signed || encrypted {
		tags = E2ETags
	}
	return Step{title, points, tags}
}

// Problem is what goes wrong on a Lesson's road, in a few words, and
// what follows.
type Problem struct {
	Text string
	Sub  []string
}

// Problems are what goes wrong with what l leaves out — the picture
// shows where, in red — on the road's order: the message, the
// connections, the domains. None, and nothing on the way reads or changes
// the message.
func Problems(l Lesson) []Problem {
	var out []Problem
	add := func(text string, sub ...string) { out = append(out, Problem{text, sub}) }
	if !l.Signed {
		add("Not signed: nothing proves you wrote it",
			"A look-alike passes as you: Step 8")
	}
	if !l.Encrypted {
		add("Not encrypted: every server on the way reads it",
			"Stored readable at both providers")
	}
	if !l.TLS {
		add("No TLS: anyone on the network reads it",
			"Your password or sign-in token too",
			"The red lines: connections in the clear")
	} else if !l.MTASTS && !l.DANE {
		add("Between servers, TLS can be stripped",
			"An attacker in between makes it plain")
	}
	if !l.MX {
		add("No MX: YOUR SERVER cannot look TARGET SERVER up",
			"It tries the domain's own address (A or AAAA)",
			"None there: the mail bounces back to you")
	}
	if !l.SPF {
		add("No SPF: nothing lists your domain's servers",
			"Any server can claim to send for it")
	}
	if !l.DKIM {
		add("No DKIM: nothing shows it arrived unchanged",
			"Forwarded mail loses all proof")
	}
	switch {
	case l.DMARC && !l.SPF && !l.DKIM:
		add("DMARC fails it: TARGET SERVER rejects it",
			"TARGET never gets it, nor your domain's other mail")
	case l.DMARC && !l.DKIM:
		add("DMARC rests on SPF: forwarded mail fails it")
	case !l.DMARC:
		add("No DMARC: your exact domain can be forged",
			"TARGET SERVER only guesses")
	}
	return out
}

// Port is a Port email uses, by its tag, and how it came to be: a few
// words a line, the year first.
type Port struct {
	Tag  string
	Says []string
}

// Ports are email's Ports: SMTP's, IMAP's, POP3's, and DNS's and HTTPS's,
// which mail asks on the way.
var Ports = []Port{
	{"SMTP:TCP:25", []string{"1982: server to server", "No encryption, no sign-in"}},
	{"SMTP:STARTTLS:TCP:25", []string{"1999: upgrades to TLS, starts in the clear",
		"Anyone in between can strip the upgrade", "2015 DANE, 2018 MTA-STS: TLS a must"}},
	{"SMTP:TCP:587", []string{"1998: apps hand mail in here, signed in", "Port 25 left to servers"}},
	{"SMTP:STARTTLS:TCP:587", []string{"1999: upgrades to TLS, starts in the clear",
		"The app must insist on it: comms-mail does", "MTA-STS and DANE are for Port 25 only"}},
	{"SMTP:TLS:TCP:465", []string{"1997: SMTP over SSL, withdrawn in 1998", "Kept in use anyway",
		"2018: official again, TLS from the start", "Preferred over STARTTLS"}},
	{"IMAP:TCP:143", []string{"1988: mail kept on the server", "In the clear"}},
	{"IMAP:STARTTLS:TCP:143", []string{"1999: upgrades to TLS, starts in the clear"}},
	{"IMAP:TLS:TCP:993", []string{"Late 1990s: TLS from the start", "2018: preferred over STARTTLS"}},
	{"POP3:TCP:110", []string{"1988: mail downloaded to one device", "In the clear"}},
	{"POP3:STARTTLS:TCP:110", []string{"1999: upgrades to TLS, starts in the clear"}},
	{"POP3:TLS:TCP:995", []string{"Late 1990s: TLS from the start", "2018: preferred over STARTTLS"}},
	{"DNS:UDP:53", []string{"1987: answers in the clear, unsigned", "A forged one sends mail astray",
		"2005: DNSSEC signs them; DANE needs it"}},
	{"HTTPS:TLS:TCP:443", []string{"2018: MTA-STS's policy is published here", "OAuth's sign-in page too"}},
}

// DNSName is DNS's tag, as the picture draws it.
const DNSName = "DNS:UDP:53"
