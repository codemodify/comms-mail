package secwords

import (
	"strconv"
	"strings"
	"time"

	"github.com/codemodify/comms-mail/mailcore"
)

// ---------------------------------------------------------------- content

// ContentOf is what to say of m's content: the report's, or — once an
// encrypted message is opened — what was decrypted, with the outer
// message's headers.
func ContentOf(m mailcore.Message, r *mailcore.SecurityReport, sec *mailcore.MessageSecurity) (mailcore.ContentReport, bool) {
	var out mailcore.ContentReport
	if r != nil {
		out = r.Content
	}
	if sec != nil && sec.Content != nil {
		c := sec.Content
		inner := mailcore.CheckContent(c.HTML, c.Body, c.Parts, nil, nil)
		inner.Headers = out.Headers
		return inner, true
	}
	return out, r != nil
}

// Quoted is a link's text, shortened, in quotes; "A link" with none.
func Quoted(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "A link"
	}
	if r := []rune(s); len(r) > 48 {
		s = string(r[:47]) + "…"
	}
	return "“" + s + "”"
}

// LinkLine is one link worth a word — and more like it — in words, with
// its mark.
func LinkLine(l mailcore.LinkIssue, more int) Line {
	what := Quoted(l.Text)
	verb := func(one, many string) string { return one }
	if more > 0 {
		what += " and " + strconv.Itoa(more) + " more"
		verb = func(one, many string) string { return many }
	}
	switch l.Kind {
	case mailcore.LinkScript:
		return line(MarkError, what+" "+verb("runs", "run")+" code ("+strings.SplitN(l.Href, ":", 2)[0]+"): comms-mail never runs it")
	case mailcore.LinkLookAlike:
		return line(MarkError, what+" "+verb("goes", "go")+" to "+l.Host+", which looks like "+l.Like+", a domain you write to")
	case mailcore.LinkElsewhere:
		return line(MarkWarning, what+" "+verb("shows", "show")+" "+l.Shown+" but "+verb("goes", "go")+" to "+l.Host)
	case mailcore.LinkAddress:
		return line(MarkWarning, what+" "+verb("goes", "go")+" to an address, "+l.Host+", not a name")
	case mailcore.LinkIDN:
		return line(MarkWarning, what+" "+verb("goes", "go")+" to "+l.Unicode+" ("+l.Host+"): letters of another alphabet can imitate familiar ones")
	case mailcore.LinkShortener:
		return line(MarkInfo, what+" "+verb("is a short link", "are short links")+" ("+l.Host+"): where "+verb("it goes", "they go")+" is hidden until opened")
	}
	return line(MarkInfo, what+" "+verb("goes", "go")+" to "+l.Host)
}

// MaxLinkLines is as many kinds of link as the Links section says one by
// one.
const MaxLinkLines = 12

// Links is the Links section.
func Links(c mailcore.ContentReport) []Line {
	if c.LinkCount == 0 {
		return []Line{line(MarkInfo, "No links")}
	}
	var rows []Line
	if len(c.Links) == 0 {
		rows = append(rows, line(MarkCheck, Pluralize(c.LinkCount, "link")+"; each goes where it says"))
	} else {
		worth := strconv.Itoa(len(c.Links)) + " are worth a word"
		if len(c.Links) == 1 {
			worth = "1 is worth a word"
		}
		rows = append(rows, line(MarkInfo, Pluralize(c.LinkCount, "link")+"; "+worth))
	}
	// Links alike — the same worry, to the same place — are one line: a
	// newsletter's hundred click-counting links are one line, not a
	// hundred.
	type group struct {
		first mailcore.LinkIssue
		more  int
	}
	var groups []*group
	byKey := map[string]*group{}
	for _, l := range c.Links {
		key := l.Kind + "|" + l.Host + "|" + l.Shown + "|" + l.Like
		if l.Kind == mailcore.LinkScript {
			key = l.Kind
		}
		if g := byKey[key]; g != nil {
			g.more++
			continue
		}
		g := &group{first: l}
		byKey[key] = g
		groups = append(groups, g)
	}
	for i, g := range groups {
		if i == MaxLinkLines {
			rest := 0
			for _, h := range groups[i:] {
				rest += 1 + h.more
			}
			rows = append(rows, line(MarkInfo, "And "+Pluralize(rest, "more link")+" like these"))
			break
		}
		rows = append(rows, LinkLine(g.first, g.more))
	}
	return append(rows, line(MarkInfo, "Clicking a link shows where it goes before it opens"))
}

