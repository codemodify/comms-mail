package mailwui

import (
	"bytes"
	"encoding/json"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/codemodify/comms-mail/internal/educate"
	"github.com/codemodify/comms-mail/internal/mailprint"
	"github.com/codemodify/comms-mail/internal/mailwords"
	"github.com/codemodify/comms-mail/internal/secwords"
	"github.com/codemodify/comms-mail/mailcore"
)

// What the window draws from Go and the page cannot compute in its own
// script without saying it in other words: the Security tab and its chips
// (internal/secwords), an invitation's card (internal/mailwords), Filters'
// lines and the rule editor's Save (internal/mailwords), the Markdown tab,
// the message as sent (Open HTML), Print (internal/mailprint's PDF) and
// Save As (the .eml). Each is the user's own, read from comms-maild with
// this server's connection, behind the same Hosts, sign-in and policy as
// /mail/html; the one that changes something (POST /mail/rule) wants the
// page's Origin too. Nothing is cached: every answer is no-store.

// OpenPolicy is the message as sent, opened in a tab of its own (Open
// HTML): HTMLPolicy's, but framed by nobody.
const OpenPolicy = "default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src data:; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'; " +
	"sandbox allow-popups allow-popups-to-escape-sandbox"

func (thisRef *mailFiles) routes(mux interface {
	HandleFunc(string, func(http.ResponseWriter, *http.Request))
	Handle(string, http.Handler)
}, origins func(http.Handler) http.Handler) {
	mux.HandleFunc("GET /mail/security", thisRef.security)
	mux.HandleFunc("GET /mail/markdown", thisRef.markdown)
	mux.HandleFunc("GET /mail/open", thisRef.open)
	mux.HandleFunc("GET /mail/print", thisRef.print)
	mux.HandleFunc("GET /mail/eml", thisRef.eml)
	mux.HandleFunc("GET /mail/invite", thisRef.invite)
	mux.HandleFunc("GET /mail/rules", thisRef.rules)
	mux.HandleFunc("GET /mail/educate", educatePage)
	mux.Handle("POST /mail/rule", origins(http.HandlerFunc(thisRef.putRule)))
}

func writeJSON(w http.ResponseWriter, v any) { writeJSONStatus(w, http.StatusOK, v) }

