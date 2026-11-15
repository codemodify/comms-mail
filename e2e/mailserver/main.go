// Command mailserver is internal/mailtest's IMAP and SMTP servers as a
// program, for the pre-try gate's smoke (e2e/smoke/vm.py, and TestSmoke on
// the host): on 127.0.0.1 alone, IMAP over TLS and SMTP with STARTTLS on a
// certificate of its own, written to --cert for comms-maild to trust
// (SSL_CERT_FILE=that file), so an account is added through the forms as a
// real one is. No password is checked. The Inbox starts with a few
// messages (one with a file); each message sent is kept in --spool as
// <n>.eml; a small HTTP server on --control tells the mailboxes
// (GET /boxes) and takes new mail (POST /deliver?box=&from=&subject=&body=).
// Never shipped: not in the try folder's build, nor make build.
//
//	mailserver --cert /tmp/ca.pem --spool /tmp/sent
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/codemodify/comms-mail/internal/mailtest"
	"goframework.io/system-service-spec/lifecycle"
)

// The seeded mail: what a first session reads.
const (
	who = "Ada Lovelace <ada@example.org>"
)

func seed(imap *mailtest.IMAP) {
	now := time.Now()
	imap.Deliver("INBOX", "Kai Nakamura <kai@example.org>", who, "Lunch on Friday?",
		"Shall we try the new place by the river?\n\nKai", now.Add(-3*time.Hour))
	imap.DeliverRaw("INBOX", strings.ReplaceAll(fmt.Sprintf(`From: Iris Patel <iris@example.org>
To: %s
Subject: Release notes
Date: %s
Message-ID: <release-notes@mailtest>
MIME-Version: 1.0
Content-Type: multipart/mixed; boundary="b1"

--b1
Content-Type: text/plain; charset=utf-8

The draft of the release notes is attached.

Iris
--b1
Content-Type: text/plain; name="notes.txt"
Content-Disposition: attachment; filename="notes.txt"

Version 1.0: the first release.
--b1--
`, who, now.Add(-2*time.Hour).Format(time.RFC1123Z)), "\n", "\r\n"), now.Add(-2*time.Hour))
	imap.Deliver("INBOX", "Morgan Lee <morgan@example.org>", who, "Quarterly report",
		"The pelican numbers are up this quarter.\n\nMorgan", now.Add(-time.Hour))
}

func main() {
	imapAddr := flag.String("imap", "127.0.0.1:47993", "the IMAP server's address (TLS from the first byte)")
	smtpAddr := flag.String("smtp", "127.0.0.1:47587", "the SMTP server's address (STARTTLS)")
	control := flag.String("control", "127.0.0.1:47580", "the control server's address (HTTP)")
	certFile := flag.String("cert", "mailtest.pem", "where the certificate to trust is written")
	spool := flag.String("spool", "sent", "the folder each message sent lands in")
	flag.Parse()

	config, certPEM, err := mailtest.Certificate()
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*certFile, certPEM, 0o644); err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(*spool, 0o755); err != nil {
		log.Fatal(err)
	}
	imap, err := mailtest.ListenIMAP(*imapAddr, config)
	if err != nil {
		log.Fatal(err)
	}
	seed(imap)
	smtp, err := mailtest.ListenSMTP(*smtpAddr, config)
	if err != nil {
		log.Fatal(err)
	}
	var mu sync.Mutex
	count := 0
	smtp.OnMessage = func(data string) {
		mu.Lock()
		defer mu.Unlock()
		count++
		// written whole, then named: a reader never sees half a message
		name := filepath.Join(*spool, fmt.Sprintf("%03d.eml", count))
		if os.WriteFile(name+".part", []byte(data), 0o644) == nil {
			os.Rename(name+".part", name)
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /boxes", func(w http.ResponseWriter, r *http.Request) {
		type row struct {
			UID     uint32   `json:"uid"`
			Subject string   `json:"subject"`
			Flags   []string `json:"flags"`
		}
		out := map[string][]row{}
		for _, box := range []string{"INBOX", "Sent", "Drafts", "Archive", "Junk", "Trash"} {
			out[box] = []row{}
			for _, m := range imap.Box(box) {
				subject := ""
				for _, line := range strings.Split(m.Raw, "\r\n") {
					if line == "" {
						break
					}
					if strings.HasPrefix(strings.ToLower(line), "subject:") {
						subject = strings.TrimSpace(line[len("subject:"):])
					}
				}
				out[box] = append(out[box], row{UID: m.UID, Subject: subject, Flags: m.Flags})
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("POST /deliver", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		box := q.Get("box")
		if box == "" {
			box = "INBOX"
		}
		uid := imap.Deliver(box, q.Get("from"), who, q.Get("subject"), q.Get("body"), time.Now())
		fmt.Fprintln(w, uid)
	})
	ln, err := net.Listen("tcp", *control)
	if err != nil {
		log.Fatal(err)
	}
	go func() { log.Fatal(http.Serve(ln, mux)) }()
	log.Printf("mailserver: IMAP (TLS) %s, SMTP (STARTTLS) %s, control %s", imap.Addr, smtp.Addr, *control)
	lifecycle.Notify("READY=1") // apptest's wait, where a test starts it

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	imap.Close()
	smtp.Close()
}
