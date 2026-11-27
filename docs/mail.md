# comms-mail — comms-maild + comms-mail

Thunderbird-chrome mail client built on goframework.io's desktop-ui
(formerly uitoolkit). Two processes:

| Process | Role |
| --- | --- |
| **comms-maild** | Owns accounts, IMAP/POP3/SMTP, OAuth tokens, local cache, folders, messages, tags, filters, identities, smart folders, VIP, categories, outbox, search, mutations. |
| **comms-mail** | Renders chrome, owns the **status item / tray**, and calls comms-maild's API (`mailcore.Mail`). **No IMAP, POP3, SMTP, or OAuth HTTP** in this process. |

Shared types and the RPC client and server live in
[`mailcore`](../mailcore), which links no GUI code; the window, dialogs
and tray live in [`mailui`](../mailui).

## What changed in the hardening pass (read this if you are upgrading)

| Change | What you may notice |
| --- | --- |
| Socket is `0600` in a `0700` dir, same-uid only, lock-file guarded | A second `comms-maild` on the same socket now **fails to start** instead of taking over |
| One fail-closed `tlsMode` (`ssl` / `starttls` / `plain`) | A `starttls` server that stops offering STARTTLS is now an **error**, not a silent cleartext login. `"tls": true` on port 143/110/587 now upgrades instead of going cleartext |
| No plaintext credentials to a remote host | An account deliberately on a custom cleartext port must say `"tlsMode": "plain"`, and even then only loopback will authenticate |
| `compose.send` takes attachment **bytes** | `attachPaths` is gone from the wire; the daemon no longer opens client-supplied paths. `Client.SendIdent` still takes paths and reads them UI-side |
| A choice of where secrets live | The desktop keyring, secretvault, an encrypted file, or `mail.json`; choosing one moves every password and token there, and `master.key`, `*.tok` and the old `secret-tool` entry go |
| `Bcc` is no longer written into the message | Blind recipients still receive it; they are just no longer disclosed |
| Moves re-key on `COPYUID` | Cache entries change id after a move; a server without UIDPLUS drops the entry until the next sync |
| Deletion reconciliation without QRESYNC | Messages deleted elsewhere finally disappear from the cache |
| Folder / message ids are sanitised | Cached folder metadata was re-keyed, so the first sync after upgrading re-reads it |

## How to start

Default socket:

- `$COMMS_MAIL_SOCK` if set
- else `$XDG_RUNTIME_DIR/comms-maild.sock`
- else `/tmp/comms-maild-<uid>.sock`

**The socket is the daemon's only authorisation boundary**, so it is locked
down: the containing directory is created `0700`, the socket itself is
`chmod 0600` immediately after bind, and every accepted connection must come
from the same uid (the kernel's peer credentials, through goframework's
`connections.PeerOf`, on Linux, the BSDs, macOS and Windows; root is also
allowed; a system that cannot say who is there lets nobody in). A `<socket>.lock`
file means a second `comms-maild` refuses to start rather than silently
stealing the path from the running one — if you see
`another daemon is already serving …`, one is already up.

**Starting the daemon.** `comms-mail` starts `comms-maild` itself when
nothing answers on the socket — the user service if one is installed,
else the `comms-maild` beside `comms-mail` or on `PATH` — and the daemon
keeps running after the window closes, so mail still syncs and notifies.
To have it start at every login:

```bash
comms-maild install     # the user service (started now unless one runs)
comms-maild uninstall   # stop starting it at login (stops the one it ran)
```

`install` makes `comms-maild` your user service through goframework's
system-service-all/manage, with whatever the system runs: a systemd user
unit (`~/.config/systemd/user/comms-maild.service`), a launchd agent on
macOS (`~/Library/LaunchAgents/comms-maild.plist`), the Windows Run key, or
an `@reboot` line in your crontab (the BSDs, OpenRC, SysV: started at boot,
not at login). Under systemd the service is restarted 5 s after a failure,
but not when the daemon exits because another one already holds the socket
(exit status 3, `RestartPreventExitStatus=3`). launchd cannot leave out exit
status 3 alone, so the launchd agent is not restarted at all; the Run key
and cron restart nothing. Started by the service manager the daemon may
have no display; opening an attachment then happens in the window instead.

**Log.** The daemon writes `~/.data/comms-mail/logs/comms-maild.log` (mode
0600, rotated to `.log.1` at 4 MB): start and stop, connections lost and
back, folders that fail to sync, sends that fail or wait in the Outbox,
Outbox retries, and every error the daemon answers to the window (the
method, never its parameters). It never holds message content or
credentials. The demo store writes none.

```bash
# By hand: the daemon (empty until you add an account), then the window
go run ./cmd/comms-maild
GOFRAMEWORK_DESKTOP_UI_SCENE=auto go run ./cmd/comms-mail-gui
go run ./cmd/comms-mail-gui -classic -light
go run ./cmd/comms-mail-gui -headless    # writes mail.png

# Seeded MemoryStore dogfood / screenshots only:
COMMS_MAIL=memory go run ./cmd/comms-maild
```

Convenience (same architecture, one process: daemon goroutine + UI client on a temp socket):

```bash
GOFRAMEWORK_DESKTOP_UI_SCENE=auto go run ./cmd/comms-mail-demo
go run ./cmd/comms-mail-demo -screenshot docs/screenshots
```

## Tray and new-mail toasts (0.16.0, 0.16.1)

`comms-mail` opens a toolkit `StatusItem` while it runs
(v0.17.0 / v0.18.1: **HostMenu** — Plasma/AppIndicator draw the native
menu from `Menu=/MenuBar`. Left-click / notify-click still raise the
window. Middle-click does not.
Toolkit chrome is `StatusItemOptions.MenuChrome = ToolkitMenu`.
v0.16.4: `Menu=/` + toolkit popup was unreliable on Plasma.
v0.16.2: envelope tray icon; Wayland Show Mail remaps after
close-to-tray. v0.16.1: Plasma `GetLayout` no longer panics):

- **Click** the tray (or the toast) → show / raise / focus the Mail window
  (create it if it was closed). The window-manager close button **hides**
  to the tray while the item is alive; **Quit** on the tray menu exits.
- **New mail** → daemon broadcasts `mail.notify` `{title, body, count}`.
  The UI shows a desktop notification (sender + subject when there is one
  message). The main window does not need to be visible. The tray's logo
  goes into a seal (`logo-new-mail.png`) and stays so until the window is
  looked at: it takes the focus, or is opened from the tray or the
  notification. Mail that comes while the window has the focus leaves
  the tray as it is.
