// Package mailwui is comms-mail-wui's HTTP side: it serves the page
// (mailwui/frontend, built from mailwui/web), passes the page's WebSocket on
// to comms-maild's (one port for the browser to reach, comms-maild's own
// staying on the loopback interface), and serves what a page must not take
// in as its own: a message's HTML and its attachments, each from its own
// address, under a policy of its own.
//
// It answers only to its own names (Config.Listen's and Config.Hosts): a
// page of another site whose name was pointed at this machine (DNS
// rebinding) is refused, 421 (httpserver.Hosts); and it passes on only its
// own page's WebSocket: one opened by a page of any other origin is
// refused, 403 (httpserver.Origins). The page's Origin goes on to
// comms-maild, which checks it again against the origins it was given
// (--wui); each browser's address goes in Forwarded.
//
// Sign-in (httpserver.Launch, goframework R112) is off by default (the
// owner, 2026-11-14; goframework R216): every request goes on, and any
// user account on the machine reaches the page; Hosts and Origins stay on,
// keeping out other sites' pages either way. With Config.SignIn every
// request needs a session: the person opens a link carrying a launch
// token, good once, for ten minutes, which the browser exchanges for a
// session cookie (HttpOnly, SameSite=Strict, named after the port), ended
// by Idle and Lifetime; POST /logout ends it too (kept, unlinked: the page
// has no Sign out since 2026-11-14, the owner). GET /sign-in tells the
// page which ({"on": bool}), so that it notices a session's end only with
// sign-in. The page's
// WebSocket goes on to comms-maild with the token comms-maild admits
// WebSocket clients by (Config.Token), never the session cookie or the
// browser's Authorization: the page holds no token.
//
// The page's policy is strict (Policy): its own scripts and styles only,
// nothing inline, frames of its own origin only. A message's HTML is never
// part of the page: it is shown in a sandboxed frame (no scripts, no
// forms, an origin of its own) whose document this server makes
// (/mail/html), under a policy of its own that loads nothing from the
// network (HTMLPolicy): images only as data: addresses, the message's own
// (cid:) put in, remote ones only when the person asks, and then fetched
// by comms-maild (public addresses only, bounded), never by the browser,
// as the window does.
//
// It starts comms-maild when it is not running (Config.Ensure), and GET
// /daemon tells the page how that went.
package mailwui

import (
	"context"
	"encoding/base64"
	"fmt"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strings"

	"github.com/codemodify/comms-mail/mailcore"
	"goframework.io/graphics-fonts/webfonts"
	httpserver "goframework.io/networking-http-server"
)

// Config is what the server needs.
type Config struct {
	// Daemon is comms-maild's WebSocket: "ws://127.0.0.1:47784/clients".
	Daemon string
	// Page is the page's files (frontend.Files).
	Page fs.FS
	// Log hears what goes wrong.
	Log func(format string, v ...any)
	// Listen is where the server is reached, "127.0.0.1:47785": on the
	// loopback interface, its names are localhost, 127.0.0.1 and [::1] at
	// that port.
	Listen string
	// Hosts are more names it answers to, for a server reached through a
	// proxy or by another name.
	Hosts []string
	// Key signs the launch links (32 bytes or more), so that another
	// program holding it (comms-mail-wui link) makes them too; empty: a
	// key of the server's own.
	Key []byte
	// Token is the token comms-maild admits WebSocket clients by
	// (comms-maild.token), read at each connection passed on; nil: none.
	Token func() (string, error)
	// Mail is comms-maild's API for what this server serves itself (a
	// message's HTML, its attachments): the user's own connection, through
	// comms-maild's socket. nil: those answer 503.
	Mail func() (*mailcore.Client, error)
	// Ensure, when given, makes sure comms-maild runs, starting it when it
	// does not (goframework R115): when the server is made, and again when
	// the page asks after a failure.
	Ensure func(ctx context.Context, starting func()) error
	// SignIn turns the launch link's sign-in on: off by default, every
	// request goes on without a session (Hosts and Origins still checked).
	SignIn bool
}

