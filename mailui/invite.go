package mailui

import (
	"fmt"
	"strings"
	"time"

	"github.com/codemodify/comms-mail/internal/mailwords"
	"github.com/codemodify/comms-mail/mailcore"
	widgets "goframework.io/desktop-ui-widgets"
)

// inviteCard shows the calendar invitation a message carries, above its
// body: what, when, where and who, and this user's answer, with Accept /
// Maybe / Decline when the invite asks for one. The answer goes to the
// organizer as an iTIP reply — with a note, or not at all when "Tell the
// organizer" is off. A cancellation, or a guest's reply to an invite this
// user sent, shows what it says with no buttons; a guest's proposal of a
// new time can be declined. Open in Calendar hands the event to the
// desktop's calendar. Less / More folds the guest list and the options
// away, for every card, so the message body keeps its room.
type inviteCard struct {
	s                      *session
	view                   *widgets.Panel
	what, when, who        *widgets.Label
	state                  *widgets.Label
	btns                   *widgets.Wrap
	accept, maybe, decline *widgets.Button
	declineCounter         *widgets.Button
	openCal, more          *widgets.Button
	opts                   *widgets.FlexBox // tell / answer as / note
	tell                   *widgets.Checkbox
	note                   *widgets.TextField
	asLabel                *widgets.Label
	as                     *widgets.ComboBox
	idents                 []mailcore.Identity
	id                     mailcore.MessageID // the message shown or loading
	inv                    mailcore.Invite
	gen                    uint64
	now                    func() time.Time
	sending                bool
}

func newInviteCard(s *session) *inviteCard {
	c := &inviteCard{s: s, now: time.Now}
	// The title has a line of its own, above the details and the answers.
	c.what = wrapLabel("")
	c.what.Title = true
	c.when = wrapLabel("")
	c.who = wrapLabel("")
	c.state = wrapLabel("")
	// Yes / Maybe / No, as calendars put it: short enough for a narrow
	// reading pane.
	c.accept = newButton("Yes", func() { c.answer(mailcore.PartStatAccepted) })
	c.accept.Tip = "Accept"
	c.maybe = newButton("Maybe", func() { c.answer(mailcore.PartStatTentative) })
	c.maybe.Tip = "Accept tentatively"
	c.decline = newButton("No", func() { c.answer(mailcore.PartStatDeclined) })
	c.decline.Tip = "Decline"
	c.declineCounter = newButton("Decline Proposal", func() { c.answer("DECLINECOUNTER") })
	// The answers and the tools fold onto another line in a narrow pane.
	c.btns = foldRow(c.accept, c.maybe, c.decline, c.declineCounter)
	c.openCal = newButton("Open in Calendar", c.openInCalendar)
	c.openCal.Tip = "Hand the event to your calendar application"
	c.more = newButton("Less", func() {
		s.inviteCompact = !s.inviteCompact
		s.inviteLayoutChanged()
		s.persistChrome() // remembered across restarts
	})
	c.tell = widgets.NewCheckbox("Tell the organizer", true, nil)
	c.note = widgets.NewTextField("", "Add a note (optional)", nil)
	c.asLabel = widgets.NewLabel("Answer as")
	c.as = widgets.NewComboBox(nil, 0, nil)
	c.opts = widgets.NewColumn(widgets.NewRow(c.tell, c.asLabel, c.as).WithGap(8), c.note).WithGap(4)
	tools := foldRow(c.openCal, c.more)
	c.view = widgets.NewPanel("", c.what, c.when, c.who, c.opts, c.state, c.btns, tools)
	c.view.Content().WithGap(4)
	c.view.SetAccessibleName("Calendar invitation")
	c.view.SetVisible(false)
	return c
}

