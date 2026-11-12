package mailui

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/codemodify/comms-mail/mailcore"
	ui "goframework.io/desktop-ui"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
)

// The window's first state (goframework R115): "Starting comms-maild…"
// while it is started, the reason and Retry when that fails, Mail once
// Retry connects. Headless; connect stands in for mailcore.EnsureDaemon,
// so nothing is started.
func TestTheWindowSaysWhyCommsMaildCannotStart(t *testing.T) {
	t.Setenv(platform.EnvTray, "fake")
	sock, stop, err := mailcore.StartDemo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()

	a := ui.New(ui.Options{Look: style.LightLook(), Headless: true, Scale: 1})
	w, err := a.NewWindow(platform.WindowOptions{Title: "Mail", Width: 1280, Height: 800, Headless: true})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	var fail atomic.Bool
	fail.Store(true)
	started := make(chan struct{})
	s := Start(a, w, func(starting func()) (*mailcore.Client, error) {
		if fail.Load() {
			starting()
			a.DrainPosted() // the window says "Starting" before the answer
			close(started)
			return nil, errors.New("comms-maild not found next to this program or on PATH")
		}
		return mailcore.DialWait(sock, 3*time.Second)
	}, AppOptions{Light: true})
	<-started
	if got := s.Status(); got != "Starting comms-maild…" {
		t.Errorf("while starting: %q", got)
	}
	s.Wait()
	a.DrainPosted()
	a.PumpOnce()
	if s.Status() != "Mail cannot reach comms-maild" || s.Detail() != "comms-maild not found next to this program or on PATH" || !s.Retrying() || s.Client() != nil {
		t.Fatalf("failed: %q %q retry=%v", s.Status(), s.Detail(), s.Retrying())
	}

	fail.Store(false)
	s.retry.OnClick()
	if s.Retrying() || s.Status() != "Connecting to comms-maild…" {
		t.Fatalf("retrying: %q retry=%v", s.Status(), s.Retrying())
	}
	s.Wait()
	a.DrainPosted()
	a.PumpOnce()
	cli := s.Client()
	if cli == nil {
		t.Fatal("not connected after Retry")
	}
	defer cli.Close()
}
