package mailcore

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeProvider is an OAuth server: /auth plays the person approving in the
// browser (it sends the browser back to the redirect with a code and the
// request's state), /token issues tokens for that code (its verifier
// checked) and refreshes them, rotating the refresh token.
type fakeProvider struct {
	srv       *httptest.Server
	mu        sync.Mutex
	lastAuth  url.Values
	lastToken url.Values
	basicUser string
	basicPass string
	challenge string
	exchanges atomic.Int32
	refreshes atomic.Int32
	expiresIn int    // the access tokens' life, seconds
	iss       string // an iss to add to the redirect
}

func newFakeProvider(t *testing.T, provider string) *fakeProvider {
	t.Helper()
	p := &fakeProvider{expiresIn: 3600}
	mux := http.NewServeMux()
	mux.HandleFunc("/auth", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		p.mu.Lock()
		p.lastAuth = q
		p.challenge = q.Get("code_challenge")
		iss := p.iss
		p.mu.Unlock()
		back := url.Values{"code": {"the-code"}, "state": {q.Get("state")}}
		if iss != "" {
			back.Set("iss", iss)
		}
		http.Redirect(w, r, q.Get("redirect_uri")+"?"+back.Encode(), http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		u, pw, _ := r.BasicAuth()
		p.mu.Lock()
		p.lastToken = r.PostForm
		p.basicUser, p.basicPass = u, pw
		challenge := p.challenge
		p.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.PostForm.Get("grant_type") {
		case "authorization_code":
			sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
			if r.PostForm.Get("code") != "the-code" || base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant"})
				return
			}
			n := p.exchanges.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "at-" + strconv.Itoa(int(n)), "refresh_token": "rt-1",
				"expires_in": p.expiresIn, "token_type": "Bearer",
			})
		case "refresh_token":
			n := p.refreshes.Add(1)
			if r.PostForm.Get("refresh_token") != "rt-"+strconv.Itoa(int(n)) {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "fresh-" + strconv.Itoa(int(n)), "refresh_token": "rt-" + strconv.Itoa(int(n)+1),
				"expires_in": 3600, "token_type": "Bearer",
			})
		case "urn:ietf:params:oauth:grant-type:device_code":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "dev-access", "refresh_token": "dev-refresh", "expires_in": 3600, "token_type": "Bearer",
			})
		default:
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "unsupported_grant_type"})
		}
	})
	mux.HandleFunc("/device", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"device_code": "dev", "user_code": "ABCD-EFGH", "expires_in": 600,
			"verification_uri": p.srv.URL + "/verify", "interval": 1,
		})
	})
	p.srv = httptest.NewServer(mux)
	t.Cleanup(p.srv.Close)
	if provider == "microsoft" {
		t.Setenv(EnvOAuthMSAuth, p.srv.URL+"/auth")
		t.Setenv(EnvOAuthMSToken, p.srv.URL+"/token")
		t.Setenv(EnvOAuthMSDevice, p.srv.URL+"/device")
	} else {
		t.Setenv(EnvOAuthGoogleAuth, p.srv.URL+"/auth")
		t.Setenv(EnvOAuthGoogleToken, p.srv.URL+"/token")
		t.Setenv(EnvOAuthGoogleDevice, p.srv.URL+"/device")
	}
	return p
}

func isolateOAuth(t *testing.T) {
	t.Helper()
	IsolateTestEnvTB(t)
	SetDefaultTokenStore(NewTokenStore(filepath.Join(t.TempDir(), "secrets")))
	t.Cleanup(func() { SetDefaultTokenStore(nil) })
}

func startLoopbackSession(t *testing.T, h *oauthHub, req OAuthRequest) (OAuthStart, *oauthSession) {
	t.Helper()
	st, err := h.start(req)
	if err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	sess := h.sess[st.SessionID]
	h.mu.Unlock()
	if sess == nil {
		t.Fatal("session not registered")
	}
	t.Cleanup(func() { h.cancel(st.SessionID) })
	return st, sess
}