// Server is the web UI's handler.
type Server struct {
	handler http.Handler
	launch  *httpserver.Launch
	daemon  *daemon
}

// ServeHTTP serves a request.
func (thisRef *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	thisRef.handler.ServeHTTP(w, r)
}

// Link returns the page's address base ("http://127.0.0.1:47785/") with a
// new launch token, good once, for ten minutes; base itself with sign-in
// off.
func (thisRef *Server) Link(base string) (string, error) { return thisRef.launch.Link(base) }

// CookiePrefix begins the session cookie's name; the port follows.
const CookiePrefix = "comms-mail-wui-"

// Policy is the page's: its own scripts, styles, images and connection (its
// WebSocket: CSP Level 3's 'self' takes ws: at its own host and port), the
// message frames of its own origin, nothing inline, nothing framing it.
const Policy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data: blob:; " +
	"connect-src 'self'; frame-src 'self'; font-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// HTMLPolicy is a message's HTML's, in its frame: nothing from the
// network, no scripts (sandbox, without allow-scripts), no forms, an
// origin of its own (no allow-same-origin), links opened in a new tab and
// out of the sandbox; its own inline styles and data: images only; framed
// by the page alone.
const HTMLPolicy = "default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src data:; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'self'; " +
	"sandbox allow-popups allow-popups-to-escape-sandbox"

// New returns the server. A name in Hosts that is not a Host value
// (host[:port]) is an error, and so is a server with no names: one
// listening off the loopback interface with no Hosts.
func New(config Config) (server *Server, err error) {
	target, err := url.Parse(config.Daemon)
	if err != nil || (target.Scheme != "ws" && target.Scheme != "wss") {
		return nil, fmt.Errorf("comms-maild's address %q is not a ws:// or wss:// URL", config.Daemon)
	}
	if _, err := fs.Stat(config.Page, "index.html"); err != nil {
		return nil, err
	}
	page, err := httpserver.Page(config.Page, httpserver.PageSettings{})
	if err != nil {
		return nil, err
	}
	defer func() { // Hosts and OriginsOf panic on a name that is not a Host value
		if problem := recover(); problem != nil {
			server, err = nil, fmt.Errorf("the server's names (listen %q, hosts %q): %v", config.Listen, config.Hosts, problem)
		}
	}()
	names := append(httpserver.LoopbackNames(config.Listen), config.Hosts...)
	if len(names) == 0 {
		return nil, fmt.Errorf("the server's address %q is not on the loopback interface: give the names it is reached by in --hosts", config.Listen)
	}
	if config.Token == nil {
		config.Token = func() (string, error) { return "", nil }
	}
	if config.Log == nil {
		config.Log = func(string, ...any) {}
	}
	_, port, _ := net.SplitHostPort(config.Listen)
	launch, err := httpserver.NewLaunch(httpserver.LaunchSettings{Off: !config.SignIn, Cookie: CookiePrefix + port, Key: config.Key})
	if err != nil {
		return nil, err
	}
	origins := httpserver.Origins(httpserver.OriginsOf(config.Listen, config.Hosts...)...)
	mux := httpserver.NewMux(httpserver.Hosts(names...), httpserver.SecurityHeaders(Policy), httpserver.Recover(nil), launch.Require)
	mux.Handle("GET /", page)
	// the page's typefaces, GoFramework UI and Code (goframework's
	// graphics-fonts/webfonts): each face's WOFF2 under /fonts/, and
	// /fonts/fonts.css, their @font-face rules, which the page links
	faces := webfonts.Default()
	mux.Handle("GET /fonts/", http.StripPrefix("/fonts/", webfonts.Handler(faces)))
	mux.Handle("GET /fonts/fonts.css", webfonts.Stylesheet("/fonts/", faces))
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write([]byte(favicon))
	})
	mux.Handle("GET /clients", origins(proxy(target, config.Token, config.Log)))
	mux.HandleFunc("GET /sign-in", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprintf(w, "{\"on\":%t,\"version\":%q}\n", !launch.Off(), mailcore.Version)
	})
	mux.Handle("POST /logout", origins(launch.Logout()))
	mail := &mailFiles{connect: config.Mail, log: config.Log}
	mux.HandleFunc("GET /mail/html", mail.html)
	mux.HandleFunc("GET /mail/part", mail.part)
	mail.routes(mux, origins)
	state := &daemon{ensure: config.Ensure}
	mux.Handle("GET /daemon", state)
	if config.Ensure != nil {
		state.attempt()
	}
	return &Server{handler: mux, launch: launch, daemon: state}, nil
}

