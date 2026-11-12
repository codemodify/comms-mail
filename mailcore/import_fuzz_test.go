package mailcore

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
)

// FuzzThunderbirdPrefs reads a prefs.js and the accounts it describes, as
// the Thunderbird importer does. A signature file the prefs name is not
// read: the fuzz input would choose the file.
func FuzzThunderbirdPrefs(f *testing.F) {
	f.Add([]byte(`// Mozilla User Preferences
user_pref("mail.accountmanager.accounts", "account1,account2");
user_pref("mail.account.account1.server", "server1");
user_pref("mail.account.account1.identities", "id1");
user_pref("mail.server.server1.type", "imap");
user_pref("mail.server.server1.hostname", "imap.example.com");
user_pref("mail.server.server1.port", 993);
user_pref("mail.server.server1.socketType", 3);
user_pref("mail.server.server1.userName", "ada\"q\\\\x");
user_pref("mail.identity.id1.useremail", "ada@example.com");
user_pref("mail.identity.id1.fullName", "Ada é");
user_pref("mail.identity.id1.htmlSigText", "<b>Ada</b><br>Engine");
user_pref("mail.identity.id1.sig_file", "/nonexistent");
user_pref("mail.smtpservers", "smtp1");
user_pref("mail.smtpserver.smtp1.hostname", "smtp.example.com");
user_pref("mail.smtpserver.smtp1.port", 587);
user_pref("mail.smtpserver.smtp1.try_ssl", 2);
user_pref("mail.account.account2.server", "server2");
user_pref("mail.server.server2.type", "pop3");
user_pref("mail.server.server2.hostname", "[::1]");
`))
	f.Add([]byte("user_pref(\"a\", \"unterminated);\nuser_pref(\"b\"\nuser_pref(\"\\"))
	f.Fuzz(func(t *testing.T, data []byte) {
		p := parseThunderbirdPrefs(bytes.NewReader(data))
		for k := range p {
			if strings.HasSuffix(k, "sig_file") {
				delete(p, k)
			}
		}
		_ = importThunderbird(p)
	})
}

// FuzzThunderbirdFilters reads a msgFilterRules.dat and turns each filter
// into a rule, or says why it cannot.
func FuzzThunderbirdFilters(f *testing.F) {
	f.Add(`version="9"
logging="no"
name="Lists"
enabled="yes"
type="17"
action="Move to folder"
actionValue="imap://ada%40example.com@imap.example.com/Lists/Go"
action="AddTag"
actionValue="$label1"
condition="AND (from,contains,golang-nuts) OR (\"List-Id\",contains,\"a, b\") AND (subject,is,\"say \\\"hi\\\"\")"
name="All"
action="Mark read"
condition="ALL"
`)
	f.Add("name=x\ncondition=OR (a,b\nactionValue=y\n")
	known := []Tag{{Name: "Important", Color: "#ff0000"}}
	f.Fuzz(func(t *testing.T, text string) {
		set := FilterSet{Source: "Thunderbird", Host: "imap.example.com", User: "ada@example.com"}
		for _, flt := range parseThunderbirdFilters(text) {
			set.Filters = append(set.Filters, flt)
			_, _ = tbRule(flt, set, "acct-1", known)
			_ = sameServer(tbFolderPath(flt.Name), set)
		}
	})
}

// FuzzKMailConfig reads a KConfig file — kmail2rc, emailidentities,
// mailtransports, an Akonadi resource's rc, the filter agent's rc — and
// what the KMail importer takes from each: identities, servers and
// filters (without Akonadi's database, which they then cannot name).
func FuzzKMailConfig(f *testing.F) {
	f.Add([]byte(`[General]
filters=2

[Filter #0]
name=Lists\sand more
Enabled=true
apply-on=check-mail
Applicability=2
accounts-set=akonadi_imap_resource_0\,x,akonadi_pop3_resource_1
contentsA=golang
fieldA=From
funcA=contains
operator=and
rules=1
actions=2
action-name-0=transfer
action-args-0=/Ada/Lists
action-name-1=set status
action-args-1=R

[Filter #1]
name=Tags
rules=1
fieldA=<recipients>
funcA=regexp
contentsA=.*
actions=1
action-name-0=add tag
action-args-0=akonadi:?tag=12

[Identity #0]
Email Address=ada@example.com
Name=Ada
Transport=1234

[Transport 1234]
host=smtp.example.com
port=465
encryption=SSL
user=ada

[network]
ImapServer=imap.example.com:993
UserName=ada
Safety=SSL
`))
	f.Add([]byte("[General]\nfilters=1000\n[Filter #999]\nrules=99999999999\nactions=-1\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		ini := parseINI(bytes.NewReader(data))
		_ = kmailIdentities(ini)
		_ = kmailDefaultSMTP(ini)
		_, _, _ = kmailIncoming(ini, false)
		_, _, _ = kmailIncoming(ini, true)
		accounts := []kmailAccount{{agent: "akonadi_imap_resource_0", host: "imap.example.com", user: "ada"}, {agent: "akonadi_pop3_resource_1", host: "pop.example.com", pop: true}}
		unresolved := false
		for i := 0; i < kmailFilterCount(ini); i++ {
			sec := "Filter #" + strconv.Itoa(i)
			if ini[sec] == nil {
				continue
			}
			for _, a := range append(kmailFilterAccounts(ini, sec, accounts), kmailAccount{}) {
				_ = kmailFilter(ini, sec, a, nil, &unresolved)
			}
		}
		for _, sec := range ini {
			for _, v := range sec {
				_ = kconfigList(v)
			}
		}
	})
}

// FuzzVCards reads the names and addresses of vCards, as the contact
// importers read .vcf files and address books.
func FuzzVCards(f *testing.F) {
	f.Add("BEGIN:VCARD\r\nVERSION:3.0\r\nFN:Ada Lovelace\r\nN:Lovelace;Ada;;;\r\nitem1.EMAIL;TYPE=INTERNET:ada@example.com\r\nEMAIL:ada@\r\n work.example\r\nEND:VCARD\r\nBEGIN:VCARD\nN:Babbage;Charles\nEMAIL:cb@example.com\nEND:VCARD\n")
	f.Add("EMAIL:x@y\nEND:VCARD\nEND:VCARD\n")
	f.Fuzz(func(t *testing.T, text string) {
		for _, c := range dedupContacts(parseVCards(text)) {
			if !strings.Contains(c.Address, "@") {
				t.Fatalf("contact %+v has no address", c)
			}
		}
	})
}

// FuzzMuttrc reads lines of a muttrc as the mutt importer does: comments
// outside quotes, set lines, quoted and bare tokens. (The files a line
// sources are not followed: the fuzz input would choose them.)
func FuzzMuttrc(f *testing.F) {
	for _, s := range []string{
		`set folder = "~/Mail" # where mail lives`,
		`set spoolfile='imaps://ada@imap.example.com/INBOX'`,
		`mailboxes +INBOX "+Sent Items" '=Drafts' "unterminated`,
		`alias ada Ada Lovelace <ada@example.com>, cb@example.com`,
		`set smtp_url = "smtps://ada@smtp.example.com:465/" # "quoted # not a comment"`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, line string) {
		line = strings.TrimSpace(stripMuttComment(line))
		if m := muttSetRe.FindStringSubmatch(line); m != nil {
			_ = muttPath(muttValue(m[2]), "/nonexistent/Mail")
			_ = isRemoteURL(muttValue(m[2]))
		}
		for _, tok := range muttTokens(line) {
			if len(tok) > len(line) {
				t.Fatalf("token %q longer than the line %q", tok, line)
			}
		}
	})
}
