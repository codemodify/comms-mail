package mailcore

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Which OAuth client (the app registered with Google or Microsoft) a
// sign-in uses. comms-mail's source holds no client id and no secret:
// the release build supplies them, so Gmail and Microsoft 365 sign in out
// of the box, and anyone may bring their own. The first of these that
// names a client id wins, its secret with it:
//
//  1. the sign-in's own request (the account form's "OAuth client id");
//  2. the environment: COMMS_MAIL_OAUTH_GOOGLE_CLIENT_ID and _SECRET,
//     COMMS_MAIL_OAUTH_MS_CLIENT_ID (and _SECRET, for a confidential app);
//  3. ~/.config/comms-mail/oauth-clients.json (OAuthClientsFile);
//  4. the build: -ldflags "-X" of the variables below (the Makefile's
//     OAUTH_* variables; docs/oauth.md).
//
// Microsoft's app is a public client: PKCE alone proves it, no secret.
// Google's desktop clients come with a "secret" that Google itself does
// not treat as one (it ships in every installed copy); the owner's rule
// is that it is never committed, so it comes from the build or the file
// like the id.

// Set by the release build, never in the source (-X needs plain string
// variables, so these are not constants).
var (
	oauthGoogleClientID     string
	oauthGoogleClientSecret string
	oauthMicrosoftClientID  string
)

// OAuthClientsFileName is the file a user, a packager or a test names its
// OAuth clients in, in ConfigDir.
const OAuthClientsFileName = "oauth-clients.json"

// OAuthClient is one provider's registered app.
type OAuthClient struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret,omitempty"`
}

// OAuthClients is oauth-clients.json: {"google": {...}, "microsoft": {...}}.
type OAuthClients struct {
	Google    OAuthClient `json:"google"`
	Microsoft OAuthClient `json:"microsoft"`
}

// OAuthClientsFile is where oauth-clients.json is read from.
func OAuthClientsFile() string { return filepath.Join(ConfigDir(), OAuthClientsFileName) }

// oauthClientsFromFile reads oauth-clients.json; a missing file is no
// clients, a broken one an error (said, never ignored silently).
func oauthClientsFromFile() (OAuthClients, error) {
	var c OAuthClients
	b, err := os.ReadFile(OAuthClientsFile())
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return OAuthClients{}, fmt.Errorf("oauth: %s: %w", OAuthClientsFileName, err)
	}
	return c, nil
}

// oauthClientCandidate is a client and where it came from (for messages:
// the id and secret themselves are never shown).
type oauthClientCandidate struct {
	OAuthClient
	From string // request, environment, file, build
}

// oauthClientChain is every client configured for provider, in the order
// above (the request's not included).
func oauthClientChain(provider string) ([]oauthClientCandidate, error) {
	var out []oauthClientCandidate
	add := func(from, id, secret string) {
		id, secret = strings.TrimSpace(id), strings.TrimSpace(secret)
		if id != "" {
			out = append(out, oauthClientCandidate{OAuthClient{id, secret}, from})
		}
	}
	file, ferr := oauthClientsFromFile()
	switch provider {
	case "google":
		add("environment", os.Getenv(EnvOAuthGoogleClient), os.Getenv(EnvOAuthGoogleSecret))
		add("file", file.Google.ClientID, file.Google.ClientSecret)
		add("build", oauthGoogleClientID, oauthGoogleClientSecret)
	case "microsoft":
		add("environment", os.Getenv(EnvOAuthMSClient), os.Getenv(EnvOAuthMSSecret))
		add("file", file.Microsoft.ClientID, file.Microsoft.ClientSecret)
		add("build", oauthMicrosoftClientID, "")
	}
	return out, ferr
}

// resolveOAuthClient fills req's client from the chain when the request
// names none, and says where it came from.
func resolveOAuthClient(req *OAuthRequest) (string, error) {
	if strings.TrimSpace(req.ClientID) != "" {
		req.ClientID = strings.TrimSpace(req.ClientID)
		req.ClientSecret = strings.TrimSpace(req.ClientSecret)
		return "request", nil
	}
	chain, err := oauthClientChain(req.Provider)
	if len(chain) == 0 {
		if err != nil {
			return "", err
		}
		return "", nil
	}
	req.ClientID, req.ClientSecret = chain[0].ClientID, chain[0].ClientSecret
	return chain[0].From, nil
}

// secretForClient is the secret configured for the client id a token was
// issued to: a token outlives the build (or the file) that signed it in,
// and is refreshed by the same client or not at all.
func secretForClient(provider, clientID string) string {
	chain, _ := oauthClientChain(provider)
	for _, c := range chain {
		if c.ClientID == clientID {
			return c.ClientSecret
		}
	}
	return ""
}

// OAuthConfigured tells whether provider can sign in without the user
// bringing a client id (what the account forms show).
func OAuthConfigured(provider string) bool {
	chain, _ := oauthClientChain(provider)
	return len(chain) > 0
}
