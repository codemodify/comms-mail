//go:build linux

package mailcore

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	dbus "goframework.io/system-dbus"
	"goframework.io/system-dbus/dbustest"
)

// A bus in the test's own process (system-dbus's dbustest) with a fake
// Secret Service on it, so the keyring code runs against the real protocol
// without going near the user's keyring. The bus starts no services:
// nothing on it can be activated, so no real keyring daemon can be started
// on it by accident.

type fakeSS struct {
	conn    *dbus.Conn
	mu      sync.Mutex
	locked  bool
	dismiss bool // the unlock prompt is dismissed
	items   map[dbus.ObjectPath]*fakeItem
	next    int
}

type fakeItem struct {
	attrs map[string]string
	value []byte
}

const (
	fakeColl    = dbus.ObjectPath("/org/freedesktop/secrets/collection/login")
	fakeSession = dbus.ObjectPath("/org/freedesktop/secrets/session/1")
	fakePrompt  = dbus.ObjectPath("/org/freedesktop/secrets/prompt/1")
)

// withFakeKeyring starts the bus and the fake, and points this process's
// session bus at it. Every object is exported up front: the items live in
// a subtree below the collection, so nothing is exported from inside a
// method call.
func withFakeKeyring(t *testing.T) *fakeSS {
	t.Helper()
	bus := dbustest.New(t)
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", bus.Address())

	ctx := context.Background()
	conn, err := dbus.Connect(ctx, bus.Address())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if reply, err := conn.RequestName(ctx, ssName, dbus.NameDoNotQueue); err != nil || reply != dbus.RequestNamePrimaryOwner {
		t.Fatalf("name: %v %v", reply, err)
	}
	f := &fakeSS{conn: conn, items: map[dbus.ObjectPath]*fakeItem{}}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(conn.Export(ssPath, dbus.Interface{Name: ssService, Methods: map[string]any{
		"OpenSession": f.openSession, "ReadAlias": f.readAlias, "Unlock": f.unlock,
	}}))
	must(conn.Export(fakeColl, dbus.Interface{Name: ssCollection, Methods: map[string]any{
		"SearchItems": f.searchItems, "CreateItem": f.createItem,
	}}))
	must(conn.ExportSubtree(fakeColl, dbus.Interface{Name: ssItem, Methods: map[string]any{
		"GetSecret": f.getSecret, "Delete": f.deleteItem,
	}}))
	must(conn.ExportSubtree(fakeColl, dbus.Interface{Name: ssProps, Methods: map[string]any{"Get": f.get}}))
	must(conn.Export(fakeSession, dbus.Interface{Name: "org.freedesktop.Secret.Session", Methods: map[string]any{
		"Close": func() error { return nil },
	}}))
	must(conn.Export(fakePrompt, dbus.Interface{Name: ssPrompt, Methods: map[string]any{"Prompt": f.prompt}}))
	theKeyring.known, theKeyring.none = map[string]string{}, map[string]bool{}
	t.Cleanup(func() { theKeyring.known, theKeyring.none = map[string]string{}, map[string]bool{} })
	return f
}

func (f *fakeSS) values() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	for _, it := range f.items {
		out[it.attrs["name"]] = string(it.value)
	}
	return out
}

func (f *fakeSS) openSession(alg string, _ dbus.Variant) (dbus.Variant, dbus.ObjectPath, error) {
	if alg != "plain" {
		return dbus.MakeVariant(""), "/", errors.New("only plain")
	}
	return dbus.MakeVariant(""), fakeSession, nil
}

func (f *fakeSS) readAlias(name string) (dbus.ObjectPath, error) {
	if name != "default" {
		return "/", nil
	}
	return fakeColl, nil
}

func (f *fakeSS) unlock(objs []dbus.ObjectPath) ([]dbus.ObjectPath, dbus.ObjectPath, error) {
	return []dbus.ObjectPath{}, fakePrompt, nil
}

func (f *fakeSS) prompt(string) error {
	go func() {
		f.mu.Lock()
		dismissed := f.dismiss
		if !dismissed {
			f.locked = false
		}
		f.mu.Unlock()
		_ = f.conn.Emit(fakePrompt, ssPrompt+".Completed", dismissed, dbus.MakeVariant(""))
	}()
	return nil
}

