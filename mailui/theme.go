package mailui

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/codemodify/comms-mail/mailcore"
	"goframework.io/desktop-ui"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
)

// The look. comms-mail follows the theme set for every desktop-ui app —
// ~/.config/goframework-desktop-ui/look.json (style.AppearancePath), what
// desktop-ui's settings application writes — unless a theme of its own is
// chosen in Settings › Appearance (goframework R218's
// desktop-ui-widgets/owntheme). That choice is desktop-ui's application
// level of the theme cascade (ui.Options.Theme, Application.SetTheme),
// kept in comms-mail-gui-theme.json beside mailui.json; corners, icons and
// fonts the pick leaves out still come from look.json, and follow it when
// it changes; no other application is touched. A theme needs its engine in
// the build (desktop-ui's engines are chosen by import): comms-mail
// imports every one (desktop.go).

// themeFileName is the window's own theme, in ConfigDir.
const themeFileName = "comms-mail-gui-theme.json"

// ThemeFile is where the window keeps its own theme:
// ~/.config/comms-mail/comms-mail-gui-theme.json on Linux.
func ThemeFile() string { return filepath.Join(mailcore.ConfigDir(), themeFileName) }

// DefaultThemePack is the window's theme while none is picked: Breeze
// light (the owner, 2026-11-20; every suite app's default). mailui links
// every theme (desktop-ui-themes-all), so it is always there.
const DefaultThemePack = "breeze6"

// StartTheme is the theme the window starts with: the one ThemeFile keeps
// (a kept "Use the shared theme", {}, follows look.json), else
// DefaultThemePack. A pick kept by an older comms-mail in mailui.json
// ("theme") moves to ThemeFile the first time.
func StartTheme() style.ThemeOverride {
	path := ThemeFile()
	if _, err := os.Stat(path); err == nil {
		t, _ := style.LoadThemeOverride(path)
		return t
	}
	p := loadChromePrefs()
	name := strings.TrimSpace(p.Theme)
	if name == "" {
		// nothing picked: Breeze light, whatever look.json says (the
		// owner, 2026-11-20); "Use the shared theme" keeps {} and look.json
		// rules from then on
		return style.ThemeOverride{Pack: DefaultThemePack}
	}
	t := style.ThemeOverride{Pack: name}
	if style.SaveThemeOverride(path, t) == nil {
		p.Theme = ""
		saveChromePrefs(p)
	}
	return t
}

// noWindowMenu leaves the window-menu button out of the caption of every
// comms-mail window the toolkit draws a frame for. The menu itself is still
// a right click on the caption. The choice is comms-mail's own: look.json's
// "hideWindowMenu", applied again whenever the file changes, does not undo
// it.
func noWindowMenu(a *ui.Application) {
	if a == nil {
		return
	}
	a.SetHideWindowMenu(true)
}

// newWindow opens every comms-mail window (the main one aside, which
// cmd/comms-mail-gui makes before Start), with no window-menu button however it
// was reached: the choice is the application's, so saying it again is
// free, and no window depends on Start or Open having run first.
func newWindow(a *ui.Application, opts platform.WindowOptions) (*ui.Window, error) {
	noWindowMenu(a)
	return a.NewWindow(opts)
}