// proxy passes the page's WebSocket on to comms-maild with the page's
// Origin as the browser sent it, so that comms-maild's own check refuses
// what Origins let through by mistake; with the browser's address in
// Forwarded; and with comms-maild's token in Authorization, in place of
// anything the browser sent there or in a token subprotocol.
func proxy(target *url.URL, token func() (string, error), log func(string, ...any)) http.Handler {
	upstream := *target
	upstream.Scheme = map[string]string{"ws": "http", "wss": "https"}[target.Scheme]
	forward := httpserver.Forward(httpserver.Proxies{})
	return &httputil.ReverseProxy{
		Rewrite: func(request *httputil.ProxyRequest) {
			request.Out.URL.Scheme, request.Out.URL.Host, request.Out.URL.Path = upstream.Scheme, upstream.Host, upstream.Path
			request.Out.URL.RawPath = ""
			request.Out.URL.RawQuery = ""
			request.Out.Host = upstream.Host
			forward(request.Out, request.In)
			request.Out.Header.Del("Cookie")
			request.Out.Header.Del("Authorization")
			withoutTokens(request.Out.Header)
			if token, err := token(); err != nil {
				log("comms-maild's token: %v", err)
			} else if token != "" {
				request.Out.Header.Set("Authorization", "Bearer "+token)
			}
		},
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			log("passing a page's connection on to comms-maild: %v", err)
			http.Error(w, "comms-maild cannot be reached", http.StatusBadGateway)
		},
	}
}

// tokenSubprotocol begins a token subprotocol (app-spec's
// websocket.TokenSubprotocol), named here so that the web UI does not link
// the protocol's WebSocket transport for one constant.
const tokenSubprotocol = "bearer."

// withoutTokens takes token subprotocols out of a handshake's
// Sec-WebSocket-Protocol: a page's own guess at comms-maild's token never
// reaches comms-maild.
func withoutTokens(header http.Header) {
	var kept []string
	for _, value := range header.Values("Sec-WebSocket-Protocol") {
		for _, item := range strings.Split(value, ",") {
			if item = strings.TrimSpace(item); item != "" && !strings.HasPrefix(item, tokenSubprotocol) {
				kept = append(kept, item)
			}
		}
	}
	header.Del("Sec-WebSocket-Protocol")
	if len(kept) > 0 {
		header.Set("Sec-WebSocket-Protocol", strings.Join(kept, ", "))
	}
}

// mailFiles serves a message's HTML and attachments, read from comms-maild.
type mailFiles struct {
	connect func() (*mailcore.Client, error)
	log     func(string, ...any)
}

func (thisRef *mailFiles) client(w http.ResponseWriter) (*mailcore.Client, bool) {
	if thisRef.connect == nil {
		http.Error(w, "comms-maild is not reached from here", http.StatusServiceUnavailable)
		return nil, false
	}
	cli, err := thisRef.connect()
	if err != nil {
		thisRef.log("comms-maild: %v", err)
		http.Error(w, "comms-maild cannot be reached", http.StatusBadGateway)
		return nil, false
	}
	return cli, true
}

