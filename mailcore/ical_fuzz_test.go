package mailcore

import (
	"strings"
	"testing"
	"time"
)

// icsSeeds are iCalendar objects as Google, Outlook and Thunderbird send
// them, and broken ones.
var icsSeeds = []string{
	demoInviteICS,
	"BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\nBEGIN:VEVENT\r\nUID:a1\r\nSEQUENCE:2\r\nDTSTART;VALUE=DATE:20261224\r\nSUMMARY:Holiday\\, all day\\nsecond line\r\nORGANIZER;CN=\"Boss, The\":mailto:boss@example.com\r\nATTENDEE;CN=Fuzz;PARTSTAT=NEEDS-ACTION;RSVP=TRUE:mailto:fuzz@example.com\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n",
	"BEGIN:VCALENDAR\nMETHOD:REQUEST\nBEGIN:VTIMEZONE\nTZID:Custom Zone\nBEGIN:STANDARD\nDTSTART:16010101T030000\nTZOFFSETFROM:+0200\nTZOFFSETTO:+0100\nRRULE:FREQ=YEARLY;BYDAY=-1SU;BYMONTH=10\nEND:STANDARD\nBEGIN:DAYLIGHT\nDTSTART:16010101T020000\nTZOFFSETFROM:+0100\nTZOFFSETTO:+0200\nRRULE:FREQ=YEARLY;BYDAY=-1SU;BYMONTH=3\nEND:DAYLIGHT\nEND:VTIMEZONE\nBEGIN:VEVENT\nUID:o1\nDTSTART;TZID=Custom Zone:20260715T100000\nDURATION:PT1H30M\nRRULE:FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,WE;UNTIL=20261231T000000Z\nORGANIZER:mailto:o@example.com\nEND:VEVENT\nEND:VCALENDAR\n",
	"BEGIN:VCALENDAR\nBEGIN:VEVENT\nUID:r1\nRECURRENCE-ID;TZID=W. Europe Standard Time:20260301T090000\nDTSTART;TZID=/mozilla.org/20050126_1/Europe/Berlin:20260301T090000\nDTEND:20260301T100000Z\nORGANIZER:mailto:o@example.com\nATTENDEE:MAILTO:FUZZ@EXAMPLE.COM\nEND:VEVENT\nEND:VCALENDAR\n",
	"BEGIN:VCALENDAR\nMETHOD:COUNTER\nBEGIN:VEVENT\nUID:c1\nDTSTART:20260301T090000\nORGANIZER:mailto:o@example.com\nATTENDEE;PARTSTAT=TENTATIVE:mailto:g@example.com\nCOMMENT:how about\n  ten?\nEND:VEVENT\nEND:VCALENDAR\n",
	"BEGIN:VCALENDAR\n" + strings.Repeat("BEGIN:X\n", 40),
	"\xef\xbb\xbfBEGIN:VCALENDAR\rBEGIN:VEVENT\rUID:x\rDTSTART:2026\rEND:VEVENT\rEND:VCALENDAR",
	// Regression: a value of continuation bytes longer than a line was
	// folded at 0 bytes, forever (icsWriter.line).
	"BEGIN:VCALENDAR\nBEGIN:VEVENT\nUID:u\nORGANIZER:mailto:o@example.com\nSUMMARY:" + strings.Repeat("\x80", 80) + "\nEND:VEVENT\nEND:VCALENDAR\n",
}

// FuzzParseInvite reads an iCalendar object as an invitation, and builds
// the reply to it and the refusal of a proposal from it. A reply that is
// built must read back: the same event, and this attendee's answer.
func FuzzParseInvite(f *testing.F) {
	for _, s := range icsSeeds {
		f.Add([]byte(s))
	}
	now := time.Date(2026, 11, 12, 10, 0, 0, 0, time.UTC)
	const me = "fuzz@example.com"
	f.Fuzz(func(t *testing.T, data []byte) {
		inv, _ := ParseInvite(data)
		_ = inv.NeedsReply()
		_ = InviteKey(inv)
		_ = InviteReplyText(inv, "Fuzz <"+me+">", PartStatAccepted)
		_, _ = BuildDeclineCounter(data, "no, thanks", now)
		reply, err := buildInviteReply(data, me, "Fuzz", PartStatAccepted, "see you", now)
		if err != nil {
			return
		}
		back, err := ParseInvite(reply)
		if err != nil {
			t.Fatalf("the reply does not read: %v\n%s", err, reply)
		}
		if back.UID != inv.UID || back.Method != "REPLY" {
			t.Fatalf("reply %q %q for %q\n%s", back.Method, back.UID, inv.UID, reply)
		}
		found := false
		for _, a := range back.Attendees {
			if strings.EqualFold(a.Email, me) && a.PartStat == PartStatAccepted {
				found = true
			}
		}
		if !found {
			t.Fatalf("the reply does not carry the answer:\n%s", reply)
		}
	})
}

