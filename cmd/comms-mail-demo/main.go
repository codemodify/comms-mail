// Command comms-mail-demo is a convenience launcher: an in-process daemon
// over a seeded MemoryStore plus the UI, talking over a temp Unix socket.
// Prefer the two real binaries for an actual two-process run:
//
//	comms-maild
//	comms-mail
//
//	comms-mail-demo
//	comms-mail-demo -headless
//	comms-mail-demo -screenshot docs/screenshots
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"time"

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
	flag.Parse()
	if *version {
		fmt.Println("comms-mail-demo", mailcore.Version)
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

	// One process, so the in-process daemon can borrow the UI's notifier.
	// comms-maild leaves this seam nil and links no toolkit code at all.
	mailcore.DesktopNotifier = mailui.DesktopNotify

	sock, stop, err := mailcore.StartDemo(context.Background())
	if err != nil {
		log.Fatal(err)
	}
	defer stop()
	cli, err := mailcore.DialWait(sock, 2*time.Second)
	if err != nil {
		log.Fatal(err)
	}
	defer cli.Close()

	look := style.PreferredLook()
	if *light {
		look = style.WithTheme(look, style.ThemeLight)
	}
	layout := mailui.LayoutVertical
	if *classic {
		layout = mailui.LayoutClassic
	}

	// AppID is what the desktop files the windows under (Wayland's app_id,
	// X11's WM_CLASS), whatever the binary is called.
	a := ui.New(ui.Options{Look: look, Headless: *headless, WatchLook: true, AppID: "comms-mail-demo"})
	// The window icon the desktop shows in its title bar, task bar and
	// switcher: comms-mail's logo (logo-normal.png).
	a.SetIcon(mailui.AppIcons()...)
	win, err := a.NewWindow(platform.WindowOptions{
		Title: "Mail", Width: 1280, Height: 800, MinWidth: 860, MinHeight: 560,
	})
	if err != nil {
		log.Fatal(err)
	}
	win.SetContent(mailui.Open(a, win, cli, mailui.AppOptions{
		Light: style.LookAppearance(look).Theme == style.ThemeLight, Layout: layout,
	}))
	if *headless {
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
