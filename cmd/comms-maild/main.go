// Command comms-maild is the comms-mail daemon: accounts, folders and
// messages, IMAP/POP3 + SMTP + OAuth, with an on-disk cache. No config means
// an empty store (the first window offers to add an account). The seeded
// MemoryStore is explicit: COMMS_MAIL=memory.
//
// It offers mailcore.Mail to its front ends over goframework's application
// protocol: on a Unix socket only the user reaches (each connection's peer
// checked to be the user), and on a WebSocket on the loopback interface for
// comms-mail-wui, which wants the token in comms-maild.token beside the
// socket. See docs/mail.md.
//
//	comms-maild
//	comms-maild --web off             # no WebSocket: the socket alone
//	comms-maild install               # start at every login, as the user's service (and now)
//	comms-maild uninstall             # stop starting at login
//	COMMS_MAIL=memory comms-maild     # seeded demo store
//	# real account: File › Add Account in a window, or ~/.config/comms-mail/mail.json
//	COMMS_MAIL_PASS=secret comms-maild
//
// It runs as a user service as well as by hand (goframework.io's
// app-as-service: systemd's readiness once the sockets are bound), and stops
// on Ctrl+C or SIGTERM. `install` makes that user service through
// goframework's system-service-all/manage (install.go). A second comms-maild
// on the same socket says so and ends with 3 (app-plugin's
// ensure.ExitAnother), which the service is not restarted after.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/codemodify/comms-mail/mailcore"
	app "goframework.io/app-as-service"
	"goframework.io/app-plugin/client/ensure"
	"goframework.io/cliflags"
	logconfig "goframework.io/logging-config"
	httpserver "goframework.io/networking-http-server"
	"goframework.io/terminal/console"
)

// Flags are the daemon's command line.
type Flags struct {
	Socket   string `flagName:"socket" flagDescription:"Unix socket to listen on (default: $COMMS_MAIL_SOCK, else comms-maild.sock in comms-mail's runtime folder, $XDG_RUNTIME_DIR/comms-mail)"`
	Web      string `flagName:"web" flagDescription:"The WebSocket comms-mail-wui reaches (default: ws://127.0.0.1:47784/clients with the default socket, none with another; off: none); it wants the token in comms-maild.token beside the socket"`
	WUI      string `flagName:"wui" flagDescription:"Where comms-mail-wui serves its page (default: 127.0.0.1:47785), whose pages alone may open the WebSocket"`
	WUIHosts string `flagName:"wui-hosts" flagDescription:"More names comms-mail-wui is reached by, comma-separated, as its --hosts"`
}

func main() {
	console.AttachParent() // Windows: no console window at logon, a prompt's when run from one
	err := cliflags.Execute(func() (*cliflags.Command, error) {
		root := &cliflags.Command{Name: mailcore.DaemonName, Version: mailcore.Version,
			Description: "The comms-mail daemon: accounts, the cache, the mail servers, and the front ends' socket",
			Examples:    []string{mailcore.DaemonName, mailcore.DaemonName + " --web off", mailcore.DaemonName + " install"},
			Flags:       &Flags{}, Handler: serve}
		if err := root.AddCommand(
			&cliflags.Command{Name: "install", Description: "Start comms-maild at every login, as your user service (a systemd user unit, a launchd agent, the Windows Run key, a crontab @reboot line), and now", Handler: install},
			&cliflags.Command{Name: "uninstall", Description: "Stop starting comms-maild at login", Handler: uninstall},
		); err != nil {
			return nil, err
		}
		return root, nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, mailcore.DaemonName+":", err)
		os.Exit(1)
	}
}

func install(*cliflags.Invocation) error {
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		return err
	}
	msg, err := installService(exe)
	if err != nil {
		return err
	}
	fmt.Println(msg)
	return nil
}

func uninstall(*cliflags.Invocation) error {
	msg, err := uninstallService()
	if err != nil {
		return err
	}
	fmt.Println(msg)
	return nil
}

func flagsOf(invocation *cliflags.Invocation) *Flags {
	if flags, ok := invocation.Flags.(*Flags); ok && flags != nil {
		return flags
	}
	if flags, ok := invocation.Globals.(*Flags); ok && flags != nil {
		return flags
	}
	return &Flags{}
}