func (f *fakeSS) searchItems(attrs map[string]string) ([]dbus.ObjectPath, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []dbus.ObjectPath{}
	for p, it := range f.items {
		match := true
		for k, v := range attrs {
			match = match && it.attrs[k] == v
		}
		if match {
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fakeSS) createItem(props map[string]dbus.Variant, sec ssSecret, replace bool) (dbus.ObjectPath, dbus.ObjectPath, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.locked {
		return "/", fakePrompt, nil
	}
	var attrs map[string]string
	if v, ok := props["org.freedesktop.Secret.Item.Attributes"]; ok {
		_ = v.Store(&attrs)
	}
	if sec.Session != fakeSession {
		return "/", "/", fmt.Errorf("unknown session %s", sec.Session)
	}
	if replace {
		for p, it := range f.items {
			if it.attrs["application"] == attrs["application"] && it.attrs["name"] == attrs["name"] {
				it.value = append([]byte(nil), sec.Value...)
				return p, "/", nil
			}
		}
	}
	f.next++
	p := dbus.ObjectPath(fmt.Sprintf("%s/%d", fakeColl, f.next))
	f.items[p] = &fakeItem{attrs: attrs, value: append([]byte(nil), sec.Value...)}
	return p, "/", nil
}

func (f *fakeSS) getSecret(call *dbus.Message, session dbus.ObjectPath) (ssSecret, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.items[call.Path]
	if it == nil || f.locked {
		return ssSecret{Session: "/", Parameters: []byte{}, Value: []byte{}}, errors.New("no such item, or locked")
	}
	return ssSecret{Session: session, Parameters: []byte{}, Value: it.value, ContentType: "text/plain"}, nil
}

func (f *fakeSS) deleteItem(call *dbus.Message) (dbus.ObjectPath, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.items, call.Path)
	return "/", nil
}

func (f *fakeSS) get(call *dbus.Message, iface, name string) (dbus.Variant, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case call.Path == fakeColl && iface == ssCollection && name == "Locked":
		return dbus.MakeVariant(f.locked), nil
	case iface == ssItem && name == "Attributes":
		if it := f.items[call.Path]; it != nil {
			return dbus.MakeVariant(it.attrs), nil
		}
	}
	return dbus.MakeVariant(""), fmt.Errorf("no property %s.%s", iface, name)
}

func TestKeyringSecretService(t *testing.T) {
	f := withFakeKeyring(t)
	if err := keyringReady(); err != nil {
		t.Fatal(err)
	}
	if err := keyringSet("pass/home/imap", "s3cret ü"); err != nil {
		t.Fatal(err)
	}
	if err := keyringSet("oauth/home", `{"accessToken":"a"}`); err != nil {
		t.Fatal(err)
	}
	if err := keyringSet("pass/home/imap", "changed"); err != nil { // replaces
		t.Fatal(err)
	}
	if got := f.values(); len(got) != 2 || got["pass/home/imap"] != "changed" {
		t.Fatalf("keyring holds %v", got)
	}
	if v, ok, err := keyringGet("pass/home/imap"); err != nil || !ok || v != "changed" {
		t.Fatalf("get: %q %v %v", v, ok, err)
	}
	if _, ok, err := keyringGet("pass/none/imap"); err != nil || ok {
		t.Fatalf("get missing: %v %v", ok, err)
	}
	names, err := keyringNames()
	if err != nil || len(names) != 2 {
		t.Fatalf("names %v %v", names, err)
	}
	if err := keyringDelete("oauth/home"); err != nil {
		t.Fatal(err)
	}
	if got := f.values(); len(got) != 1 {
		t.Fatalf("after delete %v", got)
	}

	// Locked: nothing is read or written, and nothing prompts on its own.
	f.mu.Lock()
	f.locked = true
	f.mu.Unlock()
	if err := keyringReady(); !errors.Is(err, ErrLocked) {
		t.Fatalf("ready while locked: %v", err)
	}
	if _, _, err := keyringGet("pass/home/imap"); !errors.Is(err, ErrLocked) {
		t.Fatalf("get while locked: %v", err)
	}
	// A dismissed prompt leaves it locked; an answered one unlocks it.
	setDismiss := func(on bool) { // the prompt reads it on its own goroutine
		f.mu.Lock()
		f.dismiss = on
		f.mu.Unlock()
	}
	setDismiss(true)
	if err := keyringUnlock(); err == nil {
		t.Fatal("a dismissed prompt unlocked the keyring")
	}
	setDismiss(false)
	if err := keyringUnlock(); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := keyringGet("pass/home/imap"); err != nil || !ok || v != "changed" {
		t.Fatalf("after unlock: %q %v %v", v, ok, err)
	}
}

// With no keyring on the bus, it says so.
func TestKeyringMissing(t *testing.T) {
	if err := keyringReady(); err == nil {
		t.Fatal("a keyring was found where there is none")
	}
}
