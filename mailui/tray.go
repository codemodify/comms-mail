package mailui

import (
	"time"

	"github.com/codemodify/comms-mail/mailcore"
	"goframework.io/desktop-ui"
	"goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
)

func (s *session) attachTray() {
	if s == nil || s.app == nil {
		return
	}
	if s.notifier() == nil {
		// New mail is a desktop notification of its own — the portal's
		// or the notification server's — whose click opens the window,
		// whether or not the tray has an icon.
		s.trayMu.Lock()
		s.notes = newMailNotifier(s.app)
		s.trayMu.Unlock()
	}
	if s.statusItem() == nil {
		item, err := s.app.NewStatusItem(platform.StatusItemOptions{
			ID:         "comms-mail",
			Title:      "Mail",
			Tooltip:    "Mail",
			MenuChrome: platform.HostMenu,
			Icon:       trayIcon(false),
			Menu: ui.StatusMenuFromItems([]*widgets.MenuItem{
				widgets.ItemIcon(style.IconMail, "Show Mail", s.showMain),
				widgets.Sep(),
				widgets.ItemIcon(style.IconQuit, "Quit", s.quitFromTray),
			}),
			OnClick:       s.showMain,
			OnNotifyClick: s.showMain,
		})
		if err == nil && item != nil {
			s.setStatusItem(item)
			// Closing hides the window only while a tray shows the icon to
			// bring it back: a session bus is not a tray (GNOME without an
			// AppIndicator extension has one and no tray). A tray that
			// goes away while the window is hidden puts the window back.
			if s.win != nil {
				s.win.SetCloseHides(item.Shown())
			}
			item.SetOnShownChange(func(shown bool) {
				if s.win == nil || s.win.Closed() {
					return
				}
				s.win.SetCloseHides(shown)
				if !shown {
					s.win.Show()
				}
			})
		}
	}
	// Subscribe after the tray is published so the event goroutine sees it.
	// The daemon event stream drives both the toast and the list refresh,
	// so it is wired even when the tray itself is unavailable.
	s.listenDaemon()
}

// statusItem / setStatusItem guard s.tray: it is written by the UI goroutine
// (attach, quit) and read by the daemon event goroutine.
func (s *session) statusItem() platform.StatusItem {
	s.trayMu.Lock()
	defer s.trayMu.Unlock()
	return s.tray
}

// newMailNotifier makes the window's notifier (a seam for tests).
var newMailNotifier = func(a *ui.Application) mailNotifier {
	return a.NewNotifier(platform.NotifierOptions{AppName: "Mail", DesktopEntry: "comms-mail"})
}

// mailNotifier is what Mail needs of a platform.Notifier.
type mailNotifier interface {
	Send(platform.DesktopNotification) (string, error)
	Close()
}

func (s *session) notifier() mailNotifier {
	s.trayMu.Lock()
	defer s.trayMu.Unlock()
	return s.notes
}

func (s *session) setStatusItem(it platform.StatusItem) {
	s.trayMu.Lock()
	s.tray = it
	s.trayMu.Unlock()
}

// trayIcon is the tray's picture: the logo, or the logo in a seal while
// new mail waits to be seen. Pictures, not theme names: a tray host given
// a name too would draw its theme's icon instead.
func trayIcon(newMail bool) platform.StatusIcon {
	if newMail {
		return platform.StatusIcon{Image: newMailLogo.at(trayIconSize)}
	}
	return platform.StatusIcon{Image: logo.at(trayIconSize)}
}

// setNewMail puts the new-mail logo in the tray, or the logo back. Any
// goroutine may call it; the icon is set under the lock, so two calls
// cannot leave the tray showing the older one.
func (s *session) setNewMail(on bool) {
	s.trayMu.Lock()
	defer s.trayMu.Unlock()
	if s.newMail == on {
		return
	}
	s.newMail = on
	if s.tray != nil {
		_ = s.tray.SetIcon(trayIcon(on))
	}
}

func (s *session) newMailWaiting() bool {
	s.trayMu.Lock()
	defer s.trayMu.Unlock()
	return s.newMail
}

// watchFocus puts the plain logo back in the tray when win takes the
// focus: new mail has been seen.
func (s *session) watchFocus(win *ui.Window) {
	if win == nil {
		return
	}
	win.OnActiveChange(func(active bool) {
		if active {
			s.setNewMail(false)
		}
	})
}

