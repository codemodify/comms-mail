// Command comms-mail-wui is comms-mail's web UI: it serves the page, which
// shows the mail comms-maild owns in a browser (the same the window and the
// terminal show), on the loopback interface by default, and passes the
// page's connection on to comms-maild's WebSocket. It never connects to a
// mail server itself, and holds no state.
//
//	comms-mail-wui         # prints the page's address on a terminal; starts comms-maild when it is not running
//	comms-mail-wui link    # prints the page's address (a new link with sign-in on)
//	comms-mail-wui open    # opens it in the default browser
//
// Sign-in is off by default (the owner, 2026-11-14): the page is at
// http://127.0.0.1:47785/ for every user account on the machine, while
// the Hosts and Origins checks keep other sites' pages out. With
// "signIn": true in comms-mail-wui.json in comms-mail's config folder
// (COMMS_MAIL_WUI_SIGNIN=true), or --sign-in, the page is for the person
// given its link: a launch link, good once, for ten minutes, which the
// browser exchanges for a session (goframework.io/networking-http-server's
// Launch, goframework R112), ended after 12 hours unused or 7 days at most
// (the page has no Sign out, the owner 2026-11-14); link and open give
// a new one (give them --sign-in too when the server was given it). The
// links are signed with the key in comms-mail-wui.key beside comms-maild's
// socket, which only the user may read; the page reaches comms-maild with
// the token in comms-maild.token beside it, which this server presents and
// the page never sees. A message's HTML and its attachments this server
// reads from comms-maild through its socket, as the user's own program.
//
// It runs as a user service too (goframework.io's app-as-service).
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/codemodify/comms-mail/mailcore"
	"github.com/codemodify/comms-mail/mailwui"
	"github.com/codemodify/comms-mail/mailwui/frontend"
	app "goframework.io/app-as-service"
	"goframework.io/app-spec/protocol/transport"
	"goframework.io/cliflags"
	config "goframework.io/config-json"
	source "goframework.io/config-source-file"
	logconfig "goframework.io/logging-config"
	httpserver "goframework.io/networking-http-server"
	open "goframework.io/system-open"
	disk "goframework.io/vfs-source-disk"
)

// Name names the program.
const Name = "comms-mail-wui"

// KeyName is the file holding the key the launch links are signed with,
// beside comms-maild's socket (mailcore.RuntimeFile).
const KeyName = "comms-mail-wui.key"

// Flags are the web UI's command line.
type Flags struct {
	Listen  string `flagName:"listen" flagDescription:"Where the page is served (default: 127.0.0.1:47785); give comms-maild the same with --wui"`
	Daemon  string `flagName:"daemon" flagDescription:"comms-maild's WebSocket (default: ws://127.0.0.1:47784/clients)"`
	Hosts   string `flagName:"hosts" flagDescription:"More names the page is reached by, comma-separated (mail.lan:47785); any other is refused; give comms-maild the same with --wui-hosts"`
	Socket  string `flagName:"socket" flagDescription:"comms-maild's socket, beside which its token and the links' key are (default: comms-maild.sock in $XDG_RUNTIME_DIR/comms-mail)"`
	Token   string `flagName:"token" flagDescription:"The token comms-maild admits this server by, for a comms-maild whose token file is not beside the socket (default: that file's)"`
	Verbose bool   `flagName:"verbose" flagShortName:"v" flagDescription:"Log every problem passing a page's connection on"`
	SignIn  bool   `flagName:"sign-in" flagDescription:"Turn on the launch link's sign-in: off by default, any user account on this machine reaches the page (\"signIn\": true in comms-mail-wui.json turns it on too)"`
}

// FileConfig is comms-mail-wui.json, in comms-mail's config folder
// (mailcore.ConfigDir); the environment's COMMS_MAIL_WUI_* override it.
type FileConfig struct {
	// SignIn turns on the launch link's sign-in (--sign-in does too): off
	// by default, any user account on this machine reaches the page, and
	// through it the mail; on, only the person given a link, who can sign
	// out. Turn it on where the machine's other accounts are not trusted.
	SignIn bool `json:"signIn,omitempty"`
}

// loadFileConfig reads FileConfig from folder (none there: the defaults).
func loadFileConfig(folder string) (FileConfig, error) {
	var settings FileConfig
	_, err := config.Load(&settings,
		source.Open(filepath.Join(folder, Name+".json")),
		source.Environment("COMMS_MAIL_WUI"),
	)
	return settings, err
}

