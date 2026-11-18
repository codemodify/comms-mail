package mailwui

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/comms-mail/mailcore"
)

// TestTheWindowsWordsFromTheServer: what the page shows in the window's
// words made in Go comes from this server, read from comms-maild: the
// Security tab and its chips, the Markdown tab (sandboxed, nothing from the
// network), the message as sent (Open HTML), Print's PDF, Save As's .eml,
// an invitation's card, Filters' lines; and the rule editor's Save, which
// wants the page's own Origin and says what is missing in the window's
// words.
func TestTheWindowsWordsFromTheServer(t *testing.T) {
	socket, stop, err := mailcore.StartDemo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	cli, err := mailcore.DialWait(socket, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	accounts, _ := cli.Accounts()
	inbox, _ := mailcore.SpecialFolderClient(cli, accounts[0].ID, mailcore.FolderInbox)
	id, err := cli.Append(inbox.ID, mailcore.Message{From: "Ada <ada@example.org>", To: "you@example.org", Subject: "Figures: Q3/Q4", Date: time.Now(),
		Body: "The **figures** are in.", HTML: `<p>The figures</p><script>steal()</script><img src="https://tracker.example/p.png">`})
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewUnstartedServer(nil)
	address := server.Listener.Addr().String()
	web, err := New(Config{Daemon: "ws://127.0.0.1:1/clients", Page: page, Listen: address,
		Mail: func() (*mailcore.Client, error) { return cli, nil }})
	if err != nil {
		t.Fatal(err)
	}
	server.Config.Handler = web
	server.Start()
	defer server.Close()
	base := "http://" + address

	response, body := get(t, base+"/mail/security?id="+string(id), nil)
	var sec struct {
		Chips    []struct{ Text, Section string } `json:"chips"`
		Sections []struct{ Name, Title string }   `json:"sections"`
		Remote   int                              `json:"remote"`
	}
	if response.StatusCode != http.StatusOK || json.Unmarshal([]byte(body), &sec) != nil || len(sec.Chips) == 0 || len(sec.Sections) == 0 {
		t.Fatalf("/mail/security: %d %s", response.StatusCode, body)
	}
	titles := map[string]bool{}
	for _, s := range sec.Sections {
		titles[s.Title] = true
	}
	for _, want := range []string{"Who sent it", "The way it came", "Domain signatures (DKIM)", "The sender's domain", "Links", "Signature and encryption"} {
		if !titles[want] {
			t.Errorf("the Security tab has no %q: %v", want, titles)
		}
	}
	if response.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("/mail/security is kept: %v", response.Header)
	}

	response, body = get(t, base+"/mail/markdown?id="+string(id), nil)
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Security-Policy") != HTMLPolicy || !strings.Contains(body, "The figures") || strings.Contains(body, "steal") {
		t.Errorf("/mail/markdown: %d %v\n%s", response.StatusCode, response.Header, body)
	}

	response, body = get(t, base+"/mail/open?id="+string(id), nil)
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Security-Policy") != OpenPolicy || strings.Contains(body, "steal") || !strings.Contains(body, "The figures") {
		t.Errorf("/mail/open: %d %v\n%s", response.StatusCode, response.Header, body)
	}

	response, body = get(t, base+"/mail/print?id="+string(id), nil)
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "application/pdf" || !strings.HasPrefix(body, "%PDF-") ||
		!strings.Contains(response.Header.Get("Content-Disposition"), "Figures Q3 Q4.pdf") {
		t.Errorf("/mail/print: %d %v", response.StatusCode, response.Header)
	}

	response, body = get(t, base+"/mail/eml?id="+string(id), nil)
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(response.Header.Get("Content-Disposition"), "attachment") ||
		!strings.Contains(response.Header.Get("Content-Disposition"), "Figures Q3 Q4.eml") || !strings.Contains(body, "Subject:") {
		t.Errorf("/mail/eml: %d %v\n%s", response.StatusCode, response.Header, body)
	}

	if _, body = get(t, base+"/mail/invite?id="+string(id), nil); !strings.Contains(body, `"has":false`) {
		t.Errorf("/mail/invite of a message with none: %s", body)
	}
	if response, body = get(t, base+"/mail/rules", nil); response.StatusCode != http.StatusOK || !strings.Contains(body, `"fields"`) || !strings.Contains(body, "To or Cc") {
		t.Errorf("/mail/rules: %d %s", response.StatusCode, body)
	}

	if response, body = get(t, base+"/mail/educate", nil); response.StatusCode != http.StatusOK || !strings.Contains(body, `"ports"`) || !strings.Contains(body, `"steps"`) {
		t.Errorf("/mail/educate: %d %s", response.StatusCode, body)
	}
	var edu struct {
		Steps    []struct{ Title string } `json:"steps"`
		Problems []struct{ Text string }  `json:"problems"`
	}
	_, body = get(t, base+"/mail/educate?signed=0&tls=0&mx=1&spf=1&dkim=1&dmarc=1", nil)
	if json.Unmarshal([]byte(body), &edu) != nil || len(edu.Steps) != 8 || len(edu.Problems) == 0 {
		t.Errorf("/mail/educate with no TLS: %d steps, %d problems", len(edu.Steps), len(edu.Problems))
	}

	post := func(origin, rule string) (int, string) {
		request, _ := http.NewRequest(http.MethodPost, base+"/mail/rule", bytes.NewBufferString(rule))
		request.Header.Set("Content-Type", "application/json")
		if origin != "" {
			request.Header.Set("Origin", origin)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var b bytes.Buffer
		b.ReadFrom(response.Body)
		return response.StatusCode, b.String()
	}
	good := `{"base":{"id":"","name":"","enabled":true,"stop":false},"on":true,"tests":[{"Field":"from","Op":"contains","Value":"ada"}],"acts":[{"Type":"star"}]}`
	if code, _ := post("https://elsewhere.example", good); code != http.StatusForbidden {
		t.Errorf("a rule from another site's page: %d", code)
	}
	if code, body := post(base, `{"base":{},"tests":[{"Field":"subject","Op":"contains"}],"acts":[{"Type":"star"}]}`); code != http.StatusBadRequest || !strings.Contains(body, "say what subject should contains") {
		t.Errorf("a rule with no text: %d %s", code, body)
	}
	if code, body := post(base, good); code != http.StatusOK || !strings.Contains(body, `"name":"From contains ada"`) {
		t.Errorf("a rule kept: %d %s", code, body)
	}
	rules, _ := cli.Rules()
	if len(rules) == 0 || rules[len(rules)-1].Name != "From contains ada" {
		t.Errorf("comms-maild's rules: %+v", rules)
	}
}
