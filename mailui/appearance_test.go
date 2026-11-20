package mailui

import (
	"os"
	"testing"

	"goframework.io/desktop-ui"
	"goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
)

// Settings › Appearance lists the themes in the build; picking one gives
// comms-mail that theme alone, kept in its own file — look.json, shared
// with every desktop-ui app, is not touched, and a change to it later does
// not undo the pick — and "Use the shared theme" goes back to following it.
func TestAppearanceTabGivesCommsMailItsOwnTheme(t *testing.T) {
	isolateConfig(t)
	if err := style.SaveAppearance(style.Appearance{Theme: style.ThemeDark}); err != nil {
		t.Fatal(err)
	}
	shared := style.LoadAppearance()
	_, a, _, stop := openMailLookSession(t, style.PreferredLook(), true, AppOptions{})
	defer stop()

	w, err := a.NewWindow(platform.WindowOptions{Title: "Settings", Width: 700, Height: 560, Headless: true})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	w.SetContent(prefsAppearance(a))
	a.PumpOnce()
	var table *widgets.TableView
	var follow *widgets.Button
	widget.Walk(w.Content(), func(c widget.Component) {
		switch v := c.(type) {
		case *widgets.TableView:
			table = v
		case *widgets.Button:
			follow = v
		}
	})
	if table == nil || follow == nil || table.RowCount != len(style.ListThemes()) || table.RowCount < 2 {
		t.Fatalf("the list: %v rows of %d themes", table, len(style.ListThemes()))
	}
	if follow.Enabled() {
		t.Fatal("\"use the shared theme\" is on while comms-mail already follows it")
	}

	light := -1
	for i, p := range style.ListThemes() { // the list's order, unsorted
		if p.Name == "light" {
			light = i
		}
	}
	if light < 0 {
		t.Fatal("no Light theme in the list")
	}
	table.Selected = light
	table.OnSelect(light)
	a.PumpOnce()
	if a.Theme().Pack != "light" || style.LookAppearance(a.Look()).Name != "light" {
		t.Fatalf("own %q, live %q", a.Theme().Pack, style.LookAppearance(a.Look()).Name)
	}
	if kept, err := style.LoadThemeOverride(ThemeFile()); err != nil || kept.Pack != "light" {
		t.Fatalf("kept %+v, %v", kept, err)
	}
	if got := style.LoadAppearance(); got != shared {
		t.Fatalf("look.json changed: %+v", got)
	}
	if !follow.Enabled() {
		t.Fatal("no way back to the shared theme")
	}

	// desktop-ui's settings application changes the shared theme: comms-mail keeps its own.
	if err := style.SaveAppearance(style.Appearance{Theme: style.ThemeDark, Corners: style.CornersSquare}); err != nil {
		t.Fatal(err)
	}
	a.ReloadPreferredLook()
	a.PumpOnce()
	if got := style.LookAppearance(a.Look()).Name; got != "light" {
		t.Fatalf("a change to look.json replaced comms-mail's own theme with %q", got)
	}

	follow.OnClick()
	a.PumpOnce()
	if a.Theme().Pack != "" || style.LookAppearance(a.Look()).Name != "dark" {
		t.Fatalf("after following again: own %q, live %q", a.Theme().Pack, style.LookAppearance(a.Look()).Name)
	}
	if kept, err := style.LoadThemeOverride(ThemeFile()); err != nil || kept.Pack != "" {
		t.Fatalf("kept after following again %+v, %v", kept, err)
	}
}

// With no theme file comms-mail starts in Breeze light, over a dark
// look.json too (the owner, 2026-11-20); a pick an older comms-mail kept
// in mailui.json ("theme") moves to the theme file once and is worn at
// the start; a kept file wins from then on, a kept shared theme ({})
// following look.json.
func TestStartThemeMovesTheOldPickOnce(t *testing.T) {
	isolateConfig(t)
	if got := StartTheme(); got.Pack != DefaultThemePack {
		t.Fatalf("no file, no old pick: %+v", got)
	}
	if err := style.SaveAppearance(style.Appearance{Theme: style.ThemeDark}); err != nil {
		t.Fatal(err)
	}
	if a := ui.New(ui.Options{Theme: StartTheme(), Headless: true, Scale: 1}); a.Appearance().Name != DefaultThemePack || a.Appearance().Theme == style.ThemeDark {
		t.Fatalf("no file over a dark look.json: %q (%s)", a.Appearance().Name, a.Appearance().Theme)
	}
	if _, err := os.Stat(ThemeFile()); err == nil {
		t.Fatal("a theme file written with nothing to keep")
	}

	saveChromePrefs(ChromePrefs{Theme: "next-night", Density: "compact"})
	if got := StartTheme(); got.Pack != "next-night" {
		t.Fatalf("the old pick: %+v", got)
	}
	if kept, err := style.LoadThemeOverride(ThemeFile()); err != nil || kept.Pack != "next-night" {
		t.Fatalf("not moved: %+v, %v", kept, err)
	}
	if p := loadChromePrefs(); p.Theme != "" || p.Density != "compact" {
		t.Fatalf("mailui.json after the move: %+v", p)
	}

	// The file wins over whatever mailui.json says, a shared theme ("") too.
	if err := style.SaveThemeOverride(ThemeFile(), style.ThemeOverride{}); err != nil {
		t.Fatal(err)
	}
	saveChromePrefs(ChromePrefs{Theme: "win95"})
	if got := StartTheme(); !got.Empty() {
		t.Fatalf("a kept shared theme: %+v", got)
	}

	// The application starts in it, over look.json.
	if err := style.SaveAppearance(style.Appearance{Theme: style.ThemeDark}); err != nil {
		t.Fatal(err)
	}
	if err := style.SaveThemeOverride(ThemeFile(), style.ThemeOverride{Pack: "light"}); err != nil {
		t.Fatal(err)
	}
	a := ui.New(ui.Options{Theme: StartTheme(), Headless: true, Scale: 1})
	if got := a.Appearance().Name; got != "light" {
		t.Fatalf("started in %q", got)
	}
}