func main() {
	err := cliflags.Execute(func() (*cliflags.Command, error) {
		root := &cliflags.Command{Name: Name, Version: mailcore.Version,
			Description: "The comms-mail web UI: the page, and its connection to comms-maild",
			Examples:    []string{Name, Name + " link", Name + " open", Name + " --listen 127.0.0.1:47785"},
			Flags:       &Flags{}, Handler: serve}
		if err := root.AddCommand(
			&cliflags.Command{Name: "link", Description: "Print a new link to the page, good once, for ten minutes", Handler: giveLink(false)},
			&cliflags.Command{Name: "open", Description: "Open a new link to the page in the default browser", Handler: giveLink(true)},
		); err != nil {
			return nil, err
		}
		return root, nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, Name+":", err)
		os.Exit(1)
	}
}

// settings are the flags with their defaults filled in.
type settings struct {
	Flags
	hosts []string
}

// withFile turns sign-in on when the config file (or the environment)
// does.
func (thisRef settings) withFile() (settings, error) {
	file, err := loadFileConfig(mailcore.ConfigDir())
	if err != nil {
		return thisRef, err
	}
	thisRef.SignIn = thisRef.SignIn || file.SignIn
	return thisRef, nil
}

func settingsOf(invocation *cliflags.Invocation) settings {
	flags, ok := invocation.Globals.(*Flags)
	if !ok || flags == nil {
		if flags, ok = invocation.Flags.(*Flags); !ok || flags == nil {
			flags = &Flags{}
		}
	}
	out := settings{Flags: *flags}
	if out.Listen == "" {
		out.Listen = mailcore.DefaultWUI
	}
	if out.Daemon == "" {
		out.Daemon = mailcore.DefaultWebSocket
	}
	if out.Socket == "" {
		out.Socket = mailcore.DefaultSocket()
	}
	for _, host := range strings.Split(out.Hosts, ",") {
		if host = strings.TrimSpace(host); host != "" {
			out.hosts = append(out.hosts, host)
		}
	}
	return out
}

// token is how the server reads comms-maild's token: the file's, at each
// connection passed on (comms-maild may make it after this started), or
// the one given.
func (thisRef settings) token() func() (string, error) {
	if thisRef.Token != "" {
		given := thisRef.Token
		return func() (string, error) { return given, nil }
	}
	file := mailcore.RuntimeFile(thisRef.Socket, mailcore.TokenName)
	return func() (string, error) { return transport.TokenFile(file) }
}

// daemonClient is this server's own connection to comms-maild, through its
// socket, made at the first need and kept (it is made again by itself
// whenever comms-maild comes back).
type daemonClient struct {
	socket string
	mu     sync.Mutex
	cli    *mailcore.Client
}

func (thisRef *daemonClient) get() (*mailcore.Client, error) {
	thisRef.mu.Lock()
	defer thisRef.mu.Unlock()
	if thisRef.cli != nil {
		return thisRef.cli, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cli, err := mailcore.Connect(ctx, mailcore.ClientOptions{Address: thisRef.socket, Name: "wui"})
	if err != nil {
		return nil, err
	}
	thisRef.cli = cli
	return cli, nil
}

func serve(invocation *cliflags.Invocation) error {
	given, err := settingsOf(invocation).withFile()
	if err != nil {
		return err
	}
	var (
		listener net.Listener
		web      *httpserver.Server
	)
	daemon := &daemonClient{socket: given.Socket}
	app.Run(app.App[struct{}]{
		Name:    Name,
		Version: mailcore.Version,
		Logging: logconfig.Config{Level: logconfig.Info},
		Start: func(ctx context.Context, a *app.Context[struct{}]) error {
			key, err := launchKey(given.Socket)
			if err != nil {
				return err
			}
			logf := func(string, ...any) {}
			if given.Verbose {
				logf = a.Log.Warningf
			}
			// comms-maild started when it is not running (goframework R115),
			// the default one alone: another --daemon is not this program's
			// to start; the page shows why when it could not be
			var ensure func(ctx context.Context, starting func()) error
			if given.Daemon == mailcore.DefaultWebSocket {
				ensure = func(ctx context.Context, starting func()) error {
					cli, err := mailcore.EnsureDaemonFor(ctx, given.Socket, "wui", starting)
					if err != nil {
						a.Log.Warningf("%v", err)
						return err
					}
					return cli.Close()
				}
			}
			handler, err := mailwui.New(mailwui.Config{Daemon: given.Daemon, Page: frontend.Files, Log: logf,
				Listen: given.Listen, Hosts: given.hosts, Key: key, Token: given.token(), Mail: daemon.get, Ensure: ensure, SignIn: given.SignIn})
			if err != nil {
				return err
			}
			if listener, err = net.Listen("tcp", given.Listen); err != nil {
				return err
			}
			web = &httpserver.Server{HTTP: &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}}
			a.Log.Infof("serving the page at http://%s/, comms-maild at %s", listener.Addr(), given.Daemon)
			// the link is printed where only the person sees it: a terminal,
			// not a log or a service's journal
			if info, err := os.Stdout.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
				link, err := handler.Link(pageAddress(listener.Addr().String()))
				if err != nil {
					return err
				}
				if given.SignIn {
					fmt.Printf("%s: open %s (good once, for ten minutes; %s link gives another)\n", Name, link, Name)
				} else {
					fmt.Printf("%s: open %s\n", Name, link)
				}
			} else {
				a.Log.Infof("for the page's link, run %s link (or %s open)", Name, Name)
			}
			return nil
		},
		Run: func(ctx context.Context, a *app.Context[struct{}]) error {
			return web.Serve(listener) // nil once Stop began
		},
		Stop: func(ctx context.Context, a *app.Context[struct{}]) error {
			return web.Shutdown(ctx)
		},
	})
	return nil
}