// show asks the daemon for m's invitation when m has a calendar part, and
// hides the card otherwise. Showing the message already shown (the list
// row, then the fully loaded message) keeps what is there.
func (c *inviteCard) show(m mailcore.Message) {
	if m.ID != "" && m.ID == c.id {
		return
	}
	c.clear()
	if !mailcore.HasInvitePart(m) || c.s.cli == nil {
		return
	}
	c.id = m.ID
	gen := c.gen
	id := m.ID
	c.s.async(func() (any, error) {
		inv, err := c.s.cli.Invite(id)
		if err != nil || inv == nil {
			return nil, err
		}
		idents, _ := c.s.cli.Identities("")
		return inviteLoad{inv: *inv, idents: idents}, nil
	}, func(v any, err error) {
		if gen != c.gen || err != nil || v == nil {
			return
		}
		l := v.(inviteLoad)
		c.idents = l.idents
		c.note.SetText("")
		c.tell.SetChecked(true)
		c.set(l.inv)
	})
}

type inviteLoad struct {
	inv    mailcore.Invite
	idents []mailcore.Identity
}

// clear hides the card and drops a load in flight.
func (c *inviteCard) clear() {
	c.gen++
	c.id = ""
	c.inv = mailcore.Invite{}
	c.sending = false
	c.view.SetVisible(false)
}

// set fills the card from inv.
func (c *inviteCard) set(inv mailcore.Invite) {
	c.inv = inv
	summary := strings.TrimSpace(inv.Summary)
	if summary == "" {
		summary = "(untitled event)"
	}
	compact := c.s.inviteCompact
	c.what.SetText(inviteHeading(inv) + ": " + summary)
	c.when.SetText(inviteWhen(inv, time.Local))
	c.who.SetText(inviteWho(inv))
	c.who.SetVisible(!compact)
	state := inviteState(inv, c.now())
	if inv.Note != "" {
		state += " " + inv.Note
	}
	c.state.SetText(state)
	c.more.Text = "Less"
	if compact {
		c.more.Text = "More"
	}
	c.more.Icon = actionIcon(c.more.Text)
	c.more.RequestLayout()
	c.openCal.SetVisible(inv.PartID != "" && inv.Method != "CANCEL" && inv.Method != "REPLY" &&
		inv.Method != "COUNTER" && inv.Method != "DECLINECOUNTER")

	needs := inv.NeedsReply()
	counter := inv.Method == "COUNTER" && inv.Answer != "DECLINECOUNTER"
	c.btns.SetVisible(needs || counter)
	for _, b := range []struct {
		btn *widgets.Button
		ps  string
	}{{c.accept, mailcore.PartStatAccepted}, {c.maybe, mailcore.PartStatTentative}, {c.decline, mailcore.PartStatDeclined}} {
		// The answer already given is not offered again.
		b.btn.SetVisible(needs)
		b.btn.SetEnabled(needs && !c.sending && inv.Answer != b.ps)
		b.btn.Primary = b.ps == mailcore.PartStatAccepted && inv.Answer != b.ps
	}
	c.declineCounter.SetVisible(counter)
	c.declineCounter.SetEnabled(counter && !c.sending)

	// Options: whether to tell the organizer, who answers when none of
	// the user's addresses is invited, and a note.
	pickIdentity := needs && inv.You == "" && len(c.idents) > 1
	if pickIdentity && len(c.as.Items) != len(c.idents) {
		items := make([]string, len(c.idents))
		for i, id := range c.idents {
			items[i] = id.DisplayFrom()
		}
		c.as.Items, c.as.Selected = items, 0
	}
	c.as.SetVisible(pickIdentity)
	c.asLabel.SetVisible(pickIdentity)
	c.tell.SetVisible(needs)
	c.opts.SetVisible(!compact && (needs || counter))
	c.view.SetVisible(true)
	c.view.RequestLayout()
	c.view.Invalidate()
}