// Remote is the Images and what it would load section, and its forms.
func Remote(c mailcore.ContentReport) []Line {
	var rows []Line
	if n := len(c.Trackers); n > 0 {
		rows = append(rows, line(MarkWarning, Pluralize(n, "tracking image")+", from "+strings.Join(c.Trackers, ", ")+
			": one pixel, or hidden, there to tell the sender when and where it was opened"))
	}
	if len(c.Remote) > 0 {
		rows = append(rows, line(MarkInfo, "It would load from "+strings.Join(c.Remote, ", ")+
			"; nothing loads until you choose Show Images, and then each learns you opened it"))
	} else {
		rows = append(rows, line(MarkCheck, "It loads nothing from elsewhere"))
	}
	for _, f := range c.Forms {
		rows = append(rows, line(MarkWarning, "A form, sending what is typed in it to "+f+": comms-mail does not send forms"))
	}
	if c.Password {
		rows = append(rows, line(MarkError, "It asks for a password: no one should ask for one in a message"))
	}
	return rows
}

// Attach is the Attachments section; none for a message with none.
func Attach(m mailcore.Message, c mailcore.ContentReport) []Line {
	var rows []Line
	for _, a := range c.Attachments {
		name := a.Name
		switch a.Kind {
		case mailcore.AttachRuns:
			rows = append(rows, line(MarkError, name+" is a program, a script or a disk image: opening it runs it"))
		case mailcore.AttachHidden:
			rows = append(rows, line(MarkError, name+" hides its real ending, which is a program's: "+RealEnding(name)))
		case mailcore.AttachMacros:
			rows = append(rows, line(MarkWarning, name+" can carry macros, programs inside a document: never enable them for it"))
		case mailcore.AttachMismatch:
			rows = append(rows, line(MarkWarning, name+" says it is "+a.Type+", which its name is not"))
		case mailcore.AttachArchive:
			rows = append(rows, line(MarkInfo, name+" is an archive: what it holds is not checked"))
		}
	}
	if len(rows) == 0 && len(m.Attachments) > 0 {
		rows = append(rows, line(MarkCheck, "Nothing about its "+Pluralize(len(m.Attachments), "attachment")+" stands out"))
	}
	return rows
}

// RealEnding is an attachment's ending as it really is: the last after
// its right-to-left letters are taken out.
func RealEnding(name string) string {
	clean := strings.Map(func(r rune) rune {
		switch r {
		case '‮', '‭', '‪', '‫', '⁦', '⁧', '⁨', '‏':
			return -1
		}
		return r
	}, name)
	if i := strings.LastIndexByte(clean, '.'); i >= 0 {
		return clean[i:]
	}
	return clean
}

// Headers is the Other headers section; none when they say nothing.
func Headers(m mailcore.Message, c mailcore.ContentReport) []Line {
	var rows []Line
	dom := FromDomain(m)
	for _, h := range c.Headers {
		switch h.Kind {
		case mailcore.HeaderReceipt:
			rows = append(rows, line(MarkInfo, "It asks for a read receipt, to "+h.Value+": comms-mail never sends one"))
		case mailcore.HeaderReturnPath:
			rows = append(rows, line(MarkInfo, "Bounces go to "+h.Value+", not "+dom+": usually a mailing service sending for it"))
		case mailcore.HeaderMessageID:
			rows = append(rows, line(MarkInfo, "Its Message-ID was made at "+h.Value+", not "+dom))
		case mailcore.HeaderFuture:
			rows = append(rows, line(MarkWarning, "It is dated after it arrived ("+h.Value+"): a wrong clock, or a trick to stay on top"))
		case mailcore.HeaderUnsubscribe:
			rows = append(rows, line(MarkInfo, "A mailing list: it says how to leave it"))
		case mailcore.HeaderOneClick:
			rows = append(rows, line(MarkInfo, "A mailing list: it says how to leave it, in one click"))
		}
	}
	return rows
}

