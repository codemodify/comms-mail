// Package secwords is what comms-mail says of a message's security, in
// words: the chips at a glance and the Security tab's sections — who sent
// it, the way it came, the servers that forwarded it, its domain
// signatures, its sender's domain, its links, images, attachments and
// other headers, its signatures and encryption. The window (mailui) draws
// each line with its mark; the terminal UI and the web UI show the same
// lines in their own way, so the three say the same thing.
package secwords

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/codemodify/comms-mail/mailcore"
)

// Mark is the sign before a line: what kind of thing it says.
type Mark int

// The marks.
const (
	MarkInfo Mark = iota
	MarkCheck
	MarkError
	MarkWarning
	MarkQuestion
	MarkMail
	MarkKey
	MarkLock
	MarkForward
)

// Line is one line of a section: its mark and its words.
type Line struct {
	Mark Mark   `json:"mark"`
	Text string `json:"text"`
}

// Tone is what a chip means: nothing either way, good, worth a look,
// worth stopping for.
type Tone int

// The tones.
const (
	Neutral Tone = iota
	Good
	Warn
	Bad
)

// The Security tab's sections, which the chips open it at.
const (
	SectionSender  = "sender"
	SectionRoute   = "route"
	SectionForward = "forward"
	SectionDKIM    = "dkim"
	SectionDomain  = "domain"
	SectionLinks   = "links"
	SectionRemote  = "remote"
	SectionAttach  = "attach"
	SectionHeaders = "headers"
	SectionCrypto  = "crypto"
)

// Chip is one chip: its tone, its mark, its words, and the section it
// opens.
type Chip struct {
	Tone    Tone   `json:"tone"`
	Mark    Mark   `json:"mark"`
	Text    string `json:"text"`
	Section string `json:"section"`
}

// Section is one of the Security tab's sections, as the terminal and the
// web page show it: a title and its lines.
type Section struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	Lines []Line `json:"lines"`
}

func line(mark Mark, text string) Line { return Line{mark, text} }