func waitPoll(t *testing.T, h *oauthHub, id string) OAuthPoll {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		poll, err := h.poll(id)
		if err != nil {
			t.Fatal(err)
		}
		if poll.Done {
			return poll
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the sign-in did not finish")
	return OAuthPoll{}
}

func TestOAuthAuthorizeURLCarriesStateAndPKCE(t *testing.T) {
	isolateOAuth(t)
	newFakeProvider(t, "google")

	h := newOAuthHub()
	st, sess := startLoopbackSession(t, h, OAuthRequest{
		Provider: "google", Address: "ada@example.com", ClientID: "cid",
	})
	u, err := url.Parse(st.AuthURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("state") == "" || q.Get("state") != sess.flow.State || len(q.Get("state")) < 16 {
		t.Fatalf("state %q, the session's %q", q.Get("state"), sess.flow.State)
	}
	sum := sha256.Sum256([]byte(sess.flow.Verifier))
	if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(sum[:]) {
		t.Fatalf("PKCE missing or not the verifier's: %v", q)
	}
	if !strings.HasPrefix(q.Get("redirect_uri"), "http://127.0.0.1:") || !strings.HasSuffix(q.Get("redirect_uri"), OAuthRedirectPath) {
		t.Fatalf("redirect_uri = %q", q.Get("redirect_uri"))
	}
	if q.Get("scope") != "https://mail.google.com/" || q.Get("access_type") != "offline" || q.Get("login_hint") != "ada@example.com" {
		t.Fatalf("scope or parameters: %v", q)
	}
}

func TestOAuthCallbackRejectsForeignState(t *testing.T) {
	isolateOAuth(t)
	p := newFakeProvider(t, "google")

	h := newOAuthHub()
	_, sess := startLoopbackSession(t, h, OAuthRequest{
		Provider: "google", Address: "ada@example.com", ClientID: "cid",
	})
	// Any local process (or a web page the browser is pointed at) can reach
	// the loopback port. Without the state check it could complete the flow
	// with its own code and bind the attacker's mailbox to this account.
	for _, q := range []string{"?code=attacker-code", "?code=x&state=wrong"} {
		resp, err := http.Get(sess.loopback.RedirectURL + q)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("callback %s returned %d", q, resp.StatusCode)
		}
	}
	if p.exchanges.Load() != 0 {
		t.Fatal("an attacker's code must never be exchanged")
	}
	select {
	case <-sess.done:
		t.Fatal("the session must stay open")
	default:
	}
}

// The whole sign-in, the browser played by an HTTP client following the
// provider's redirect: the client from the build (as the release supplies
// it), the code exchanged with its verifier, the token kept with the
// client id and not the configured secret.
func TestOAuthSignInWithTheBuildsClient(t *testing.T) {
	isolateOAuth(t)
	p := newFakeProvider(t, "google")
	oauthGoogleClientID, oauthGoogleClientSecret = "build-cid", "build-secret"
	t.Cleanup(func() { oauthGoogleClientID, oauthGoogleClientSecret = "", "" })

	h := newOAuthHub()
	st, _ := startLoopbackSession(t, h, OAuthRequest{Provider: "google", Address: "ada@example.com"})
	if q, _ := url.Parse(st.AuthURL); q.Query().Get("client_id") != "build-cid" {
		t.Fatalf("authorize URL's client: %q", q.Query().Get("client_id"))
	}
	resp, err := http.Get(st.AuthURL) // the browser: consent, then back to 127.0.0.1
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(body), "signed in") {
		t.Fatalf("the browser's page: %d %q", resp.StatusCode, body)
	}
	poll := waitPoll(t, h, st.SessionID)
	if poll.Error != "" || poll.Account.Address != "ada@example.com" {
		t.Fatalf("poll = %+v", poll)
	}
	if p.basicUser != "build-cid" || p.basicPass != "build-secret" {
		t.Fatal("the token request did not authenticate as the build's client")
	}
	cfg, ok := h.takeConfig(st.SessionID)
	if !ok || cfg.IMAP.Host != "imap.gmail.com:993" || cfg.IMAP.Auth != "xoauth2" || cfg.SMTP.Auth != "xoauth2" {
		t.Fatalf("account = %+v", cfg)
	}
	tok, err := DefaultTokenStore().Get("ada@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if tok.ClientID != "build-cid" || tok.ClientSecret != "" || tok.RefreshToken != "rt-1" || tok.AccessToken != "at-1" {
		t.Fatalf("kept %+v", tok)
	}
}