// windowInFront reports whether the window is open and has the focus, so
// new mail is seen as it comes. UI goroutine only.
func (s *session) windowInFront() bool {
	return s.win != nil && !s.win.Closed() && s.win.Visible() && s.win.Active()
}
func (s *session) listenDaemon() {
	if s.cli == nil || s.refresher != nil {
		return
	}
	// Bursts of IDLE-driven mail.changed events collapse into one refresh:
	// each refresh re-queries every folder's unread count.
	s.refresher = newRefreshCoalescer(250*time.Millisecond, func() {
		queued := s.postLive(func() {
			s.pendingRefresh.Store(false)
			s.refreshList()
			s.rebuildTree()
			s.refreshStatus()
		})
		if !queued {
			s.pendingRefresh.Store(true)
		}
	})
	s.cli.OnEvent(s.onDaemonEvent)
	// a removal another window or the terminal made is waiting already:
	// its Undo shows here too
	go func() {
		if waiting, err := s.cli.PendingRemovals(); err == nil && len(waiting) > 0 {
			s.postLive(func() { s.showPending(waiting) })
		}
	}()
}

// DrainDaemonEvents applies a refresh that a daemon event asked for while no
// UI loop was pumping. It reports whether anything was pending. Headless
// renderers and tests call it; the running UI never needs to.
func (s *session) DrainDaemonEvents() bool {
	if s == nil || !s.pendingRefresh.Swap(false) {
		return false
	}
	s.refreshList()
	s.rebuildTree()
	s.refreshStatus()
	return true
}
func (s *session) showMain() {
	if s == nil || s.app == nil {
		return
	}
	if s.win == nil || s.win.Closed() {
		win, err := newWindow(s.app, platform.WindowOptions{
			Title: "Mail", Width: 1200, Height: 700, MinWidth: 860, MinHeight: 560,
		})
		if err != nil {
			return
		}
		s.win = win
		s.watchFocus(win)
		win.SetContent(s.build())
		if it := s.statusItem(); it != nil && it.Shown() {
			win.SetCloseHides(true)
		}
	}
	s.win.Show()
	s.win.Raise()
	s.setNewMail(false)
}
func (s *session) quitFromTray() {
	s.commitUndoNow()
	if s.refresher != nil {
		s.refresher.stop()
	}
	if s.win != nil {
		s.win.SetCloseHides(false)
		s.win.Close()
	}
	if it := s.statusItem(); it != nil {
		_ = it.Close()
		s.setStatusItem(nil)
	}
	if n := s.notifier(); n != nil {
		n.Close()
	}
	if s.app != nil {
		s.app.Quit()
	}
}
func (s *session) onDaemonEvent(ev mailcore.Event) {
	switch ev.Method {
	case mailcore.EventChanged, mailcore.EventFetched, mailcore.EventSynced:
		// New mail, a flag change, or a deletion from another client: the
		// window used to show nothing until the user pressed Fetch.
		if s.refresher != nil {
			s.refresher.request()
		}
	case mailcore.EventPending:
		s.onPending(ev)
	case mailcore.EventProgress:
		// A long move or delete says how far it is ("Moving to Archive…
		// 200 of 500").
		if ev.Title != "" {
			title := ev.Title
			s.post(func() { s.mark(title) })
		}
	case mailcore.EventNotify:
		title := ev.Title
		if title == "" {
			title = "New mail"
		}
		if n := s.notifier(); n != nil {
			// One notification for new mail, replaced by the next rather
			// than stacked (Thunderbird's and KMail's way); this runs on
			// the daemon's event goroutine, so the D-Bus call may wait.
			_, _ = n.Send(newMailNotification(title, ev.Body, s.showMain))
		}
		// The tray wears the new-mail logo until the window is looked at,
		// unless it is being looked at now. With no loop running there is
		// no window to look at.
		if !s.postLive(func() {
			if !s.windowInFront() {
				s.setNewMail(true)
			}
		}) {
			s.setNewMail(true)
		}
		if s.refresher != nil {
			s.refresher.request()
		}
	}
}

// newMailNotification is the desktop notification for new mail: a click on
// it, or on its button, opens the window.
func newMailNotification(title, body string, open func()) platform.DesktopNotification {
	return platform.DesktopNotification{
		ID:       "new-mail",
		Title:    title,
		Body:     body,
		IconName: "mail-unread",
		Actions:  []platform.NotificationAction{{ID: "open", Label: "Open Mail"}},
		OnActivate: func(string) {
			if open != nil {
				open()
			}
		},
	}
}

// uiNotes is the notifier a UI process uses when it raises a toast for
// mail the daemon reported (see [session.onDaemonEvent]), and what the
// in-process launcher plugs into the core's DesktopNotifier seam.
var uiNotes = platform.NewNotifier(platform.NotifierOptions{AppName: "Mail", DesktopEntry: "comms-mail"})

// DesktopNotify shows title/body as a plain desktop notification. It fits
// the DesktopNotifier seam, so a process that already links the UI can
// give an in-process daemon its toasts back.
func DesktopNotify(title, body string) {
	_, _ = uiNotes.Send(newMailNotification(title, body, nil))
}

// trayIconSize is the logo's size for the tray: large enough for a
// high-density panel, which scales it down to its own size.
const trayIconSize = 64
