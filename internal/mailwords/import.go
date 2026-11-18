package mailwords

import (
	"fmt"
	"strings"

	"github.com/codemodify/comms-mail/mailcore"
)

// Import's words: what each mail program offers, and what an import did.

// ImportOutcome is what the Import button did.
type ImportOutcome struct {
	Accounts int
	Errs     []string
	DidMail  bool
	Mail     mailcore.ImportResult
	MailErr  error
	People   int // contacts new to the address book
	PeopleOK bool
	Filters  *mailcore.FilterImport
}

// ImportSummary says what an import did, for the closing message.
func ImportSummary(r ImportOutcome) string {
	var b strings.Builder
	if r.Accounts > 0 {
		fmt.Fprintf(&b, "Added %d account(s) — set a password for each in Accounts (or sign in).\n", r.Accounts)
	}
	if r.DidMail {
		if r.MailErr != nil {
			fmt.Fprintf(&b, "Emails: %s\n", r.MailErr)
		} else {
			fmt.Fprintf(&b, "Imported %d message(s) into %d folder(s) under “%s”.\n", r.Mail.Messages, r.Mail.Folders, mailcore.LocalAccountName)
		}
	}
	if r.PeopleOK {
		fmt.Fprintf(&b, "Added %d contact(s) to the address book (the rest it already had).\n", r.People)
	}
	if f := r.Filters; f != nil {
		fmt.Fprintf(&b, "Added %d filter(s) as rules (the Filters tab in Settings).\n", f.Added)
		for _, s := range f.Skipped {
			fmt.Fprintf(&b, "Not imported: %s.\n", s)
		}
	}
	for _, e := range r.Errs {
		fmt.Fprintf(&b, "%s\n", e)
	}
	return strings.TrimSpace(b.String())
}

// AccountLine is one account in the import list: address, protocol, host.
func AccountLine(a mailcore.AccountConfig) string {
	in, proto := a.IMAP, "IMAP"
	if a.Protocol == mailcore.ProtoPOP3 {
		in, proto = a.POP, "POP3"
	}
	line := fmt.Sprintf("%s  ·  %s %s", a.Address, proto, in.Host)
	if a.Provider != "" {
		line += "  ·  sign in with " + a.Provider
	}
	return line
}

// StoreList names the folders an Emails checkbox covers, up to max.
func StoreList(st []mailcore.LocalMailStore, max int) string {
	var names []string
	for i, s := range st {
		if i == max {
			names = append(names, fmt.Sprintf("… and %d more", len(st)-max))
			break
		}
		names = append(names, s.Name+"  ("+s.Kind+")")
	}
	return strings.Join(names, "\n")
}

// FilterCount is how many filters sets hold.
func FilterCount(sets []mailcore.FilterSet) int {
	n := 0
	for _, s := range sets {
		n += len(s.Filters)
	}
	return n
}
