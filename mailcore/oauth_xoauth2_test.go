package mailcore

import (
	"encoding/base64"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// Signed in, then mail: the access token about to expire is refreshed
// once for every connection asking together (the rotated refresh token
// kept), and IMAP's AUTHENTICATE XOAUTH2 and SMTP's AUTH XOAUTH2 carry the
// fresh token. Every server is on 127.0.0.1.
func TestOAuthSignInThenXOAUTH2(t *testing.T) {
	isolateOAuth(t)
	p := newFakeProvider(t, "microsoft")
	p.expiresIn = 30 // under a minute: a Source renews it before use
	t.Setenv(EnvOAuthMSClient, "ms-cid")

	h := newOAuthHub()
	st, _ := startLoopbackSession(t, h, OAuthRequest{Provider: "microsoft", Address: "ada@example.com"})
	resp, err := http.Get(st.AuthURL)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if poll := waitPoll(t, h, st.SessionID); poll.Error != "" {
		t.Fatal(poll.Error)
	}
	cfg, ok := h.takeConfig(st.SessionID)
	if !ok || cfg.IMAP.Host != "outlook.office365.com:993" || cfg.SMTP.Host != "smtp.office365.com:587" {
		t.Fatalf("account %+v", cfg)
	}

	// IMAP, five connections at once.
	var mu sync.Mutex
	var bearers []string
	srv := newScriptIMAP(t, "AUTH=XOAUTH2", func(s *imapSession, tag, cmd, line string) bool {
		if cmd != "AUTHENTICATE" {
			return false
		}
		f := strings.Fields(line)
		raw, _ := base64.StdEncoding.DecodeString(f[len(f)-1])
		mu.Lock()
		bearers = append(bearers, string(raw))
		mu.Unlock()
		s.send("%s OK authenticated", tag)
		return true
	})
	imap := cfg.IMAP
	imap.Host, imap.TLSMode = srv.addr(), string(TLSPlain)
	var wg sync.WaitGroup
	errs := make(chan error, 5)
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := newIMAPClient(imap, cfg.Address)
			c.cmdTimeout = 5 * time.Second
			if err := c.connect(); err != nil {
				errs <- err
				return
			}
			c.close()
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	want := "user=ada@example.com\x01auth=Bearer fresh-1\x01\x01"
	if len(bearers) != 5 {
		t.Fatalf("%d AUTHENTICATE", len(bearers))
	}
	for _, b := range bearers {
		if b != want {
			t.Fatalf("XOAUTH2 = %q, want %q", b, want)
		}
	}
	if n := p.refreshes.Load(); n != 1 {
		t.Fatalf("%d refreshes for five connections", n)
	}
	kept, err := DefaultTokenStore().Get("ada@example.com")
	if err != nil || kept.RefreshToken != "rt-2" || kept.AccessToken != "fresh-1" || kept.ClientID != "ms-cid" {
		t.Fatalf("the rotated token was not kept: %+v %v", kept, err)
	}

	// SMTP: the same fresh token, no second refresh.
	f := startScriptSMTP(t, []string{"AUTH XOAUTH2", "8BITMIME"})
	smtp := cfg.SMTP
	smtp.Host, smtp.TLSMode = f.addr, string(TLSPlain)
	if err := SendSMTP(smtp, cfg.Address, []string{"bob@example.org"}, []byte("Subject: x\r\n\r\nbody\r\n")); err != nil {
		t.Fatal(err)
	}
	lines, got := f.seen()
	enc := base64.StdEncoding.EncodeToString([]byte(want))
	found := false
	for _, l := range lines {
		found = found || strings.Contains(l, enc)
	}
	if !found || len(got) != 1 {
		t.Fatalf("no XOAUTH2 with the fresh token, or nothing delivered: %q", lines)
	}
	if n := p.refreshes.Load(); n != 1 {
		t.Fatalf("SMTP refreshed again: %d", n)
	}
}

// A refresh token the provider no longer takes: the person is told to
// sign in again, by name.
func TestOAuthRevokedGrantAsksToSignInAgain(t *testing.T) {
	isolateOAuth(t)
	newFakeProvider(t, "google")
	if err := DefaultTokenStore().Put("ada@example.com", TokenBlob{Provider: "google", ClientID: "cid",
		AccessToken: "old", RefreshToken: "revoked", Expiry: time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	_, err := resolveAccessToken(ServerConfig{User: "ada@example.com", Auth: "xoauth2"}, "ada@example.com")
	if err == nil || !strings.Contains(err.Error(), "sign in with Google again") {
		t.Fatalf("err = %v", err)
	}
}