func writeJSONStatus(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// message reads ?id='s message, or answers 404.
func (thisRef *mailFiles) message(w http.ResponseWriter, r *http.Request) (*mailcore.Client, mailcore.Message, bool) {
	cli, ok := thisRef.client(w)
	if !ok {
		return nil, mailcore.Message{}, false
	}
	m, found, err := cli.GetMessage(mailcore.MessageID(r.URL.Query().Get("id")))
	if err != nil || !found {
		http.Error(w, "no such message", http.StatusNotFound)
		return nil, mailcore.Message{}, false
	}
	return cli, m, true
}

// security is the reader's say on a message's security, as the window's
// reader puts it together: the chips, the Security tab's sections, the
// sender's notes under From, and for a signed or encrypted message what
// secretvault (or comms-mail's own keys) said, with the decrypted text
// when it was opened (held in the page only while it shows). The report's
// sender's domain is in it when it was looked up within the hour
// (CheckDomain, over the page's connection).
func (thisRef *mailFiles) security(w http.ResponseWriter, r *http.Request) {
	cli, m, ok := thisRef.message(w, r)
	if !ok {
		return
	}
	type answer struct {
		Chips      []secwords.Chip    `json:"chips"`
		Sections   []secwords.Section `json:"sections"`
		Notes      []secwords.Line    `json:"notes"`
		Subject    string             `json:"subject,omitempty"`
		Body       string             `json:"body,omitempty"`
		Opened     bool               `json:"opened,omitempty"`
		Encrypted  bool               `json:"encrypted,omitempty"`
		Locked     bool               `json:"locked,omitempty"`
		KeysLocked string             `json:"keysLocked,omitempty"`
		Domain     string             `json:"domain,omitempty"`
		LookUp     string             `json:"lookUp,omitempty"`
		Remote     int                `json:"remote"`
		Confirmed  bool               `json:"confirmed"`
		Sender     string             `json:"sender,omitempty"`
		Allowed    bool               `json:"allowed"`
	}
	var out answer
	var report *mailcore.SecurityReport
	if rep, err := cli.SecurityReport(m.ID); err == nil {
		report = &rep
		out.Notes = secwords.SenderNotes(rep.Sender)
	}
	var sec *mailcore.MessageSecurity
	secErr := ""
	if m.Signed || m.Encrypted || m.Autocrypt {
		s, err := cli.MessageSecurity(m.ID, m.Encrypted)
		if err != nil {
			secErr = err.Error()
			sec = &mailcore.MessageSecurity{Signed: "none", Encrypted: "none"}
		} else {
			sec = &s
			out.Subject = s.Subject
			out.Locked, out.KeysLocked = s.Locked, s.KeysLocked
			if s.Content != nil {
				out.Body, out.Opened = mailcore.DisplayBody(*s.Content), true
			}
		}
		out.Encrypted = m.Encrypted
	}
	out.Chips = secwords.Chips(m, report, sec)
	out.Sections = secwords.Tab(m, report, sec, secErr)
	if dom := secwords.FromDomain(m); dom != "" && report != nil {
		out.Domain = dom
		out.LookUp = secwords.LookUpWords(dom, report.Domain, false)
	}
	md := markdownOf(m, sec)
	out.Remote = len(remoteImages(md))
	out.Sender = strings.ToLower(mailcore.ExtractAddr(m.From))
	out.Confirmed = m.Auth == mailcore.AuthPass
	if senders, err := cli.RemoteImageSenders(); err == nil {
		for _, s := range senders {
			if strings.EqualFold(s, out.Sender) {
				out.Allowed = true
			}
		}
	}
	writeJSON(w, out)
}

// markdownOf is the Markdown tab's HTML for m: what was decrypted, when it
// was.
func markdownOf(m mailcore.Message, sec *mailcore.MessageSecurity) string {
	if sec != nil && sec.Content != nil {
		m = *sec.Content
	}
	return mailcore.SanitizeHTMLKeepingStyles(mailcore.MarkdownToHTML(mailcore.BodyMarkdown(m)))
}

// markdown is the Markdown tab: the message rendered, in a sandboxed frame
// under HTMLPolicy, its own images in it, its remote images only with
// &remote=1, fetched by comms-maild.
func (thisRef *mailFiles) markdown(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", HTMLPolicy)
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	cli, m, ok := thisRef.message(w, r)
	if !ok {
		return
	}
	var sec *mailcore.MessageSecurity
	if m.Encrypted && r.URL.Query().Get("decrypt") == "1" {
		if s, err := cli.MessageSecurity(m.ID, true); err == nil {
			sec = &s
		}
	}
	body := markdownOf(m, sec)
	if strings.TrimSpace(body) == "" {
		body = "<p><em>This message has no text.</em></p>"
	}
	thisRef.document(w, cli, m.ID, body, r.URL.Query().Get("remote") == "1")
}

// document writes body as a document of its own, its cid: images and (with
// remote) its remote ones put in as data: addresses.
func (thisRef *mailFiles) document(w http.ResponseWriter, cli *mailcore.Client, id mailcore.MessageID, body string, remote bool) {
	images := map[string]string{}
	if strings.Contains(body, "cid:") {
		if inline, err := cli.InlineImages(id); err == nil {
			for _, image := range inline {
				images["cid:"+image.CID] = dataURL(image.MIME, image.Data)
			}
		}
	}
	if remote {
		if fetched, err := cli.FetchImages(remoteImages(body)); err == nil {
			for _, image := range fetched {
				if image.Error == "" && len(image.Data) > 0 {
					images[image.URL] = dataURL(image.MIME, image.Data)
				}
			}
		}
	}
	body = withImages(body, images)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte("<!doctype html><html><head><meta charset=utf-8><base target=_blank>" +
		"<meta name=referrer content=no-referrer><style>body{font:15px/1.45 system-ui,sans-serif;margin:12px;overflow-wrap:anywhere}img{max-width:100%;height:auto}</style>" +
		"</head><body>" + body + "</body></html>"))
}