// ContentChips are the chips for the content: risky links, tracking
// images, a form, risky attachments.
func ContentChips(c mailcore.ContentReport, add func(Tone, Mark, string, string)) {
	var bad, look int
	for _, l := range c.Links {
		switch l.Kind {
		case mailcore.LinkScript, mailcore.LinkLookAlike:
			bad++
		case mailcore.LinkElsewhere, mailcore.LinkAddress, mailcore.LinkIDN:
			look++
		}
	}
	switch {
	case bad > 0:
		add(Bad, MarkError, Pluralize(bad+look, "risky link"), SectionLinks)
	case look > 0:
		add(Warn, MarkWarning, Pluralize(look, "link")+" to look at", SectionLinks)
	}
	if n := len(c.Trackers); n > 0 {
		add(Neutral, MarkInfo, Pluralize(n, "tracking image"), SectionRemote)
	}
	switch {
	case c.Password:
		add(Bad, MarkError, "Asks for a password", SectionRemote)
	case len(c.Forms) > 0:
		add(Warn, MarkWarning, "Has a form", SectionRemote)
	}
	var risky, odd int
	for _, a := range c.Attachments {
		switch a.Kind {
		case mailcore.AttachRuns, mailcore.AttachHidden:
			risky++
		case mailcore.AttachMacros, mailcore.AttachMismatch:
			odd++
		}
	}
	switch {
	case risky > 0:
		add(Bad, MarkError, Pluralize(risky, "risky attachment"), SectionAttach)
	case odd > 0:
		add(Warn, MarkWarning, Pluralize(odd, "attachment")+" to look at", SectionAttach)
	}
}

// ---------------------------------------------------------------- the sender's domain

// DomainHint is the section's line before a look-up: what looking up
// tells, and what it costs. LookUpWords are its button's words.
func DomainHint(dom string) Line {
	return line(MarkInfo, "What "+dom+" publishes about its mail — who may send for it, what to do with forgeries, "+
		"whether mail to it must use TLS — looked up only when you ask: your DNS resolver sees which domain you look up")
}

// LookUpWords are the look-up button's words: before, after, and while it
// looks.
func LookUpWords(dom string, d *mailcore.DomainReport, looking bool) string {
	switch {
	case looking:
		return "Looking up " + dom + "…"
	case d != nil:
		return "Look up again"
	}
	return "Look up " + dom + " in DNS"
}

// Domain is the sender's domain section but its button: the hint before a
// look-up, then what was found.
func Domain(dom string, d *mailcore.DomainReport) []Line {
	if dom == "" {
		return []Line{line(MarkInfo, "From has no domain to look up")}
	}
	if d == nil {
		return []Line{DomainHint(dom)}
	}
	var rows []Line
	add := func(mark Mark, text string) { rows = append(rows, line(mark, text)) }
	if len(d.MX) > 0 {
		add(MarkMail, "Its mail servers: "+strings.Join(d.MX, ", "))
	} else {
		add(MarkWarning, "It has no mail servers (MX): it takes no mail, and replies to it bounce")
	}
	switch {
	case d.SPF == "":
		add(MarkWarning, "No SPF: it does not say which servers send for it")
	case d.SPFAll == "-all":
		add(MarkCheck, "SPF ends with -all: mail from any server it does not list is to be refused")
	case d.SPFAll == "~all":
		add(MarkInfo, "SPF ends with ~all: mail from servers it does not list is only marked")
	case d.SPFAll == "?all":
		add(MarkWarning, "SPF says nothing of other servers (?all)")
	case d.SPFAll == "+all":
		add(MarkError, "SPF lets any server send as it (+all): it proves nothing")
	default:
		add(MarkInfo, "SPF hands over to another domain's record")
	}
	pct := ""
	if d.Pct > 0 && d.Pct < 100 {
		pct = " (for " + strconv.Itoa(d.Pct) + "% of it)"
	}
	switch d.Policy {
	case "reject":
		add(MarkCheck, "DMARC: mail that fails its checks is to be rejected"+pct)
	case "quarantine":
		add(MarkCheck, "DMARC: mail that fails its checks is to go to spam"+pct)
	case "none":
		add(MarkWarning, "DMARC only asks for reports: mail forged in its name is delivered anyway")
	default:
		add(MarkWarning, "No DMARC: nothing says what to do with mail forged in its name")
	}
	if d.SubPolicy != "" && d.SubPolicy != d.Policy {
		add(MarkInfo, "For its subdomains: "+d.SubPolicy)
	}
	if d.Reports {
		add(MarkInfo, "Mail failing its checks is reported to it (DMARC rua)")
	}
	if d.MTASTS != "" {
		add(MarkCheck, "MTA-STS: it publishes a policy for servers sending to it to use TLS; whether it enforces it is in the policy on its web server, which is not fetched (it would see you)")
	} else {
		add(MarkInfo, "No MTA-STS: mail sent to it can be made to go in the clear by someone in between")
	}
	for _, h := range d.DANE {
		switch {
		case h.Records > 0 && d.DNSSEC:
			add(MarkCheck, "DANE for "+h.Host+": "+Pluralize(h.Records, "TLSA record")+", signed: servers sending to it must use TLS, with its certificate")
		case h.Records > 0:
			add(MarkInfo, "DANE for "+h.Host+": "+Pluralize(h.Records, "TLSA record")+", but not confirmed signed: they count only with DNSSEC")
		default:
			add(MarkInfo, "No DANE for "+h.Host)
		}
	}
	if d.TLSRPT {
		add(MarkInfo, "It asks for reports when TLS to it fails (TLS-RPT)")
	}
	switch {
	case d.BIMI != "" && d.BIMICert:
		add(MarkCheck, "BIMI: a logo, vouched for by a mark certificate")
	case d.BIMI != "":
		add(MarkInfo, "BIMI: a logo, with no mark certificate: most mail apps will not show it")
	}
	switch {
	case d.DNSSEC:
		add(MarkCheck, "DNSSEC: your resolver checked these answers' signatures")
	case d.Checked:
		add(MarkInfo, "DNSSEC not confirmed: the domain does not sign, or your resolver does not check")
	default:
		add(MarkInfo, "DNSSEC could not be asked: no resolver in /etc/resolv.conf")
	}
	for _, e := range d.Errors {
		add(MarkWarning, "Not answered — "+e)
	}
	add(MarkInfo, "Looked up "+d.At.Local().Format("15:04")+"; kept for an hour")
	return rows
}

