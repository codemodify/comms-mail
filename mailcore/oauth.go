package mailcore

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	oauth2 "goframework.io/auth-oauth2"
	open "goframework.io/system-open"
)

// Signing in with Google or Microsoft (OAuth 2.0), on goframework's
// auth-oauth2: the authorization code grant with PKCE (S256) through the
// system browser and a redirect to 127.0.0.1 (RFC 8252), or the device
// grant (a code typed on another device; Microsoft only, as Google gives
// Gmail's scope to no device client); refresh through a Source per
// account, once for every connection waiting, the rotated refresh token
// saved before use. Tokens are kept in the secret store in use
// (secret.go's TokenStore). The token signs IMAP and SMTP in by XOAUTH2.
// Which client (registered app) signs in: oauthclients.go.

const (
	EnvOAuthGoogleClient = "COMMS_MAIL_OAUTH_GOOGLE_CLIENT_ID"
	EnvOAuthGoogleSecret = "COMMS_MAIL_OAUTH_GOOGLE_CLIENT_SECRET"
	EnvOAuthMSClient     = "COMMS_MAIL_OAUTH_MS_CLIENT_ID"
	EnvOAuthMSSecret     = "COMMS_MAIL_OAUTH_MS_CLIENT_SECRET"
	EnvOAuthGoogleAuth   = "COMMS_MAIL_OAUTH_GOOGLE_AUTH_URL"
	EnvOAuthGoogleToken  = "COMMS_MAIL_OAUTH_GOOGLE_TOKEN_URL"
	EnvOAuthGoogleDevice = "COMMS_MAIL_OAUTH_GOOGLE_DEVICE_URL"
	EnvOAuthMSAuth       = "COMMS_MAIL_OAUTH_MS_AUTH_URL"
	EnvOAuthMSToken      = "COMMS_MAIL_OAUTH_MS_TOKEN_URL"
	EnvOAuthMSDevice     = "COMMS_MAIL_OAUTH_MS_DEVICE_URL"
)

// OAuthRedirectPath is the loopback redirect's path: the browser comes
// back to http://127.0.0.1:<a free port>/oauth/callback.
const OAuthRedirectPath = "/oauth/callback"

// OAuthStart is oauth.start result (browser or device flow).
type OAuthStart struct {
	SessionID       string `json:"sessionId"`
	Provider        string `json:"provider"`
	Flow            string `json:"flow"` // loopback | device
	AuthURL         string `json:"authUrl,omitempty"`
	DeviceCode      string `json:"deviceCode,omitempty"`
	UserCode        string `json:"userCode,omitempty"`
	VerificationURL string `json:"verificationUrl,omitempty"`
	Message         string `json:"message"`
}

// OAuthPoll is oauth.poll result.
type OAuthPoll struct {
	Done    bool    `json:"done"`
	Pending bool    `json:"pending"`
	Error   string  `json:"error,omitempty"`
	Account Account `json:"account,omitempty"`
}

// OAuthRequest is StartOAuth's input: the provider, the address, and the
// client ID and secret when the user brings their own.
type OAuthRequest struct {
	Provider     string `json:"provider"`
	Address      string `json:"address"`
	Name         string `json:"name,omitempty"`
	ClientID     string `json:"clientId,omitempty"`
	ClientSecret string `json:"clientSecret,omitempty"`
	Flow         string `json:"flow,omitempty"` // loopback (default), device
}

// oauthSessionLife is how long a sign-in waits for the person.
const oauthSessionLife = 15 * time.Minute

type oauthSession struct {
	id         string
	req        OAuthRequest
	clientFrom string // where the client came from (oauthclients.go)
	flowKind   string
	config     *oauth2.Config
	flow       *oauth2.Flow     // loopback
	loopback   *oauth2.Loopback // loopback
	device     *oauth2.Device   // device
	authURL    string
	ctx        context.Context
	stop       context.CancelFunc
	mu         sync.Mutex
	done       chan struct{}
	err        error
	account    Account
	cfg        AccountConfig
	started    time.Time
}

type oauthHub struct {
	mu   sync.Mutex
	sess map[string]*oauthSession
}

func newOAuthHub() *oauthHub {
	return &oauthHub{sess: map[string]*oauthSession{}}
}