- The **daemon raises no toast of its own**. `comms-maild` links no GUI
  code at all (see [the daemon/UI split](#the-daemonui-split)), so the
  `mail.notify` event is the whole story: whoever is connected shows it.
  `comms-mail-demo`, which is one process and already links the UI, fills
  the `mailcore.DesktopNotifier` seam with `mailui.DesktopNotify`, so a
  one-process run toasts as before. Prefs → Notify still gates `Enabled`
  and VIP-only.

Linux tray hosts: see desktop-ui-platform-freedesktop's readme
(KDE SNI, GNOME AppIndicator, Waybar, …). Headless / `CGO_ENABLED=0`
tests use a stub or `GOFRAMEWORK_DESKTOP_UI_TRAY=fake`.

## The daemon/UI split

| Package | Contains | Links desktop-ui |
| --- | --- | --- |
| [`mailcore`](../mailcore) | `Store` and its backends, accounts, folders, MIME, IMAP, POP3, SMTP, OAuth, the API (`Mail`), its server and its client | **no** |
| [`mailui`](../mailui) | the three-pane window, compose / account / preferences / filter dialogs, the tray item, the screenshot harness | yes |

`go list -deps ./cmd/comms-maild | grep goframework.io/desktop-ui` is
empty: the daemon links no widget set and no font stack (of goframework.io
it links only graphics-paint2d, for a tag's colour). `mailcore` has
exactly one seam pointing at a desktop:

```go
// nil in comms-maild; comms-mail-demo sets it to mailui.DesktopNotify.
var DesktopNotifier func(title, body string)
```

## Real IMAP or POP3 + SMTP (primary path)

`comms-maild` is meant to be pointed at a real account. **Add Account** takes a typed (masked) password; it is kept where you chose — the desktop keyring, secretvault, an encrypted file, or `mail.json` (see [Where passwords are kept](#where-passwords-are-kept)). OAuth sign-ins are kept there too. Optional `passEnv` / `COMMS_MAIL_PASS` still work when no password is saved.

### Connection security (`tlsMode`)

Each server block resolves to exactly one mode, and the client obeys it
**fail-closed** — it never downgrades:

| `tlsMode` | Meaning | Usual ports |
| --- | --- | --- |
| `ssl` | TLS from the first byte | 993 / 995 / 465 |
| `starttls` | cleartext connect, then a **mandatory** upgrade | 143 / 110 / 587 |
| `plain` | no TLS — opt-in only, never a fallback | custom |

- If a `starttls` server does not advertise STARTTLS/STLS the connection is
  **aborted**; it is never continued in the clear. (An SMTP server that drops
  `250-STARTTLS` used to get a cleartext `AUTH`.)
- Credentials are never sent over an unencrypted connection to a non-loopback
  host — neither by the accounts, nor by **Test connection**.
- Certificate verification is always on. There is no switch to disable it.

The older `"tls"` / `"starttls"` booleans are still read. They now map
fail-closed: `"tls": true` on a STARTTLS port (143/110/587) **upgrades**
instead of producing the silent cleartext session it used to. Omit both and
the port decides; an unrecognised port defaults to `ssl` for IMAP/POP3 and
`starttls` for SMTP.

Config directory (`mail.json`, `mailui.json`):

- `$COMMS_MAIL_CONFIG` overrides the account file path directly
- else `~/.config/comms-mail`, on every system (`%USERPROFILE%\.config\comms-mail`
  on Windows): goframework's UserPlaces, the home folder from `HOME`
  (`USERPROFILE` on Windows) alone; `XDG_CONFIG_HOME` moves nothing

Cache / offline store:

- `$COMMS_MAIL_DATA`
- else `~/.data/comms-mail`, on every system (UserPlaces' Data)

The cache is deliberately not under the XDG `~/.local/share` default:
config and data sit beside each other as `~/.config/comms-mail` and
`~/.data/comms-mail`, so the whole cache can be deleted (a re-sync rebuilds
it) without touching the account file.

What lives in it:

| Path | Holds |
| --- | --- |
| `mail.db` (+ `-wal`, `-shm`) | SQLite, mode `0600`. `messages`: one row per message — headers, flags, tags, thread, parts — plus its decoded text once downloaded. `message_text`: the search index — each downloaded message's text in trigrams (FTS5, no copy of the text). `folder_meta`: each folder's UIDVALIDITY / UIDNEXT / HIGHESTMODSEQ. `kv`: accounts, identities and signatures, folders, tags, filter rules, smart folders, VIPs, muted threads, categories, notification settings, the offline outbox. |
| `raw/<account>/<message>.eml` | The message exactly as the server sent it, once downloaded (a click, or the background prefetch). Source view, attachments and re-parsing read it. |
| `open/` | Attachment copies written for **Open** to hand to the desktop; removed after a day (the next time one is opened, and at start). |
| `secrets/` | `vault.json`: passwords and OAuth tokens, encrypted with your passphrase (the encrypted-file store). |

Settings are not in the cache: `mail.json` (accounts; passwords only for the plain-file store) is in the
config directory above, and the window's own settings (layout, density, card
view) are in `mailui.json` beside it.

Example `mail.json` (written mode `0600`). With the plain-file store (and before a store is chosen) `password` is here in plain text; any other store takes it out of this file:

```json
{
  "accounts": [
    {
      "id": "home",
      "name": "Ada Lovelace",
      "address": "ada@example.com",
      "protocol": "imap",
      "imap": {
        "host": "imap.example.com:993",
        "user": "ada@example.com",
        "password": "your-app-password",
        "tlsMode": "ssl"
      },
      "smtp": {
        "host": "smtp.example.com:587",
        "user": "ada@example.com",
        "password": "your-app-password",
        "tlsMode": "starttls"
      }
    }
  ]
}
```

```bash
# File → Add Account, type the password, Save account
go run ./cmd/comms-maild
go run ./cmd/comms-mail-gui
```

Optional env fallback when `password` is omitted: `"passEnv": "COMMS_MAIL_PASS"` and `export COMMS_MAIL_PASS='…'`.

Saving an account without its password (`accounts.put`, Settings) keeps the saved one only for the same server and user — the port may change. Pointing a server at another host, or another user, needs that server's password again; the save is refused until it is given, so no request can send a saved password to a host of its choosing.

Mail written here gets a Message-ID like other clients' — `<32 random hex digits@sender's domain>` — which names neither the software nor the sender, and does not say when it was written.

Single-account env (no file) still works:

```bash
export COMMS_MAIL=imap
export COMMS_MAIL_HOST=imap.example.com:993
export COMMS_MAIL_USER=you@example.com
export COMMS_MAIL_PASS=secret
export COMMS_MAIL_SMTP=smtp.example.com:587   # optional; guessed from IMAP host
export COMMS_MAIL_NAME='Ada Lovelace'
go run ./cmd/comms-maild
```

POP3 account (inbox retrieve; SMTP still used to send):

```json
{
  "id": "home-pop",
  "name": "Ada Lovelace",
  "address": "ada@example.com",
  "protocol": "pop3",
  "pop": {
    "host": "pop.example.com:995",
    "user": "ada@example.com",
    "password": "your-app-password",
    "tlsMode": "ssl"
  },
  "smtp": {
    "host": "smtp.example.com:587",
    "user": "ada@example.com",
    "password": "your-app-password",
    "tlsMode": "starttls"
  }
}
```

Default when **no** config and `COMMS_MAIL` is unset: **empty** LocalStore (no demo accounts). The UI asks *There are no accounts, want to add one?* Yes opens File → Add Account. No leaves empty chrome. Password / `mail.json` mode `0600` notes live on the Add Account form, not that Yes/No dialog.

`COMMS_MAIL=memory` is the **only** way to load the seeded MemoryStore demo (and `comms-mail-demo` and the screenshots still use that on purpose).

### Add Account polish

The wizard has an explicit **IMAP** / **POP3** choice (default IMAP). It guesses hosts from the email domain (`gmail.com` → `imap.gmail.com:993` / `pop.gmail.com:995` / `smtp.gmail.com:465`, Outlook/Hotmail, Yahoo, iCloud, Fastmail, Proton, else `imap.<domain>:993` / `pop.<domain>:995` / `smtp.<domain>:587`). You can still edit the hosts.

**Find settings** asks for more, when you press it (the domain is looked up and the provider's web server asked, so neither happens by itself), and shows what it found to confirm or edit: the providers comms-mail knows (no network), then Thunderbird's autoconfig (`https://autoconfig.<domain>/mail/config-v1.1.xml`, then `https://<domain>/.well-known/autoconfig/mail/config-v1.1.xml`; https only), then RFC 6186's SRV records (`_imaps._tcp`, `_imap._tcp`, `_pop3s._tcp`, `_pop3._tcp`, `_submissions._tcp`, `_submission._tcp`, through goframework's networking-dns), then the domain's MX: a Google Workspace or Microsoft 365 domain gets its provider's servers and its sign-in; else `imap.`, `mail.`, `pop.`, `smtp.` of the domain and of the MX's domain are tried on their TLS ports. A server offered only without encryption is never chosen: it is left out and the note says so. The TLS mode found goes with the host while it is left as found (mailcore/autoconfig.go).

**Test connection** dials the typed user/password and reports success or failure (which protocol worked, `host:port`, TLS mode: `ssl` / `starttls` / `plain`). After email + password are entered, a background auto-detect may also probe common `imap.` / `pop.` / `mail.` names on 993/143/995/110 (timeout + status line; it does not freeze the form).

Type the incoming/SMTP password (masked field); **Save account** writes `protocol` plus `password` into `mail.json` (file mode `0600`). `passEnv` is optional fallback only. Account Central and Settings → Accounts show **IMAP** or **POP3** after save.

### Message view: text and HTML

The reading pane — and a message opened in a tab of its own, which is the
same thing larger — is four tabs, starting at its top: **Message** (the
default: the header — subject, From, the security chips under it (see
*Security at a glance* below), To, Cc, Date, tags, attachments, whether
you replied or forwarded — the invitation card, a row of actions over the
attachments, and the `text/plain` body under them), **Security** (all
there is to say of its security, below), **Source** (the raw RFC822,
fetched when the tab is shown) and **Markdown** (the message rendered,
below).

Nothing of a message's HTML is drawn in the window. A message that has an
HTML part has **Open HTML** in the action row, beside the attachments'
Open / Save / Save All: it opens the part as it was sent in the browser
(see *Message / Source / Markdown tabs* below). The row folds onto a
second line in a narrow pane.

Images: a `data:` image draws as it is, and an inline `cid:` image — a
picture carried in the message itself, a logo or a chart — is read from its
part (by Content-ID, `messages.inlineImages`) and drawn at once; nothing
leaves the machine. A remote (`http(s)`) image is a read receipt for the
sender, so it stays a placeholder and a line above the body says so, with
**Show Images** (this message) and **Always from This Sender** (remembered;
`images.allowSender`). comms-maild does the fetching (`images.fetch`): http
and https only, public addresses only — a message cannot make your machine
call `localhost`, your router or a cloud metadata address, checked on the
address actually dialled — at most 100 images of 8 MB each and 48 MB in
all, 15 s each, no cookies, no proxy, not while working offline. PNG, JPEG,
GIF and WebP are drawn; pictures seen once are kept for the session.
**Settings › Security › Remote images** lists the senders trusted with Always and takes
them back. Always holds only for a message your mail server confirmed came
from its sender (*Who sent it*, below): a forged From cannot borrow it, the
button is not offered for an unconfirmed message, and the line says why a
trusted sender's images did not load. A message opened in a tab has the
same views.

A link is followed on a click, after a confirmation showing the real target
so link text cannot disguise where it goes; a `mailto:` opens a
pre-addressed Write window instead.

**Print…** (Ctrl+P, or the message's context menu) prints the message
through the system's print dialog (goframework's desktop-ui-print: the
print portal on Linux, else CUPS; the Print dialog on Windows): its
subject, headers, then its text (an HTML message as text; inline images
are not printed), drawn as pages and kept as text in the PDF the printer
gets. Nothing is loaded, so printing is not a read receipt. The pages are
laid out for A4; on a smaller paper or turned, the column is shrunk to fit
(goframework R74). Attachments dragged out to another window are removed
after a day.
**Save As…** writes the message exactly as stored, as a `.eml`
(`messages.getRaw`).

**Ctrl+U** opens a read-only JetBrains Mono
window of the stored RFC822 (`messages.getSource`). The Source tab in the
preview pane uses the same daemon bytes — not a reconstructed header dump.

### Calendar invitations

A message that carries a meeting invitation — a `text/calendar` part or an
`.ics` attachment, as Google Calendar, Outlook / Exchange, Thunderbird and
Apple Calendar send — shows an **invite card** above its body, in the
reading pane and in a message tab: the title, when (in your time zone) and
where, how it repeats, the organizer, and each guest with their answer
(yes / maybe / no). When the invite asks you, **Accept**, **Maybe** and
**Decline** answer it.

An answer is an iTIP `REPLY` (RFC 5546) mailed to the organizer the way
calendar software expects (RFC 6047): a short text line and a
`text/calendar; method=REPLY` alternative, carrying the event's UID,
SEQUENCE and occurrence and your `PARTSTAT`, with times in UTC so no
time-zone block has to travel. It goes out like any mail — from the
identity whose address is on the guest list, through the account's SMTP,
queued in the Outbox when offline, a copy filed in Sent. The answer you sent
is remembered per version of the invite, so the card says *You accepted*;
an organizer's update (a new SEQUENCE) asks again. You can change your
answer — that sends a new reply.

Under the buttons: **Tell the organizer** (untick it to keep your answer
here without mailing anyone), a **note** that goes with the answer (as the
reply's `COMMENT` and in its text), and — when the invite reached you
through a list, none of your addresses on it — **Answer as**, to pick the
identity that answers (it is added as a guest). **Open in Calendar** hands
the event to your desktop's calendar application (the invite's `.ics`,
opened like an attachment). **Less** folds the guest list and the options
away on every card, so a short window keeps room for the message; **More**
brings them back.

A **cancellation** says so with no buttons; a guest's **reply** to an
invite you sent says who accepted, declined or said maybe; a **published**
event (shared for information) asks nothing. A guest's **proposal of a new
time** (`COUNTER`) shows the time proposed with **Decline Proposal**, which
mails them an iTIP `DECLINECOUNTER`; taking the new time is done in your
calendar, which then sends everyone the update. Time zones are read from
the IANA name, the Windows names Outlook uses, or the invite's own
`VTIMEZONE` rules.

If the server cannot be reached, an answer (like any message) waits in the
Outbox and the card says so; it is sent once, when the server answers. A
server that refuses the message outright (a rejected address, a failed
login) is reported and nothing is queued.

## OAuth (Google + Microsoft)

Real **authorization-code + PKCE loopback** (`http://127.0.0.1:<port>/oauth/callback`) or **device code** flow. IMAP/SMTP then use **AUTH XOAUTH2**. The `COMMS_MAIL_XOAUTH2` bearer passthrough, inline `password`, and `passEnv` / `COMMS_MAIL_PASS` still work.

The loopback callback carries an unguessable **`state`** nonce and only the
matching callback is accepted (and only once). Any local process — or a web
page the browser is pointed at — can reach `127.0.0.1:<port>`, so without it
an attacker could complete the flow with their own code and attach their
mailbox to the account. Provider error text echoed into the browser tab is
HTML-escaped and served as `text/plain`.

The release build carries comms-mail's own Google and Microsoft clients, so **Sign in with Google / Microsoft** works with nothing to type; your own app's client id (form, `COMMS_MAIL_OAUTH_*` variables or `~/.config/comms-mail/oauth-clients.json`) takes their place. What is registered, the scopes, and how the build injects the ids without them ever being in the repository: [oauth.md](oauth.md).

Device flow: **Device code…** on the same dialog (useful when loopback cannot bind, or over ssh). Microsoft only: Google gives Gmail's scope to no device client.

### Token storage

Refresh/access tokens are **never** written to `mail.json`. They are kept beside the passwords, in the store you chose ([Where passwords are kept](#where-passwords-are-kept)). The OAuth **client id** (and secret, when the app is confidential) is stored with the token, so refreshing an hour later works even if the `COMMS_MAIL_OAUTH_*` variables are no longer exported.

Access tokens are refreshed a minute before they expire, once per account for every IMAP and SMTP connection waiting (auth-oauth2's Source), and a rotated refresh token is saved before use. A refresh token the provider no longer takes asks you to sign in again.

## Sync (IDLE / QRESYNC / CONDSTORE)

After listen, LocalStore starts a **push supervisor**:

The folder the window shows is watched too (`folders.focus`), besides Inbox
and Sent, and caught up the moment it is chosen; the other folders are
polled every two minutes.

- **IDLE** on **Inbox and Sent** (one IMAP connection per watched mailbox; IMAP allows only one selected mailbox per connection).
- IDLE wake (EXISTS / FETCH / EXPUNGE / RECENT) → incremental sync of that folder.
- **QRESYNC** when the server advertises it (`ENABLE QRESYNC`): `SELECT … (QRESYNC (uidvalidity highestmodseq))`, apply `VANISHED`, then flag refresh.
- Else **CONDSTORE** `UID FETCH … (CHANGEDSINCE highestmodseq)` for flags.
- Else a full `UID FETCH 1:* (UID FLAGS)`.
- **Deletion reconciliation**: on a server without QRESYNC (so no `VANISHED`)
  each pass also diffs the mailbox's UID set against the cache and drops what
  is gone. Messages deleted from another client used to stay in the cache for
  ever, and later UID commands then addressed a message that no longer
  existed.
- Other folders: CONDSTORE/FLAGS poll about every **2 minutes**, plus File → Get Messages.
- `UIDVALIDITY` change still wipes that folder’s cache.

Manual Get Messages / `sync.run` always does a full account pass (LIST + incremental UID FETCH).

Sync never holds the store lock across network I/O (snapshot → I/O → re-lock
and apply) and only one sync runs at a time, so a slow or unresponsive server
no longer blocks unrelated RPCs. Progress is announced with `mail.changed` /
`mail.fetched` as each folder completes, and the UI refreshes on those events
instead of waiting for the whole pass. Every IMAP command has a deadline, and
an `AUTHENTICATE` that draws a `+` continuation is answered so the server can
report its error rather than both sides waiting for ever.

**Moves keep server state straight.** A `UID MOVE` / `UID COPY` response
carrying `COPYUID` (UIDPLUS) re-keys the cached message to its destination
UID; without one the cache entry is dropped and the next sync re-adds it. A
message is expunged with `UID EXPUNGE` where UIDPLUS is available, so a bare
`EXPUNGE` can no longer purge other `\Deleted` messages that another client
flagged.

Work Offline (`status.set`) stops treating the transport as reachable; mutations go to the outbox (below). Going online flushes the queue.


**Tags and other clients.** Tags are IMAP keywords on the server.
Thunderbird's five default tags — the same five comms-mail starts with,
Important / Work / Personal / To Do / Later — are written and read as its
keywords `$label1`…`$label5`, so a tag set in either client shows in the
other; other tags are their name with spaces as underscores. A sync applies
the tag changes made elsewhere since it last looked (each message remembers
the keywords it last saw), so a tag added or removed in another client
arrives here, while a tag only this machine has — a filter rule's — is left
alone. Other clients' bookkeeping keywords (`$Forwarded`, `$MDNSent`,
`NonJunk`, …) are not tags.

**Mark Folder Read** marks the messages that were unread when you chose it
— by UID, not the whole mailbox, which would also mark mail that arrived
since — and is queued like any change when offline; a sync meanwhile does
not set them unread again.
## Offline outbox

While offline (or after a transport error), **send / move / delete / flag** apply to the local cache immediately and enqueue an `OutboxOp`. The folder tree **Outbox** node lists queued sends.

Queued sends keep their **attachments**, so a message composed offline goes
out complete. A send that fails in transport is queued **once** and reports
the error (it used to both queue a copy and error, so a user retry sent the
message twice).

Flush: File → Work Offline (toggle back on), Get Messages, or `outbox.flush`.
Queued **flag** changes are also retried on their own every two minutes while
online, so a mark-read that hit a network blip still reaches the server.

A queued move or delete records the folder the message came from and that
folder's `UIDVALIDITY`. Replay only does the server's half — `UID MOVE` from
that folder, or `\Deleted` + `UID EXPUNGE` there for a delete from Trash —
because the cache took the change when it was made. An op whose folder was
renumbered since is dropped rather than sent to a UID that now names
something else, and so is an op queued by an older comms-maild that did not
record its source. Removing a tag clears its IMAP keyword; the Unread,
Starred and Attachment pins are never written as keywords.

Conflict-safe cache:

- Pending ops skip CONDSTORE/QRESYNC flag overwrite for that UID (local mutation wins until flush).
- Flush of a vanished UID is a no-op (dropped).
- `UIDVALIDITY` change drops stale UIDs; the user re-syncs.


What waits in the Outbox — sends, drafts, moves, flag and tag changes — is
retried every two minutes while online, not only when you go back online;
an op that has failed ten times waits for a flush by hand. Only one replay
runs at a time, and a send that fails again on retry is not queued a second
time, so nothing is sent twice.
## Cache integrity

`mail.db` is SQLite in WAL mode. A save writes only the messages whose
fields changed (each row carries a fingerprint of them) and the collections
whose encoding changed, all in one transaction, so a crash leaves the state
before the save or after it — never half of one. Marking a message read
writes one row; it used to rewrite every cache file, the message list
included (30 MB on a real mailbox), with the store lock held.

The schema has a version (`PRAGMA user_version`, 2 since the search index).
A newer comms-maild upgrades an older cache in place; an older one refuses a
newer cache rather than misread it.

A `mail.db` that will not open is moved aside as `mail.db.corrupt` and a
fresh one is created; `Status` reports it in `health` so you know the
next sync is refilling the cache from the server. Other files — `mail.json`,
token blobs, `.eml` blobs, saved attachments — are written
**tmp → fsync → rename**, with the parent directory fsynced.

Account ids are reduced to `[a-z0-9_-]` and every derived path is checked
against the data directory, so an `accounts.put` with an id like `../../..`
cannot write (or, on `accounts.delete`, `RemoveAll`) outside the cache.

`mail.json` is re-`chmod`ed to `0600` on every save, including a file you
created by hand with a looser umask.

### Where passwords are kept

comms-mail keeps every secret it needs — account passwords and OAuth
sign-ins — in one of four places, chosen by you (`"secretStore"` in
`mail.json`). PGP and S/MIME keys are not among them: those stay in
secretvault, which does that work itself (see the security primer).

| Store | Where | Unlocking |
| --- | --- | --- |
| **System Keyring** | The system's own: the freedesktop Secret Service on Linux (GNOME Keyring, KWallet, KeePassXC), the Keychain on macOS, the Credential Manager on Windows. Items are labelled `comms-mail: <name>` (attributes `application=comms-mail`, `name=…`). | The desktop unlocks it at login; a locked one shows its own prompt. |
| **Secret Vault** | [codemodify/secretvault](https://github.com/codemodify/secretvault), the owner's own store, reached through its daemon's socket (`$SECRETVAULT_SOCK`, else `$XDG_RUNTIME_DIR/secretvault/secretvaultd.sock`) with its JSON-RPC protocol; comms-mail links none of its code. Items `comms-mail/pass/<account>/<imap\|pop\|smtp>` (kind `password`) and `comms-mail/oauth/<account>` (kind `api-key`) in its default vault, or the one named in Settings (mail.json `secretVault`), labelled for its own windows. Every item call names that vault; a vault that is not there answers `-32008` (a missing item `-32003`), and is said, never read as "no password saved". | secretvault's: it asks before letting `comms-maild` read, and remembers. While it is locked, comms-maild holds no secret — what it read is dropped and its sessions closed — and waits; it asks secretvault to unlock only when you do (Fetch, or Settings › Security › Passwords › **Unlock secretvault…**). |
| **Encrypted file** | `~/.data/comms-mail/secrets/vault.json` (mode `0600`): AES-256-GCM under a key from your passphrase (Argon2id; the salt and cost are bound into the encryption, so they cannot be swapped for weaker ones). | Your passphrase, once each time comms-maild starts. |
| **Plain file** | Passwords in `mail.json`, as comms-mail always kept them; OAuth tokens in `oauth-tokens.json` beside it (both `0600`). Readable by any program running as you. | — |

- **Choosing.** The window asks — with nothing picked beforehand — when
  it finds passwords readable in `mail.json` (an install from before the
  choice), and before the first account's password is saved. **Not now**
  leaves everything as it is.
- **Settings › Security › Passwords** is the same choice, in the page
  itself, with no text over it. Each place is its name with what it is in
  brackets, and no description: **System Keyring (Secret Service)** — the
  keyring in use, `SecretsStatus.keyringBackend`: Secret Service, macOS
  Keychain, Windows Credential Manager — **Secret Vault**, **Encrypted
  file (Argon2id hashing + AES-256-GCM encryption)** and **Plain file
  (open to anyone)**; the place in use is picked, with a green check
  after its name. The two files show their full paths under their names, as the
  daemon has them (`SecretsStatus.encryptedFile` / `plainFile`), in a
  read-only box that can be selected and copied and is as tall as the
  path wrapped to its width. A place that cannot be used here says why.
  Under Secret Vault: which of secretvault's vaults — **Default** (named,
  `SecretsStatus.secretVaultDefault`) or **Custom** with the vault's name
  (`SecretsStatus.secretVault`, mail.json `secretVault`). Under the place
  in use: that it is locked, with **Unlock…** (**Unlock secretvault…**
  for secretvault, which shows its own prompt), and **Change
  passphrase…** for the encrypted file. That a forgotten passphrase
  cannot be recovered is said over the passphrase fields. The places
  scroll; the passphrase fields and **Apply** stay in view, and Apply is
  on only while another place — or, with secretvault, another vault — is
  picked (Custom needs a name). The window that asks shows the places the
  same way, under its own words.
- **Moving.** **Apply** there moves every secret to the place picked
  (the encrypted file's passphrase typed twice): they are written there
  first and taken out of the old place last (the encrypted file deleted,
  keyring items removed, or the passwords taken out of `mail.json`), so a
  failure part-way leaves them where they were. From one of secretvault's
  vaults to another is the same: written to the new vault, then deleted
  from the old one; the default vault chosen by its own name moves and
  deletes nothing. A vault secretvault does not have yet is asked for
  (`vault.request`, by name alone): secretvault asks you whether to make
  it, and for its passphrase and recovery key, in its own prompt —
  comms-mail never sees them — and the secrets move in once it is made; a
  no, or a closed question, moves nothing and is said. The same holds for
  comms-mail's own keys kept in a Secret Vault vault. A vault taken away
  while in use is said (secretvault's `-32008`), never read as no password
  saved. Moving from an install before the choice also deletes the
  old token files, `master.key`, and the copy of that key older builds
  put in the keyring through `secret-tool`.
- **Locked.** While the store in use cannot be read — the encrypted file
  not yet unlocked, the keyring or secretvault locked, secretvault told
  no — the daemon connects to **no server** (it never tries a login
  without its password): mail already downloaded shows, a message you
  send waits in the Outbox, and accounts cannot be changed. The window
  unlocks at start and on Fetch; for secretvault it waits at start, and
  sync resumes by itself when secretvault unlocks (or starts, if it was
  not running yet).
- **The passphrase** (encrypted file): at least 8 characters; Settings ›
  Security › Passwords › **Change passphrase…**; **Forgot it…** on the unlock window
  starts over — every saved secret is deleted, no store is chosen, the
  accounts and their mail stay, and each account needs its password again.
- The RPC log records these requests by name only, never a passphrase.

`secrets.status`, `secrets.use` (`{store, passphrase, vault}` — `vault` the secretvault vault, "" its default), `secrets.unlock`,
`vault.change` and `vault.reset` are the daemon's side of this, and for
comms-mail's own keys `keys.view` (`{format}`), `keys.use` (`{format,
engine, store, vault, passphrase}`), `keys.unlock`, `keys.import`
(`{format, data, passphrase}`), `keys.remove` (`{format, id, own}`) and
`keys.backup` (`{format, id, passphrase}` → `{data, name}`). A store
that keeps no secrets (the demo) reports `supported: false`, and the window
asks nothing. Tests never reach your real keyring or secretvault: they
run the keyring code against a fake Secret Service on a private D-Bus, and
the secretvault code against a stand-in daemon (`internal/svtest`).

## Security at a glance, and the Security tab

Under From, a row of chips says a message's security at a glance — green
for what holds, amber for what is worth a look, red for what is worth
stopping for, grey for what is simply not there, worst first — as few as
say it:

- **the sender** — *example.com confirmed* (your provider's check of the
  sender's domain passed), *… not confirmed* (it failed), *… not checked*
  (no check, or none conclusive), *Sender check not your provider's* (the
  only one came with the message) — or, when there are warnings about the
  sender (below), *2 warnings about the sender*;
- **the signature and the encryption** — *Signed by Alice*, *Signed, key
  not verified*, *Signed, unknown key*, *Signature broken*, *Encrypted*,
  *Encrypted, not opened*, *Not encrypted* — or, for most mail, one *Not
  signed or encrypted*;
- **the way it came** — *TLS on every hop*, *1 hop in the clear*, or *TLS
  on 2 of 3 hops* where a server did not say (hops inside one organisation
  do not count);
- **what its content does** — *2 risky links* (one that runs code, or goes
  to a look-alike of a domain you write to), *3 links to look at* (that
  show one domain and go to another, or to an address, or to an
  international domain), *2 tracking images*, *Asks for a password*, *Has
  a form*, *1 risky attachment* (a program, a script, a disk image, or one
  that hides its real ending), *1 attachment to look at* (macros, or a
  type its name is not);
- **a weak domain signature** — when the DKIM signature that vouches for
  From's domain uses SHA-1, or signs only the first part of the text
  (`l=`), so more can be added after it.

A chip — clicked, or Return or Space on it — opens the **Security** tab at
its section. The tab has all there is (`messages.report`, and
`messages.security` for signed and encrypted mail):

- **Who sent it** — From; who checked the sender, and whether that is your
  provider's server (below); each check the server wrote, in a few words,
  with the domain it checked and whether that is From's: *SPF pass: sent
  from a server mail.example.com allows — From's domain*, *DKIM pass:
  signed by example.com (key s1)*, *DMARC pass: example.com's policy is
  met; it asks to reject what fails*, ARC, Microsoft's `compauth`,
  `iprev`, BIMI, `auth`; that a pass proves the domain, not the person;
  and the warnings and notes about the sender.
- **The way it came** — drawn as Educate draws it, from the `Received`
  headers read bottom up: each server a disc, the first the sender's app
  when it signed in to send; each hop an arrow down to the next, green with
  TLS, red in the clear, grey and dashed inside one organisation, grey
  where the server did not say — and by it the protocol (`ESMTPS`,
  `ESMTPSA`, `SMTP`, `LMTP`, Microsoft's), the TLS version and cipher as
  the server noted them (Gmail's `version=TLS1_3 cipher=…`, Postfix's
  `using TLSv1.3 with cipher …`, Exim's `(TLS1.3) tls …`, Microsoft's),
  whether the sender signed in, and when, how long after the hop before.
  The servers your provider's own wrote — down to the one that took it in
  from outside — can be believed; the hops under them came with the
  message, and the tab says how many. The last hop is yours: from your
  mailbox to *you, in comms-mail*, as comms-mail fetches the account's
  mail — IMAP or POP3, its TLS mode, and, while a connection is open, its
  TLS version, cipher and who certified the server; in the clear, it is
  red and said. TLS 1.0, 1.1 and SSL are warned of, and that TLS hides a
  hop from the network, not from the servers.
- **Links** — how many, and each worth a word: *“www.paypal.com” shows
  paypal.com but goes to evil.example*, one that runs code
  (`javascript:`, `vbscript:`, `data:text/html`), one to a look-alike of a
  domain you write to, to an IP address, to an international domain
  (shown both ways), a short link (bit.ly and the like) — from the HTML as
  sent, or the addresses in plain text.
- **Images and what it would load** — the tracking images (one pixel, or
  hidden) and whose they are; every organisation the HTML would load
  anything from — images, style sheets, backgrounds — none of which loads
  until you choose Show Images; its forms and where they send, and a
  password asked for.
- **Attachments** — a program, a script or a disk image (`.exe`, `.js`,
  `.iso`, `.one`, … — opening it runs it); one that hides its real ending
  (`invoice.pdf.exe`, or right-to-left letters); Office files that can carry
  macros (`.docm`, `.xlsm`, the old `.doc`/`.xls`); an archive, whose
  contents are not checked; a type its name is not.
- **Other headers** — a read receipt asked for (comms-mail never sends
  one), bounces or the Message-ID on another domain than From's, a date
  after it arrived, a mailing list's way out (in one click, RFC 8058).

  An encrypted message's links, images and attachments are checked on what
  was decrypted, in the window, once it is opened.
- **Forwarded on the way** — what each server that passed the message on
  saw as it got it, as it signed it (ARC): a mailing list or a forwarder
  changes a message, which can break its checks. Your provider's own ARC
  set is not repeated.
- **Domain signatures (DKIM)** — each `DKIM-Signature`: the domain, its
  key's selector, the algorithm, whether it is From's domain, when it was
  signed, and whether it held; SHA-1, `l=` and an expired signature are
  said.
- **The sender's domain** — what it publishes about its mail, looked up
  in DNS only when you press **Look up example.com in DNS** (your
  resolver sees which domain you look up; `domains.check`), kept an hour
  and shown meanwhile for its other messages: its mail servers (MX), how
  its SPF ends (`-all` refuse the rest, `~all` mark them, `?all`, `+all`
  anyone), its DMARC policy (reject, quarantine, only reports, or none) and
  for how much, its subdomains' and whether failures are reported to it,
  MTA-STS (its DNS record: the policy itself is on the domain's web server,
  which would see you fetch it, and is not fetched), DANE's TLSA records
  for its first three mail servers (counting only when signed), TLS-RPT,
  BIMI (a logo, and whether a mark certificate vouches for it), and
  whether the resolver checked the answers' signatures (DNSSEC). It asks
  the first nameserver of `/etc/resolv.conf` itself, with the DNSSEC flag
  set, or the resolver `COMMS_MAIL_DNS` names (`host:port`); tests never
  reach a real one.
- **Signature and encryption** — the lines below (*Signed and encrypted
  mail*); each signature's key — fingerprint in groups of four, size, when
  it was made and when it expires — when and with what it was made (hash,
  algorithm), an S/MIME signer's certificate (who issued it, its dates, the
  chain to a root), with SHA-1 and MD5, short RSA keys and expired keys or
  certificates warned of; whom each encrypted layer is encrypted to — keys
  by ID or fingerprint, certificates by issuer and serial, a passphrase,
  a recipient the message hides — which of them opened it, and the cipher
  and its integrity (authenticated encryption, the older MDC, or none, which
  is warned of) — from secretvault's `mail.inspect`, or comms-mail's own
  reading of the OpenPGP packets; what checked
  it (secretvault and its vault, or comms-mail with the keys in Settings),
  that the subject shown is the protected one, the key the message carries
  (Autocrypt) — and, for what is not done, what follows: *Not signed:
  nothing proves who wrote it*, *Not encrypted: each server on its way
  could read it, and both providers keep it readable*.

## Who sent it

Under From, the reading pane says what is worth knowing about the sender,
and nothing for a sender with nothing to say (`messages.sender`, and the
`sender` of `messages.report`):

- **Your mail server's check of the sender's domain.** On arrival your
  provider checks SPF, DKIM and DMARC and writes the outcome into an
  `Authentication-Results` header. comms-mail reads the **topmost** one —
  the one your provider added last; headers further down came with the
  message and a sender can write any it likes. DMARC decides when it is
  there (and Microsoft 365's `compauth` counts as it); otherwise a DKIM
  signature for the From domain passes, and a failed DKIM or SPF fails. A
  failure is a warning: *Your mail server could not confirm this is from
  paypal.com: it failed paypal.com's own sender policy (DMARC).* The
  verdict is kept with the message (`auth`), and read from the raw message
  for one cached before.
- **Only your provider's check counts.** The header names the server that
  wrote it (its `authserv-id`, which Microsoft 365 leaves out). It is your
  provider's when that server's organisation is one of your account's —
  its IMAP, POP3 and SMTP servers', its address's, the other domains a
  big provider's servers go by (Gmail's are `google.com`, Fastmail's
  `messagingengine.com`, Microsoft's `outlook.com` and `office365.com`,
  Yahoo's, iCloud's, Proton's, Zoho's, GMX's, Yandex's) — or the server
  that put the message in your mailbox (the topmost `Received`, which no
  sender writes), or the one that checked at least 80% of the account's
  mail (10 or more). Microsoft's unnamed header counts for a Microsoft
  account or a message Microsoft delivered. Any other server's verdict came
  with the message: it counts for nothing — not for the chips, not for
  loading a sender's images by themselves — and a note says *The sender
  check in this message was written by mx.evil.example, not by your
  provider's server: it came with the message, and proves nothing.* The
  cache keeps what the message says, and who wrote it (`authServer`,
  `deliveredBy`), read from the raw message for one cached before. Mail
  imported from files has no account to tell by: its verdict counts, as it
  did.
- **A name that shows another address or domain** — `"service@paypal.com"
  <x@evil.biz>`, `PayPal.com Support <…@evil.biz>`.
- **A name you know on an address you do not** — the name of someone you
  write to, on another address than theirs.
- **A look-alike domain** — one letter off a domain you write to, or the
  same once look-alike letters are read alike (`rn`/`m`, `0`/`o`, `1`/`l`,
  a dropped hyphen); and **another alphabet** — an international domain
  whose letters can imitate familiar ones, shown in both forms.
- **Replies that go elsewhere** — a Reply-To on another domain, as a note
  (mailing lists do it too).

"Someone you write to" means the recipients of what you have sent, your
saved contacts and your own addresses — never everyone who has written to
you, which a forger would be. These checks prove the domain at most, never
the person: that is what signatures are for (below).

## Signed and encrypted mail

comms-mail tells signed and encrypted mail apart by its structure —
PGP/MIME (`multipart/signed`, `multipart/encrypted`), S/MIME (detached
`smime.p7s`, opaque or enveloped `smime.p7m`) and inline OpenPGP.
Checking a signature, judging whose key made it, decrypting, signing and
encrypting are done, **format by format**, by whoever keeps the keys —
chosen in **Settings › Security › Keys** among the places the passwords
can be, and apart from them:

| | **Secret Vault** (the default) | **System Keyring, Encrypted file, Plain file** |
| --- | --- | --- |
| Who does the work | secretvault, in its own daemon (`mail.inspect`, `mail.compose`), with the keys in the vault chosen for them — its default, or a Custom one (asked for when it is not there) | comms-maild itself: OpenPGP with ProtonMail's go-crypto, S/MIME with comms-mail's own CMS (`internal/cms`, standard library only) |
| Your private keys | in secretvault; comms-mail never holds one | in that place (the plain file is `keys.json` beside `mail.json`) |
| Other people's keys | secretvault's contacts | comms-mail's own list: OpenPGP keys from Autocrypt headers and attached keys (first seen in mail), S/MIME certificates from signed mail whose certificate holds, and what you bring in from a file |
| Trust | secretvault's verdicts (in person, organisation, published, …) | OpenPGP: your own key, a key you brought in (verified), or first seen in mail (not verified); a key for another address than From is someone else's. S/MIME: a certificate issued, through the certificates the message carries, by an authority this computer trusts, for the From address — or one you brought in |

The two formats are chosen separately, so OpenPGP's keys can be
comms-mail's while secretvault does S/MIME, or the other way round, and
each format's secretvault vault is its own (whether it is locked is that
vault's, not the passwords'). Your keys and the
passwords can share a place: each keeps to its own names there
(`pass/…`, `oauth/…`, `keys/<format>/…`), moving one never takes the
other with it, and the encrypted file — one file, one passphrase, for
whatever is kept in it — is deleted only when nothing is left in it.
The keys' public halves, and other people's keys, are not secret: they
are in the data folder, `keys/index.json`.

- **As it arrives.** An encrypted message keeps no text: its ciphertext is
  neither shown, nor kept as its body, nor indexed for search, and its
  container (`encrypted.asc`, `smime.p7m`) is not listed as an attachment.
  A detached signature (`signature.asc`, `smime.p7s`) is not either.
  Messages cached by an older comms-mail are read again from their raw
  source when opened.
- **When you open one,** comms-maild hands the message, as received, to
  the engine for its format (`messages.security`), which checks it and
  opens what is encrypted to you — secretvault asks you the first time
  comms-maild wants to decrypt; comms-mail's own opens with your keys from
  where they are kept, peeling layer after layer (signed inside encrypted,
  and so on). In the Security tab, a line for each layer (a chip under From
  says it at a glance):
  - a check — *Signed by Alice, verified in person* (or vouched for by the
    organisation, your own key, a key you brought in, certified by an
    authority your computer trusts, …);
  - a question — the signature holds but whose key it is was never
    verified, or the key is not among your contacts, or you do not have it;
  - a warning or an error — the key belongs to someone else's address, the
    message was changed after it was signed, or the signature cannot be
    trusted (expired, revoked, a certificate from an authority this
    computer does not trust …);
  - a lock — *Encrypted: opened with your key*, or why it was not.
- **What is decrypted** is shown in the Message and Markdown tabs under
  the real subject (an encrypted message's outer subject is often `...`),
  and held in that window only: it is never written to the cache or the
  search index. The message you reply to or move stays the one received.
- **Keys a message carries** — an Autocrypt header, an attached key, an
  S/MIME signer's certificate — go to the engine's contacts: secretvault
  records how each was seen (`trust.seen`); comms-mail's own records an
  Autocrypt key only for the sender's own address, and a certificate only
  when it holds. Nothing is trusted for arriving.
- **While the keys are locked** — secretvault, or where comms-mail keeps
  its own — nothing is opened and nobody is asked: the line says so, and
  **Unlock secretvault…** or **Unlock your keys…** under the header
  (the encrypted file's passphrase; the keyring and secretvault show their
  own prompts).

Your keys — **Settings › Security › Keys**, OpenPGP and S/MIME a page
each (switched at the top), asked again each time it shows:

- **Where the keys are:** the same places as the passwords, each with its
  path and a green check on the one in use — *Secret Vault (keeps the keys
  and does the work)*, with Default or Custom, or a place of comms-mail's,
  where it does the work itself. The encrypted file asks a new passphrase
  twice, or, when it already keeps other secrets, its own passphrase if it
  is not open. **Apply** makes it so, moving comms-mail's own keys to a new
  place of its own (written there first, taken out of the old one last).
  Choosing Secret Vault leaves them where they are, for when a place of
  comms-mail's is chosen again. Another of secretvault's vaults takes the
  keys along: secretvault moves that format's keys (`item.move`, the items
  starting `pgp/` or `smime/`) inside its daemon, after asking you in its
  own prompt, so comms-mail never holds them; the place changes once they
  are there. When the move does not happen — you say no, the other vault
  has keys of those names already, a secretvault from before `item.move`
  — Apply says why and nothing changes; a move that stops midway leaves
  keys in both vaults or the first, never lost, and says which. Nothing
  to move asks nothing, and the default named by its own name is the
  same vault. Leaving Secret Vault for a place of comms-mail's leaves the
  keys in secretvault, which they never leave: Apply first says how many
  stay, and in which vault, and that choosing it again finds them; **No**
  changes nothing.
- **Your keys,** for each address you send from: the OpenPGP key and the
  S/MIME certificates. With secretvault, comms-mail asks it about those
  addresses only (`pgp.public`, `smime.list`) and never holds a private
  key; **Make an OpenPGP key** has secretvault make one (`pgp.generate`)
  and **Import S/MIME…** hands a `.p12` / `.pfx` and its password to it
  (`smime.import`). Built in, **Make an OpenPGP key** makes an Ed25519 /
  X25519 key under the name you send as; **Import a key…** brings in an
  OpenPGP key from a file (yours — asking its passphrase when it has one —
  or someone else's); **Import S/MIME…** brings in your certificate and
  its key from a `.p12`; **Save a backup…** writes your key, locked with a
  passphrase you choose (typed twice), as `.asc` or `.p12`; **Remove…**
  deletes it, once you say so. **Copy public key** puts an OpenPGP key's
  public half on the clipboard. Passwords and passphrases are asked in
  fields that hold bytes, never strings, and wiped.
- **Other people's keys** (built in): how each came and when it was last
  seen, **Import…** (an OpenPGP public key, or `.pem` / `.cer`
  certificates) and **Remove**.

Sending:

- **Write has Sign and Encrypt** (the *Security* row, shown while an
  engine is there for a format). **Sign is on whenever there is a key for
  the From address** — an OpenPGP key or an S/MIME certificate
  (`compose.keys`, which never asks anything to unlock); with no key it is
  off and says so, and while the keys are locked it is on and the message
  is signed if a key turns out to be there. **Encrypt** is off, and on for
  a reply to, or forward of, an encrypted message — which quotes what was
  decrypted, under the real subject.
- **On Send**, comms-maild builds the message as always and the engine
  makes it signed and encrypted: signed with your key for From, encrypted
  to each recipient's key and to your own, so Sent stays readable.
  OpenPGP is tried first, then S/MIME — the first whose engine can do what
  was asked (with secretvault doing both, it picks, as it always has).
  Signed alone, it is `multipart/signed`; encrypted, PGP/MIME
  `multipart/encrypted` or S/MIME `enveloped-data` (signed first, inside),
  the real subject inside (RFC 9788) and `...` outside. What goes out is
  what the engine returned, and so is the copy in **Sent** — never the
  plain text. Built in, a signed part is made 7-bit safe first (text as
  quoted-printable), so the signature holds however it travels, and mail
  from an address with a comms-mail OpenPGP key offers it in an
  **Autocrypt** header, signed or not.
- **While the keys are locked** the message waits in the Outbox, as for a
  locked password store, and is signed and encrypted when it goes.
  Anything else that cannot be done as asked — a recipient with no key, no
  key for From — comes back to the Write window, and nothing is sent. An
  encrypted message cannot have Bcc recipients (it is encrypted to the
  recipients it names, and Bcc is not among them), and Sign or Encrypt
  with no engine to do it is refused.
- **A draft of a message to be encrypted is kept on this machine only**:
  never written to the server's Drafts, and a copy saved there before
  Encrypt was ticked is taken off it. Drafts and messages waiting in the
  Outbox are kept here as written, plain.

## Folders

Right-click a folder for **New Folder…** / **New Subfolder…** (each asks
for a name, over the window; the button — Create or Rename — stays grey
until there is one, and a name the server refuses is said under the
field, with the name still there),
**Rename Folder…**, **Move Folder To** (another folder, or the
top level), **Delete Folder…**, **Mark Folder Read** and **Compact Folder**
(removes from the server what another client deleted by marking it). Only
folders you made can be renamed, moved or deleted; Inbox, Sent, Drafts,
Trash and the rest cannot.

A folder can also be **dragged**: onto another folder of its account it
goes inside it, onto the account it goes to the top level — the same move
as Move Folder To (`folders.move`). It does not go into itself, into a
folder inside it, or into another account.

Folders nest as the server names them: `Archives/2023` shows as `2023`
under `Archives`, using the server's own delimiter (`/` or `.`). A mailbox
that only holds others (Gmail's `[Gmail]`, `\Noselect`) is their parent and
is never opened. On a server that keeps every folder under `INBOX.` (a
namespace), they are not all shown inside Inbox. A list that mixes folders
— All folders, a unified or tag view — names each message's folder beside
its sender.

A rename is an IMAP `RENAME` (the server renames the folders under it
too). The folder keeps its id and its messages keep theirs, so nothing is
downloaded again. Sync matches folders to server mailboxes by their server
name, not by an id made from the name, so a renamed folder is not added a
second time; and a folder renamed or deleted in another client is dropped
here (its new name arrives as a folder of its own) once the server no
longer lists it. Folder names outside ASCII (`Entwürfe`, `送信済み`) are
sent in IMAP's modified UTF-7 once — they used to be encoded twice and
could not be opened.

## Fast search + Smart folders

A query is a case-insensitive piece of text — part of a word, or several words as they appear — looked for in the subject, the addresses and the message text. The text is what the Message tab shows, so words in HTML-only mail are found, and markup is not.

The text is looked up in a full-text index in `mail.db` (`message_text`, SQLite FTS5 with trigrams), written in the same transaction as the message: it lasts across restarts and is not rebuilt. A cache from before it is indexed once, at the first start (under a second for ~700 downloaded messages). Text downloaded but not yet saved is read directly, and a query of one or two characters (too short for trigrams) looks in the plain-text part only. Search in one folder (`messages.list` with a filter) and in all of them (`messages.search`) both use it, then apply the pins.

A list (`messages.list`, `messages.search`, `messages.searchServer`) carries each message's headers, flags, parts and snippet, but not its text — on a real Inbox that is 0.6 MB a refresh instead of 3.7 MB. The reading pane fetches the text of the message it shows (`messages.get`), and shows it at once when this window has read it before.

**Search:** the **Search** button after Write (or Ctrl+F) opens the search dialog: the words to look for, **All folders**, **On the server too**, and **Search** / **Cancel** / **Clear**. Search narrows the list to what matches; the Search button stays pressed while it does (its tip says what is being searched for), and Clear, in the same dialog, shows the whole folder again. **All folders** makes it a search across every folder (and account) rather than the current one — over the daemon's index, so it covers every synced header and the bodies already downloaded. Results are a flat, date-sorted list with each message's folder beside its sender; picking a folder returns to the folder view.

**On the server too:** every message's headers are cached, but only some bodies (the recent ones and any opened), so a word in the body of older mail is not in the index. With **On the server too** ticked, a search is also sent to the mail server — `UID SEARCH TEXT` in the current folder, or in every folder with All folders (`messages.searchServer`) — and the messages it finds join the list; the status line says how many came from the server. The local results show at once; the server's are merged when they arrive. Each word must match (a "quoted phrase" is one word); a query outside ASCII is sent as a UTF-8 literal. On Gmail (a server that advertises `X-GM-EXT-1`) the query goes whole as `X-GM-RAW`, so Gmail's own operators work: `has:attachment`, `older_than:1y`, `from:`, `label:`, `larger:5M`. Not while working offline, and not for POP or imported mail.

**Smart / Search folders:** still exist on the daemon (`smart.*` RPC) but are **not shown** in the folder tree or File/Tools menus as of v0.10.4. Use Search for ad-hoc search.

## Threading + mute

Conversations group by `In-Reply-To` / `References` when Message-IDs exist, otherwise a normalized subject key. Roots are re-derived across the whole cache after a sync adds messages, so a reply that arrives before its parent (or a reply to a reply) still lands in the right conversation. View → **Threaded** indents replies under the first message and shows a count on the root.

Replies you send carry **`In-Reply-To`** and **`References`**, so they thread
in the recipient's client too, and Reply honours the sender's `Reply-To`.

**Message → Mute Thread** (and Unmute). Muted threads:

- stay in normal folders, with a muted-bell icon before the topic
- do not drive notifications
- View → Hide muted threads removes them from the list

## Attachments

Message view stays **text-only**. Each attachment row shows its name plus inline **Open** and **Save As** (toolkit `Button`). A single click on the name selects only; a double click — or that row’s **Open** — calls `messages.openPart`: comms-maild writes a cache file under the data dir (`open/` or a temp file for MemoryStore) and launches `xdg-open` (or `open` on macOS) when a display is available. `COMMS_MAIL_NO_OPEN=1` skips the spawn (tests / headless). **Save As** uses the toolkit file dialog and writes `messages.part` bytes to the chosen path (mode `0600`). Attachment bytes are decoded from the cached `.eml`, so a row saves **its own** part (a `report.pdf` row no longer writes the text body under that name).

`messages.openPart` refuses to hand the desktop opener anything it would
execute or render as markup (`.desktop`, `.sh`, `.js`, `.html`, `.svg`, …) —
save it and inspect it instead. The cache file is written under the data dir
with the attachment's **base** name, so a `filename="../../…"` cannot escape. The attachment toolbar (where the shared Open used to sit) has **Save All**: a folder dialog picks where (a path typed in it that names a file uses its folder; a missing one with no extension is created), then every attachment on the current message is written there (`0600`; `name-2.ext` on collisions).

## Outgoing mail

`BuildRFC822Strict` is the only way a message reaches the wire:

- **`Bcc` is never written as a header.** Blind recipients are passed to SMTP
  as `RCPT TO` only; the header used to disclose the whole blind list to
  every recipient and to the copy filed in Sent.
- Every header value is rejected or folded if it contains CR/LF, and display
  names / subjects / filenames are RFC 2047-encoded. A `To:` field containing
  `\r\nX-Evil: 1` can no longer inject a header or a body.
- Attachment filenames are reduced to a base name before they go into the
  `filename=` parameter.

### Drafts and autosave

The Write window saves a changed message to Drafts on its own every 10
seconds — the same draft, updated in place — so a crash or a lost window
costs at most that much; the status line says when it last did. Closing
asks first when something is unsaved (the menu's Close and the window's
close button alike): **Yes** keeps the draft, **No** throws away a draft
only autosave made (a draft you saved or opened is kept, as last saved).
Sending removes the draft.

A message that went closes its Write window, and is in Sent — no dialog to
dismiss. Only what needs attention asks for it: a send that failed (the
window stays, with the error), or one the server could not be reached for
("Not sent yet": it waits in the Outbox and goes when the server answers).

On an IMAP account a saved draft is appended to the server's Drafts and
the cached copy takes the UID the server gives it (UIDPLUS `APPENDUID`),
so a sync does not add it a second time; saving again appends the new
version and removes the old one, so the server holds one draft, the latest.
A server that does not report UIDs gets its copy recognised by Message-ID
on the next sync. Sent copies are filed the same way. A draft saved while offline is kept here and
appended to the server's Drafts — once, with its latest text — when the
account is reachable again.

## VIP, notifications, categories

- **VIP** senders (Message → Add sender to VIP). The VIP smart folder is **not** shown in the sidebar; Settings still lists VIP contacts, and VIP-only notifications still work.
- **Notification rules** (**Menu → Notify**): new mail, optional VIP-only, optional `notify-send` on Linux. No display / no `notify-send` → stub (RPC event `mail.notify` still fires). `COMMS_MAIL_NO_NOTIFY=1` disables the desktop helper.
- **Categories** (Gmail-lite, local) still classify on the daemon; they are **not** a folder-tree section as of v0.10.4.

Calendar / iTip is **not** in this release (Tier C later).

## IMAP / POP3 / SMTP status (honest)

Implemented in comms-maild:

- IMAP: CONNECT, implicit TLS (993) and **mandatory** STARTTLS (143), mailbox names in modified UTF-7, LOGIN, AUTH PLAIN, AUTH XOAUTH2 (env bearer **or** stored OAuth token), CAPABILITY, ENABLE QRESYNC/CONDSTORE, LIST/LSUB, SELECT/EXAMINE (+ QRESYNC), UID FETCH (ENVELOPE, FLAGS, BODYSTRUCTURE, BODY.PEEK[] / sections), UID STORE, UID SEARCH, UID COPY, UID MOVE (or COPY+\\Deleted+EXPUNGE), APPEND, EXPUNGE, IDLE (Inbox+Sent supervisor), CONDSTORE CHANGEDSINCE, VANISHED when QRESYNC.
- POP3: CONNECT, implicit TLS (995) and STLS (110), USER/PASS, STAT, UIDL, RETR into the local Inbox (leave-on-server — no DELE). Incremental skip by UIDL (or RFC Message-ID if UIDL is missing). Local Drafts/Sent/Trash exist for compose.
- Incremental cache: UIDVALIDITY wipe, UIDNEXT, highestmodseq. Raw `.eml` on disk after body fetch.
- MIME: multipart (nested), text/plain + text/html, attachments (decoded to their own bytes), RFC 2047, charset via `golang.org/x/text`, numeric + named HTML entities, and a 64 MiB cap per decoded part.
- SMTP: implicit TLS (465), STARTTLS (587), AUTH PLAIN / LOGIN / XOAUTH2. Send then IMAP APPEND to Sent (or outbox if offline).
- Multiple accounts in one config; folder tree mirrors LIST + local specials + virtuals.
- Offline read of anything already synced; queued mutations.

Known gaps:

- BODYSTRUCTURE walker covers common multipart/alternative + mixed; exotic message/rfc822 nests may miss a part id. Part ids follow RFC 3501 section numbering (`1`, `1.1`, `2`) in both the parser and the walker — they used to disagree, and nested parts could collide.
- HTML mail is **rendered** (desktop-ui-richtext's HTML subset) with clickable links; scripts, external CSS and remote images never load. A `text/plain` part, when present, is shown as text instead.
- OAuth uses the clients the release build carries ([oauth.md](oauth.md)), or your own. OAuth accounts are **IMAP + SMTP** only (not POP3).
- IDLE watches Inbox + Sent, not every mailbox (others poll). POP3 has no IDLE (Get Messages / periodic Sync).
- **POP3** is inbox retrieve only: no server folders, no server-side flags (read/starred are local), no MOVE/APPEND on the server, deletes stay local (server copy remains), no TOP preview. Sent goes out SMTP and is filed locally.
- Sieve is not implemented (local Sorting Office rules only).
- Desktop notifications need `notify-send` + a display; otherwise they are a no-op.
- iTip / Calendar is out of scope (Tier C).

## Protocol

comms-maild offers one API, `mailcore.Mail` (mailcore/api.go), over
goframework's application protocol (goframework.io/app-spec, its
kit/clienthost): on its Unix socket for the user's own programs (the GUI,
the TUI), and on a WebSocket on the loopback interface
(`ws://127.0.0.1:47784/clients` with the default socket; `--web off` for
none) for comms-mail-wui, which presents the token in `comms-maild.token`
beside the socket. The Go stub and the method table are generated
(`go generate ./mailcore`: mail_stub.go, and mail_stub_test.go, which
fails when they drift). Until 2026-11-12 it was the app's own NDJSON
JSON-RPC 2.0 (`messages.list`, `compose.send`...): the methods are the
same, named as Go names them.

Events, to every front end, each a `mailcore.EventData`: `mail.changed`
(`folderId`, `reason`), `mail.fetched`, `mail.synced`, `mail.notify`
(`title`, `body`, `vip`), `mail.progress`.

| Group | Methods |
| --- | --- |
| status | `Ping`, `Status` |
| accounts | `Accounts`, `PutAccount` (a password left empty keeps the saved one), `AccountConfig` (without passwords), `DeleteAccount`, `TestAccount`, `ProbeHosts`, `GuessHosts`, `DiscoverHosts`, `StartOAuth`, `PollOAuth`, `CancelOAuth` |
| folders | `Folders`, `VirtualFolders`, `Folder`, `CreateFolder`, `DeleteFolder`, `RenameFolder`, `MoveFolder` (IMAP `RENAME`), `CompactFolder` (`EXPUNGE`), `MarkFolderRead`, `FocusFolder` (IDLE on it), `Unread` (`""`: the total), `UnreadAll` |
| reading | `Messages` (a folder's rows, filtered when a `filter` is given), `Search`, `SearchServer` (IMAP `UID SEARCH TEXT`, Gmail `X-GM-RAW`), `Message` (with its text), `Source`, `Raw`, `Part`, `PartBytes`, `OpenPart`, `InlineImages`, `FetchImages` (public http(s) addresses only, size and time bounded), `RemoteImageSenders`, `AllowRemoteImages` |
| changing | `SetFlags`, `Move`, `Delete`, `Append`, `Update`, `Fetch`, `Sync`, `SetOnline` (going online flushes the Outbox), `Outbox`, `FlushOutbox`, `ApplyRules` |
| writing | `Send` (the attachments' bytes in the call's buffer, each as long as its `size`: the daemon never opens a path a front end names), `SaveDraft`, `SuggestContacts`, `Identities`, `PutIdentity`, `DeleteIdentity`, `SigningKeys`, `Invite`, `AnswerInvite` |
| security | `MessageSecurity`, `SenderCheck`, `SecurityReport`, `CheckDomain`, `OwnKeys`, `MakePGPKey`, `ImportSMIME`, `KeysView`, `UseKeys`, `UnlockKeys`, `ImportKeys`, `RemoveKey`, `KeyBackup`, `SecretsStatus`, `UseSecrets`, `UnlockSecrets`, `ChangePassphrase`, `ResetVault` |
| organising | `Tags`, `PutTag`, `DeleteTag`, `Rules`, `PutRule`, `DeleteRule`, `SmartFolders`, `PutSmartFolder`, `DeleteSmartFolder`, `MuteThread`, `MutedThreads`, `VIPs`, `PutVIP`, `DeleteVIP`, `NotifyPrefs`, `PutNotifyPrefs`, `SetSenderCategory`, `SenderCategories` |
| importing | `ImportScan`, `ImportScanPath`, `ImportMail`, `ImportContacts`, `ImportFilters` |

Lists of messages and images come as sequences (streams, item by item),
and message sources, raw messages and parts as buffers, outside JSON: a
JSON message is at most 16 MiB, a buffer 256 MiB.

Search in a window calls `Messages` with the pin and query filter, so the
list is filtered by the daemon.

### Filter rules (Sorting Office)

```json
{
  "id": "rule-01",
  "name": "Tag invoices",
  "enabled": true,
  "stop": false,
  "conditions": [{"field": "subject", "op": "contains", "value": "Invoice"}],
  "actions": [{"type": "tag", "tag": "Work"}]
}
```

Condition fields: `from`, `to`, `subject`, `body`, `header` (with `"header": "List-Id"` — any header of the message), `attachment`, `unread`, `tag`.

A **header** test reads the header it names (`List-Id`, `X-Spam-Flag`, `Reply-To`, …). New mail is fetched with the headers the enabled rules test (`BODY.PEEK[HEADER.FIELDS (…)]`, for those headers alone) and keeps them (`Message.Headers`); **Run now** gets them first for mail already here — from the stored source when a message is downloaded, else from the server (up to 5,000 messages a run) — and a header looked for and absent is remembered as empty, so it is not asked for again. A header a message lacks reads as empty: it contains nothing. A name that could not be a header's (spaces, colons, brackets) is refused when the rule is saved.
Actions: `move` (`folder`), `tag`, `markRead`, `markUnread`, `delete`, `stop`.
AND across conditions. Persist in MemoryStore or the disk cache. The sidebar Tags group and Settings → Tags share one Tags store (locked Unread / Starred / Attachment plus keywords). Settings can add, edit, and remove user tags.

## UI features (v0.10.13)

- **Empty by default** — no demo accounts unless `COMMS_MAIL=memory`. First-run Yes/No is only “There are no accounts, want to add one?” Password / `0600` notes are on the Add Account form.
- **Import from other mail clients** — Settings → Accounts → Import scans every client it knows and lists each one it finds as its own section, with two checkboxes:
  - *Config* — the accounts it has set up (servers, ports, encryption, user names, identities, signatures), with a checkbox per account beneath. Accounts already set up here are left out. Passwords are never read; each imported account gets an empty password to fill in, or sign in with OAuth (a Gmail / Outlook account from Geary is marked for it).
  - *Contacts* — the people in its address book (Thunderbird's abook / collected addresses, Evolution's local books, KAddressBook vCards, Claws Mail's address books, mutt aliases, macOS Contacts), added to the address book the Write window completes from.
  - *Filters* — Thunderbird's and KMail's message filters, as rules (Settings → Filters), each scoped to its account's Inbox as the client ran it; a filter that tests or does something rules here cannot (age, priority, forward, reply, moving mail to another account…) is left out whole, and the import says which and why. A filter on a header of the message's own — Thunderbird's custom header, KMail's `List-Id` and the like — comes as a header test.
    - Thunderbird: each server's `msgFilterRules.dat`.
    - KMail: `akonadi_mailfilter_agentrc` (older KMail: `kmail2rc`). A KMail filter runs on the accounts it names, all of them, or — KMail's default — all but IMAP ones; it becomes a rule for each of those that is set up here. Filters that run only by hand or on sending are left out. KMail names the folder a filter moves mail to, and a tag it adds, by an id in Akonadi's database, which is looked up there: the SQLite file (the default since KDE Gear 26.04), opened read-only, or Akonadi's own MySQL server, reached over its socket (`UNIX_SOCKET` in `akonadiserverrc`, else `$XDG_RUNTIME_DIR/akonadi/mysql.socket`) with a read-only session — which answers only while Akonadi runs, so the import says to start KMail and scan again when it does not. PostgreSQL is not read; those filters are left out and the import says so.
  - *Emails* — mail kept only on disk. It goes into an **On This Computer** account that has no server and is never synced, one folder per source folder, read / unread and starred as the client had them (maildir `:2,S`/`F` file names, mbox `Status:` / `X-Status:` and Thunderbird's `X-Mozilla-Status`, Claws Mail's `.claws_mark`, MH `.mh_sequences`, Apple `.emlx` flags; mail from a store that records nothing comes in read), messages the client had marked deleted left out, its original bytes kept (so source and attachments open), de-duplicated by Message-ID (or a digest where there is none) so importing twice adds nothing. Mail on an IMAP server is not listed: it syncs once the account is added.

  | Client | Config from | Emails from |
  | --- | --- | --- |
  | Thunderbird (also Flatpak / Snap) | `prefs.js` | Local Folders (mbox / maildir) |
  | KMail (best-effort) | Akonadi resources, `mailtransports`, `emailidentities` | local maildir |
  | Evolution (also Flatpak) | `sources/*.source` | "On This Computer" Maildir++ |
  | Claws Mail | `accountrc` | MH mailboxes from `folderlist.xml` |
  | Geary (also Flatpak) | `geary.ini` | — (IMAP cache only) |
  | mutt / neomutt | `muttrc` (`folder`, `spoolfile`, `smtp_url`, `from`, `source`) | local `folder`, spool, `mailboxes` |
  | Apple Mail | `MailData/Accounts.plist` (to OS X 10.10), else Internet Accounts (`~/Library/Accounts/Accounts4.sqlite`, best-effort) | "On My Mac" `.mbox` (`.emlx`) |
  | Any folder | — | **Add a folder…** (a folder dialog: maildir, MH, `.eml` / `.emlx`, or a tree of them) or **Add a mailbox file…** (mbox) |

  Other clients' databases (Thunderbird's address books, Akonadi, Contacts, Internet Accounts) are opened read-only, or a copy of them is, so a client left running is neither locked nor changed. macOS Contacts is `AddressBook-v22.abcddb` in `~/Library/Application Support/AddressBook` and each account's copy under `Sources/`. Property lists are read in XML or binary form, NSKeyedArchiver archives included.

  Outlook (`.pst`) is not supported yet.
- **Add account** — IMAP vs POP3 radios, domain auto-guess (including POP hosts), **Test connection** (and optional auto-detect after email+password), masked password field, or Sign in with Google / Microsoft (or device code; IMAP). Saved accounts show the protocol on Account Central and in Settings. `passEnv` remains an optional fallback.
- **Edit account** — Settings → Accounts → **Edit** (or a double click on the account) opens the Add account form on its settings: name, address, protocol, hosts and user. The password is left empty and stays as saved unless one is typed; changing a server or user asks for its password again. What the form does not show — connection security (unless the host changes, when its port decides again), the sign-in method, identities and their signatures — stays as it was, and the identity with the account's name and address takes the new ones. A signature written in Settings › Signatures is kept when the account is saved again or the daemon restarts.
- **Remove account** — File menu, Account Central, and Settings → Accounts. Confirm, then drop the account from `mail.json` and the local cache. The folder tree refreshes; if none remain, the first-run “add one?” prompt returns.
- **Message / Source / Markdown tabs** — Message is the `text/plain` body (default) and Source the raw RFC822. A message with no plain-text part shows the text of its HTML (`mailcore.HTMLToText`, on goframework's codecs-text-html tokenizer): nothing from comments — Outlook's conditional blocks and commented-out markup with them — the head, title, style or script; every entity decoded; the invisible characters senders repeat to pad an inbox's preview dropped; white space collapsed; a line per block and a blank line per paragraph, a table row's cells on one line, never two blank lines in a row; a picture as its description. Mail cached by an older converter is converted again, once, when it is opened (`Message.HTMLText` holds the converter's version), from the raw message where the cache has it.
  - **Open HTML** (in the action row, for a message with an HTML part; nothing of the HTML is drawn in the window) opens the part as it was sent (only its transfer encoding and charset undone — styles, layout and remote images kept; `mailcore.OriginalHTML`), its inline `cid:` images embedded, opened as a temporary page (removed after an hour) under a Content-Security-Policy that blocks scripts, plugins, frames and forms, since a local file could run them. Loading its remote images tells the sender you opened it; the button's tip says so. A message without HTML has no Open HTML.
  - **Markdown** is the message's body rendered from Markdown (`mailcore.BodyMarkdown`) in the window's rich-text view — a clean reading view of HTML mail, and real formatting (headings, emphasis, lists, links, code) for mail written in Markdown. HTML mail is converted — headings, **bold** / *italic*, `code`, links as `[text](url)`, images as `![alt](address)` (never fetched; a 1×1 tracking pixel is left out, an embedded `data:` image is named), lists, `>` quotes, fenced code, and data tables as Markdown tables, while the tables newsletters use for layout become plain blocks. The rendering draws inline images at once; remote ones wait for **Show Images** / **Always**, as before. Tables are drawn as tables (a bold header row, ruled columns, cells keeping their bold, code and links and wrapping to their column), quotes with a rule down their side for each level, and `---` as a line. An image that is not drawn — a remote one not yet asked for — shows its alt text. Markdown written by others is read by comms-mail's own converter (`mailcore.MarkdownToHTML`: CommonMark's common ground and GitHub's tables); raw HTML in it stays text.
  - A message opened in its own tab has the same header, action row and tabs.
- **3-pane splitters** — dragging folder|list or list|preview keeps exclusive pane bounds; preview chrome cannot paint over the thread list.
- **Overflow scrollbars** — thread list, folder tree, and long message bodies show a vertical track/thumb; wheel/trackpad still scroll; offset clamps at the last row. The thread table clips rows under the sticky header (flush at the top; no paint-through while scrolling).
- **Thread columns** — three columns of marks, headed by their icons: a star (filled amber on a starred message), a paperclip (attachments) and the status — a dot while unread, then forward or reply once you have forwarded or answered it (IMAP `$Forwarded` / `\Answered`, from any client). Then Topic (a muted thread's topic starts with a muted bell), Who and When. No Size. Click a column header to sort; the status column puts unread first, then forwarded, then replied. Marks are icons from the look's icon set, never characters from the font. Unread rows are also bold.
- **Card / Table** — **Menu → View** Card view. Remembered in `~/.config/comms-mail/mailui.json`. Star after the message context menu paints immediately.
- **Density** — **Menu → View** Compact / Default / Relaxed.
- **Theme** — comms-mail follows the theme chosen for every desktop-ui app (`~/.config/goframework-desktop-ui/look.json`, what desktop-ui's settings application writes; uitoolkit's `~/.config/uitoolkit/look.json` while that one is missing), and follows it live. **Settings › Appearance** lists the themes in the build (a filter for light or dark, sortable by name, year, light or dark); clicking one gives comms-mail that theme alone (desktop-ui-widgets/owntheme's page; an Icons choice beside it) — kept in `comms-mail-gui-theme.json` beside `mailui.json` (a pick an older comms-mail kept in `mailui.json`'s `"theme"` moves there at the next start), over look.json's, which is not touched, so other desktop-ui apps keep theirs and a later change to look.json does not undo it. **Use the shared theme** goes back to following look.json. Corners, icons and fonts still come from look.json. desktop-ui only draws a theme whose engine is imported: mailui imports all of them (`desktop-ui-themes-all`); a theme name no engine draws is shown as the default, and comms-mail says so on stderr when it starts. It imports `desktop-ui-text-complex` too: a character the interface face lacks (Cyrillic, Greek, CJK, Arabic, Hebrew, the Indic scripts) is borrowed from an installed font, Arabic joins and right-to-left text runs right to left, lines break where Unicode allows (Japanese never starts a line with 。), and emoji are drawn in colour from the machine's emoji font, a sequence (a family, a flag, a keycap, a skin tone) as the one picture the font makes of it.
- **Folder actions** — the folder tree's right-click menu creates a folder, marks a real folder read (cache + server `UID STORE \Seen`), and deletes a user-created folder (system and virtual folders are refused; the server mailbox is `DELETE`d, then the folder, its messages and its sync state are dropped — confirmed first).
- **Folder tree** — account folders and Tags at the top of the sidebar; Outbox is pinned to the **bottom** of the pane (separated from Tags). Unified Folders, Smart Folders, Categories, and VIP are not shown. Click an account root to open that Inbox. The Tags group is the same list as Settings → Tags: locked Unread / Starred / Attachment pins (a check icon when on) plus every keyword (Important, Work, Personal, To Do, Later, and user-created).
- **Chrome** — no path/subtitle strip, no bottom status bar, no unread-folder-count footer, no sidebar Account / Folders section headers, no identity or Tags ComboBox, and no active-filter banner (`Filter on · N shown` / `Clear filter`) above the thread list. The folder pane runs the window's height on the left, with nothing over it: the tree (including Tags) at its top and Outbox at its foot. The title bar holds the app menu's button, **Fetch**, **Write** and **Search** — push buttons with an icon alone, their names in their tips (the menu's is the menu icon, three bars; Search stays pressed while a search is narrowing the list) — and the tabs, starting where the list and the reading pane do; over the folder pane it is empty, and like the rest of its free space it moves the window. That row is the window's title bar (`Window.SetTitleBar`): where desktop-ui draws the frame — by default on KDE Plasma, always on GNOME — it is the caption, with the caption buttons at the desktop's sides, under every theme (comms-mail asks for `CaptionMerged`, so a classic theme such as KDE 1 or Windows 95 does not put its own title strip above it, and under BeOS it is a full-width caption rather than the yellow tab); with **Use system title bar and borders** (or `GOFRAMEWORK_DESKTOP_UI_DECORATIONS=server`) it is the first row under the desktop's frame. See the readmes of desktop-ui and its platform modules. Tag, Archive, Junk, Cards, Classic, and Delete are not on that row. There is no strip above the Topic / Who / When header, and no search field in the window: search is a dialog (see *Search* above). Filter pins are only on the Tags tree. Reply and Forward are keyboard / context menu only. There is no menu bar: the app menu drops from its button (or F10) — **View** submenu (layout / list / density / Threaded / Hide muted threads), **Notify** submenu (new mail / VIP-only / desktop), Settings (Ctrl+,), Quit (Ctrl+Q). Settings is Accounts, Signatures, Tags (the same Tags model as the sidebar), Filters, Security and Appearance: the tabs start at the top of its window, each list starts its tab, **Close** is at the right under them, and the status bar names the config file in use. Security is two panes, its topics on the left — **Passwords** (where they are kept, the passphrase, unlocking secretvault; not in the demo), **Keys**, **Remote images** and **Educate** — and the one picked on the right. **Educate** is email security step by step, as a message goes from YOU to TARGET. One picture of its route, round a U — YOU and TARGET on the left, YOUR SERVER and TARGET SERVER on the right — drawn in symbols: the message is an envelope, with a padlock when encrypted, a wax seal when you signed it, a postmark when your domain did (DKIM); each connection is an arrow the envelope rides on, green with TLS, red in the clear. 1 you sign and encrypt, and OpenPGP and S/MIME join you and the recipient directly, end to end, past every server; 2 the envelope, sealed and locked, goes along an arrow to your server (SMTP; TLS or STARTTLS; a password or OAuth), comms-mail first finding its address in DNS; 3 your server adds its postmark (DKIM) and finds theirs (MX); 4 down to their server (SMTP; STARTTLS; MTA-STS or DANE); 5 their server checks the sender; 6 to the recipient (TLS; IMAP or POP3), the recipient's app first finding its server in DNS; 7 the recipient's app verifies and opens it; 8 an attacker's envelope, postmarked by its own look-alike domain (acrne.com), comes into their server — and what catches it: your OpenPGP or S/MIME signature, verified with a key TARGET knows is yours (a look-alike, or a broken-into mailbox, has no such key), comms-mail's warning of a look-alike domain (one close to a domain you write to, or in another alphabet's letters), BIMI's verified logo, and confirming payment changes another way. DNS is drawn twice, each by the server that asks it, with no lines: **TARGET's domain** (DNS:UDP:53 and MX), which YOUR SERVER asks, over it — beside step 2's tags where there is room, else at the top of the column right of line 4 — and **Your domain** (DNS:UDP:53, SPF, DKIM, DMARC), which TARGET SERVER asks, just over TARGET SERVER. Each step's standards are drawn by it as tags, and alternatives — either one does the job — stand across its line: one over the other by a line across, side by side by a line down (the line from you to the recipient runs between OpenPGP and S/MIME). Under the picture, what the symbols mean, then which message and road, by ticks on one line across the page — all in view with the picture — the message's (Signed, Encrypted), the connections' (TLS, MTA-STS, DANE, these two only with TLS), the domains' (MX, SPF, DKIM, DMARC) — first nothing done to the message and no TLS, the domains doing all they can, so turning each off shows what it is for. Each protocol's tag has what it runs over and its default port (SMTP:TLS:TCP:465 or SMTP:STARTTLS:TCP:587 to your server, SMTP:STARTTLS:TCP:25 between servers, IMAP:TLS:TCP:993, IMAP:STARTTLS:TCP:143, POP3:TLS:TCP:995 or POP3:STARTTLS:TCP:110 to TARGET, DNS:UDP:53 — TCP for big answers; without TLS SMTP:TCP:587 or SMTP:TCP:25, SMTP:TCP:25, IMAP:TCP:143 or POP3:TCP:110). It works as a simulator of the road: what is turned off stays where it would be, in red and struck through — MX, SPF, DKIM and DMARC by DNS, MTA-STS and DANE on step 4 with TLS, OpenPGP and S/MIME when the message is neither signed nor encrypted — and red marks where it goes wrong: the connections without TLS (in the clear), a stop on step 6 where TARGET SERVER rejects it (DMARC with neither SPF nor DKIM), "or your domain" by the attacker without DMARC; and beside the picture, in view with it where the page is wide enough (else under the ticks), **What goes wrong**, in red, each thing left out and what follows from it (or, with nothing left out, that nothing on the way reads or changes it, and that step 8 says what catches look-alikes). The picture's key always shows every symbol — the green arrow, TLS, goes without TLS, your envelopes' postmark without DKIM, each of MX, SPF, DKIM and DMARC from DNS and MTA-STS and DANE from step 4 when off; and the steps say what follows from what is off: no MX, the domain's own address (A or AAAA) or no delivery; no DKIM, no domain signature to check; DMARC with neither SPF nor DKIM, even your own mail fails it; with SPF alone, forwarding breaks it; no DMARC, nothing ties the checks to From and your exact domain can be forged; TLS between servers nothing makes a must can be stripped, and with MTA-STS or DANE stripping stops the mail. Under the ticks, the steps — a tab a step, no title over them, 1 to 8 as the picture numbers them, its numbers white on the look's blue (darkened as far as white needs, 4.5:1, where a look's own text on its accent is black) — saying what is done to the message and nothing of what is not — step 1 (YOU send it as written, sign it, encrypt it, or sign and encrypt it) with only the signing and the encrypting done, steps 4 and 5 with the servers reading it or keeping it still encrypted, step 7 (TARGET opens it, verifies it, decrypts it, or all three) with only the checks there are to make: each step again, its number, name and tags — alternatives joined by "or" — and its points, lettered a, b, c…, a few words each of what does what, with sub-points (i, ii, iii…) where a detail clears up what a point could be taken to mean — the session key is random, made for that message, and is itself encrypted with TARGET's public key, and a second copy with yours for Sent (with the key itself for RSA, with a key derived from it for X25519 and ECDH) — said as what happens, not as a lock; STARTTLS starts plain and comms-mail does not send when the upgrade is not offered; DKIM proves the domain, not you; only the topmost Authentication-Results counts: ports, what is checked against what, what each standard does not protect (no forward secrecy, visible metadata, servers reading what TLS only carries, look-alike domains and broken-into accounts passing every check). Every tag drawn is one of its step's, every step names its standards in its words, and each envelope carries what it should by then (tested). The picture keeps its size whatever is ticked — it keeps the room the most it can draw takes (step 6's four tags with TLS, the attacker forging your domain too) — so ticking moves nothing under it. The picture, its key and the ticks stay in view while the words under them scroll, a rule between them, so each step can be read with the picture there — when the page leaves the words some lines of room (Settings opens 960×900 for it — the picture and what goes wrong in view side by side, what goes wrong taking 28% of the width — Security's topics in a narrow column, and is never narrower than 710, the picture's least). Beside the steps, under what goes wrong, **Ports, then and now**: each port email uses, by the tag the picture draws, and a few words of how it came to be — SMTP:TCP:25 1982, server to server, no encryption, no sign-in; STARTTLS on it 1999, starts in the clear and can be stripped, DANE (2015) and MTA-STS (2018) make TLS a must; SMTP:TCP:587 1998, for apps handing mail in, signed in; STARTTLS on it 1999, the app must insist (MTA-STS and DANE are for port 25 only); SMTP:TLS:TCP:465 1997, withdrawn 1998, kept in use, official again in 2018 (TLS from the start, preferred); IMAP:TCP:143 and POP3:TCP:110 1988, STARTTLS on them 1999, IMAP:TLS:TCP:993 and POP3:TLS:TCP:995 late 1990s, preferred since 2018; DNS:UDP:53 1987, unsigned until DNSSEC (2005), which DANE needs; HTTPS:TLS:TCP:443, where MTA-STS's policy is published (2018) and OAuth signs in. Every port a step names is among them (tested); where the page is too narrow for what goes wrong beside the picture, the ports go under the steps. In a shorter window the picture scrolls with the words. Where the picture is wide enough, the attacker's words are under the attacker; narrower, over it, under your domain's DNS. The picture is drawn, not shipped (mailui/educate.go, mailui/figure.go): in the look's own colours, its discs shrinking and its names and tags wrapping down to Settings' narrowest. The captions desktop-ui draws for comms-mail's windows have no window-menu button (KWin's layout puts one at the left end): comms-mail turns it off for itself alone (`Application.SetHideWindowMenu`, which look.json's `hideWindowMenu` does not undo). The desktop's reduced-motion setting applies to comms-mail (`style.SetFollowDesktopMotion`), since desktop-ui only records it unless an application asks. The window menu is still a right click on the caption. The windows and the tray wear comms-mail's logo (`logo-normal.png`, embedded; scaled to each size the desktop asks for); the tray, while new mail waits to be seen, the logo in a seal (`logo-new-mail.png`). Menu and toolbar hover do not refresh the folder tree or the message list.
- **Threaded** view and **Mute Thread**.
- **Message tabs** — **E**, a double click or Return on a row opens the message in a tab of its own (an envelope before its subject; the Mail tab shows the inbox), in the title bar after the menu button and Fetch / Write / Search, the way the desktop-ui Files sample opens folders. A tab's page takes the place of the list and the reading pane; the folder pane stays. The first tab, **Mail**, is the list and the reading pane and cannot be closed. Ctrl+Tab / Ctrl+Shift+Tab switch tabs and Ctrl+W closes one; a tab's right-click menu has Close Tab and Close Other Tabs. The message keys act on the tab's message while it is in front, and archiving, junking, deleting or moving it closes its tab. Open tabs survive a layout or density change. The message tabs open when comms-mail closes come back when it starts again — those whose message is still there, in their order, the one that was showing in front — kept in `mailui.json` (`tabs`, `tabShowing`) as they open, close and change, so a crash keeps them too.
- **Recipients as chips** — each address in To / Cc / Bcc is a chip with a cross that takes it out. A comma, a semicolon or Return ends an address; a comma inside a quoted name (`"Doe, Jane" <jane@example.com>`) is part of the name. Text that is not an address stays in the field as text, where you can see and fix it (and Send still says what is wrong with it); an address already there is not added twice; Backspace in the empty field takes the last chip back to edit; leaving the field keeps what was typed. A draft or a reply opens with its recipients as chips.
- **Address autocomplete** — To / Cc / Bcc complete from an address book built out of the cached messages (everyone in a From, To or Cc). Type into a recipient and a ranked list drops over the window under it — most-corresponded-with first, matched on name or address, leaving out anyone already on the field — while the keyboard stays in the field, so typing goes on; Down/Up choose, Return or Tab (or a click) makes the highlighted one a chip, Escape dismisses. A name with a comma in it is quoted when it goes in. `contacts.suggest` serves it.
- **Attach by dropping** — files dropped anywhere on the Write window, the message text included, are attached (not typed in as their paths); text dropped on a field goes into it.
- **Reply / Reply All** — Reply goes to the sender (or `Reply-To`) only. Reply All adds everyone else on To and keeps the original Cc, leaving out every address you send from.
- **Move to** — the message menu's Move to lists the account's folders as the sidebar nests them. Dragging selected rows onto a folder in the sidebar moves them too.
- **Undo** — Archive, Junk, Delete and Move take the rows out at once and show a bar with **Undo** (also Ctrl+Z) for six seconds; the daemon hears of the change only when that window closes, a second move cuts it short, or the window closes or Mail quits.
- **Signatures** — Settings → Signatures sets one per From address: the addresses on the left, the one picked's signature on the right, saved as it is typed (a moment after the typing stops, and at once when another is picked) — there is no Save button. Write puts it under the message and above any quote, where it can be edited or deleted, and swaps it when you change From; a message sent from Write is never given a second copy.
- **Attachments** — per-row Open / Save As; toolbar Save All (one folder pick, then write all files); single click selects, double click or row Open opens.
- **Snappy open** — a click shows the headers from the list row at once and loads the body in the background ("Loading message…", Retry on failure); recent bodies are prefetched after each sync, so most clicks need no round trip.
- **Colored tags** — Settings → Tags is the same list as the sidebar Tags group, with Add / Edit / Remove (Remove disabled for Unread, Starred, and Attachment). New mail is tagged Unread; parts with a filename get Attachment.

## Keyboard (Thunderbird-like)

Documented in desktop-ui-widgets' readme and doc comments. When the thread list (not a text field) has focus:

| Key | Action |
| --- | --- |
| **n** / **p** | Next / previous message |
| **d** / **#** / **Del** | Delete |
| **t** | Tag menu (toggle any of your tags) |
| **e** / double click / Return | Open in a new tab |
| **Ctrl+Tab** / **Ctrl+Shift+Tab** | Next / previous tab |
| **Ctrl+W** | Close the tab |
| **r** | Reply |
| **Shift+R** / **Ctrl+Shift+R** | Reply All |
| **f** | Forward |
| **a** | Archive |
| **Ctrl+Z** | Undo the last archive / junk / delete / move |
| **c** | Compose |
| **m** | Mark as read |
| **s** | Star / unstar |
| **j** | Junk (move to Junk; Ctrl+Z takes it back) |
| **Ctrl+F** | Search |
| **Ctrl+U** | Message Source |
| **Ctrl+P** | Print |
| **Ctrl+,** | Settings |
| **F10** | The app menu |
| **Ctrl+Q** | Quit |

The terminal UI (comms-mail-tui) has the same keys, and **Alt+X** quits it
too, as every suite TUI (the owner, 2026-11-18). It has none of a
terminal's own keys (no Ctrl+L redraw, Ctrl+Z suspend or Ctrl+C quit). A
terminal without the kitty keyboard protocol cannot send Ctrl+Shift+R,
Ctrl+,, Ctrl+Tab or Ctrl+Enter: there Alt+Shift+R, Alt+,, Alt+Tab and
Alt+Enter do the same (the Menu names Alt+, then). Neither the terminal
nor the web page shows a keys list: the window shows none.

The web page (comms-mail-wui) has the window's keys a browser tab lets a
page take. What a page cannot do, accepted by the owner (2026-11-18):
no Quit (a tab cannot close itself); Ctrl+N, Ctrl+T, Ctrl+W and Ctrl+Tab
stay the browser's (the buttons and the tabs' × do them); Import takes
typed paths on the daemon's machine; Print opens the message as a PDF in
a new tab, printed from there; Save As, attachments and key backups are
downloads, under the browser's own download permissions.

## How to try (dogfood)

```bash
COMMS_MAIL=memory go run ./cmd/comms-maild
GOFRAMEWORK_DESKTOP_UI_SCENE=auto go run ./cmd/comms-mail-gui
```

- **VIP** — open a Kai / Thunderbird Team message → Message → Add sender to VIP (Menu → Notify can restrict alerts to VIP senders; no VIP folder in the tree).
- **Threading** — View → Threaded; look for “Thread: lunch plans (3)”. Message → Mute Thread.
- **OAuth** — File → Add Account, enter a Gmail/Outlook address (hosts fill in), Sign in with Google / Microsoft (a build without comms-mail's clients wants your client id: [oauth.md](oauth.md)). Approve in the browser (or use Device code, Microsoft). Then Get Messages.

## Screenshots

```bash
go run ./cmd/comms-mail-demo -screenshot docs/screenshots
```

Writes `mail-dark.png`, `mail-light.png`, `mail-classic.png`, `mail-compose.png`, `mail-prefs.png`, `mail-cards.png`, `mail-compact.png`, `mail-filters.png`, `mail-empty.png` (first-run dialog), `mail-account.png` (Add Account), `mail-smart.png` (daemon saved-search view; not a tree section), `mail-invite.png` (a meeting invitation's card), and `mail.png`, the README's picture: the window in Aqua with the reading pane on the Security tab. Aqua's engine is only in a build that imports `desktop-ui-themes-all` (mailui does), so a build without it skips `mail.png` (and says so) rather than drawing it in another look. The repository keeps `mail.png` alone.