// A client the person typed is kept with its secret, so a refresh works
// when nothing else names it.
func TestOAuthTypedClientIsKept(t *testing.T) {
	isolateOAuth(t)
	newFakeProvider(t, "google")
	h := newOAuthHub()
	st, _ := startLoopbackSession(t, h, OAuthRequest{
		Provider: "google", Address: "ada@example.com", ClientID: "cid", ClientSecret: "csec",
	})
	resp, err := http.Get(st.AuthURL)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if poll := waitPoll(t, h, st.SessionID); poll.Error != "" {
		t.Fatal(poll.Error)
	}
	tok, err := DefaultTokenStore().Get("ada@example.com")
	if err != nil || tok.ClientID != "cid" || tok.ClientSecret != "csec" {
		t.Fatalf("kept %+v %v", tok, err)
	}
}

func TestOAuthProviderRefusal(t *testing.T) {
	isolateOAuth(t)
	newFakeProvider(t, "google")
	h := newOAuthHub()
	st, sess := startLoopbackSession(t, h, OAuthRequest{Provider: "google", Address: "ada@example.com", ClientID: "cid"})
	evil := `<script>alert(1)</script>`
	resp, err := http.Get(sess.loopback.RedirectURL + "?error=access_denied&error_description=" + url.QueryEscape(evil) + "&state=" + url.QueryEscape(sess.flow.State))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if strings.Contains(string(body), "<script>") || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("the page echoed the provider's words: %q %q", resp.Header.Get("Content-Type"), body)
	}
	poll := waitPoll(t, h, st.SessionID)
	if !strings.Contains(poll.Error, "not granted") {
		t.Fatalf("poll = %+v", poll)
	}
}

// Microsoft's /common serves every tenant: its Server's issuer is the
// template https://login.microsoftonline.com/{tenantid}/v2.0 (goframework
// R213), so any tenant's iss is taken, a Microsoft URL of another shape or
// another server's refused, and an answer without iss taken.
func TestOAuthMicrosoftTenantIssuer(t *testing.T) {
	for _, c := range []struct {
		iss string
		ok  bool
	}{
		{"https://login.microsoftonline.com/9188040d-6c67-4c5b-b112-36a304b66dad/v2.0", true},
		{"https://evil.example.com", false},
		{"https://login.microsoftonline.com/common/oauth2/v2.0/token", false},
		{"https://login.microsoftonline.com/a/b/v2.0", false},
		{"", true},
	} {
		isolateOAuth(t)
		p := newFakeProvider(t, "microsoft")
		p.iss = c.iss
		h := newOAuthHub()
		st, _ := startLoopbackSession(t, h, OAuthRequest{Provider: "microsoft", Address: "ada@example.com", ClientID: "ms-cid"})
		if q, _ := url.Parse(st.AuthURL); !strings.Contains(q.Query().Get("scope"), "IMAP.AccessAsUser.All") {
			t.Fatalf("scope %q", q.Query().Get("scope"))
		}
		resp, err := http.Get(st.AuthURL)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		poll := waitPoll(t, h, st.SessionID)
		if (poll.Error == "") != c.ok {
			t.Fatalf("iss %q: poll = %+v", c.iss, poll)
		}
		if c.ok && (p.basicUser != "" || p.lastToken.Get("client_id") != "ms-cid") {
			t.Fatal("Microsoft's public client must send its id and no secret")
		}
	}
}

// Microsoft's device grant: a code to type on another device.
func TestOAuthDeviceFlow(t *testing.T) {
	isolateOAuth(t)
	newFakeProvider(t, "microsoft")
	t.Setenv(EnvOAuthMSClient, "env-cid")
	h := newOAuthHub()
	st, err := h.start(OAuthRequest{Provider: "microsoft", Address: "ada@example.com", Flow: "device"})
	if err != nil {
		t.Fatal(err)
	}
	if st.UserCode != "ABCD-EFGH" || st.Flow != "device" {
		t.Fatalf("%+v", st)
	}
	poll := waitPoll(t, h, st.SessionID)
	if poll.Error != "" || poll.Account.Address != "ada@example.com" {
		t.Fatalf("poll %+v", poll)
	}
	tok, err := DefaultTokenStore().Get("ada-example-com")
	if err != nil || tok.AccessToken != "dev-access" || tok.ClientID != "env-cid" {
		t.Fatalf("stored %+v %v", tok, err)
	}
}

