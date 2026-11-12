package mailcore

import (
	"fmt"
	"strings"
)

// What a reply or a forward starts with, the same in every front end: the
// terminal and the web UI ask comms-maild for it (Mail.Prepare), so they
// write what the window writes.

// The kinds of message Prepare starts.
const (
	PrepareReply    = "reply"
	PrepareReplyAll = "replyAll"
	PrepareForward  = "forward"
)

// Prepared is a message to write, as Prepare starts it.
type Prepared struct {
	// Message holds To, Cc, Subject, Body (the quote or the forwarded
	// text, the identity's signature above it), InReplyTo, References and
	// IdentityID: the identity it is best sent as.
	Message Message `json:"message"`
	// ForwardOf is the message forwarded, to give Send.
	ForwardOf MessageID `json:"forwardOf,omitempty"`
}

// PrepareRequest is Prepare's input.
type PrepareRequest struct {
	Kind string    `json:"kind"` // PrepareReply, PrepareReplyAll, PrepareForward
	ID   MessageID `json:"id"`
}

// PrepareMessage starts a reply, a reply to all or a forward of m, sent as
// the identity of idents its recipients name (the first one else).
func PrepareMessage(kind string, m Message, idents []Identity) (Prepared, error) {
	var out Prepared
	var named string // the addresses the identity is chosen by
	switch kind {
	case PrepareReply, PrepareReplyAll:
		if kind == PrepareReplyAll {
			self := make([]string, 0, len(idents))
			for _, id := range idents {
				self = append(self, id.Address)
			}
			out.Message.To, out.Message.Cc = ReplyAllRecipients(m, self)
		} else if r := strings.TrimSpace(m.ReplyTo); r != "" {
			out.Message.To = FirstAddr(r)
		} else {
			out.Message.To = FirstAddr(m.From)
		}
		out.Message.Subject = "Re: " + StripSubjectPrefixes(m.Subject)
		out.Message.Body = QuoteBody(m)
		out.Message.InReplyTo, out.Message.References = ReplyThreadHeaders(m)
		named = m.To + ", " + m.Cc
	case PrepareForward:
		out.ForwardOf = m.ID
		out.Message.Subject = "Fwd: " + strings.TrimSpace(m.Subject)
		out.Message.Body = ForwardBody(m)
		named = m.To
	default:
		return Prepared{}, fmt.Errorf("mail: nothing to prepare of the kind %q", kind)
	}
	out.Message.AccountID = m.AccountID
	if ident, ok := identityNamed(idents, named); ok {
		out.Message.IdentityID = ident.ID
		out.Message.From = ident.DisplayFrom()
		// the signature where it can be seen and edited: under what is
		// written, above the quote
		out.Message.Body = SignatureBlock(ident.Signature) + out.Message.Body
		out.Message.SignatureInBody = true
	}
	return out, nil
}

// identityNamed is the identity among idents whose address names (a list
// of addresses) holds, the first one else.
func identityNamed(idents []Identity, names string) (Identity, bool) {
	if len(idents) == 0 {
		return Identity{}, false
	}
	low := strings.ToLower(names)
	for _, id := range idents {
		if a := strings.ToLower(strings.TrimSpace(id.Address)); a != "" && strings.Contains(low, a) {
			return id, true
		}
	}
	for _, id := range idents {
		if id.Default {
			return id, true
		}
	}
	return idents[0], true
}

// SignatureBlock is a signature as it goes under what is written: "-- "
// on its own line above it; empty for none.
func SignatureBlock(sig string) string {
	sig = strings.TrimRight(sig, "\n")
	if strings.TrimSpace(sig) == "" {
		return ""
	}
	return "\n\n-- \n" + sig + "\n"
}

// StripSubjectPrefixes is a subject without its Re:, Fwd: and Fw:.
func StripSubjectPrefixes(s string) string {
	s = strings.TrimSpace(s)
	for {
		low := strings.ToLower(s)
		switch {
		case strings.HasPrefix(low, "re:"):
			s = strings.TrimSpace(s[3:])
		case strings.HasPrefix(low, "fwd:"):
			s = strings.TrimSpace(s[4:])
		case strings.HasPrefix(low, "fw:"):
			s = strings.TrimSpace(s[3:])
		default:
			return s
		}
	}
}

// QuoteBody is m's text quoted for a reply, under a line saying who wrote
// it and when.
func QuoteBody(m Message) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n\nOn %s, %s wrote:\n", m.Date.Format("Mon 2 Jan 2006 15:04"), DisplayName(m.From))
	for _, line := range strings.Split(m.Body, "\n") {
		b.WriteString("> ")
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}

// ForwardBody is m's text as a forward carries it, under its headers.
func ForwardBody(m Message) string {
	return fmt.Sprintf("\n\n-------- Forwarded Message --------\nFrom: %s\nDate: %s\nSubject: %s\nTo: %s\n\n%s",
		m.From, m.Date.Format("Mon 2 Jan 2006 15:04 MST"), m.Subject, m.To, m.Body)
}