// errNoOAuthClient says how to give comms-mail a client.
func errNoOAuthClient(provider string) error {
	env := EnvOAuthGoogleClient
	if provider == "microsoft" {
		env = EnvOAuthMSClient
	}
	return fmt.Errorf("oauth: this build of comms-mail has no %s client id: set %s, name one in %s, or type your own app's id in the account form (docs/oauth.md)",
		providerTitle(provider), env, OAuthClientsFile())
}

func providerTitle(p string) string {
	switch p {
	case "google":
		return "Google"
	case "microsoft":
		return "Microsoft"
	}
	return p
}

func (h *oauthHub) start(req OAuthRequest) (OAuthStart, error) {
	req.Provider = strings.ToLower(strings.TrimSpace(req.Provider))
	if req.Provider == "" {
		req.Provider = ProviderForAddress(req.Address)
	}
	if req.Provider != "google" && req.Provider != "microsoft" {
		return OAuthStart{}, fmt.Errorf("oauth: provider must be google or microsoft (got %q)", req.Provider)
	}
	from, err := resolveOAuthClient(&req)
	if err != nil {
		return OAuthStart{}, err
	}
	if req.ClientID == "" {
		return OAuthStart{}, errNoOAuthClient(req.Provider)
	}
	flow := strings.ToLower(strings.TrimSpace(req.Flow))
	if flow == "" {
		flow = "loopback"
	}
	ctx, stop := context.WithTimeout(context.Background(), oauthSessionLife)
	s := &oauthSession{
		id: randID(12), req: req, clientFrom: from, flowKind: flow,
		config: oauthConfig(req), ctx: ctx, stop: stop,
		done: make(chan struct{}), started: time.Now(),
	}
	switch flow {
	case "device":
		err = s.startDevice()
	case "loopback":
		if err = s.startLoopback(); err != nil && req.Provider == "microsoft" {
			// no loopback port (a sandbox): Microsoft's device grant still works
			lerr := err
			s.flowKind = "device"
			if err = s.startDevice(); err != nil {
				err = fmt.Errorf("oauth: loopback: %v; device: %w", lerr, err)
			}
		}
	default:
		err = fmt.Errorf("oauth: flow must be loopback or device (got %q)", flow)
	}
	if err != nil {
		stop()
		return OAuthStart{}, err
	}
	h.mu.Lock()
	h.sess[s.id] = s
	h.mu.Unlock()
	if s.flowKind == "loopback" {
		openAuthURL(s.authURL)
	}
	return s.toStart(), nil
}

func (h *oauthHub) poll(id string) (OAuthPoll, error) {
	h.mu.Lock()
	s := h.sess[id]
	h.mu.Unlock()
	if s == nil {
		return OAuthPoll{}, fmt.Errorf("oauth: unknown session")
	}
	select {
	case <-s.done:
		acct, ferr := s.result()
		if ferr != nil {
			return OAuthPoll{Done: true, Error: ferr.Error()}, nil
		}
		return OAuthPoll{Done: true, Account: acct}, nil
	default:
		if time.Since(s.started) > oauthSessionLife {
			return OAuthPoll{Done: true, Error: "oauth: timed out"}, nil
		}
		return OAuthPoll{Pending: true}, nil
	}
}