// Pluralize is n and word, plural past one: "1 link", "3 links".
func Pluralize(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

// GroupFingerprint is a fingerprint in fours, upper case.
func GroupFingerprint(fp string) string {
	fp = strings.ToUpper(strings.NewReplacer(" ", "", ":", "").Replace(fp))
	var b strings.Builder
	for i, r := range fp {
		if i > 0 && i%4 == 0 {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// CertName is a certificate's issuer by its common name, where it has one.
func CertName(dn string) string {
	for _, part := range strings.Split(dn, ",") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(part), "CN="); ok {
			return v
		}
	}
	return dn
}

// FromDomain is the domain of m's From, as a person reads it.
func FromDomain(m mailcore.Message) string {
	addr := strings.ToLower(mailcore.ExtractAddr(m.From))
	if i := strings.LastIndexByte(addr, '@'); i >= 0 {
		return addr[i+1:]
	}
	return ""
}

// ---------------------------------------------------------------- the chips

// Chips are the chips for m, as few as say it: its sender — the warnings
// about it, when there are any — its signature and encryption, risky
// links, tracking images, a form, risky attachments, the TLS of its way
// here, and a weak signature by From's domain, worst first. r is the
// report (nil: not in yet), sec what the signatures and encryption came
// to (nil: not yet, or nothing to check).
func Chips(m mailcore.Message, r *mailcore.SecurityReport, sec *mailcore.MessageSecurity) []Chip {
	var out []Chip
	add := func(tone Tone, mark Mark, text, section string) {
		out = append(out, Chip{tone, mark, text, section})
	}
	dom := FromDomain(m)
	if dom == "" {
		dom = "The sender"
	}
	if r != nil {
		switch n := len(r.Sender.Warnings); {
		case n > 0:
			add(Bad, MarkWarning, Pluralize(n, "warning")+" about the sender", SectionSender)
		case r.Sender.Auth == mailcore.AuthPass:
			add(Good, MarkCheck, dom+" confirmed", SectionSender)
		case r.Sender.Auth == mailcore.AuthFail:
			add(Bad, MarkError, dom+" not confirmed", SectionSender)
		case r.Trust == mailcore.AuthByOther:
			add(Warn, MarkWarning, "Sender check not your provider's", SectionSender)
		default:
			add(Neutral, MarkInfo, dom+" not checked", SectionSender)
		}
	}
	switch {
	case !m.Signed && !m.Encrypted:
		add(Neutral, MarkInfo, "Not signed or encrypted", SectionCrypto)
	default:
		if m.Signed || sec != nil && len(sec.Signatures) > 0 {
			tone, text := SignatureChip(sec)
			mark := map[Tone]Mark{Good: MarkCheck, Warn: MarkQuestion, Bad: MarkError, Neutral: MarkInfo}[tone]
			add(tone, mark, text, SectionCrypto)
		} else {
			add(Neutral, MarkInfo, "Not signed", SectionCrypto)
		}
		switch {
		case !m.Encrypted:
			add(Neutral, MarkInfo, "Not encrypted", SectionCrypto)
		case sec == nil:
			add(Neutral, MarkLock, "Encrypted: opening…", SectionCrypto)
		case sec.Decrypted:
			add(Good, MarkLock, "Encrypted", SectionCrypto)
		default:
			add(Warn, MarkLock, "Encrypted, not opened", SectionCrypto)
		}
	}
	if c, ok := ContentOf(m, r, sec); ok {
		ContentChips(c, add)
	}
	if r != nil {
		if tone, text, ok := RouteSummary(Edges(r.Route, r.Fetched)); ok {
			mark := map[Tone]Mark{Good: MarkLock, Warn: MarkWarning, Neutral: MarkInfo}[tone]
			add(tone, mark, text, SectionRoute)
		}
		for _, d := range r.DKIM {
			// Only From's domain's, which is what vouches for the sender.
			if d.Aligned && d.Result == "pass" && (d.Weak != "" || d.Length > 0) {
				add(Warn, MarkWarning, "Weak domain signature", SectionDKIM)
				break
			}
		}
	}
	// Worst first: what is worth stopping for, then a look, then what
	// holds, then what is simply not there.
	rank := map[Tone]int{Bad: 0, Warn: 1, Good: 2, Neutral: 3}
	sort.SliceStable(out, func(i, j int) bool { return rank[out[i].Tone] < rank[out[j].Tone] })
	return out
}

// SignatureChip is the signature chip's tone and words, from what the
// signatures came to (nil: not yet).
func SignatureChip(sec *mailcore.MessageSecurity) (Tone, string) {
	switch {
	case sec == nil:
		return Neutral, "Signed: checking…"
	case len(sec.Signatures) == 0:
		return Neutral, "Signed, not checked"
	}
	sig := sec.Signatures[0]
	who := sig.Signer
	if who == "" {
		who = "an unknown signer"
	}
	switch sig.Status {
	case "valid":
	case "bad":
		return Bad, "Signature broken"
	case "unknown-key":
		return Warn, "Signed, unknown key"
	default:
		return Bad, "Signature not trusted"
	}
	switch sig.Trust {
	case "verified":
		return Good, "Signed by " + who
	case "suspicious":
		return Bad, "Signed with another's key"
	}
	return Warn, "Signed, key not verified"
}

// ---------------------------------------------------------------- the tab

// Tab is the Security tab as text, section by section, in the window's
// order and words: r the report (nil: not in yet: then only what the
// signatures and encryption say), sec what secretvault said (nil: not
// checked, or nothing to check), secErr why it could not check. The way
// it came is the hops in words, where the window draws them; the sender's
// domain says how to look it up, where the window has a button.
func Tab(m mailcore.Message, r *mailcore.SecurityReport, sec *mailcore.MessageSecurity, secErr string) []Section {
	var out []Section
	add := func(name, title string, lines []Line) {
		out = append(out, Section{name, title, lines})
	}
	if r != nil {
		add(SectionSender, "Who sent it", Sender(m, *r))
		add(SectionRoute, "The way it came", append(RouteHops(r.Route, r.Fetched), RouteNotes(*r)...))
		if lines := Forward(*r); len(lines) > 0 {
			add(SectionForward, "Forwarded on the way", lines)
		}
		add(SectionDKIM, "Domain signatures (DKIM)", DKIM(*r))
		add(SectionDomain, "The sender's domain", Domain(FromDomain(m), r.Domain))
	}
	if c, ok := ContentOf(m, r, sec); ok {
		add(SectionLinks, "Links", Links(c))
		add(SectionRemote, "Images and what it would load", Remote(c))
		if lines := Attach(m, c); len(lines) > 0 {
			add(SectionAttach, "Attachments", lines)
		}
		if lines := Headers(m, c); len(lines) > 0 {
			add(SectionHeaders, "Other headers", lines)
		}
	}
	var crypto []Line
	switch {
	case secErr != "":
		crypto = append(crypto, line(MarkWarning, "Could not check this message: "+secErr))
	case sec != nil:
		crypto = append(crypto, Security(*sec)...)
	}
	add(SectionCrypto, "Signature and encryption", append(crypto, Crypto(m, sec, r)...))
	return out
}

// ---------------------------------------------------------------- who sent it

// resultMark is the mark for a check's result.
func resultMark(result string) Mark {
	switch result {
	case "pass":
		return MarkCheck
	case "fail":
		return MarkError
	case "softfail", "permerror", "temperror", "policy":
		return MarkWarning
	}
	return MarkInfo
}

// Sender is the Who sent it section: who checked the sender, and what
// each check found, then the sender check's warnings and notes.
func Sender(m mailcore.Message, r mailcore.SecurityReport) []Line {
	rows := []Line{line(MarkMail, "From "+m.From)}
	server := r.Server
	if server == "?" {
		server = "a server that does not name itself (Microsoft 365's do not)"
	}
	switch {
	case r.Server == "":
		rows = append(rows, line(MarkInfo, "No server added a check of the sender to this message"))
	case r.Trust == mailcore.AuthByProvider:
		rows = append(rows, line(MarkCheck, "Checked by your provider's server, "+server))
	case r.Trust == mailcore.AuthByOther:
		rows = append(rows, line(MarkWarning, "Checked by "+server+", which is not your provider's: these results came with the message, and prove nothing"))
	default:
		rows = append(rows, line(MarkInfo, "Checked by "+server+" (imported mail: there is no account to tell your provider by)"))
	}
	for _, c := range r.Checks {
		rows = append(rows, line(resultMark(c.Result), CheckWords(c)))
	}
	if r.Sender.Auth == mailcore.AuthPass {
		rows = append(rows, line(MarkCheck, "So it comes from "+FromDomain(m)+": the domain, not the person — a signature proves the person"))
	}
	for _, w := range r.Sender.Warnings {
		rows = append(rows, line(MarkWarning, w))
	}
	for _, n := range r.Sender.Notes {
		rows = append(rows, line(MarkInfo, n))
	}
	return rows
}

// SenderNotes are the sender check's warnings and notes, which the window
// shows under From.
func SenderNotes(c mailcore.SenderCheck) []Line {
	var rows []Line
	for _, w := range c.Warnings {
		rows = append(rows, line(MarkWarning, w))
	}
	for _, n := range c.Notes {
		rows = append(rows, line(MarkInfo, n))
	}
	return rows
}

// CheckWords says one check in a few words: the method, its result, what
// that means, and whether the domain it checked is From's.
func CheckWords(c mailcore.AuthCheck) string {
	d := c.Domain
	if d == "" {
		d = "the domain"
	}
	result := strings.ToUpper(c.Method) + " " + c.Result
	unchecked := result + ": it could not be checked"
	var says string
	switch c.Method {
	case "spf":
		says = map[string]string{
			"pass":     "sent from a server " + d + " allows",
			"fail":     "sent from a server " + d + " does not allow",
			"softfail": d + " says this server probably may not send for it",
			"neutral":  d + " says nothing either way",
			"none":     d + " lists no servers",
		}[c.Result]
	case "dkim":
		says = map[string]string{
			"pass": "signed by " + d,
			"fail": "the signature by " + d + " does not hold: changed on the way, or forged",
			"none": "no domain signature",
		}[c.Result]
		if c.Selector != "" && c.Result == "pass" {
			says += " (key " + c.Selector + ")"
		}
	case "dmarc":
		says = map[string]string{
			"pass": d + "'s policy is met",
			"fail": d + "'s policy is not met",
			"none": d + " publishes no policy",
		}[c.Result]
		if p := PolicyWords(c.Policy); p != "" && c.Result != "none" {
			says += "; it asks to " + p
		}
		if c.Disposition != "" && c.Disposition != "none" && c.Result == "fail" {
			says += "; the server did: " + c.Disposition
		}
	case "arc":
		says = map[string]string{
			"pass": "the chain of servers that forwarded it holds",
			"fail": "the chain of servers that forwarded it is broken",
			"none": "not forwarded with ARC",
		}[c.Result]
	case "compauth":
		says = "Microsoft's overall verdict"
		if c.Reason != "" {
			says += " (reason " + c.Reason + ")"
		}
	case "iprev":
		says = map[string]string{
			"pass": "the sending server's address names it back",
			"fail": "the sending server's name and address do not match",
		}[c.Result]
		if c.Address != "" && says != "" {
			says += " (" + c.Address + ")"
		}
	case "bimi":
		says = map[string]string{
			"pass": d + " has a verified logo",
		}[c.Result]
	case "auth":
		if c.Result == "pass" {
			says = "sent by someone signed in to the server"
			if c.User != "" {
				says += " (" + c.User + ")"
			}
		}
	}
	if says == "" {
		if c.Result == "temperror" || c.Result == "permerror" {
			return unchecked
		}
		return result
	}
	out := result + ": " + says
	if c.Domain != "" && (c.Method == "spf" || c.Method == "dkim") && c.Result == "pass" {
		if c.Aligned {
			out += " — From's domain"
		} else {
			out += " — not From's domain"
		}
	}
	return out
}

// PolicyWords is what a DMARC policy asks of mail that fails it.
func PolicyWords(p string) string {
	switch p {
	case "reject":
		return "reject what fails"
	case "quarantine":
		return "put what fails in spam"
	case "none":
		return "only report what fails"
	}
	return ""
}

// ---------------------------------------------------------------- forwarded

// Forwarders are the servers that passed the message on and said so
// (ARC), other than the one that checked it on arrival.
func Forwarders(r mailcore.SecurityReport) []string {
	var out []string
	for _, a := range r.ARC {
		name := a.Server
		if name == "" {
			name = a.Signer
		}
		if name == "" || name == r.Server || a.Signer != "" && containsFold(r.Provider, orgOf(a.Signer)) {
			continue
		}
		out = append(out, name)
	}
	return out
}

// orgOf is d's last two labels: enough to tell a provider's servers by.
func orgOf(d string) string {
	labels := strings.Split(strings.Trim(d, "."), ".")
	if len(labels) <= 2 {
		return d
	}
	return strings.Join(labels[len(labels)-2:], ".")
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// Forward is the Forwarded on the way section: what each server that
// passed the message on saw, as it said (ARC).
func Forward(r mailcore.SecurityReport) []Line {
	var rows []Line
	by := map[string]bool{}
	for _, f := range Forwarders(r) {
		by[f] = true
	}
	for _, a := range r.ARC {
		name := a.Server
		if name == "" {
			name = a.Signer
		}
		if !by[name] {
			continue
		}
		var saw []string
		for _, c := range a.Checks {
			if c.Method == "arc" {
				continue
			}
			s := strings.ToUpper(c.Method) + " " + c.Result
			if c.Domain != "" {
				s += " for " + c.Domain
			}
			saw = append(saw, s)
		}
		text := strconv.Itoa(a.Instance) + ". " + name
		if len(saw) > 0 {
			text += " saw " + strings.Join(saw, ", ")
		}
		mark := MarkForward
		if a.Seal == "fail" {
			mark = MarkWarning
			text += "; the chain was already broken when it got it"
		}
		rows = append(rows, line(mark, text))
	}
	if len(rows) > 0 {
		rows = append(rows, line(MarkInfo, "A forwarder or a mailing list changes a message on the way, which can break its checks; what it saw on arrival is said here, signed by it"))
	}
	return rows
}

// ---------------------------------------------------------------- DKIM

// DKIM is the Domain signatures section: each DKIM-Signature, what the
// server found of it, and what makes one weak.
func DKIM(r mailcore.SecurityReport) []Line {
	if len(r.DKIM) == 0 {
		return []Line{line(MarkInfo, "No domain signed it")}
	}
	var rows []Line
	for _, d := range r.DKIM {
		parts := []string{d.Domain}
		if d.Selector != "" {
			parts = append(parts, "key "+d.Selector)
		}
		if d.Algorithm != "" {
			parts = append(parts, d.Algorithm)
		}
		if d.Aligned {
			parts = append(parts, "From's domain")
		} else {
			parts = append(parts, "not From's domain")
		}
		if !d.Signed.IsZero() {
			parts = append(parts, "signed "+d.Signed.Local().Format("02 Jan 2006 15:04"))
		}
		mark, held := resultMark(d.Result), ""
		switch d.Result {
		case "pass":
			held = "holds"
		case "fail":
			held = "does not hold"
		case "":
			mark, held = MarkInfo, "not checked by your server"
		default:
			held = d.Result
		}
		rows = append(rows, line(mark, strings.Join(parts, " · ")+": "+held))
		if d.Weak != "" {
			rows = append(rows, line(MarkWarning, "Its algorithm uses "+d.Weak))
		}
		if d.Length > 0 {
			rows = append(rows, line(MarkWarning, "It signs only the first "+strconv.Itoa(d.Length)+" bytes of the text: more can be added after them, and it still holds"))
		}
		if !d.Expires.IsZero() && d.Expires.Before(time.Now()) {
			rows = append(rows, line(MarkInfo, "It stopped holding on "+d.Expires.Local().Format("02 Jan 2006")))
		}
	}
	return rows
}

// ---------------------------------------------------------------- signatures and encryption

// day is a date as the tab says it.
func day(t time.Time) string { return t.Local().Format("02 Jan 2006") }

// Security is what secretvault said of the message: a line for the
// encryption and one for each signature, why it was not checked, and its
// warnings.
func Security(sec mailcore.MessageSecurity) []Line {
	var rows []Line
	if sec.Encrypted != "none" {
		switch {
		case sec.Decrypted:
			rows = append(rows, line(MarkLock, "Encrypted"+Coverage(sec.Encrypted)+": opened with your key"))
		case sec.DecryptError != "":
			rows = append(rows, line(MarkLock, "Encrypted"+Coverage(sec.Encrypted)+": not opened ("+sec.DecryptError+")"))
		default:
			rows = append(rows, line(MarkLock, "Encrypted"+Coverage(sec.Encrypted)+": not opened"))
		}
	}
	for _, sig := range sec.Signatures {
		rows = append(rows, SignatureLine(sig))
	}
	if !sec.Checked && sec.Why != "" && (sec.Signed != "none" || sec.Encrypted != "none") {
		what := "Signed"
		if sec.Encrypted != "none" {
			what = "Encrypted"
		}
		rows = append(rows, line(MarkInfo, what+", not checked: "+sec.Why))
	}
	for _, w := range sec.Warnings {
		rows = append(rows, line(MarkWarning, w))
	}
	return rows
}

// Coverage is " (only part of the message)" for a partial layer.
func Coverage(c string) string {
	if c == "partial" {
		return " (only part of the message)"
	}
	return ""
}

// SignatureLine says what one signature means, with the mark for it: a
// check for a signature that holds from a key verified as the sender's,
// a question for one that holds from a key nobody has verified, a warning
// for anything that should worry the reader.
func SignatureLine(sig mailcore.SignatureCheck) Line {
	who := sig.Signer
	if who == "" {
		who = "an unknown signer"
	}
	part := ""
	if sig.Part {
		part = " (only part of the message is signed)"
	}
	reason := ""
	if len(sig.Reasons) > 0 {
		reason = ": " + sig.Reasons[0]
	}
	switch sig.Status {
	case "valid":
	case "bad":
		return line(MarkError, "The signature does not match: the message was changed after "+who+" signed it"+part)
	case "unknown-key":
		return line(MarkQuestion, "Signed with a key you do not have, so it cannot be checked"+part)
	default:
		problem := sig.Problem
		if problem == "" {
			problem = strings.ReplaceAll(sig.Status, "-", " ")
		}
		return line(MarkWarning, "Signed by "+who+", but the signature cannot be trusted: "+problem+part)
	}
	switch sig.Trust {
	case "verified":
		return line(MarkCheck, "Signed by "+who+", "+LevelWords(sig.Level)+part)
	case "suspicious":
		return line(MarkWarning, "Signed with a key that is not the sender's: the address belongs to someone else's key"+reason+part)
	case "unverified":
		return line(MarkQuestion, "Signed by "+who+"; the signature holds, but whose key it is has not been verified"+reason+part)
	default:
		return line(MarkQuestion, "Signed by "+who+", with a key not among your contacts"+part)
	}
}

// LevelWords is how secretvault came to trust a key.
func LevelWords(level string) string {
	switch level {
	case "in-person":
		return "verified in person"
	case "organisation":
		return "vouched for by the organisation"
	case "published":
		return "published by the address's own domain"
	case "logged":
		return "recorded in a transparency log"
	case "tofu":
		return "seen before (not verified)"
	case "own":
		return "your own key"
	case "imported":
		return "with a key you brought in yourself"
	case "certificate":
		return "certified by an authority your computer trusts"
	}
	return "verified"
}

// Crypto is the Signature and encryption section's lines after
// Security's: each signature's key, what checked it, and what is not done
// and what follows.
func Crypto(m mailcore.Message, sec *mailcore.MessageSecurity, r *mailcore.SecurityReport) []Line {
	var rows []Line
	if sec != nil {
		for _, sig := range sec.Signatures {
			rows = append(rows, SignatureDetail(sig)...)
		}
		for _, enc := range sec.Encryptions {
			rows = append(rows, Encryption(enc)...)
		}
		switch sec.Engine {
		case mailcore.EngineSecretVault:
			vault := sec.Vault
			if vault == "" {
				vault = "its default vault"
			} else {
				vault = "the vault " + vault
			}
			rows = append(rows, line(MarkInfo, "Checked by secretvault, with "+vault))
		case mailcore.EngineOwn:
			rows = append(rows, line(MarkInfo, "Checked by comms-mail, with the keys in Settings › Security › Keys"))
		}
		if sec.Subject != "" {
			rows = append(rows, line(MarkInfo, "The subject shown is the one inside the encryption"))
		}
	}
	if !m.Signed {
		rows = append(rows, line(MarkInfo, "Not signed: nothing proves who wrote it"))
	}
	if !m.Encrypted {
		rows = append(rows, line(MarkInfo, "Not encrypted: each server on its way could read it, and both providers keep it readable"))
	}
	if m.Autocrypt || r != nil && r.Autocrypt {
		rows = append(rows, line(MarkInfo, "It carries the sender's OpenPGP key (Autocrypt), kept for writing back encrypted"))
	}
	return rows
}

// SignatureDetail is what is known of how a signature was made: its key,
// when, with what, and an S/MIME signer's certificate.
func SignatureDetail(sig mailcore.SignatureCheck) []Line {
	var rows []Line
	format := "OpenPGP"
	if sig.Format == "smime" {
		format = "S/MIME"
	}
	if sig.Fingerprint != "" {
		key := format + " key " + GroupFingerprint(sig.Fingerprint)
		if sig.KeyBits > 0 {
			key += ", " + strconv.Itoa(sig.KeyBits) + "-bit"
		}
		if !sig.KeyCreated.IsZero() {
			key += ", made " + day(sig.KeyCreated)
		}
		if !sig.KeyExpires.IsZero() {
			key += ", expires " + day(sig.KeyExpires)
		}
		rows = append(rows, line(MarkKey, key))
	}
	if !sig.SignedAt.IsZero() || sig.Hash != "" {
		made := "Signed"
		if !sig.SignedAt.IsZero() {
			made += " " + sig.SignedAt.Local().Format("Mon 02 Jan 2006 15:04")
		}
		switch {
		case sig.Hash != "" && sig.Algorithm != "":
			made += " with " + sig.Hash + " and " + sig.Algorithm
		case sig.Hash != "":
			made += " with " + sig.Hash
		}
		rows = append(rows, line(MarkInfo, made))
	}
	if h := strings.ToUpper(strings.ReplaceAll(sig.Hash, "-", "")); h == "SHA1" || h == "MD5" {
		rows = append(rows, line(MarkWarning, sig.Hash+" is broken: a signature made with it can be forged"))
	}
	if strings.HasPrefix(strings.ToUpper(sig.Algorithm), "RSA") && sig.KeyBits > 0 && sig.KeyBits < 2048 {
		rows = append(rows, line(MarkWarning, "A "+strconv.Itoa(sig.KeyBits)+"-bit RSA key is too short to be safe"))
	}
	if !sig.KeyExpires.IsZero() && sig.KeyExpires.Before(time.Now()) {
		rows = append(rows, line(MarkWarning, "The key expired on "+day(sig.KeyExpires)))
	}
	if sig.Issuer != "" {
		cert := "Certificate from " + CertName(sig.Issuer)
		if !sig.NotBefore.IsZero() && !sig.NotAfter.IsZero() {
			cert += ", valid " + day(sig.NotBefore) + " to " + day(sig.NotAfter)
		}
		rows = append(rows, line(MarkInfo, cert))
		if !sig.NotAfter.IsZero() && sig.NotAfter.Before(time.Now()) {
			rows = append(rows, line(MarkWarning, "The certificate expired on "+day(sig.NotAfter)))
		}
	}
	if len(sig.Chain) > 0 {
		var names []string
		for _, c := range sig.Chain {
			names = append(names, CertName(c))
		}
		rows = append(rows, line(MarkInfo, "Chain: "+strings.Join(names, " → ")))
	}
	return rows
}

// Encryption is whom an encrypted layer is encrypted to — and which of
// them opened it — and with what.
func Encryption(enc mailcore.EncryptionCheck) []Line {
	var rows []Line
	if n := len(enc.Recipients); n > 0 {
		var who []string
		for _, r := range enc.Recipients {
			var s string
			switch {
			case r.Passphrase:
				s = "a passphrase"
			case r.KeyID == "hidden":
				s = "a key it does not name"
			case r.Fingerprint != "":
				s = GroupFingerprint(r.Fingerprint)
			case r.KeyID != "":
				s = GroupFingerprint(r.KeyID)
			case r.Serial != "":
				s = "certificate " + r.Serial
				if r.Issuer != "" {
					s += " from " + CertName(r.Issuer)
				}
			case r.SubjectKeyID != "":
				s = "certificate key " + GroupFingerprint(r.SubjectKeyID)
			default:
				s = "a key"
			}
			if r.Algorithm != "" {
				s += " (" + r.Algorithm + ")"
			}
			if r.Opened {
				s += ", which opened it"
			}
			who = append(who, s)
		}
		rows = append(rows, line(MarkLock, "Encrypted to "+Pluralize(n, "key")+": "+strings.Join(who, "; ")))
	}
	switch enc.Integrity {
	case "aead":
		cipher := enc.Cipher
		if cipher == "" {
			cipher = "Its cipher"
		}
		rows = append(rows, line(MarkCheck, cipher+", with authenticated encryption: any change on the way would show"))
	case "mdc":
		rows = append(rows, line(MarkInfo, strings.TrimSpace(enc.Cipher+" with the older integrity check (MDC): a change would show, but AEAD is the newer way")))
	case "none":
		rows = append(rows, line(MarkWarning, "Nothing keeps it from being changed on the way: it has no integrity check"))
	default:
		if enc.Cipher != "" {
			rows = append(rows, line(MarkInfo, "Cipher: "+enc.Cipher))
		}
	}
	return rows
}
