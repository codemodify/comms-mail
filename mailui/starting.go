package mailui

import (
	"sync"

	"github.com/codemodify/comms-mail/mailcore"
	"goframework.io/desktop-ui"
	"goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/widget"
)

// Starting is the window's first state, while comms-maild is started when
// it is not running and the connection is made (goframework R115): it says
// "Connecting to comms-maild…", or "Starting comms-maild…" when it starts
// it, then gives the window to Mail (Open). When that fails the window
// stays, saying why in ensure's words ("comms-maild not found next to this
// program or on PATH"), with Retry; it never ends the program with no
// window, as main's log.Fatal did until then.
type Starting struct {
	app     *ui.Application
	win     *ui.Window
	connect func(starting func()) (*mailcore.Client, error)
	opts    AppOptions

	status, detail *widgets.Label
	retry          *widgets.Button

	mu      sync.Mutex
	cli     *mailcore.Client
	running sync.WaitGroup
}

// Start shows the starting state in win and makes the connection with
// connect in the background, which tells starting when it starts
// comms-maild; once connected, Mail is built with opts.
func Start(a *ui.Application, win *ui.Window, connect func(starting func()) (*mailcore.Client, error), opts AppOptions) *Starting {
	// no window-menu button while it connects either (Open says it again)
	noWindowMenu(a)
	s := &Starting{app: a, win: win, connect: connect, opts: opts}
	s.status = widgets.NewTitle("Connecting to " + mailcore.DaemonName + "…")
	s.detail = widgets.NewLabel("")
	s.retry = widgets.NewButton("Retry", s.attempt)
	s.retry.SetVisible(false)
	buttons := widgets.NewRow(s.retry).WithGap(8)
	buttons.AddFlex(widgets.NewSpacer(), 1)
	var root widget.Component = widgets.NewColumn(s.status, s.detail, buttons).WithGap(12).WithPadding(32, 32, 32, 32)
	win.SetContent(root)
	s.attempt()
	return s
}

// attempt makes the connection once, in the background.
func (s *Starting) attempt() {
	s.retry.SetVisible(false)
	s.status.SetText("Connecting to " + mailcore.DaemonName + "…")
	s.detail.SetText("")
	s.running.Add(1)
	go func() {
		defer s.running.Done()
		cli, err := s.connect(func() {
			s.app.Post(func() { s.status.SetText("Starting " + mailcore.DaemonName + "…") })
		})
		s.app.Post(func() {
			if err != nil {
				s.status.SetText("Mail cannot reach " + mailcore.DaemonName)
				s.detail.SetText(err.Error())
				s.retry.SetVisible(true)
				return
			}
			s.mu.Lock()
			s.cli = cli
			s.mu.Unlock()
			s.win.SetContent(Open(s.app, s.win, cli, s.opts))
		})
	}()
}

// Wait waits for the attempt under way; what it found is posted to the
// application (a headless frame drains it with PumpOnce).
func (s *Starting) Wait() { s.running.Wait() }

// Client is the connection once made, else nil.
func (s *Starting) Client() *mailcore.Client {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cli
}

// Status and Detail are what the starting state says now.
func (s *Starting) Status() string { return s.status.Text }
func (s *Starting) Detail() string { return s.detail.Text }

// Retrying tells whether Retry is offered.
func (s *Starting) Retrying() bool { return s.retry.Visible() }
