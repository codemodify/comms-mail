package mailui

import (
	"os"
	"testing"

	"github.com/codemodify/comms-mail/mailcore"
	"goframework.io/desktop-ui/platform/platformtest"
)

// TestMain keeps every test away from the user's own files: config (the
// window's mailui.json, mail.json), data and the daemon socket all go to a
// temporary directory. Without it, tests that switch layout or density
// wrote the user's real mailui.json.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "comms-mailui-test-")
	if err != nil {
		panic(err)
	}
	// desktop-ui's own isolation first (every GOFRAMEWORK_DESKTOP_UI_*
	// switch unset, links opening nothing, the XDG and Windows folders in
	// dir), then the mail-only part over it (the same folders, the mail
	// variables, no session bus, no resolver, no secretvault).
	if err := platformtest.Isolate(dir); err != nil {
		panic(err)
	}
	if err := mailcore.IsolateTestEnv(dir); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// isolateConfig gives a test settings of its own: desktop-ui's look.json
// (XDG_CONFIG_HOME) and comms-mail's mailui.json (ConfigDir, which follows
// HOME alone, as goframework's UserPlaces does) in a folder of its own.
func isolateConfig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	isolateConfigAt(t, dir)
	return dir
}

// isolateConfigAt is isolateConfig in dir.
func isolateConfigAt(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}
