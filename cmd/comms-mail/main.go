// Command comms-mail is the comms-mail desktop UI. It connects to
// comms-maild over a Unix socket and never speaks IMAP itself.
//
//	comms-mail            # starts comms-maild when it is not running
//	comms-maild install   # or have it start at every login
//
//	COMMS_MAIL_SOCK=/tmp/mail.sock comms-mail
package main

import (
	"flag"
	"fmt"
	"log"

	"github.com/codemodify/comms-mail/mailcore"
	"github.com/codemodify/comms-mail/mailui"
	"goframework.io/desktop-ui"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
)

func main() {
	headless := flag.Bool("headless", false, "paint offscreen and write mail.png")
	shot := flag.String("screenshot", "", "write mail-*.png into this directory and exit")
	light := flag.Bool("light", false, "start with the light look")
	classic := flag.Bool("classic", false, "classic layout (preview below the thread list)")
	version := flag.Bool("version", false, "print the version and exit")
	sock := flag.String("socket", mailcore.DefaultSocket(), "comms-maild Unix socket")
	flag.Parse()
	if *version {
		fmt.Println("comms-mail", mailcore.Version)
		return
	}
	// The icon packs built with comms-mail, found after the user's own.
	mailui.UseShippedArt()

	if *shot != "" {
		if err := mailui.WriteScreenshots(*shot); err != nil {
			log.Fatal(err)
		}
		return
	}

	// The theme every desktop-ui app shares (look.json), or comms-mail's own
	// from Settings › Appearance. desktop-ui only draws the themes whose
	// engines are imported: mailui imports all of them.
	for _, name := range []string{style.LoadAppearance().Name, mailui.OwnTheme()} {
		if note := style.MissingThemeNote(name); note != "" {
			log.Printf("comms-mail: %s", note)
		}
	}
	look := mailui.PreferredLook()
	if *light {
		look = style.WithTheme(look, style.ThemeLight)
	}
	layout := mailui.LayoutVertical
	if *classic {
		layout = mailui.LayoutClassic
	}

	// AppID is what the desktop files the windows under (Wayland's app_id,
	// X11's WM_CLASS), whatever the binary is called.
	a := ui.New(ui.Options{Look: look, Headless: *headless, WatchLook: true, AppID: "comms-mail"})
	// The window icon the desktop shows in its title bar, task bar and
	// switcher: comms-mail's logo (logo-normal.png).
	a.SetIcon(mailui.AppIcons()...)
	win, err := a.NewWindow(platform.WindowOptions{
		Title: "Mail", Width: 1280, Height: 800, MinWidth: 860, MinHeight: 560,
	})
	if err != nil {
		log.Fatal(err)
	}
	// The window at once: "Connecting to comms-maild…", or "Starting
	// comms-maild…" when nothing answers and it is started (goframework
	// R114; comms-maild install makes it start at every login instead),
	// then Mail; when it cannot be, why, with Retry.
	starting := mailui.Start(a, win, func(started func()) (*mailcore.Client, error) {
		return mailcore.EnsureDaemon(*sock, started)
	}, mailui.AppOptions{
		Light: style.LookAppearance(look).Theme == style.ThemeLight, Layout: layout,
	})
	defer func() {
		if cli := starting.Client(); cli != nil {
			cli.Close()
		}
	}()
	if *headless {
		starting.Wait()
		a.PumpOnce()
		if err := win.WritePNG("mail.png"); err != nil {
			log.Fatal(err)
		}
		fmt.Println("wrote mail.png")
		return
	}
	if err := a.Run(); err != nil {
		log.Fatal(err)
	}
}
