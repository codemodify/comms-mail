package mailui

import (
	"fmt"
	"strings"

	"github.com/codemodify/comms-mail/mailcore"
	"goframework.io/desktop-ui"
	"goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
)

// OpenMessageSource is Thunderbird View → Message Source (Ctrl+U):
// a read-only, selectable, GoFramework Code window of the stored RFC822.
func OpenMessageSource(a *ui.Application, msg mailcore.Message, rfc822 string) (*ui.Window, error) {
	title := "Message Source"
	if subj := strings.TrimSpace(msg.Subject); subj != "" {
		title = "Message Source: " + subj
	}
	win, err := newWindow(a, platform.WindowOptions{
		Title: title, Width: 820, Height: 640, MinWidth: 480, MinHeight: 320,
	})
	if err != nil {
		return nil, err
	}
	setContent(win, MessageSourceApp(win, msg, rfc822))
	return win, nil
}

// MessageSourceApp is the source window chrome.
func MessageSourceApp(win *ui.Window, msg mailcore.Message, rfc822 string) widget.Component {
	body := widgets.NewMonoTextView(rfc822, "No source")
	status := widgets.NewStatusBar(
		fmt.Sprintf("%d bytes", len(rfc822)),
		string(msg.ID),
	)
	menubar := widgets.NewMenuBar(
		widgets.NewMenu("&File",
			iconItem(style.IconClose, "&Close Window", "Ctrl+W", func() { win.Close() }),
		),
		widgets.NewMenu("&Edit",
			widgets.ItemAccel("Select &All", "Ctrl+A", func() {
				body.SetSelection(0, len([]rune(body.Text)))
			}),
		),
		widgets.NewMenu("&Help",
			widgets.ItemIcon(style.IconInfo, "About Message Source", func() {
				widgets.Info(win.Content(), "Message Source",
					"Raw RFC822 as stored by comms-maild (IMAP FETCH / .eml).\n"+
						"GoFramework Code, read-only, selectable.",
					nil)
			}),
		),
	)
	bodyPad := widgets.NewPad(8, body)
	root := widgets.NewColumn(
		menubar,
		widgets.NewTitleBar(titleFromSource(msg), "Message source"),
		bodyPad,
		status,
	).WithGap(0)
	root.AddFlex(bodyPad, 1)
	return root
}

func titleFromSource(msg mailcore.Message) string {
	if s := strings.TrimSpace(msg.Subject); s != "" {
		return s
	}
	return "Message Source"
}
