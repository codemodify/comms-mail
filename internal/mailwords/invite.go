// Package mailwords is words the three front ends share: what a
// calendar invitation says (its heading, its time, its people, the answer
// given), so the window, the terminal and the web page say it alike.
package mailwords

import (
	"fmt"
	"strings"
	"time"

	"github.com/codemodify/comms-mail/mailcore"
)

// Summary is the event's name, "(untitled event)" without one.
func Summary(inv mailcore.Invite) string {
	if s := strings.TrimSpace(inv.Summary); s != "" {
		return s
	}
	return "(untitled event)"
}

// CanOpenInCalendar says whether Open in Calendar is offered: an event
// with a calendar part, not a cancellation, a reply or a proposal.
func CanOpenInCalendar(inv mailcore.Invite) bool {
	return inv.PartID != "" && inv.Method != "CANCEL" && inv.Method != "REPLY" &&
		inv.Method != "COUNTER" && inv.Method != "DECLINECOUNTER"
}

// Answered is what the status line says once an answer went: ps the
// answer, noSend when the organizer was not told.
func Answered(ps string, noSend bool, got mailcore.Invite) string {
	switch {
	case ps == "DECLINECOUNTER":
		return "Declined the proposed time for “" + got.Summary + "”"
	case noSend:
		return fmt.Sprintf("You %s “%s” — %s was not told.", mailcore.PartStatWords(ps), got.Summary, Organizer(got))
	}
	return fmt.Sprintf("You %s “%s” — %s was told.", mailcore.PartStatWords(ps), got.Summary, Organizer(got))
}

// Sending is the state line while an answer goes.
func Sending(ps string, noSend bool, inv mailcore.Invite) string {
	switch {
	case noSend:
		return "Keeping your answer…"
	case ps == "DECLINECOUNTER":
		return "Telling the guest…"
	}
	return "Sending your answer to " + Organizer(inv) + "…"
}

// Heading names what kind of calendar message this is.
func Heading(inv mailcore.Invite) string {
	switch {
	case inv.Method == "CANCEL" || inv.Status == "CANCELLED":
		return "Cancelled event"
	case inv.Method == "REPLY":
		return "Invitation reply"
	case inv.Method == "COUNTER":
		return "New time proposed"
	case inv.Method == "DECLINECOUNTER":
		return "Proposal declined"
	case inv.Method == "PUBLISH":
		return "Event"
	case inv.Sequence > 0:
		return "Updated invitation"
	}
	return "Invitation"
}

