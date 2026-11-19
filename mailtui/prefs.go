package mailtui

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/codemodify/comms-mail/mailcore"
	"goframework.io/terminal-ui-widgets/owntheme"
)

// tuiPrefs are the terminal's own choices, as the window keeps its own in
// mailui.json: the look (Light, the default, or Dark: the owner,
// 2026-11-18) and View's (layout, table or cards, density, threaded,
// muted threads hidden), and the invitation card's Less / More. Kept in
// comms-mail-tui.json beside mail.json.
type tuiPrefs struct {
	Dark          bool `json:"dark,omitempty"`
	Classic       bool `json:"classic,omitempty"`
	Cards         bool `json:"cards,omitempty"`
	Density       int  `json:"density,omitempty"`
	Threaded      bool `json:"threaded,omitempty"`
	HideMuted     bool `json:"hideMuted,omitempty"`
	InviteCompact bool `json:"inviteCompact,omitempty"`
}

// The densities.
const (
	densityDefault = iota
	densityCompact
	densityRelaxed
)

func prefsPath() string {
	return filepath.Join(filepath.Dir(mailcore.ConfigPath()), "comms-mail-tui.json")
}

func loadPrefs() tuiPrefs {
	var p tuiPrefs
	if b, err := os.ReadFile(prefsPath()); err == nil {
		_ = json.Unmarshal(b, &p)
	}
	return p
}

func (u *UI) savePrefs() {
	b, err := json.MarshalIndent(u.prefs, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(prefsPath()), 0o700); err != nil {
		return
	}
	if err := mailcore.WriteFileAtomic(prefsPath(), append(b, '\n'), 0o600); err != nil {
		u.say("Settings: " + err.Error())
	}
}

// themeName is the look kept, as terminal-ui-widgets/owntheme names it.
func (p tuiPrefs) themeName() string {
	if p.Dark {
		return owntheme.Dark
	}
	return owntheme.Light
}

// applyTheme is Light or Dark (owntheme's, goframework R301).
func (u *UI) applyTheme() { u.app.SetTheme(owntheme.Theme(u.prefs.themeName())) }
