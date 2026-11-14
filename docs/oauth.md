# Signing in with Google and Microsoft: the OAuth clients

Gmail and Microsoft 365 (and outlook.com) sign in out of the box once the
release build carries comms-mail's OAuth clients: the apps the owner
registers with Google and Microsoft. **No client id and no secret is ever
written into this repository** (commander's Google Drive secret was; it
must not happen again). The build passes them in; a user, a packager or a
test can name others.

## How a sign-in works

comms-maild runs it, on goframework's auth-oauth2 (mailcore/oauth.go):

- the authorization code grant with PKCE (S256), in the system browser
  (goframework system-open: xdg-open, open, ShellExecute), back to a
  redirect on `http://127.0.0.1:<a free port>/oauth/callback` that
  answers the flow's state once (RFC 8252);
- or, for Microsoft only, the device grant (a code typed on any device:
  over ssh, in a sandbox); Google gives Gmail's scope to no device client;
- the tokens kept in the secret store chosen (the desktop's keyring,
  secretvault or the encrypted file), never in mail.json, with the client
  id they were issued to (and a secret only when the person typed it);
- refreshed a minute before they expire by a Source per account, once for
  every IMAP and SMTP connection waiting, a rotated refresh token saved
  before use; a refresh token the provider refuses asks the person to sign
  in again, by name;
- IMAP's `AUTHENTICATE XOAUTH2` and SMTP's `AUTH XOAUTH2` carry the token.

## Which client signs in

The first of these that names a client id, its secret with it
(mailcore/oauthclients.go):

1. the account form's **OAuth client id** (and secret): someone's own app;
2. the environment: `COMMS_MAIL_OAUTH_GOOGLE_CLIENT_ID`,
   `COMMS_MAIL_OAUTH_GOOGLE_CLIENT_SECRET`, `COMMS_MAIL_OAUTH_MS_CLIENT_ID`
   (and `COMMS_MAIL_OAUTH_MS_CLIENT_SECRET` for a confidential app);
3. `~/.config/comms-mail/oauth-clients.json`, mode 0600:
   ```json
   {"google": {"clientId": "….apps.googleusercontent.com", "clientSecret": "…"},
    "microsoft": {"clientId": "00000000-0000-0000-0000-000000000000"}}
   ```
4. the build: `-ldflags -X` of mailcore's `oauthGoogleClientID`,
   `oauthGoogleClientSecret` and `oauthMicrosoftClientID`.

A token is always refreshed by the client it was issued to: a later build
with another client id leaves earlier sign-ins on theirs.

## What the owner registers

### Microsoft (Microsoft Entra ID, "App registrations")

- **New registration**: name `comms-mail`; supported account types
  **"Accounts in any organizational directory and personal Microsoft
  accounts"** (multitenant and personal: Microsoft 365 and outlook.com).
- **Platform**: "Mobile and desktop applications", redirect URI
  `http://127.0.0.1/oauth/callback` (Microsoft ignores the port of a
  loopback redirect; comms-mail picks a free one each time).
- **Authentication → Advanced settings → Allow public client flows: Yes**
  (the device grant needs it; the app has no secret: PKCE proves it).
- **API permissions** (delegated): Office 365 Exchange Online
  `IMAP.AccessAsUser.All` and `SMTP.Send`, and Microsoft Graph
  `offline_access`. comms-mail asks for exactly
  `offline_access https://outlook.office.com/IMAP.AccessAsUser.All https://outlook.office.com/SMTP.Send`.
- **No client secret.** The Application (client) ID is all the build
  needs. It is public: it may ship in the binary.
- Optional, for users' trust: **Branding & properties** (publisher
  domain) and publisher verification, so Microsoft does not mark the app
  "unverified" on its consent screen. A Microsoft 365 tenant whose admin
  allows no user consent needs the admin to consent once.
- Each Microsoft 365 mailbox must have IMAP and authenticated SMTP
  (SMTP AUTH) turned on by its admin; outlook.com has both.

### Google (Google Cloud console, "Google Auth Platform")

- A project for comms-mail; **enable the Gmail API**.
- **Branding / OAuth consent screen**: user type **External**; app name,
  support email, the app's home page and privacy policy URL, the
  authorised domain they are on.
- **Data access (scopes)**: add `https://mail.google.com/` (the only scope
  that gives IMAP and SMTP). It is a **restricted** scope: until Google
  verifies the app, only the test users listed (up to 100) can sign in,
  and their grants expire after 7 days while the app is in "Testing".
  Publishing to everyone needs Google's verification of the app **and a
  yearly security assessment (CASA)** by an assessor Google names; plan
  for it before the release.
- **Clients → Create client → Application type: Desktop app**. Desktop
  clients take any `http://127.0.0.1:<port>` redirect: none is
  registered. Google gives the client an id and a "client secret" that it
  does not treat as confidential (it ships in every copy of a desktop
  app), but its token endpoint still wants it: both go to the build.

## How the release build injects them

The Makefile reads `OAUTH_GOOGLE_CLIENT_ID`, `OAUTH_GOOGLE_CLIENT_SECRET`
and `OAUTH_MICROSOFT_CLIENT_ID` (from the environment, as make does) and
passes them to `comms-maild` (and `comms-mail-demo`), the one program
that signs in:

```sh
# the values from the release machine's secret store or CI secrets, never a file in the repository
export OAUTH_GOOGLE_CLIENT_ID='….apps.googleusercontent.com'
export OAUTH_GOOGLE_CLIENT_SECRET='…'
export OAUTH_MICROSOFT_CLIENT_ID='00000000-0000-0000-0000-000000000000'
make build      # or make install
```

Without make, the same flags:

```sh
M=github.com/codemodify/comms-mail/mailcore
go build -ldflags "-X '$M.oauthGoogleClientID=$OAUTH_GOOGLE_CLIENT_ID' \
  -X '$M.oauthGoogleClientSecret=$OAUTH_GOOGLE_CLIENT_SECRET' \
  -X '$M.oauthMicrosoftClientID=$OAUTH_MICROSOFT_CLIENT_ID'" ./cmd/comms-maild
```

Passing them on make's command line instead would put them in the
process list and the shell history: use the environment. The values end
up in the binary (and Go's build information, `go version -m`, records
the `-ldflags`): that is what a public client is, and why the Microsoft
app has no secret and Google's is one Google calls non-confidential. A
distribution that builds comms-mail itself registers its own apps the
same way, or ships an `oauth-clients.json`.

A build without them works: Sign in with Google or Microsoft then says
which variable, file or form field to use.

## Checked

Against a local OAuth server in mailcore's tests (oauth_state_test.go,
oauth_xoauth2_test.go): the code grant with PKCE through a browser played
by an HTTP client, the build's client and the token request's
authentication, the state refused when not the flow's, a provider's
refusal, Microsoft's tenant issuer, the device grant, the client chain,
five IMAP connections refreshing one expiring token once (the rotated
refresh token kept), IMAP and SMTP XOAUTH2 with the fresh token, a revoked
grant. **Not yet checked against Google's and Microsoft's servers**: that
needs the owner's registered clients, then one sign-in of each.
