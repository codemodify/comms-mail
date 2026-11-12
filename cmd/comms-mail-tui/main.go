// Command comms-mail-tui is comms-mail in a terminal: the folders, the
// messages, reading, writing, searching and the accounts, keyboard first
// (mutt's and aerc's keys where they have them; ? lists them all). It talks
// to comms-maild over the same socket and the same API as the window, so
// both may be open at once and agree, and it starts comms-maild when it is
// not running.
//
//	comms-mail-tui                       # starts comms-maild when it is not running
//	COMMS_MAIL_SOCK=/tmp/mail.sock comms-mail-tui
//
// Built on goframework.io's terminal-ui.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/codemodify/comms-mail/mailcore"
	"github.com/codemodify/comms-mail/mailtui"
	ui "goframework.io/terminal-ui"
)

func main() {
	sock := flag.String("socket", mailcore.DefaultSocket(), "comms-maild's Unix socket")
	version := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *version {
		fmt.Println("comms-mail-tui", mailcore.Version)
		return
	}

	app := ui.New(ui.Options{Mouse: ui.MouseClicks, Title: "Mail"})
	// the screen at once: "Connecting…", or "Starting comms-maild…" while
	// it is started (goframework R115), then the mail; on failure the
	// reason, on the screen, with Retry
	starting := mailtui.NewStarting(app, func(started func()) (*mailcore.Client, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		return mailcore.EnsureDaemonFor(ctx, *sock, "tui", started)
	})
	defer func() {
		if cli := starting.Client(); cli != nil {
			_ = cli.Close() // a removal waiting out its undo window is comms-maild's: it goes through
		}
	}()
	app.Do(starting.Start)
	if err := app.Run(starting.Root()); err != nil {
		fmt.Fprintln(os.Stderr, "comms-mail-tui:", err)
		os.Exit(1)
	}
}
