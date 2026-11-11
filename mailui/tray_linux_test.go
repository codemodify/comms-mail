//go:build linux

package mailui

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/codemodify/comms-mail/mailcore"
	"goframework.io/desktop-ui"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	dbus "goframework.io/system-dbus"
)

const (
	sniWatcher     = "org.kde.StatusNotifierWatcher"
	sniWatcherPath = "/StatusNotifierWatcher"
	dbusMenuPath   = "/MenuBar"
	dbusMenuIface  = "com.canonical.dbusmenu"
)

// TestMailUIStartsWithStatusNotifierWatcher opens Mail on a session bus
// that has org.kde.StatusNotifierWatcher (real Plasma, or a fake that
// immediately calls GetLayout — the v0.16.0 panic). The UI process must
// keep its window. It needs a display and a session bus: run it in a VM.
func TestMailUIStartsWithStatusNotifierWatcher(t *testing.T) {
	os.Unsetenv(platform.EnvTray)
	address, err := dbus.SessionBusAddress()
	if err != nil {
		t.Skipf("no session bus: %v", err)
	}
	conn, err := dbus.Connect(context.Background(), address)
	if err != nil {
		t.Skipf("no session bus: %v", err)
	}
	defer conn.Close()

	if !nameHasOwner(conn, sniWatcher) {
		stop, err := startFakeSNIWatcher(conn)
		if err != nil && !nameHasOwner(conn, sniWatcher) {
			t.Skipf("cannot provide %s: %v", sniWatcher, err)
		}
		if err == nil {
			defer stop()
		}
	}

	mailcore.IsolateTestEnvTB(t)
	// Keep the session bus after isolate rewrites XDG_RUNTIME_DIR.
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", address)
	t.Setenv(platform.EnvTray, "")

	sock, stopDemo, err := mailcore.StartDemo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stopDemo()
	cli, err := mailcore.DialWait(sock, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Mail panicked with StatusNotifierWatcher: %v", r)
		}
	}()

	a := ui.New(ui.Options{Look: style.DarkLook(), Headless: false})
	w, err := a.NewWindow(platform.WindowOptions{Title: "Mail", Width: 640, Height: 400})
	if err != nil {
		t.Skipf("no display for Mail window: %v", err)
	}
	w.SetContent(Open(a, w, cli, AppOptions{}))
	a.PumpOnce()
	if w.Closed() {
		t.Fatal("Mail window closed at startup")
	}

	var tray platform.StatusItem
	for _, it := range a.StatusItems() {
		if it != nil {
			tray = it
			break
		}
	}
	if tray == nil {
		t.Fatal("Mail Open should attach a StatusItem")
	}
	time.Sleep(300 * time.Millisecond)
	if !w.Visible() && w.Closed() {
		t.Fatal("window lost after watcher GetLayout")
	}
	if tray.Backend() == "stub" {
		t.Fatal("expected live SNI tray on a session with StatusNotifierWatcher")
	}
	if !tray.Alive() {
		t.Fatal("tray died after watcher GetLayout")
	}
	_ = tray.Close()
}

func nameHasOwner(conn *dbus.Conn, name string) bool {
	owner, err := conn.NameHasOwner(context.Background(), name)
	return err == nil && owner
}

type fakeSNIWatcher struct {
	conn *dbus.Conn
}

func (w *fakeSNIWatcher) RegisterStatusNotifierItem(call *dbus.Message, service string) error {
	go func() {
		dest, path := service, dbus.ObjectPath(dbusMenuPath)
		if len(service) > 0 && service[0] == '/' {
			path = dbus.ObjectPath(service)
			dest = call.Sender
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = w.conn.Object(dest, path).Call(ctx,
			dbusMenuIface+".GetLayout", int32(0), int32(-1), []string{},
		).Values()
	}()
	return nil
}

func startFakeSNIWatcher(conn *dbus.Conn) (func(), error) {
	ctx := context.Background()
	reply, err := conn.RequestName(ctx, sniWatcher, dbus.NameDoNotQueue)
	if err != nil {
		return func() {}, err
	}
	if reply != dbus.RequestNamePrimaryOwner {
		return func() {}, errString("StatusNotifierWatcher already owned")
	}
	w := &fakeSNIWatcher{conn: conn}
	if err := conn.Export(sniWatcherPath, dbus.Interface{Name: sniWatcher, Methods: map[string]any{
		"RegisterStatusNotifierItem": w.RegisterStatusNotifierItem,
	}}); err != nil {
		_, _ = conn.ReleaseName(ctx, sniWatcher)
		return func() {}, err
	}
	return func() {
		conn.Unexport(sniWatcherPath, sniWatcher)
		_, _ = conn.ReleaseName(ctx, sniWatcher)
	}, nil
}

type errString string

func (e errString) Error() string { return string(e) }
