package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codemodify/comms-mail/mailcore"
	"goframework.io/cliflags"
	httpserver "goframework.io/networking-http-server"
	disk "goframework.io/vfs-source-disk"
)

// --sign-in, on the server or on link and open, turns sign-in on; so does
// "signIn": true in the config file, or the environment's
// COMMS_MAIL_WUI_SIGNIN; off without any (the default, the
// owner 2026-11-14).
func TestSignInSettings(t *testing.T) {
	build := func() (*cliflags.Command, error) {
		root := &cliflags.Command{Name: Name, Flags: &Flags{}, Handler: func(*cliflags.Invocation) error { return nil }}
		err := root.AddCommand(&cliflags.Command{Name: "open", Handler: func(*cliflags.Invocation) error { return nil }})
		return root, err
	}
	for _, test := range []struct {
		args []string
		on   bool
	}{
		{nil, false}, {[]string{"open"}, false}, {[]string{"--sign-in"}, true}, {[]string{"--sign-in", "open"}, true}, {[]string{"open", "--sign-in"}, true},
	} {
		invocation, err := cliflags.Parse(build, test.args)
		if err != nil {
			t.Fatalf("%q: %v", test.args, err)
		}
		if got := settingsOf(invocation).SignIn; got != test.on {
			t.Errorf("%q: sign-in %v, want %v", test.args, got, test.on)
		}
	}

	folder := t.TempDir()
	if file, err := loadFileConfig(folder); err != nil || file.SignIn {
		t.Errorf("no config file: %+v %v, want sign-in off", file, err)
	}
	if err := os.WriteFile(filepath.Join(folder, Name+".json"), []byte(`{"signIn": true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if file, err := loadFileConfig(folder); err != nil || !file.SignIn {
		t.Errorf(`"signIn": true: %+v %v`, file, err)
	}
	t.Setenv("COMMS_MAIL_WUI_SIGNIN", "false")
	if file, err := loadFileConfig(folder); err != nil || file.SignIn {
		t.Errorf("the environment's false over the file: %+v %v", file, err)
	}
}

// captured runs do with os.Stdout going to a pipe, and returns what it
// printed.
func captured(t *testing.T, do func() error) string {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Stdout
	os.Stdout = writer
	failed := do()
	os.Stdout = saved
	writer.Close()
	data, _ := io.ReadAll(reader)
	if failed != nil {
		t.Fatal(failed)
	}
	return string(data)
}

// link and open with sign-in off give the page's plain address (no key
// made); with sign-in on, a launch link and the key beside the socket.
func TestTheLinkCommandsBothWays(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "run", "comms-maild.sock")
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		t.Fatal(err)
	}
	var opened []string
	saved := openBrowser
	openBrowser = func(address string) error { opened = append(opened, address); return nil }
	defer func() { openBrowser = saved }()

	off := settings{Flags: Flags{Listen: "0.0.0.0:47785", Socket: socket}}
	if got := captured(t, func() error { return give(false, off, disk.Places{}) }); got != "http://127.0.0.1:47785/\n" {
		t.Errorf("link with sign-in off: %q", got)
	}
	if err := give(true, off, disk.Places{}); err != nil || len(opened) != 1 || opened[0] != "http://127.0.0.1:47785/" {
		t.Errorf("open with sign-in off: %v %q", err, opened)
	}
	if _, err := os.Stat(mailcore.RuntimeFile(socket, KeyName)); !os.IsNotExist(err) {
		t.Errorf("the key with sign-in off: %v, want none made", err)
	}

	on := settings{Flags: Flags{Listen: "127.0.0.1:47785", Socket: socket, SignIn: true}}
	if got := captured(t, func() error { return give(false, on, disk.Places{}) }); !strings.HasPrefix(got, "http://127.0.0.1:47785/?"+httpserver.LaunchParameter+"=") {
		t.Errorf("link with sign-in on: %q", got)
	}
	if _, err := os.Stat(mailcore.RuntimeFile(socket, KeyName)); err != nil {
		t.Errorf("the key with sign-in on: %v", err)
	}
}
