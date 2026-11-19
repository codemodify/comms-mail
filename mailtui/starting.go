package mailtui

import (
	"sync"

	"github.com/codemodify/comms-mail/mailcore"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
	"goframework.io/terminal-ui-widgets/owntheme"
)

// Starting is the terminal's first state, while comms-maild is started when
// it is not running and the first connection is made (goframework's
// app-plugin/client/ensure, through mailcore.EnsureDaemon): it says
// "Connecting…", or "Starting comms-maild…" when it starts it, then gives
// the screen to the mail (New). When that fails the screen stays, saying
// why in the daemon's own words, with Retry (Ctrl+Q or Alt+X quits).
type Starting struct {
	app     *ui.App
	connect func(starting func()) (*mailcore.Client, error)

	root           *ui.Flex
	page           *ui.Flex
	status, detail *widgets.Label
	retry          *widgets.Button

	mu      sync.Mutex
	cli     *mailcore.Client
	view    *UI
	running sync.WaitGroup
}

// NewStarting builds the starting state in app; Start (on the app's
// goroutine) makes the connection with connect in the background, which
// tells starting when it starts comms-maild.
func NewStarting(app *ui.App, connect func(starting func()) (*mailcore.Client, error)) *Starting {
	s := &Starting{app: app, connect: connect}
	terminalKeys(app)
	// the look chosen (Light, the default, or Dark) from the first screen
	app.SetTheme(owntheme.Theme(loadPrefs().themeName()))
	s.status = widgets.NewLabel("Connecting to comms-maild…")
	s.detail = widgets.NewLabel("")
	s.detail.SetWrap(true)
	s.retry = widgets.NewButton("Retry", s.Start)
	s.retry.SetHidden(true)
	s.page = ui.Column(s.status, s.detail, s.retry)
	s.page.SetGap(1)
	s.page.SetPadding(ui.Edges{Top: 1, Left: 2, Right: 2})
	s.root = ui.Column(s.page)
	s.root.SetWidth(ui.Fill(1))
	s.root.SetHeight(ui.Fill(1))
	return s
}

// Root is the widget to run in the app.
func (s *Starting) Root() ui.Widget { return s.root }

// Start makes the connection once, in the background.
func (s *Starting) Start() {
	s.retry.SetHidden(true)
	s.status.SetText("Connecting to comms-maild…")
	s.detail.SetText("")
	s.running.Add(1)
	go func() {
		defer s.running.Done()
		cli, err := s.connect(func() {
			s.app.Do(func() { s.status.SetText("Starting " + mailcore.DaemonName + "…") })
		})
		s.app.Do(func() {
			if err != nil {
				s.status.SetText("comms-mail cannot reach " + mailcore.DaemonName)
				s.detail.SetText(err.Error())
				s.retry.SetHidden(false)
				s.retry.Focus()
				return
			}
			view := New(s.app, cli)
			s.mu.Lock()
			s.cli, s.view = cli, view
			s.mu.Unlock()
			s.root.Remove(s.page)
			s.root.Add(view.Root())
			view.Start()
		})
	}()
}

// Wait waits for the attempt under way; what it found is handed to the app
// with Do.
func (s *Starting) Wait() { s.running.Wait() }

// Client is the connection once made, else nil.
func (s *Starting) Client() *mailcore.Client {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cli
}

// View is the mail once shown, else nil.
func (s *Starting) View() *UI {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.view
}

// Status and Detail are what the starting state says now; Retrying tells
// whether Retry is offered.
func (s *Starting) Status() string { return s.status.Text() }
func (s *Starting) Detail() string { return s.detail.Text() }
func (s *Starting) Retrying() bool { return !s.retry.Hidden() }