func TestOAuthWithoutAClientSaysHow(t *testing.T) {
	isolateOAuth(t)
	_, err := newOAuthHub().start(OAuthRequest{Provider: "google", Address: "ada@example.com"})
	if err == nil || !strings.Contains(err.Error(), EnvOAuthGoogleClient) || !strings.Contains(err.Error(), OAuthClientsFileName) {
		t.Fatalf("err = %v", err)
	}
	if _, err := newOAuthHub().start(OAuthRequest{Provider: "google", Address: "ada@example.com", ClientID: "c", Flow: "device"}); err == nil {
		t.Fatal("Google's device flow cannot reach Gmail: it must be refused")
	}
}

// The request's client, then the environment's, the file's, the build's.
func TestOAuthClientChain(t *testing.T) {
	isolateOAuth(t)
	oauthMicrosoftClientID = "build-ms"
	t.Cleanup(func() { oauthMicrosoftClientID = "" })
	resolve := func(r OAuthRequest) (OAuthRequest, string) {
		from, err := resolveOAuthClient(&r)
		if err != nil {
			t.Fatal(err)
		}
		return r, from
	}
	if r, from := resolve(OAuthRequest{Provider: "microsoft"}); r.ClientID != "build-ms" || from != "build" {
		t.Fatalf("build: %+v %s", r, from)
	}
	if !OAuthConfigured("microsoft") || OAuthConfigured("google") {
		t.Fatal("OAuthConfigured")
	}
	if err := os.MkdirAll(ConfigDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(OAuthClientsFile(), []byte(`{"microsoft":{"clientId":"file-ms"},"google":{"clientId":"file-g","clientSecret":"file-gs"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if r, from := resolve(OAuthRequest{Provider: "microsoft"}); r.ClientID != "file-ms" || from != "file" {
		t.Fatalf("file: %+v %s", r, from)
	}
	if r, _ := resolve(OAuthRequest{Provider: "google"}); r.ClientID != "file-g" || r.ClientSecret != "file-gs" {
		t.Fatalf("file google: %+v", r)
	}
	t.Setenv(EnvOAuthMSClient, "env-ms")
	if r, from := resolve(OAuthRequest{Provider: "microsoft"}); r.ClientID != "env-ms" || from != "environment" {
		t.Fatalf("environment: %+v %s", r, from)
	}
	if r, from := resolve(OAuthRequest{Provider: "microsoft", ClientID: " typed "}); r.ClientID != "typed" || from != "request" {
		t.Fatalf("request: %+v %s", r, from)
	}
	if got := secretForClient("google", "file-g"); got != "file-gs" {
		t.Fatalf("secretForClient = %q", got)
	}
	if err := os.WriteFile(OAuthClientsFile(), []byte(`{broken`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvOAuthMSClient, "")
	if _, err := resolveOAuthClient(&OAuthRequest{Provider: "google"}); err == nil {
		t.Fatal("a broken oauth-clients.json must be said, not ignored")
	}
}

func TestRefreshUsesStoredClientID(t *testing.T) {
	isolateOAuth(t)
	p := newFakeProvider(t, "google")
	fresh, err := refreshOAuthToken(TokenBlob{
		Provider: "google", RefreshToken: "rt-1", ClientID: "stored-cid", ClientSecret: "stored-secret",
	})
	if err != nil {
		t.Fatalf("refresh failed without env credentials: %v", err)
	}
	if fresh.AccessToken != "fresh-1" || fresh.RefreshToken != "rt-2" || fresh.ClientID != "stored-cid" {
		t.Fatalf("token = %+v", fresh)
	}
	if p.basicUser != "stored-cid" || p.refreshes.Load() != 1 {
		t.Fatal("refreshed as another client, or not once")
	}
	if _, err := refreshOAuthToken(TokenBlob{Provider: "google", RefreshToken: "rt"}); err == nil {
		t.Fatal("refresh without any client id must error")
	}
}
