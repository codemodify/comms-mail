package mailui

import (
	"goframework.io/desktop-ui"
	"goframework.io/desktop-ui-widgets/owntheme"
	"goframework.io/desktop-ui/widget"
)

// Settings › Appearance: desktop-ui-widgets/owntheme's page (goframework
// R218): the themes in this build, one click to use one in comms-mail
// alone (theme.go), and a way back to the shared one.
func prefsAppearance(a *ui.Application) widget.Component {
	return owntheme.New(a, ThemeFile(), "comms-mail").Component()
}