func (h *oauthHub) takeConfig(id string) (AccountConfig, bool) {
	h.mu.Lock()
	s := h.sess[id]
	h.mu.Unlock()
	if s == nil {
		return AccountConfig{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cfg.ID == "" {
		return AccountConfig{}, false
	}
	return s.cfg, true
}

// cancel gives the sign-in up: its loopback port closes, its device poll
// stops.
func (h *oauthHub) cancel(id string) {
	h.mu.Lock()
	s := h.sess[id]
	delete(h.sess, id)
	h.mu.Unlock()
	if s != nil {
		s.stop()
	}
}

func (s *oauthSession) toStart() OAuthStart {
	msg := "Open the page in a browser and approve access."
	if s.flowKind == "device" && s.device != nil {
		msg = "Visit " + s.device.VerificationURI + " and enter code " + s.device.UserCode
	}
	out := OAuthStart{
		SessionID: s.id, Provider: s.req.Provider, Flow: s.flowKind,
		AuthURL: s.authURL, Message: msg,
	}
	if s.device != nil {
		out.DeviceCode, out.UserCode, out.VerificationURL = s.device.DeviceCode, s.device.UserCode, s.device.VerificationURI
	}
	return out
}

// oauthProviderHosts are the provider's IMAP and SMTP servers, for an
// address whose domain is its own (a Google Workspace or Microsoft 365
// domain as much as gmail.com).
func oauthProviderHosts(provider string) (imap, smtp ServerConfig) {
	if provider == "google" {
		return ServerConfig{Host: "imap.gmail.com:993", TLSMode: string(TLSImplicit)},
			ServerConfig{Host: "smtp.gmail.com:465", TLSMode: string(TLSImplicit)}
	}
	return ServerConfig{Host: "outlook.office365.com:993", TLSMode: string(TLSImplicit)},
		ServerConfig{Host: "smtp.office365.com:587", TLSMode: string(TLSStartTLS)}
}

func (s *oauthSession) finishOK(tok *oauth2.Token) {
	addr := strings.TrimSpace(s.req.Address)
	if addr == "" {
		addr = "user@" + s.req.Provider + ".invalid"
	}
	name := strings.TrimSpace(s.req.Name)
	if name == "" {
		name = DisplayName(addr)
	}
	id := safeID(addr)
	imap, smtp := oauthProviderHosts(s.req.Provider)
	imap.User, imap.Auth = addr, "xoauth2"
	smtp.User, smtp.Auth = addr, "xoauth2"
	cfg := AccountConfig{
		ID: id, Name: name, Address: addr, Provider: s.req.Provider, Protocol: ProtoIMAP,
		IMAP: imap, SMTP: smtp,
	}
	blob := blobFromToken(tok)
	blob.Provider = s.req.Provider
	// The client id is needed an hour later to refresh: a token is
	// refreshed by the client it was issued to. The secret is kept only
	// when the person typed it; a configured one is looked up again then.
	blob.ClientID = s.req.ClientID
	if s.clientFrom == "request" {
		blob.ClientSecret = s.req.ClientSecret
	}
	forgetOAuthSources(id, addr)
	putErr := errors.Join(DefaultTokenStore().Put(id, blob), DefaultTokenStore().Put(addr, blob))
	if putErr != nil {
		s.fail(fmt.Errorf("oauth: signed in, but the token could not be kept: %w", putErr))
		return
	}
	s.mu.Lock()
	s.account = accountFromConfig(cfg, ProtoIMAP)
	s.cfg = cfg
	s.mu.Unlock()
	s.closeDone()
}

func (s *oauthSession) fail(err error) {
	s.mu.Lock()
	if s.err == nil {
		s.err = err
	}
	s.mu.Unlock()
	s.closeDone()
}

func (s *oauthSession) result() (Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.account, s.err
}

func (s *oauthSession) closeDone() {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-s.done:
	default:
		close(s.done)
		s.stop()
	}
}

// startLoopback begins the code grant with its redirect on 127.0.0.1;
// auth-oauth2's Loopback answers the browser's return of this flow once
// (another state is answered 400 and changes nothing).
func (s *oauthSession) startLoopback() error {
	lb, err := oauth2.NewLoopback(OAuthRedirectPath)
	if err != nil {
		return err
	}
	lb.Done = "comms-mail is signed in. You can close this tab."
	lb.Failed = "comms-mail is not signed in. You can close this tab and try again from comms-mail."
	config := *s.config
	config.RedirectURL = lb.RedirectURL
	flow, err := config.Begin(s.ctx)
	if err != nil {
		lb.Close()
		return err
	}
	s.config, s.flow, s.loopback, s.authURL = &config, flow, lb, flow.URL
	go func() {
		query, err := lb.Wait(s.ctx, flow)
		if err != nil {
			s.fail(fmt.Errorf("oauth: %w", err))
			return
		}
		acceptTenantIssuer(s.req.Provider, flow, query)
		tok, err := config.Complete(s.ctx, flow, query)
		if err != nil {
			s.fail(oauthError(err))
			return
		}
		s.finishOK(tok)
	}()
	return nil
}

// acceptTenantIssuer: Microsoft's /common endpoint serves every tenant,
// each its own issuer (https://login.microsoftonline.com/<tenant>/v2.0),
// so the Server names none; should the answer carry one (RFC 9207), one
// of Microsoft's own is taken as the flow's. A mix-up between servers
// cannot happen here anyway: each sign-in has a loopback port of its own,
// for one server.
func acceptTenantIssuer(provider string, flow *oauth2.Flow, query url.Values) {
	if provider != "microsoft" || flow.Issuer != "" {
		return
	}
	if iss := query["iss"]; len(iss) == 1 && strings.HasPrefix(iss[0], "https://login.microsoftonline.com/") {
		flow.Issuer = iss[0]
	}
}

func (s *oauthSession) startDevice() error {
	if s.req.Provider == "google" && os.Getenv(EnvOAuthGoogleDevice) == "" {
		return fmt.Errorf("oauth: Google does not allow Gmail's access to the device flow: sign in in a browser (the loopback flow)")
	}
	device, err := s.config.Device(s.ctx)
	if err != nil {
		return oauthError(err)
	}
	s.device = device
	s.authURL = device.VerificationURIComplete
	if s.authURL == "" {
		s.authURL = device.VerificationURI
	}
	go func() {
		tok, err := s.config.PollDevice(s.ctx, device)
		if err != nil {
			s.fail(oauthError(err))
			return
		}
		s.finishOK(tok)
	}()
	return nil
}

// oauthError words the framework's errors for the person.
func oauthError(err error) error {
	switch {
	case errors.Is(err, oauth2.ErrAccessDenied):
		return fmt.Errorf("oauth: access was not granted (%w)", err)
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("oauth: timed out")
	case errors.Is(err, context.Canceled):
		return fmt.Errorf("oauth: cancelled")
	}
	return err
}

// oauthServer is provider's authorization server, written by hand from
// its documentation (neither publishes RFC 8414 metadata for these
// endpoints); the COMMS_MAIL_OAUTH_* URL variables point it at a test's.
// It names no revocation endpoint: comms-mail never revokes a grant
// (removing an account forgets its tokens here, nothing more), so no
// call can reach a provider that way (TestOAuthNeverRevokes).
func oauthServer(provider string) *oauth2.Server {
	env := func(name, def string) string {
		if v := strings.TrimSpace(os.Getenv(name)); v != "" {
			return v
		}
		return def
	}
	if provider == "microsoft" {
		return &oauth2.Server{
			AuthorizationEndpoint:       env(EnvOAuthMSAuth, "https://login.microsoftonline.com/common/oauth2/v2.0/authorize"),
			TokenEndpoint:               env(EnvOAuthMSToken, "https://login.microsoftonline.com/common/oauth2/v2.0/token"),
			DeviceAuthorizationEndpoint: env(EnvOAuthMSDevice, "https://login.microsoftonline.com/common/oauth2/v2.0/devicecode"),
		}
	}
	server := &oauth2.Server{
		AuthorizationEndpoint:       env(EnvOAuthGoogleAuth, "https://accounts.google.com/o/oauth2/v2/auth"),
		TokenEndpoint:               env(EnvOAuthGoogleToken, "https://oauth2.googleapis.com/token"),
		DeviceAuthorizationEndpoint: env(EnvOAuthGoogleDevice, "https://oauth2.googleapis.com/device/code"),
	}
	if os.Getenv(EnvOAuthGoogleAuth) == "" {
		// Google names itself in its answers (RFC 9207's iss)
		server.Issuer = "https://accounts.google.com"
	}
	return server
}

// oauthScopes are the scopes asked: IMAP and SMTP, and a refresh token.
func oauthScopes(provider string) []string {
	if provider == "microsoft" {
		return []string{"offline_access", "https://outlook.office.com/IMAP.AccessAsUser.All", "https://outlook.office.com/SMTP.Send"}
	}
	return []string{"https://mail.google.com/"}
}

// oauthHTTP is the client used for every token endpoint call: bounded.
// auth-oauth2 follows no redirect.
var oauthHTTP = &http.Client{Timeout: 60 * time.Second}

// oauthConfig is the auth-oauth2 client for req's provider and client.
func oauthConfig(req OAuthRequest) *oauth2.Config {
	params := url.Values{}
	if req.Provider == "google" {
		params.Set("access_type", "offline") // a refresh token
		params.Set("prompt", "consent")
	} else {
		params.Set("prompt", "select_account")
	}
	if req.Address != "" {
		params.Set("login_hint", req.Address)
	}
	return &oauth2.Config{
		Server: oauthServer(req.Provider), ClientID: req.ClientID, ClientSecret: req.ClientSecret,
		Scopes: oauthScopes(req.Provider), Parameters: params, HTTP: oauthHTTP,
	}
}

// blobFromToken and tokenFromBlob carry a token between auth-oauth2 and
// the secret store's TokenBlob (whose JSON older builds wrote).
func blobFromToken(t *oauth2.Token) TokenBlob {
	return TokenBlob{AccessToken: t.AccessToken, RefreshToken: t.RefreshToken, Expiry: t.Expiry,
		TokenType: t.TokenType, Scope: t.Scope}
}

func tokenFromBlob(b TokenBlob) *oauth2.Token {
	typ := b.TokenType
	if typ == "" {
		typ = "Bearer"
	}
	return &oauth2.Token{AccessToken: b.AccessToken, RefreshToken: b.RefreshToken, Expiry: b.Expiry,
		TokenType: typ, Scope: b.Scope}
}

// refreshClient is the client a stored token is refreshed by: the one it
// was issued to, its secret as typed then or as configured now.
func refreshClient(tok TokenBlob) (OAuthRequest, error) {
	req := OAuthRequest{Provider: tok.Provider, ClientID: tok.ClientID, ClientSecret: tok.ClientSecret}
	if req.ClientID == "" {
		// a token of an older build that kept no client id: the configured one
		if _, err := resolveOAuthClient(&req); err != nil {
			return req, err
		}
	} else if req.ClientSecret == "" {
		req.ClientSecret = secretForClient(req.Provider, req.ClientID)
	}
	if req.ClientID == "" {
		return req, fmt.Errorf("oauth: cannot refresh without client id")
	}
	return req, nil
}

// refreshOAuthToken refreshes tok once (no Source, no store): what a
// caller keeping the token itself uses.
func refreshOAuthToken(tok TokenBlob) (TokenBlob, error) {
	req, err := refreshClient(tok)
	if err != nil {
		return TokenBlob{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	fresh, err := oauthConfig(req).Refresh(ctx, tokenFromBlob(tok))
	if err != nil {
		return TokenBlob{}, err
	}
	out := blobFromToken(fresh)
	out.Provider, out.ClientID, out.ClientSecret = tok.Provider, req.ClientID, tok.ClientSecret
	return out, nil
}

// blobStore is auth-oauth2's Store on one key of the TokenStore: a Source
// reads it before refreshing (another process may have refreshed) and
// saves a rotated refresh token before anyone uses the new access token.
type blobStore struct {
	key  string
	meta TokenBlob // provider and client, kept with every save
}

func (b *blobStore) Token(context.Context) (*oauth2.Token, error) {
	tok, err := DefaultTokenStore().Get(b.key)
	if err != nil {
		return nil, err
	}
	return tokenFromBlob(tok), nil
}

func (b *blobStore) SaveToken(_ context.Context, t *oauth2.Token) error {
	blob := blobFromToken(t)
	blob.Provider, blob.ClientID, blob.ClientSecret = b.meta.Provider, b.meta.ClientID, b.meta.ClientSecret
	return DefaultTokenStore().Put(b.key, blob)
}

// oauthSources are the Sources of the accounts signed in, by token key:
// every IMAP and SMTP connection of an account asks the same one, so an
// expiring token is refreshed once.
var oauthSources struct {
	mu sync.Mutex
	of map[string]*oauth2.Source
}

func oauthSourceFor(key string, tok TokenBlob) (*oauth2.Source, error) {
	oauthSources.mu.Lock()
	defer oauthSources.mu.Unlock()
	if src := oauthSources.of[key]; src != nil {
		return src, nil
	}
	req, err := refreshClient(tok)
	if err != nil {
		return nil, err
	}
	meta := TokenBlob{Provider: tok.Provider, ClientID: req.ClientID, ClientSecret: tok.ClientSecret}
	src := oauthConfig(req).Source(tokenFromBlob(tok), &blobStore{key: key, meta: meta})
	if oauthSources.of == nil {
		oauthSources.of = map[string]*oauth2.Source{}
	}
	oauthSources.of[key] = src
	return src, nil
}

// forgetOAuthSources drops the Sources of keys: a new sign-in replaces
// their tokens (and ends a Source that needed reauthorizing).
func forgetOAuthSources(keys ...string) {
	oauthSources.mu.Lock()
	defer oauthSources.mu.Unlock()
	for _, k := range keys {
		delete(oauthSources.of, k)
	}
}

// openAuthURL opens the sign-in page in the person's browser, through
// goframework's system-open (xdg-open, open, ShellExecute), when there is
// a desktop to show it on; the front ends show the address either way.
func openAuthURL(u string) {
	if u == "" || os.Getenv("COMMS_MAIL_NO_OPEN") != "" || !open.Possible() {
		return
	}
	_ = open.URI(u, "https")
}

func randID(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
