package mailui

import (
	"errors"
	"testing"

	"github.com/codemodify/comms-mail/mailcore"
	"goframework.io/desktop-ui"
	"goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/chrome"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
)

// captionButtons are the buttons w's toolkit-drawn caption shows.
func captionButtons(w *ui.Window) []platform.CaptionButton {
	var out []platform.CaptionButton
	walkAll(mailTree(w), func(c widget.Component) {
		if wc, ok := c.(*widgets.WindowControls); ok {
			out = append(out, wc.Shown()...)
		}
	})
	return out
}

func hasWindowMenu(bs []platform.CaptionButton) bool {
	for _, b := range bs {
		if b == platform.CaptionMenu {
			return true
		}
	}
	return false
}

// comms-mail's windows have no window-menu button in the caption the
// toolkit draws, also after the shared look is applied again (look.json
// changing): the button is left out for the whole app, so a window opened
// before the mail window loses it too.
func TestNoWindowMenuButton(t *testing.T) {
	t.Setenv("COMMS_MAIL_NO_OPEN", "1")
	cli := demoClient(t)
	a := ui.New(ui.Options{Look: style.LightLook(), Headless: true, Scale: 1})
	// A desktop whose captions have the button (KWin's default does).
	tb := a.TitleBarPrefs()
	tb.Layout = platform.ParseButtonLayout("menu:minimize,maximize,close")
	a.SetTitleBarPrefs(tb)
	opts := platform.WindowOptions{Title: "Mail", Width: 1280, Height: 800, Headless: true, Decorations: platform.DecorationsClient}
	open := func(content func(*ui.Window) widget.Component) *ui.Window {
		w, err := a.NewWindow(opts)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(w.Close)
		w.SetContent(content(w))
		a.PumpOnce()
		return w
	}
	before := open(func(w *ui.Window) widget.Component { return newSession(a, w, cli, AppOptions{}).build() })
	if bs := captionButtons(before); !hasWindowMenu(bs) {
		t.Fatalf("no window-menu button to leave out: %v", bs)
	}
	main := open(func(w *ui.Window) widget.Component { return Open(a, w, cli, AppOptions{}) })
	check := func(when string) {
		t.Helper()
		for _, w := range []*ui.Window{main, before} {
			if bs := captionButtons(w); len(bs) == 0 || hasWindowMenu(bs) {
				t.Errorf("%s, a caption has %v", when, bs)
			}
		}
	}
	check("opened")
	// What desktop-ui's settings application changing look.json does.
	a.ApplyAppearance(style.DefaultAppearance())
	a.PumpOnce()
	check("after look.json")
}

// frameButtons are the buttons of the caption desktop-ui draws in w's
// frame (Window.Caption), whatever the content.
func frameButtons(w *ui.Window) []platform.CaptionButton {
	var out []platform.CaptionButton
	if c := w.Caption(); c != nil {
		for _, side := range []*chrome.WindowControls{c.LeadControls(), c.TrailControls()} {
			if side != nil {
				out = append(out, side.Shown()...)
			}
		}
	}
	return out
}

// menuApp is a headless application whose windows get desktop-ui's own
// frame under a desktop layout that asks for the window-menu button.
func menuApp(t *testing.T) *ui.Application {
	t.Helper()
	t.Setenv(platform.EnvDecorations, "client")
	a := ui.New(ui.Options{Look: style.DarkLook(), Headless: true, Scale: 1})
	tb := a.TitleBarPrefs()
	tb.Layout = platform.ParseButtonLayout("menu:minimize,maximize,close")
	a.SetTitleBarPrefs(tb)
	return a
}

// The main window has no window-menu button from its first screen (the
// owner, 2026-11-15): while it connects to comms-maild, or says why it
// cannot, before Open has run (Start).
func TestNoWindowMenuWhileConnecting(t *testing.T) {
	a := menuApp(t)
	w, err := a.NewWindow(platform.WindowOptions{Title: "Mail", Width: 1200, Height: 700, Headless: true})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	a.PumpOnce()
	if bs := frameButtons(w); !hasWindowMenu(bs) {
		t.Fatalf("no window-menu button to leave out: %v", bs)
	}
	s := Start(a, w, func(func()) (*mailcore.Client, error) { return nil, errors.New("no comms-maild here") }, AppOptions{})
	s.Wait()
	a.DrainPosted()
	a.PumpOnce()
	if bs := frameButtons(w); len(bs) == 0 || hasWindowMenu(bs) {
		t.Errorf("while it connects, the caption has %v", bs)
	}
}

// A dialog has no window-menu button however it is reached: the tag
// editor, opened in an application nothing else of comms-mail's has
// touched (every window goes through newWindow).
func TestADialogOnItsOwnHasNoWindowMenu(t *testing.T) {
	a := menuApp(t)
	d, err := OpenTagEditor(a, mailcore.Tag{}, false, func(mailcore.Tag) {})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	a.PumpOnce()
	if bs := frameButtons(d); len(bs) == 0 || hasWindowMenu(bs) {
		t.Errorf("the tag editor's caption has %v", bs)
	}
}
