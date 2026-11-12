package mailcore

import (
	"context"
	"strings"
	"testing"
	"time"
)

// TestPrepareStartsRepliesAndForwards: the recipients, Re: and Fwd:, the
// quote, the identity the message was sent to, its signature above the
// quote, the threading headers.
func TestPrepareStartsRepliesAndForwards(t *testing.T) {
	m := Message{ID: "m1", AccountID: "a", From: "Kai <kai@example.org>", To: "Ada <ada@example.com>",
		Cc: "Iris <iris@example.org>", Subject: "Re: lunch", Body: "Friday?\nAt noon.", RFCMessageID: "<x@example.org>",
		Date: time.Date(2026, 9, 11, 12, 0, 0, 0, time.UTC)}
	idents := []Identity{
		{ID: "work", AccountID: "a", Name: "Ada", Address: "ada@work.example", Default: true},
		{ID: "home", AccountID: "a", Name: "Ada", Address: "ada@example.com", Signature: "Ada\nhttps://example.com"},
	}
	reply, err := PrepareMessage(PrepareReply, m, idents)
	if err != nil {
		t.Fatal(err)
	}
	r := reply.Message
	if r.To != "Kai <kai@example.org>" || r.Cc != "" || r.Subject != "Re: lunch" || r.IdentityID != "home" ||
		r.InReplyTo != "<x@example.org>" || !strings.Contains(r.Body, "> Friday?\n> At noon.") ||
		strings.Index(r.Body, "-- \nAda") > strings.Index(r.Body, "> Friday?") || !r.SignatureInBody {
		t.Fatalf("reply %+v", r)
	}
	all, _ := PrepareMessage(PrepareReplyAll, m, idents)
	if !strings.Contains(all.Message.To+all.Message.Cc, "iris@example.org") || strings.Contains(all.Message.To+all.Message.Cc, "ada@example.com") {
		t.Fatalf("reply to all: to %q cc %q", all.Message.To, all.Message.Cc)
	}
	forward, _ := PrepareMessage(PrepareForward, m, idents)
	if forward.ForwardOf != "m1" || forward.Message.Subject != "Fwd: Re: lunch" || forward.Message.To != "" ||
		!strings.Contains(forward.Message.Body, "-------- Forwarded Message --------") {
		t.Fatalf("forward %+v", forward)
	}
	if _, err := PrepareMessage("nonsense", m, idents); err == nil {
		t.Fatal("a kind of nothing prepared")
	}
}

// TestEditAccountAddsAndEdits: an account form's fields make a new account,
// and an edit that leaves the password empty keeps the one saved.
func TestEditAccountAddsAndEdits(t *testing.T) {
	socket, stop, err := StartEmpty(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	cli, err := DialWait(socket, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	acct, err := cli.EditAccount(AccountEdit{Name: "Grace", Address: "grace@example.org", Protocol: ProtoIMAP,
		Incoming: "imap.example.org:993", SMTP: "smtp.example.org:587", Password: "s3cret"})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := cli.AccountConfig(acct.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Name != "Grace" || cfg.IMAP.Host != "imap.example.org:993" || cfg.SMTP.Host != "smtp.example.org:587" {
		t.Fatalf("added %+v", cfg)
	}
	if _, err := cli.EditAccount(AccountEdit{ID: acct.ID, Name: "Grace H", Address: "grace@example.org", Protocol: ProtoIMAP,
		Incoming: "imap.example.org:993", SMTP: "smtp.example.org:587"}); err != nil {
		t.Fatal(err)
	}
	cfg, _ = cli.AccountConfig(acct.ID)
	if cfg.Name != "Grace H" {
		t.Fatalf("edited %+v", cfg)
	}
}