// open is Open HTML: the message as it was sent, in a tab of its own, its
// scripts blocked (OpenPolicy's sandbox) and its remote images fetched by
// comms-maild, never by the browser.
func (thisRef *mailFiles) open(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", OpenPolicy)
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	cli, m, ok := thisRef.message(w, r)
	if !ok {
		return
	}
	html := m.HTML
	if raw, err := cli.Raw(m.ID); err == nil {
		if original, ok := mailcore.OriginalHTML(raw); ok {
			html = original
		}
	}
	if strings.TrimSpace(html) == "" {
		http.Error(w, "this message has no HTML", http.StatusNotFound)
		return
	}
	thisRef.document(w, cli, m.ID, mailcore.SanitizeHTMLKeepingStyles(html), true)
}

// print is Print: the message laid out as the window prints it, as a PDF
// the browser shows, to print.
func (thisRef *mailFiles) print(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	_, m, ok := thisRef.message(w, r)
	if !ok {
		return
	}
	var b bytes.Buffer
	if err := mailprint.WritePDF(&b, m); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	name := strings.TrimSuffix(mailprint.EMLFileName(m), ".eml") + ".pdf"
	// a PDF this server made, shown by the browser's PDF viewer, which a
	// sandbox or an object-src would stop: framed by nobody
	w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": name}))
	_, _ = w.Write(b.Bytes())
}

// eml is Save As: the message exactly as stored, to save.
func (thisRef *mailFiles) eml(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "no-store")
	cli, m, ok := thisRef.message(w, r)
	if !ok {
		return
	}
	raw, err := cli.Raw(m.ID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": mailprint.EMLFileName(m)}))
	_, _ = w.Write(raw)
}

// invite is the invitation card's words: ?id= the message; with
// &answered=PS (and &nosend=1) the line once that answer went, with
// &sending=PS the line while it goes.
func (thisRef *mailFiles) invite(w http.ResponseWriter, r *http.Request) {
	cli, ok := thisRef.client(w)
	if !ok {
		return
	}
	q := r.URL.Query()
	inv, err := cli.Invite(mailcore.MessageID(q.Get("id")))
	if err != nil || inv == nil {
		writeJSON(w, map[string]any{"has": false})
		return
	}
	noSend := q.Get("nosend") == "1"
	out := map[string]any{
		"has": true, "heading": mailwords.Heading(*inv), "summary": mailwords.Summary(*inv),
		"when": mailwords.When(*inv, time.Local), "who": mailwords.Who(*inv), "state": mailwords.State(*inv, time.Now()),
		"note": inv.Note, "canOpen": mailwords.CanOpenInCalendar(*inv), "needsReply": inv.NeedsReply(),
		"counter": inv.Method == "COUNTER" && inv.Answer != "DECLINECOUNTER", "answer": inv.Answer,
		"you": inv.You, "partId": inv.PartID, "messageId": inv.MessageID,
	}
	if ps := q.Get("answered"); ps != "" {
		out["answered"] = mailwords.Answered(ps, noSend, *inv)
	}
	if ps := q.Get("sending"); ps != "" {
		out["sending"] = mailwords.Sending(ps, noSend, *inv)
	}
	writeJSON(w, out)
}

type ruleTarget struct {
	ID    mailcore.FolderID `json:"id"`
	Label string            `json:"label"`
}

type ruleRow struct {
	Rule     mailcore.FilterRule  `json:"rule"`
	Summary  string               `json:"summary"`
	Editable bool                 `json:"editable"`
	Tests    []mailwords.RuleTest `json:"tests"`
	Acts     []mailwords.RuleDo   `json:"acts"`
	Inbox    bool                 `json:"inbox"`
	Stop     bool                 `json:"stop"`
}

// moveTargets is every folder a rule can move mail to, as the window's
// editor lists them.
func moveTargets(cli *mailcore.Client) []ruleTarget {
	var out []ruleTarget
	accts, _ := cli.Accounts()
	for _, a := range accts {
		fs, _ := cli.ListFolders(a.ID)
		for _, f := range fs {
			if f.Virtual || f.NoSelect {
				continue
			}
			out = append(out, ruleTarget{f.ID, a.Address + " · " + f.Name})
		}
	}
	return out
}