func serve(invocation *cliflags.Invocation) error {
	flags := flagsOf(invocation)
	socket := flags.Socket
	if socket == "" {
		socket = mailcore.DefaultSocket()
	}
	web, wui := flags.Web, flags.WUI
	if web == "" && socket == mailcore.DefaultSocket() {
		// another socket is another daemon's (a test's, a second
		// profile's): it would clash on the port, so it has none unless
		// given
		web = mailcore.DefaultWebSocket
	}
	if web == "off" {
		web = ""
	}
	if wui == "" {
		wui = mailcore.DefaultWUI
	}
	origins, err := originsOf(wui, flags.WUIHosts)
	if err != nil {
		return err
	}
	// A second comms-maild on the same socket says so and ends with 3
	// (ensure.ExitAnother): the front ends' ensure waits for that one, and
	// the user service is not restarted into the same clash
	// (RestartPreventExitStatus=3 in the systemd unit `install` makes).
	if running, err := mailcore.DaemonRunning(socket); err == nil && running {
		fmt.Fprintf(os.Stderr, "%s: %v at %s\n", mailcore.DaemonName, mailcore.ErrDaemonRunning, socket)
		os.Exit(ensure.ExitAnother)
	}
	var listener *mailcore.Listener
	app.Run(app.App[struct{}]{
		Name:        mailcore.DaemonName,
		Version:     mailcore.Version,
		Logging:     logconfig.Config{Level: logconfig.Info},
		StopTimeout: 15 * time.Second,
		// Start binds the sockets, so the daemon is ready (systemd's
		// READY=1) once a front end can connect.
		Start: func(ctx context.Context, a *app.Context[struct{}]) error {
			// the suite's layout (2026-11-26): the files an earlier version
			// kept elsewhere move once, before anything is read
			if os.Getenv(mailcore.EnvMail) == "" || strings.EqualFold(os.Getenv(mailcore.EnvMail), "imap") {
				mailcore.MigrateLayout(func(line string) { a.Log.Infof("%s", line) })
			}
			store, err := mailcore.OpenStore()
			if err != nil && store == nil {
				return err
			}
			if err != nil {
				a.Log.Warningf("%v (serving anyway; Status reports the error)", err)
			}
			if store.Backend() != "memory" {
				if p, err := mailcore.OpenLog(mailcore.DataDir()); err == nil {
					a.Log.Infof("log       %s", p)
					mailcore.Logf("comms-maild started (pid %d, backend %s, socket %s)", os.Getpid(), store.Backend(), socket)
				}
			}
			listener, err = mailcore.Listen(ctx, socket, store, mailcore.ListenOptions{WebSocket: web, Origins: origins, Log: a.LogPipe()})
			if errors.Is(err, mailcore.ErrDaemonRunning) {
				mailcore.Logf("comms-maild: %v", err)
			}
			if err != nil {
				return err
			}
			a.Log.Infof("%s %s  backend=%s", mailcore.DaemonName, mailcore.Version, store.Backend())
			a.Log.Infof("socket    %s  (mode 0600, this user only)", socket)
			if web != "" {
				a.Log.Infof("web       %s  (the token in %s; pages of %s)", web, mailcore.RuntimeFile(socket, mailcore.TokenName), wui)
			}
			return nil
		},
		Run: func(ctx context.Context, _ *app.Context[struct{}]) error {
			defer mailcore.Logf("comms-maild stopped")
			return listener.Serve(ctx)
		},
	})
	return nil
}

// originsOf are the origins of the web UI's pages, given where it is
// reached (its address, and more names comma-separated): an error for a
// name that is not a Host value (host[:port]).
func originsOf(wui, hosts string) (list []string, err error) {
	var names []string
	for _, host := range strings.Split(hosts, ",") {
		if host = strings.TrimSpace(host); host != "" {
			names = append(names, host)
		}
	}
	defer func() { // OriginsOf panics on such a name
		if problem := recover(); problem != nil {
			list, err = nil, fmt.Errorf("the web UI's names (%q, hosts %q): %v", wui, hosts, problem)
		}
	}()
	return httpserver.OriginsOf(wui, names...), nil
}