// When is the event's time in loc — "Tue 15 Sep 2026, 10:00 – 11:00
// CEST", or an all-day date or range — and place, and how it repeats.
func When(inv mailcore.Invite, loc *time.Location) string {
	if inv.Start.IsZero() {
		return "Time not given"
	}
	var when string
	if inv.AllDay {
		start, end := inv.Start.UTC(), inv.End.UTC().AddDate(0, 0, -1)
		if !end.After(start) {
			when = start.Format("Mon 2 Jan 2006") + " (all day)"
		} else {
			when = start.Format("Mon 2 Jan") + " – " + end.Format("Mon 2 Jan 2006") + " (all day)"
		}
	} else {
		start, end := inv.Start.In(loc), inv.End.In(loc)
		switch {
		case !end.After(start):
			when = start.Format("Mon 2 Jan 2006, 15:04 MST")
		case sameDay(start, end):
			when = start.Format("Mon 2 Jan 2006, 15:04") + " – " + end.Format("15:04 MST")
		default:
			when = start.Format("Mon 2 Jan 2006, 15:04") + " – " + end.Format("Mon 2 Jan 2006, 15:04 MST")
		}
	}
	if loc := strings.TrimSpace(inv.Location); loc != "" {
		when += "  ·  " + loc
	}
	if inv.Repeats != "" {
		when += "\n" + inv.Repeats
	}
	if inv.RecurrenceID != "" {
		when += "\n(one occurrence of a repeating event)"
	}
	return when
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// Who is the organizer and the guests with how each answered.
func Who(inv mailcore.Invite) string {
	var b strings.Builder
	if inv.Organizer.Email != "" {
		b.WriteString("Organizer: " + Organizer(inv))
	}
	if inv.Method == "REPLY" || len(inv.Attendees) == 0 {
		return b.String()
	}
	var names []string
	for _, a := range inv.Attendees {
		n := a.Name
		if n == "" {
			n = a.Email
		}
		if strings.EqualFold(a.Email, inv.You) {
			n += " (you)"
		}
		names = append(names, n+partStatMark(a.PartStat))
	}
	const show = 6
	if len(names) > show {
		counts := map[string]int{}
		for _, a := range inv.Attendees {
			counts[a.PartStat]++
		}
		names = append(names[:show], fmt.Sprintf("and %d more (%d yes, %d maybe, %d no)", len(names)-show,
			counts[mailcore.PartStatAccepted], counts[mailcore.PartStatTentative], counts[mailcore.PartStatDeclined]))
	}
	if b.Len() > 0 {
		b.WriteString("\n")
	}
	b.WriteString("Guests: " + strings.Join(names, ", "))
	return b.String()
}

// partStatMark is an attendee's answer after their name. Words, not
// check marks: marks are icons, and this is a line of text.
func partStatMark(ps string) string {
	switch ps {
	case mailcore.PartStatAccepted:
		return " (yes)"
	case mailcore.PartStatTentative:
		return " (maybe)"
	case mailcore.PartStatDeclined:
		return " (no)"
	}
	return ""
}

// Organizer is who organized the event, by name where it has one.
func Organizer(inv mailcore.Invite) string {
	if inv.Organizer.Name != "" {
		return inv.Organizer.Name
	}
	if inv.Organizer.Email != "" {
		return inv.Organizer.Email
	}
	return "the organizer"
}

// State is the line under the details: this user's answer, what a
// cancellation or reply says, or the question.
func State(inv mailcore.Invite, now time.Time) string {
	var s string
	switch {
	case inv.Method == "CANCEL" || inv.Status == "CANCELLED":
		s = Organizer(inv) + " cancelled this event."
	case inv.Method == "REPLY":
		if len(inv.Attendees) == 0 {
			return "A reply to your invitation."
		}
		a := inv.Attendees[0]
		who := a.Name
		if who == "" {
			who = a.Email
		}
		return fmt.Sprintf("%s %s your invitation.", who, mailcore.PartStatWords(a.PartStat))
	case inv.Method == "COUNTER":
		who := "A guest"
		if len(inv.Attendees) > 0 {
			who = firstNonEmpty(inv.Attendees[0].Name, inv.Attendees[0].Email)
		}
		if inv.Answer == "DECLINECOUNTER" {
			return "You declined " + who + "'s proposed time."
		}
		return who + " proposes the time above. To take it, change the event in your calendar; Decline Proposal tells them no."
	case inv.Method == "DECLINECOUNTER":
		return Organizer(inv) + " declined the time you proposed."
	case inv.Method == "PUBLISH":
		s = "Shared for your information — no answer is needed."
	case inv.You != "" && strings.EqualFold(inv.You, inv.Organizer.Email):
		s = "You organized this event."
	default:
		switch inv.Answer {
		case mailcore.PartStatAccepted:
			s = "You accepted."
		case mailcore.PartStatTentative:
			s = "You said maybe."
		case mailcore.PartStatDeclined:
			s = "You declined."
		default:
			s = "Going?"
		}
		if inv.Answer != "" && inv.Answer != "NEEDS-ACTION" && inv.NeedsReply() {
			s += " You can change your answer."
		}
		if inv.You == "" && inv.NeedsReply() {
			s += " (None of your addresses is on the guest list; answering adds you.)"
		}
	}
	end := inv.End
	if end.IsZero() {
		end = inv.Start
	}
	if inv.Repeats == "" && !end.IsZero() && end.Before(now) {
		s += " This event is over."
	}
	return s
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