// rules is Settings › Filters: each rule in a line (the window's words),
// whether the editor shows it whole, and what the editor offers.
func (thisRef *mailFiles) rules(w http.ResponseWriter, _ *http.Request) {
	cli, ok := thisRef.client(w)
	if !ok {
		return
	}
	rules, err := cli.Rules()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	targets := moveTargets(cli)
	names := map[mailcore.FolderID]string{}
	for _, t := range targets {
		names[t.ID] = t.Label
	}
	folderName := func(id mailcore.FolderID) string {
		if n := names[id]; n != "" {
			return n
		}
		return string(id)
	}
	rows := []ruleRow{}
	for _, r := range rules {
		tests, inbox := mailwords.RuleTests(r)
		acts, stop := mailwords.RuleDos(r)
		rows = append(rows, ruleRow{r, mailwords.RuleSummary(r, folderName), mailwords.EditableRule(r), tests, acts, inbox, stop})
	}
	var tags []string
	if all, err := cli.Tags(); err == nil {
		for _, t := range all {
			if !mailcore.IsSystemTag(t.Name) {
				tags = append(tags, t.Name)
			}
		}
	}
	writeJSON(w, map[string]any{"rules": rows, "fields": mailwords.EditorFields, "ops": mailwords.RuleOps,
		"actions": mailwords.EditorActions, "folders": targets, "tags": tags})
}

// putRule is the rule editor's Save: the rule built as the window builds
// it (mailwords.BuildRule), kept by comms-maild; a 400 says what is
// missing, in the window's words.
func (thisRef *mailFiles) putRule(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Base      mailcore.FilterRule  `json:"base"`
		Name      string               `json:"name"`
		Any       bool                 `json:"any"`
		InboxOnly bool                 `json:"inboxOnly"`
		Stop      bool                 `json:"stop"`
		On        bool                 `json:"on"`
		Tests     []mailwords.RuleTest `json:"tests"`
		Acts      []mailwords.RuleDo   `json:"acts"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		http.Error(w, "the rule could not be read", http.StatusBadRequest)
		return
	}
	rule, err := mailwords.BuildRule(in.Base, in.Name, in.Any, in.InboxOnly, in.Stop, in.On, in.Tests, in.Acts)
	if err != nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	cli, ok := thisRef.client(w)
	if !ok {
		return
	}
	kept, err := cli.PutRule(rule)
	if err != nil {
		writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, kept)
}

// educatePage is Settings › Security › Educate in words, as the window's
// picture says them (internal/educate): the lesson the ticks make (?signed=1
// &encrypted=1&tls=1&mx=1&spf=1&dkim=1&dmarc=1&mtasts=1&dane=1; none given:
// the first lesson), what goes wrong, the eight steps with their standards
// (each group's alternatives joined by " or ") and points, and the ports.
func educatePage(w http.ResponseWriter, r *http.Request) {
	l := educate.FirstLesson
	q := r.URL.Query()
	if len(q) > 0 {
		on := func(name string) bool { return q.Get(name) == "1" }
		l = educate.Lesson{Signed: on("signed"), Encrypted: on("encrypted"), TLS: on("tls"), MX: on("mx"), SPF: on("spf"),
			DKIM: on("dkim"), DMARC: on("dmarc"), MTASTS: on("mtasts"), DANE: on("dane")}
	}
	type step struct {
		Title  string          `json:"title"`
		Tags   []string        `json:"tags"`
		Points []educate.Point `json:"points"`
	}
	steps := []step{}
	for _, st := range educate.Steps(l) {
		var tags []string
		for _, g := range st.Tags {
			tags = append(tags, strings.Join(g, " or "))
		}
		steps = append(steps, step{st.Title, tags, st.Points})
	}
	problems := educate.Problems(l)
	if problems == nil {
		problems = []educate.Problem{}
	}
	writeJSON(w, map[string]any{
		"lesson": map[string]bool{"signed": l.Signed, "encrypted": l.Encrypted, "tls": l.TLS, "mx": l.MX, "spf": l.SPF,
			"dkim": l.DKIM, "dmarc": l.DMARC, "mtasts": l.MTASTS, "dane": l.DANE},
		"problems": problems, "steps": steps, "ports": educate.Ports,
		"none": []string{"Nothing on the way reads or changes it", "Look-alikes still get through: step 8 says what catches them"},
	})
}