// launchKey is the key the links are signed with: the key file's, made
// when missing, only the user may read it.
func launchKey(socket string) ([]byte, error) {
	text, err := transport.TokenFile(mailcore.RuntimeFile(socket, KeyName))
	if err != nil {
		return nil, err
	}
	return []byte(text), nil
}

// giveLink prints a new launch link, or opens it in the default browser
// through a page beside the socket that sends the browser on, so that the
// link is never on a command line other users of the machine may read
// (xdg-open's, the browser's). With sign-in off, the page's plain address,
// printed or opened as it is: it holds no secret.
//
// "open" first starts the server when none answers (serving), with the
// flags it was given, so that App Katalog's Run reaches the page whether
// it runs or not.
func giveLink(opening bool) func(*cliflags.Invocation) error {
	return func(invocation *cliflags.Invocation) error {
		given, err := settingsOf(invocation).withFile()
		if err != nil {
			return err
		}
		if opening {
			places, err := disk.UserPlaces(mailcore.PlacesName)
			if err != nil {
				return err
			}
			if err := serving(Name, given.Listen, serverArgs(os.Args[1:]), places); err != nil {
				return err
			}
		}
		return give(opening, given)
	}
}

// serverArgs are the flags "open" was given, for the server it starts
// (serving): its command line without "open".
func serverArgs(args []string) []string {
	for i, arg := range args {
		if arg == "open" {
			return append(append([]string(nil), args[:i]...), args[i+1:]...)
		}
	}
	return args
}

// give prints or opens the page's link for given.
func give(opening bool, given settings) error {
	if !given.SignIn {
		address := pageAddress(given.Listen)
		if !opening {
			fmt.Println(address)
			return nil
		}
		return openAddress(address)
	}
	key, err := launchKey(given.Socket)
	if err != nil {
		return err
	}
	link, err := httpserver.LaunchLink(key, pageAddress(given.Listen))
	if err != nil {
		return err
	}
	if !opening {
		fmt.Println(link)
		return nil
	}
	page, err := writeOpenPage(mailcore.RuntimeFile(given.Socket, Name+"-open.html"), link)
	if err != nil {
		return err
	}
	return open.File(page)
}

// openAddress opens the page's plain address in the default browser; a
// variable, for tests.
var openAddress = func(address string) error { return open.URI(address, "http") }

// writeOpenPage writes page, only the user may read it, a page refreshing
// to link at once.
func writeOpenPage(page, link string) (string, error) {
	escaped := strings.NewReplacer("&", "&amp;", `"`, "&quot;", "<", "&lt;", ">", "&gt;").Replace(link)
	content := "<!doctype html><meta charset=utf-8><meta name=referrer content=no-referrer><meta http-equiv=refresh content=\"0;url=" + escaped + "\"><title>Mail</title><a href=\"" + escaped + "\">Mail</a>\n"
	os.Remove(page)
	file, err := os.OpenFile(page, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	if _, err := file.WriteString(content); err != nil {
		file.Close()
		return "", err
	}
	return page, file.Close()
}

// pageAddress is the page's address for a link, from where the server
// listens: an address of every interface (0.0.0.0, ::, none) is reached at
// 127.0.0.1.
func pageAddress(listen string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "http://" + listen + "/"
	}
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/"
}
