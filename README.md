# comms-mail

A desktop mail client for Linux, written in Go. Familiar Thunderbird-shaped
chrome — folder tree, thread list, message preview — over IMAP or POP3 for
receiving and SMTP for sending, with OAuth for Google and Microsoft
accounts and an on-disk cache so the mailbox is there when the network is
not.

First steps for people using it: [guide.md](guide.md).

![comms-mail](docs/screenshots/mail.png)

## Two processes

comms-mail is split the way a mail client should be: a headless daemon
owns the mail, and a UI process draws it.

| Binary | What it does |
| --- | --- |
| **`comms-maild`** | Accounts, folders, messages, tags, filters, identities, smart folders, VIP, categories, the outbox and search. It is the only process that speaks IMAP, POP3, SMTP or OAuth, and the only one that touches the cache on disk. |
| **`comms-mail-gui`** | The window. It calls comms-maild's API over a Unix socket and owns the tray item. It never opens a network connection to a mail server. |
| **`comms-mail-tui`** | The terminal UI: folders, messages, reading (HTML as text), Write, search, accounts, keyboard first with the window's keys, and only those (`Alt` stands in where an older terminal cannot send a key; `Alt+X` or `Ctrl+Q` quits). The same API as the window: both may be open at once, and agree. |
| **`comms-mail-wui`** | The web UI: its own program serving the page on the loopback interface and passing it on to comms-maild's WebSocket. Sign-in is off by default (any account on the machine can open the page; other sites' pages are refused either way); turned on, a launch link (good once, ten minutes) gives a browser a session. The page's policy is strict (its own scripts and styles only); a message's HTML shows in a sandboxed frame that runs nothing and loads nothing from the network, its remote images fetched by comms-maild only when asked. |
| `comms-mail-demo` | The daemon and the window in one process, over a temp socket, against a seeded in-memory store. For trying it out, for screenshots, and for a quick look without an account. A development aid, not part of the release: `make demo` builds it. |

They talk goframework's application protocol (one API, `mailcore.Mail`,
with a generated client) over a Unix socket; comms-mail-wui reaches the
same API through comms-maild's WebSocket on the loopback interface, with
the token only the user may read. The socket is the daemon's only authorisation boundary, so
it is created `0600` inside a `0700` directory, every connection is checked
against the caller's uid (the kernel's record of the peer, through
goframework's `connections.PeerOf`, on Linux, the BSDs, macOS and Windows), and a lock file stops a second
daemon from quietly stealing the path.

That split runs all the way down into the source. The daemon links no GUI
code at all:

| Package | Contains | Links a UI toolkit |
| --- | --- | --- |
| [`mailcore`](mailcore) | `Store` and its backends, accounts and folders, MIME, IMAP, POP3, SMTP, OAuth, the protocol and the socket server | no |
| [`mailui`](mailui) | the three-pane window, the compose / account / preferences / filter dialogs, the tray item | yes |
| [`mailtui`](mailtui) | the terminal UI, on goframework's terminal-ui | terminal-ui |
| [`mailwui`](mailwui) | the web UI's server; the page in mailwui/web (TypeScript, built into mailwui/frontend by web/build.sh) | no |

```console
$ go list -deps ./cmd/comms-maild | grep -c goframework.io/desktop-ui
0
```

## Build and run

Go 1.27 or newer. The cache is SQLite through the pure-Go `modernc.org/sqlite`,
linked by `comms-maild` alone: the window, the terminal UI and the web UI
link no SQLite. No program needs cgo on Linux, Windows or the BSDs
(desktop-ui's X11 and Wayland window systems are in Go); built with cgo,
the window can also use desktop-ui's GPU renderer (EGL and GLES). On macOS
the window needs cgo, for AppKit.

Until goframework.io publishes desktop-ui, comms-mail builds against a
checkout of the goframework.io workspace at `~/go/src/goframework.io`,
through a `go.work` that uses every module of it. `make workspace` writes it
(from `GOFRAMEWORK=<folder>`), and you run it again when the workspace gains
a module. It names this machine's folders, so it stays out of git. Build
with `GOPROXY=off`.

```bash
git clone https://github.com/codemodify/comms-mail
cd comms-mail
make workspace  # go.work, against ~/go/src/goframework.io
make            # bin/comms-maild, bin/comms-mail-gui, bin/comms-mail-tui, bin/comms-mail-wui
make demo       # bin/comms-mail-demo (not part of the release)
```

The window is built with every desktop-ui theme engine
(it imports `desktop-ui-themes-all`) and with desktop-ui's full text
support (`desktop-ui-text-complex`): a character the interface face lacks — Cyrillic, Greek,
CJK, Arabic, Hebrew, the Indic scripts — is borrowed from a font installed
on the machine instead of drawn as a box, right-to-left text is laid out
right to left, lines break where Unicode allows, and emoji are drawn in
colour from the machine's emoji font (Noto Color Emoji on most Linux
desktops). desktop-ui only draws a theme whose engine is imported
(desktop-ui-themes-all's readme), so every build of comms-mail, `go build`
and `go install` included, has them all, and shows whichever theme you
chose for all desktop-ui apps (`~/.config/goframework-desktop-ui/look.json`;
uitoolkit's `~/.config/uitoolkit/look.json` is read while that one is
missing) or its own (Settings › Appearance).

Its icons are desktop-ui's own drawings (the Classic and Sharp sets,
Settings › Appearance), or a set you installed yourself in
`~/.config/goframework-desktop-ui/icons`; comms-mail ships no icon pack
and never writes to that directory. No icon in it is a third party's.

Try it without an account, in one process:

```bash
go run ./cmd/comms-mail-demo
```

Or run it properly, in two terminals:

```bash
# Terminal 1 — the daemon. Empty until you add an account.
go run ./cmd/comms-maild

# Terminal 2 — the window. It offers to add an account on first run.
go run ./cmd/comms-mail-gui

# or in a terminal (over ssh too): the window's keys; Alt+X quits
go run ./cmd/comms-mail-tui

# or in a browser: it prints the page's address, http://127.0.0.1:47785/
go run ./cmd/comms-mail-wui
```

Each front end starts comms-maild when it is not running.

The web UI's sign-in is **off by default**: `comms-mail-wui open` opens
`http://127.0.0.1:47785/` (`link` prints it), and every user account on
this machine can reach the page, and through it your mail. Other sites'
pages are refused either way (the page answers only to its own names and
only its own page reaches comms-maild). Turn sign-in on where the
machine's other accounts are not trusted (a shared machine): `"signIn":
true` in `~/.config/comms-mail/comms-mail-wui.json` (or
`COMMS_MAIL_WUI_SIGNIN=true`, or `comms-mail-wui --sign-in`). The page is
then for the person given its link: comms-mail-wui prints one on a
terminal, good once, for ten minutes, `comms-mail-wui link` prints a new
one and `comms-mail-wui open` opens one (give them `--sign-in` too when
the setting is not in the file); the browser gets a session, which ends
after 12 hours idle or 7 days at most (the page has no Sign out).

Then **Add account** (offered on first run, and in Settings › Accounts): type an address and **Find settings**: comms-mail
finds the servers (the big providers it knows, the provider's autoconfig,
the domain's SRV records, its MX), never one without encryption, and shows
them to confirm or edit; or set the hosts yourself. For Gmail, Microsoft
365 and Outlook, **Sign in with Google / Microsoft** does OAuth in your
browser and stores an encrypted refresh token instead of a password
(the release build carries comms-mail's clients: [docs/oauth.md](docs/oauth.md)).
Accounts live in `~/.config/comms-mail/mail.json`, mode `0600`; the cache is `~/.data/comms-mail`.

To install the binaries:

```bash
make install    # into $GOBIN
# or, without a checkout:
go install github.com/codemodify/comms-mail/cmd/comms-maild@latest
go install github.com/codemodify/comms-mail/cmd/comms-mail-gui@latest
```

`go install …@latest` works again once goframework.io publishes desktop-ui:
until then comms-mail builds only through a local go.work.

### Useful flags and variables

```bash
go run ./cmd/comms-mail-gui -light            # start in the light theme
go run ./cmd/comms-mail-gui -classic          # preview below the thread list
go run ./cmd/comms-mail-gui -headless         # render once to mail.png and exit
go run ./cmd/comms-mail-gui -socket /tmp/x    # a daemon somewhere else

COMMS_MAIL=memory  go run ./cmd/comms-maild   # seeded in-memory store
COMMS_MAIL_SOCK=/tmp/mail.sock                # where the socket lives
COMMS_MAIL_PASS=secret                        # password out of the environment
COMMS_MAIL_NO_NOTIFY=1                        # no daemon-side desktop toast
```

The socket defaults to `$COMMS_MAIL_SOCK`, else
`$XDG_RUNTIME_DIR/comms-maild.sock`, else `/tmp/comms-maild-<uid>.sock`.

## Tests

Run them through `tools/testenv.sh`, not with a bare `go test`. The UI
tests build real widget trees, and on a desktop machine an unguarded run
reaches the display and the session bus you are sitting in front of.
`testenv.sh` takes away `DISPLAY`, `WAYLAND_DISPLAY` and `WAYLAND_SOCKET`,
gives the tests a private D-Bus session bus that can start no services, and
points every XDG directory at a temp dir.

```bash
tools/testenv.sh go test ./...
```

The tests never touch a real mailbox; see [docs/testing.md](docs/testing.md)
for the rules that keep it that way.

## Built on goframework.io desktop-ui

The UI is written with goframework.io's desktop-ui (formerly uitoolkit),
a pure-Go desktop widget toolkit — Wayland and X11, its own layout, text
and theming, no GTK or Qt underneath. comms-mail uses only desktop-ui's
exported API:

```console
$ go list -deps ./... | grep goframework.io/desktop-ui | grep internal
$
```

## Documentation

- [docs/mail.md](docs/mail.md) — the long version: protocol, TLS modes,
  OAuth, sync, the outbox, threading, filters, keyboard map, the UI feature
  list.
- [docs/tray.md](docs/tray.md) — the status item and new-mail toasts.
- [docs/testing.md](docs/testing.md) — how to run the tests, and the mail
  safety rules.
- [docs/security/security-primer.md](docs/security/security-primer.md) — how
  mail is secured (TLS, PGP, S/MIME, OAuth, SPF/DKIM/DMARC), where comms-mail
  stands, and the open security decisions. Also as
  [PDF](docs/security/security-primer.pdf) and
  [HTML](docs/security/security-primer.html).

## Status

Linux is the target. IMAP with IDLE, QRESYNC and CONDSTORE, POP3, SMTP
with STARTTLS or implicit TLS, OAuth for Google and Microsoft, the offline
outbox, threading, tags, filters, smart folders and full-text search all
work. HTML mail is shown formatted (desktop-ui-richtext's HTML subset: no
scripts, no external CSS, remote images only when asked); Open HTML shows a
message as it was sent, in the browser. desktop-ui draws on Windows (win32)
and macOS (AppKit) too, but comms-mail has not been tried there yet. Write
is plain text, with attachments. See [docs/mail.md](docs/mail.md) for the
honest per-feature state.

## Licence

[The Free License](LICENSE). You are free to use this. No restrictions.