// answer sends ps (or, with Tell the organizer off, only keeps it) and
// shows the result.
func (c *inviteCard) answer(ps string) {
	if c.id == "" || c.sending || c.s.cli == nil {
		return
	}
	id, inv := c.id, c.inv
	gen := c.gen
	ans := mailcore.InviteAnswer{PartStat: ps, Comment: strings.TrimSpace(c.note.Text)}
	if ps != "DECLINECOUNTER" && c.tell.Visible() && !c.tell.Checked {
		ans.NoSend = true
	}
	if c.as.Visible() && c.as.Selected >= 0 && c.as.Selected < len(c.idents) {
		ans.IdentityID = c.idents[c.as.Selected].ID
	}
	c.sending = true
	c.set(inv)
	switch {
	case ans.NoSend:
		c.state.SetText("Keeping your answer…")
	case ps == "DECLINECOUNTER":
		c.state.SetText("Telling the guest…")
	default:
		c.state.SetText("Sending your answer to " + organizerName(inv) + "…")
	}
	c.s.async(func() (any, error) {
		return c.s.cli.AnswerInvite(id, ans)
	}, func(v any, err error) {
		if gen != c.gen {
			return
		}
		c.sending = false
		if err != nil {
			c.set(inv)
			widgets.Warn(c.s.win.Content(), "Invitation", "Your answer was not sent.\n\n"+err.Error(), nil)
			return
		}
		got := v.(mailcore.Invite)
		c.note.SetText("")
		c.set(got)
		switch {
		case ps == "DECLINECOUNTER":
			c.s.mark("Declined the proposed time for “" + got.Summary + "”")
		case ans.NoSend:
			c.s.mark(fmt.Sprintf("You %s “%s” — %s was not told.", mailcore.PartStatWords(ps), got.Summary, organizerName(got)))
		default:
			c.s.mark(fmt.Sprintf("You %s “%s” — %s was told.", mailcore.PartStatWords(ps), got.Summary, organizerName(got)))
		}
		c.s.inviteAnswered(c, got)
	})
}

// openInCalendar hands the invite's calendar object to the desktop, whose
// calendar application imports it.
func (c *inviteCard) openInCalendar() {
	inv := c.inv
	if inv.MessageID == "" || inv.PartID == "" {
		return
	}
	c.s.async(func() (any, error) {
		return c.s.cli.OpenPart(inv.MessageID, inv.PartID)
	}, func(_ any, err error) {
		if err != nil {
			widgets.Warn(c.s.win.Content(), "Open in Calendar", err.Error(), nil)
			return
		}
		c.s.mark("Opened “" + inv.Summary + "” in your calendar application")
	})
}

// inviteLayoutChanged re-lays every card after Less / More.
func (s *session) inviteLayoutChanged() {
	for _, c := range s.inviteCards() {
		if c.inv.UID != "" {
			c.set(c.inv)
		}
	}
}

func (s *session) inviteCards() []*inviteCard {
	var cards []*inviteCard
	if s.rd != nil {
		cards = append(cards, s.rd.invite)
	}
	if s.tabs != nil {
		for i := 1; i < s.tabs.Len(); i++ {
			if mt, ok := s.tabs.Tab(i).Data.(*messageTab); ok {
				cards = append(cards, mt.rd.invite)
			}
		}
	}
	return cards
}

// inviteAnswered updates the other cards showing the same invitation (the
// reading pane and a message tab).
func (s *session) inviteAnswered(from *inviteCard, inv mailcore.Invite) {
	for _, c := range s.inviteCards() {
		if c != nil && c != from && c.id == inv.MessageID && c.inv.UID != "" {
			c.set(inv)
		}
	}
}

func inviteHeading(inv mailcore.Invite) string { return mailwords.Heading(inv) }

func inviteWhen(inv mailcore.Invite, loc *time.Location) string { return mailwords.When(inv, loc) }

func inviteWho(inv mailcore.Invite) string { return mailwords.Who(inv) }

func organizerName(inv mailcore.Invite) string { return mailwords.Organizer(inv) }

func inviteState(inv mailcore.Invite, now time.Time) string { return mailwords.State(inv, now) }