// ---------------------------------------------------------------- the way it came

// Edges are the route's arrows: the hops, then comms-mail's fetch as one
// more.
func Edges(hops []mailcore.RouteHop, fetch *mailcore.ConnectionInfo) []mailcore.RouteHop {
	out := append([]mailcore.RouteHop(nil), hops...)
	if f := fetch; f != nil && len(hops) > 0 {
		h := mailcore.RouteHop{With: f.Protocol, Version: f.Version, Cipher: f.Cipher, TLS: mailcore.HopTLS}
		if f.Mode == string(mailcore.TLSPlain) {
			h.TLS = mailcore.HopClear
		}
		out = append(out, h)
	}
	return out
}

// FetchWhen is the line under the fetch's arrow: the server, and the
// certificate it showed.
func FetchWhen(f *mailcore.ConnectionInfo) string {
	s := "comms-mail fetches it from " + f.Server
	switch {
	case f.Live && f.Issuer != "":
		s += ", certified by " + f.Issuer
	case !f.Live && f.Mode == string(mailcore.TLSStartTLS):
		s += " (STARTTLS)"
	}
	return s
}

// Node is one of the route's stops: where it started, each server that
// took it, and you.
type Node struct {
	Name, IP, Note string
	Person         bool
}

// Nodes are the route's stops: where it started, then each server that
// took it, then you, when comms-mail fetches it.
func Nodes(hops []mailcore.RouteHop, fetch *mailcore.ConnectionInfo) []Node {
	if len(hops) == 0 {
		return nil
	}
	first := hops[0]
	start := Node{Name: first.From, IP: first.FromIP, Person: first.Auth}
	if start.Name == "" {
		start.Name = "where it started"
	}
	if first.Auth {
		start.Name = "the sender's app"
		if first.FromIP != "" {
			start.IP = first.FromIP
		}
	}
	if start.IP == start.Name {
		start.IP = ""
	}
	out := []Node{start}
	for i, h := range hops {
		name := h.By
		if name == "" {
			name = "a server that does not name itself"
		}
		n := Node{Name: name}
		if i == len(hops)-1 {
			n.Note = "your mailbox"
		} else if h.Yours && !hops[i+1].Yours {
			n.Note = "your provider's"
		}
		out = append(out, n)
	}
	if fetch != nil {
		out = append(out, Node{Name: "you, in comms-mail", Person: true})
	}
	return out
}

// HopWords are the two lines beside a hop's arrow: how, and when.
func HopWords(h mailcore.RouteHop, before time.Time) (how, when string) {
	var parts []string
	if h.With != "" {
		parts = append(parts, h.With)
	}
	switch {
	case h.TLS == mailcore.HopTLS:
		tls := "TLS"
		if h.Version != "" {
			tls = h.Version
		}
		if h.Cipher != "" {
			tls += " " + h.Cipher
		}
		parts = append(parts, tls)
	case h.Inside:
		parts = append(parts, "inside one organisation")
	case h.TLS == mailcore.HopClear:
		parts = append(parts, "in the clear")
	default:
		parts = append(parts, "TLS not noted")
	}
	if h.Auth {
		parts = append(parts, "signed in")
	}
	how = strings.Join(parts, " · ")
	if !h.At.IsZero() {
		when = h.At.Local().Format("Mon 02 Jan 15:04:05")
		if !before.IsZero() {
			when += ", " + LaterWords(h.At.Sub(before))
		}
	}
	return how, when
}

