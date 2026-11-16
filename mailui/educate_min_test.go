package mailui

import (
	"slices"
	"testing"

	"goframework.io/desktop-ui"
	"goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
)

// Settings › Security › Educate has the room its picture needs at
// Settings' smallest size, and at its first keeps the picture and the
// ticks in view, what goes wrong beside it and the ports beside the steps
// — as first shown, and with everything turned on.
func TestEducateFitsSettings(t *testing.T) {
	t.Setenv("COMMS_MAIL_NO_OPEN", "1")
	cli := demoClient(t)
	for _, sz := range []struct {
		w, h   int
		pinned bool
	}{{710, 440, false}, {960, 900, true}} { // Settings' smallest, and a tall screen's (its first, 960x640, scrolls the picture as the smallest does)
		a := ui.New(ui.Options{Look: style.LightLook(), Headless: true, Scale: 1})
		w, err := a.NewWindow(platform.WindowOptions{Title: "Settings", Width: sz.w, Height: sz.h, Headless: true})
		if err != nil {
			t.Fatal(err)
		}
		w.SetContent(PrefsApp(a, w, cli, nil))
		a.PumpOnce()
		var tv *widgets.TabView
		widget.Walk(w.Content(), func(c widget.Component) {
			if v, ok := c.(*widgets.TabView); ok && tv == nil {
				tv = v
			}
		})
		page := selectTab(a, tv, "Security")
		var list *widgets.ListView
		widget.Walk(page, func(c widget.Component) {
			if v, ok := c.(*widgets.ListView); ok {
				list = v
			}
		})
		for i := 0; i < list.Count; i++ {
			if list.ItemText(i) == "Educate" {
				list.Selected = i
				list.OnSelect(i)
			}
		}
		a.PumpOnce()
		var ed *educatePage
		widget.Walk(page, func(c widget.Component) {
			if v, ok := c.(*educatePage); ok {
				ed = v
			}
		})
		if ed == nil {
			t.Fatalf("%dx%d: no Educate page", sz.w, sz.h)
		}
		if got, need := ed.scene.Bounds().Dx(), ed.scene.MinWidth(); got < need {
			t.Errorf("%dx%d: the picture has %v wide and needs %v", sz.w, sz.h, got, need)
		}
		if ed.pinned != sz.pinned || ed.beside != sz.pinned {
			t.Errorf("%dx%d: the picture pinned %v, what goes wrong beside it %v", sz.w, sz.h, ed.pinned, ed.beside)
		}
		if sz.pinned {
			// The ticks in view: inside the page, above the steps, on two
			// lines at most. They were on one until GoFramework UI
			// (goframework R179a, 2026-11-15): its wider words put DMARC,
			// the ninth, on a line of its own at 960, the picture still
			// pinned and everything in view.
			var ys []float32
			origin, steps := widget.DeviceOrigin(ed), widget.DeviceOrigin(ed.steps)
			widget.Walk(ed, func(c widget.Component) {
				if v, ok := c.(*widgets.Checkbox); ok {
					o := widget.DeviceOrigin(v)
					ys = append(ys, o.Y)
					if o.X < origin.X || o.X+float32(v.Bounds().Dx()) > origin.X+float32(ed.Bounds().Dx()) || o.Y+float32(v.Bounds().Dy()) > steps.Y {
						t.Errorf("%dx%d: a tick at %v, out of the page's view (the page at %v, %v wide; the steps at %v)", sz.w, sz.h, o, origin, ed.Bounds().Dx(), steps)
					}
				}
			})
			if lines := len(slices.Compact(slices.Sorted(slices.Values(ys)))); len(ys) != 9 || lines > 2 {
				t.Errorf("%dx%d: %d ticks on %d lines: %v", sz.w, sz.h, len(ys), lines, ys)
			}
			// The ports beside the steps, under what goes wrong.
			steps, ports, side := widget.DeviceOrigin(ed.steps), widget.DeviceOrigin(ed.ports), widget.DeviceOrigin(ed.side)
			if ports.X < steps.X+float32(ed.steps.Bounds().Dx()) || ports.Y != steps.Y || ports.X != side.X {
				t.Errorf("%dx%d: the ports at %v, the steps at %v, what goes wrong at %v", sz.w, sz.h, ports, steps, side)
			}
			// Everything turned on draws the most, and stays in view too.
			all := lesson{signed: true, encrypted: true, tls: true, mx: true, spf: true, dkim: true, dmarc: true, mtaSTS: true, dane: true}
			choose(t, a, page, all)
			a.PumpOnce()
			if !ed.pinned || !ed.beside {
				t.Errorf("%dx%d: everything on, the picture pinned %v, what goes wrong beside it %v", sz.w, sz.h, ed.pinned, ed.beside)
			}
		}
		w.Close()
	}
}