// FuzzFindInvite looks for an invitation in a whole message, as the
// reader does for each message with a calendar part.
func FuzzFindInvite(f *testing.F) {
	for _, s := range icsSeeds[:3] {
		f.Add([]byte("From: a@example.com\r\nSubject: s\r\nContent-Type: text/calendar; method=REQUEST\r\n\r\n" + s))
		f.Add([]byte("From: a@example.com\r\nContent-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\nContent-Type: text/plain\r\n\r\nhi\r\n--b\r\nContent-Type: application/ics; name=invite.ics\r\nContent-Transfer-Encoding: base64\r\n\r\nQkVHSU46VkNBTEVOREFSDQo=\r\n--b\r\nContent-Type: text/calendar\r\n\r\n" + s + "\r\n--b--\r\n"))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		_, _, _ = FindInvite(raw)
	})
}

// FuzzICSValues reads the values an event's properties hold — DURATION,
// UTC-OFFSET, RRULE (in words, and BYDAY as a day), TEXT — and checks that
// TEXT escaping undoes, and that a content line folded for writing
// unfolds to what was written.
func FuzzICSValues(f *testing.F) {
	for _, s := range []string{"P1W", "-PT15M", "P1DT2H30M5S", "PT", "+0530", "-123000", "FREQ=YEARLY;BYDAY=-1SU;BYMONTH=10", "FREQ=MONTHLY;BYDAY=2MO,+3TU;COUNT=4", "a\\, b\\; c\\n\\\\", "Ünïcödé text, folded " + strings.Repeat("ü", 60), strings.Repeat("\x80", 200)} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		_, _ = parseICSDuration(s)
		_, _ = parseUTCOffset(s)
		_ = describeRRule(s)
		rule := parseRRule(s)
		_, _ = yearlyOnset(time.Date(1601, 1, 1, 3, 0, 0, 0, time.UTC), rule, 2026)
		_, _ = nthWeekday(2026, time.March, s)
		_, _ = parseICSLine(s)
		_ = calAddress(s)

		want := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", ""))
		if got := icsText(icsEscape(s)); got != want {
			t.Fatalf("icsText(icsEscape(%q)) = %q", s, got)
		}

		var w icsWriter
		w.line(s)
		for _, l := range strings.Split(strings.TrimSuffix(w.b.String(), "\r\n"), "\r\n") {
			if len(l) > 75 {
				t.Fatalf("a folded line of %d octets: %q", len(l), l)
			}
		}
		flat := strings.NewReplacer("\r", "", "\n", "").Replace(s)
		if strings.TrimSpace(flat) == "" || strings.HasPrefix(flat, "\xef\xbb\xbf") {
			return
		}
		if got := unfoldICS(w.b.Bytes()); len(got) != 1 || got[0] != flat {
			t.Fatalf("line(%q) unfolds to %q", flat, got)
		}
	})
}

// A content line of 4 MB folded into 1.3 million continuation lines is
// unfolded in one pass: joining each to the line before made it quadratic.
func TestUnfoldICSIsLinear(t *testing.T) {
	data := "BEGIN:VCALENDAR\r\nX-BIG:a" + strings.Repeat("\r\n b", (maxICSBytes-64)/4) + "\r\nEND:VCALENDAR\r\n"
	done := make(chan []string, 1)
	go func() { done <- unfoldICS([]byte(data)) }()
	select {
	case lines := <-done:
		if len(lines) != 3 || len(lines[1]) != len("X-BIG:a")+(maxICSBytes-64)/4 {
			t.Fatalf("%d lines", len(lines))
		}
	case <-time.After(30 * time.Second):
		t.Fatal("unfolding 4 MB took over 30 s")
	}
}