// html is a message's HTML as a document of its own, for the page's
// sandboxed frame: ?id= the message, &remote=1 with its remote images
// (fetched by comms-maild).
func (thisRef *mailFiles) html(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", HTMLPolicy)
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	cli, ok := thisRef.client(w)
	if !ok {
		return
	}
	id := mailcore.MessageID(r.URL.Query().Get("id"))
	m, found, err := cli.GetMessage(id)
	if err != nil || !found {
		http.Error(w, "no such message", http.StatusNotFound)
		return
	}
	body := m.HTML
	if strings.TrimSpace(body) == "" {
		body = "<pre>" + htmlEscape(m.Body) + "</pre>"
	} else {
		body = mailcore.SanitizeHTMLKeepingStyles(body)
	}
	images := map[string]string{}
	if strings.Contains(body, "cid:") {
		if inline, err := cli.InlineImages(id); err == nil {
			for _, image := range inline {
				images["cid:"+image.CID] = dataURL(image.MIME, image.Data)
			}
		}
	}
	if r.URL.Query().Get("remote") == "1" {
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
	fmt.Fprintf(w, "<!doctype html><html><head><meta charset=utf-8><base target=_blank>"+
		"<meta name=referrer content=no-referrer><style>body{font:15px/1.45 system-ui,sans-serif;margin:12px;overflow-wrap:anywhere}img{max-width:100%%;height:auto}</style>"+
		"</head><body>%s</body></html>", body)
}

// part is an attachment, saved by the browser (never shown in the page):
// ?id= the message, &part= its part.
func (thisRef *mailFiles) part(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "no-store")
	cli, ok := thisRef.client(w)
	if !ok {
		return
	}
	query := r.URL.Query()
	p, err := cli.GetPart(mailcore.MessageID(query.Get("id")), query.Get("part"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	name := mailcore.AttachFileName(p.Filename)
	if p.Filename == "" {
		name = "part-" + p.ID
	}
	// what the person saves, never a page shown here
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Write(p.Data)
}

func dataURL(mimeType string, data []byte) string {
	if !strings.HasPrefix(mimeType, "image/") || strings.Contains(mimeType, "svg") {
		mimeType = "application/octet-stream" // an SVG could carry script; the frame's policy refuses it either way
	}
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// imageSource finds the images' addresses in sanitized HTML.
var imageSource = regexp.MustCompile(`(?i)(<img\b[^>]*?\bsrc\s*=\s*)("([^"]*)"|'([^']*)')`)

// remoteImages are the http(s) addresses of html's images.
func remoteImages(html string) []string {
	var out []string
	seen := map[string]bool{}
	for _, match := range imageSource.FindAllStringSubmatch(html, -1) {
		src := match[3] + match[4]
		low := strings.ToLower(src)
		if (strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "http://")) && !seen[src] {
			seen[src] = true
			out = append(out, src)
		}
	}
	if len(out) > 100 {
		out = out[:100]
	}
	return out
}

// withImages puts images (an address's data: URL) in html's img tags.
func withImages(html string, images map[string]string) string {
	if len(images) == 0 {
		return html
	}
	return imageSource.ReplaceAllStringFunc(html, func(tag string) string {
		match := imageSource.FindStringSubmatch(tag)
		src := match[3] + match[4]
		data, ok := images[src]
		if !ok {
			data, ok = images[strings.TrimSuffix(strings.TrimPrefix(src, "cid:<"), ">")]
		}
		if !ok {
			return tag
		}
		return match[1] + `"` + data + `"`
	})
}

func htmlEscape(text string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(text)
}

// favicon is an envelope, in the GUI's icon colour.
const favicon = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect x="3" y="7" width="26" height="18" rx="3" fill="#2f6fd0"/><path d="M4 9l12 9 12-9" fill="none" stroke="#fff" stroke-width="2"/></svg>`
