package mailui

import (
	"goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/widget"
)

// confirmLoss asks a question whose Yes loses something: No is the
// default, with the focus, pressed by Return (goframework R211), and Yes
// keeps the accent of the dialog's main action (the owner, 2026-11-20:
// "Delete keeps its accent colour"). widgets.DefaultButton(ResultNo)
// draws No as the main action instead and Yes plain (desktop-ui-widgets
// messagebox.go, actionButtons: Primary follows the default): the faces
// are set back here, the default left as it is (a framework row).
func confirmLoss(from widget.Component, title, message string, on func(bool)) *widgets.MessageBox {
	mb := widgets.Confirm(from, title, message, on, widgets.DefaultButton(widgets.ResultNo))
	keepActionAccent(mb, "Yes", "No")
	return mb
}

// keepActionAccent draws the action button in the accent and the safe
// one plain, the safe one still the default (Button.SetDefault).
func keepActionAccent(mb *widgets.MessageBox, action, safe string) {
	if mb == nil {
		return
	}
	widget.Walk(mb.Overlay(), func(c widget.Component) {
		if b, ok := c.(*widgets.Button); ok {
			switch b.Text {
			case action:
				b.Primary = true
				b.SetDefault(false)
			case safe:
				b.Primary = false
				b.SetDefault(true)
			}
		}
	})
}