// LaterWords is how long after the hop before, in words.
func LaterWords(d time.Duration) string {
	switch {
	case d < 0:
		return "before the hop before it (a clock is off)"
	case d < time.Second:
		return "at once"
	case d < time.Minute:
		return strconv.Itoa(int(d.Seconds())) + " s later"
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())) + " min later"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d.Hours())) + " h later"
	}
	return strconv.Itoa(int(d.Hours()/24)) + " days later"
}

// HopMark is the mark for a hop's arrow: the lock with TLS, a warning in
// the clear, the forward arrow otherwise.
func HopMark(h mailcore.RouteHop) Mark {
	switch {
	case h.TLS == mailcore.HopTLS:
		return MarkLock
	case h.TLS == mailcore.HopClear && !h.Inside:
		return MarkWarning
	}
	return MarkForward
}

// RouteHops are the window's drawing of the way it came, in lines: each
// stop, and under it the hop to the next, how and when.
func RouteHops(hops []mailcore.RouteHop, fetch *mailcore.ConnectionInfo) []Line {
	if len(hops) == 0 {
		return nil
	}
	nodes := Nodes(hops, fetch)
	edges := Edges(hops, fetch)
	var rows []Line
	for i, n := range nodes {
		text := n.Name
		if n.IP != "" {
			text += " (" + n.IP + ")"
		}
		if n.Note != "" {
			text += " — " + n.Note
		}
		mark := MarkMail
		if n.Person {
			mark = MarkInfo
		}
		rows = append(rows, line(mark, text))
		if i >= len(edges) {
			continue
		}
		e := edges[i]
		var before time.Time
		if i > 0 {
			before = hops[i-1].At
		}
		how, when := HopWords(e, before)
		if i == len(hops) && fetch != nil {
			when = FetchWhen(fetch)
		}
		text = "  ↓ " + how
		if when != "" {
			text += " — " + when
		}
		rows = append(rows, line(HopMark(e), text))
	}
	return rows
}

// RouteSummary is the route chip's tone and words: the hops across the
// internet, how many had TLS. ok is false with none to say.
func RouteSummary(hops []mailcore.RouteHop) (tone Tone, text string, ok bool) {
	var across, tls, clear int
	for _, h := range hops {
		if h.Inside {
			continue
		}
		across++
		switch h.TLS {
		case mailcore.HopTLS:
			tls++
		case mailcore.HopClear:
			clear++
		}
	}
	switch {
	case across == 0:
		return Neutral, "", false
	case clear > 0:
		return Warn, Pluralize(clear, "hop") + " in the clear", true
	case tls == across:
		return Good, "TLS on every hop", true
	}
	return Neutral, "TLS on " + strconv.Itoa(tls) + " of " + strconv.Itoa(across) + " hops", true
}

// RouteNotes are the Way it came section after its drawing: what can be
// believed of it ("No server wrote down how it took it" with no hops).
func RouteNotes(r mailcore.SecurityReport) []Line {
	if len(r.Route) == 0 {
		return []Line{line(MarkInfo, "No server wrote down how it took it")}
	}
	var rows []Line
	theirs := 0
	known := false
	for _, h := range r.Route {
		if h.Yours {
			known = true
		} else {
			theirs++
		}
	}
	switch {
	case known && theirs > 0:
		rows = append(rows, line(MarkInfo, "Your provider's servers wrote the last "+Pluralize(len(r.Route)-theirs, "hop")+
			"; the first "+Pluralize(theirs, "hop")+" came with the message, as the sender's servers — or anyone — wrote them"))
	case !known:
		rows = append(rows, line(MarkInfo, "Each server wrote its own hop at the top; only those your provider's servers wrote can be believed, and this message has no account to tell them by"))
	}
	for _, h := range r.Route {
		if h.TLS == mailcore.HopTLS && (strings.HasPrefix(h.Version, "TLS 1.0") || strings.HasPrefix(h.Version, "TLS 1.1") || strings.HasPrefix(h.Version, "SSL")) {
			rows = append(rows, line(MarkWarning, h.By+" took it over "+h.Version+", which is broken and retired"))
		}
	}
	if f := r.Fetched; f != nil && f.Mode == string(mailcore.TLSPlain) {
		rows = append(rows, line(MarkError, "comms-mail fetches this account's mail in the clear: anyone on the network can read it, and your password — Settings › Accounts"))
	}
	rows = append(rows, line(MarkInfo, "TLS hides a hop from the network, not from the servers: each one reads the message unless it is encrypted end to end"))
	return rows
}
