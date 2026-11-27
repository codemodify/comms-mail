# Handover: comms-mail (as of 2026-11-20: the w11 smoke in the gate; destructive questions default to No; owntheme and the adoption round; see the last sections at the end)

For whoever picks this up next, a Claude session or a person: what this
is, the rules the owner set, how to build and check it, where it stands,
and what comes next. Read this first, then [README.md](README.md),
[docs/mail.md](docs/mail.md) (the long, per-feature version),
[docs/testing.md](docs/testing.md) (the mail safety rules) and this
app's rows in goframework's ledger (app-requests.md). The suite's rules are in
`~/go/src/github.com/codemodify/CLAUDE.md` and its status in
`suite-handover.md` beside it.

> **Since 2026-11-09 goframework-gaps.md is retired** (its last version is at
> bb1c695; a "goframework-gaps.md #N" in the code or the docs means that file).
> What comms-mail needs from the framework, and what it still has to adopt,
> is in the framework's one ledger, `/home/user/go/src/goframework.io/app-requests.md`.
> New needs go by message to the framework session, with a row added
> there (../CLAUDE.md, "The loop"). Read every "log a gap in
> goframework-gaps.md" below that way.

## 2026-11-27: webui, socket folders

- The owner, 2026-11-27: the WUI's open and link are goframework's app-plugin/client/ensure/webui (R408), its own serve.go and open-page code gone; checked on desk offline: with nothing running, link printed the address, open started the server and the page answered; the daemon's Unix socket is in disk.SocketFolder(runtime, len(name)) (R411), the same rule for the daemon, its is-it-running check and the UIs, so a deep %TEMP% or $TMPDIR no longer breaks bind.

## 2026-11-26: comms-mail-gui, the release's platforms, Run

- The owner, 2026-11-26: the main window is comms-mail-gui (cmd/comms-mail-gui; the desktop entry's command name and the app IDs stay comms-mail); the release's platforms (linux/amd64, linux/arm64, windows/amd64, windows/arm64, freebsd/amd64, darwin/amd64 and darwin/arm64 as an unsigned preview) in appkatalog-app.json with each command's path per system (.exe and zip on Windows); `./build-all.sh` builds every release program into dist/<os>-<arch>/bin (footprint-apps.json's list); the ui roles (gui, tui, wui) in appkatalog-app.json; the WUI's `open` starts its server when nothing answers (serve.go, the suite's one shape: app-plugin/client/ensure at the page's address, this program, under a lock in the runtime folder, 10 s), then opens the signed link (test: TestOpenStartsTheServerFirst).

## 2026-11-26: the suite's one layout

- The suite's one layout (the owner, 2026-11-26), mailcore.MigrateLayout at comms-maild's start: the logs from D/logs/ to D/comms-maild.log (.log.1, .out beside it); keys.json and oauth-tokens.json from ~/.config to D/secrets/; the plain store's (and the not-chosen-yet) passwords out of mail.json into D/secrets/passwords.json, 0600 (SaveConfig writes them there, LoadConfig reads them back; mail.json keeps the store choice and the accounts, by which each password is named); the socket in R(comms-mail), not the top of $XDG_RUNTIME_DIR; secretvault's socket by secretvault's documented rule on UserPlaces("secretvault").Runtime (no copy of its code). Wording: "a plain file" for mail.json; the WUI bundle rebuilt (that string only). Tests: mailcore TestTheOldLayoutMovesOnce, TestTheLayoutNeverWritesOver, TestTheSocketsAreInTheirAppsRuntimeFolders.

## What it is

A desktop mail client for Linux in Go, Thunderbird-shaped: folder tree,
thread list, message preview. IMAP (IDLE, QRESYNC, CONDSTORE) or POP3 in,
SMTP out, OAuth for Google and Microsoft, an on-disk cache, an offline
outbox, threading, tags, filters, smart folders, full-text search,
calendar invitations, PGP and S/MIME, sender checks and a Security tab.
A daemon owns the mail; three front ends show it, all on one API
(`mailcore.Mail`, goframework's application protocol: app-spec's
clienthost in the daemon, app-plugin's client and generated stubs in the
front ends, since 474161c; until then the app's own NDJSON JSON-RPC):

- `comms-maild`, the daemon: the only process that speaks IMAP, POP3,
  SMTP or OAuth and touches the cache. It links no UI code. Its Unix
  socket (0600 in a 0700 folder, a lock file, each connection's peer
  checked to be the user through clienthost's Admit and
  `connections.PeerOf`) for the user's programs; a WebSocket on the
  loopback interface (`ws://127.0.0.1:47784/clients`, the default socket
  only) for comms-mail-wui, wanting the token in comms-maild.token.
- `comms-mail`, the window and the tray item. It never connects to a mail
  server.
- `comms-mail-tui`, the terminal UI (mailtui, on terminal-ui).
- `comms-mail-wui`, the web UI's server (mailwui) and its page
  (mailwui/web, TypeScript).
- `comms-mail-demo`: the daemon and the window in one process, over a
  temp socket, against a seeded in-memory store. Not part of the release
  (the owner's D7, 2026-11-13): `make build` and `make install` leave it
  out, `make demo` builds it.

The UI was ported from uitoolkit to goframework.io's desktop-ui on
2026-10-23 (fe30fcf). The mail code was not ported: it is still the
app's own, on the standard library and a few third-party modules (see
"Framework modules" below).

## Where the code is

| Path | What |
| --- | --- |
| `cmd/comms-maild`, `cmd/comms-mail-gui`, `cmd/comms-mail-tui`, `cmd/comms-mail-wui`, `cmd/comms-mail-demo` | the binaries (`comms-maild install` / `uninstall`: the user service through goframework's system-service-all/manage, cmd/comms-maild/install.go; `comms-mail-wui link` / `open` give the page's link) |
| `mailcore/api.go`, `mail_stub.go`, `server.go`, `listen.go`, `client.go`, `pending.go`, `prepare.go`, `accountedit.go` | the API (`Mail`, its inputs, its events), the generated Go stub and method table (`go generate ./mailcore`, which also writes mailwui/web/src/mailapi.ts), the daemon's side of it, its listener (socket, WebSocket, Admit), the front ends' client, the undo window held by the daemon, replies and forwards started alike for every front end, account forms kept alike |
| `mailtui/` | the terminal UI: index, reader, Write, accounts, help, the starting screen |
| `mailwui/` | the web UI's server (`server.go`: Launch, Hosts, Origins, the proxy, /mail/html and /mail/part), the page's sources in `web/` (index.html, app.css, src/main.ts, src/mailapi.ts generated; `web/build.sh`, tsc and esbuild, into `frontend/`, which is embedded) |
| `internal/mailtest` | an IMAP and an SMTP server on 127.0.0.1 for tests |
| `e2e/` | the programs built and run with goframework's apptest against internal/mailtest |
| `mailcore/` | everything without a UI: `Store` and its backends (`memory.go`, `sqlstore.go` on SQLite with FTS5), accounts and config (`config.go`), MIME (`mime.go`, `mimeraw.go`), IMAP (`imap.go`, `imapc.go`, `utf7.go`), POP3, SMTP (`smtp.go`, net/smtp), OAuth (`oauth.go`), the protocol and socket server (`proto.go`, `server.go`, `sock.go`, `daemon.go`), filters, search, threading, tags, iCalendar (`ical.go`), HTML to text and Markdown, sender and domain checks (`sender.go`, `domaincheck.go`), keys and secrets (`keyring_*.go`, `vault.go`, `secretvault.go`, `pgp*.go`, `smime*.go`), imports from Thunderbird, KMail, Apple Mail and other clients (`import_*.go`) |
| `mailui/` | the three-pane window, the Write, account, settings and filter dialogs, the Security tab, the tray (`tray.go`), printing through the browser (`print.go`) |
| `internal/cms` | the app's own CMS (S/MIME), standard library only |
| `internal/svtest` | a fake secretvault for tests |
| `tools/testenv.sh` | runs a command with no display, a private D-Bus bus that starts no services, and temp XDG folders |
| `docs/` | `mail.md`, `tray.md`, `testing.md`, `security/` (the security primer, also as PDF and HTML), `screenshots/mail.png` |
| `BACKLOG.md` | the polish list, by area, including what the 2026-10-23 end-to-end run found |
| `Makefile` | `build` (bin/ and the icon packs into share/), `install`, `test`, `vet`, `clean`, and `workspace` (writes go.work, see below) |

`comms-mail` at the root is an old binary from 2026-09-29 (gitignored).
Don't run it.

## The owner's rules (follow them)

1. **No Claude attribution in git, ever.** No `Co-Authored-By: Claude…`
   trailer, no "Generated with Claude Code" line, no footer, in commits,
   PRs or tags. Commits are the owner's alone. This is in
   `~/.claude/CLAUDE.md` and overrides any tool default that asks for
   attribution. All 179 commits so far are the owner's, with none.
2. **Commit or push only when asked.** Work on `dev`. Commit messages are
   prose: `area: what changed`, then why.
3. **The local goframework, through go.work, with `GOPROXY=off`.**
   Develop against `~/go/src/goframework.io`, never a published copy, so
   a missing module fails loudly instead of being fetched. Never fetch an
   unpublished goframework version into ~/go/pkg/mod.
4. **Use the framework for everything it offers.** Don't hand-roll or
   pull in a third-party library for something a goframework module does
   or should do. Where it falls short, keep the smallest workaround and
   file a gap.
5. **Gaps go in goframework's ledger** (app-requests.md, a row, and a
   message to the framework session): what we need and why, what the
   framework does today (file:line), the workaround kept (file:line), a
   suggested API. A row moves to Closed only once the fix holds in our
   own use, with a line on how that was checked. (The
   "uitoolkit-gaps.md #N" and "goframework-gaps.md #N" cited in code and
   BACKLOG.md are the older files, in git history.)
6. **Mail safety** (docs/testing.md): no test may delete, move, junk,
   archive, expunge or send real mail, or touch a live account. Tests use
   `StartDemo` / `MemoryStore` and `IsolateTestEnv`.
7. **Host safety** (the suite's rule): run Go only as
   `env -i HOME=$HOME PATH=$PATH GOPROXY=off DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent go ...`.
   Launch a UI only when the owner asks. Display, bus and OS tests belong
   in the framework's VMs (`~/go/src/goframework.io/tools/vm.py`). Never
   print host names, IPs other than 127.0.0.1, tokens or personal emails.
8. Before editing, check `git status`: a large uncommitted tree is
   another session's work in flight.

## Wiring: go.work only (since bb1c695, 2026-11-09)

go.mod names no goframework module: no replace block, no require lines.
`make workspace` (tools/app-workspace.py) writes a go.work that uses the
app and every workspace module. It is gitignored, and you rerun it
whenever the framework gains a module. Until 2026-11-09 go.mod had a
replace block written by `make replace` (244 modules). It went stale as
the workspace grew to 341, and `GOPROXY=off` builds stopped with "updates
to go.mod needed". Don't put goframework require lines back: a require
at tidy's `v0.0.0-00010101000000-000000000000` matches none of go.work's
versioned replacements, and the build fails with "module lookup disabled".
Don't run `go mod tidy` either: it ignores go.work.

## Building, testing, running

Every command here was run on 2026-11-09 against workspace 6227181,
from this folder, with `E` as the safe prefix:

```sh
E="env -i HOME=$HOME PATH=$PATH GOPROXY=off DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent"
$E go build ./...                                  # passes (about 5 s warm)
for os in linux windows darwin freebsd; do $E GOOS=$os go vet ./...; done   # clean on all four
$E go test -count=1 ./mailcore ./internal/...      # passes (mailcore ~25 s)
$E go test -race -count=1 ./mailcore ./internal/...  # internal/cms passes; mailcore FAILS, see below
$E go test -count=1 -run '^$' ./mailui ./cmd/...   # mailui's tests compile (none run)
$E go list -deps ./cmd/comms-maild | grep -c goframework.io/desktop-ui   # 0: the daemon links no GUI
$E go list -f '{{join .Imports "\n"}}' ./... | grep -c 'goframework.io/.*internal'   # 0
```

- mailcore's tests use fakes on 127.0.0.1 only (IMAP, POP3, SMTP, a UDP
  DNS resolver, an httptest OAuth server), `IsolateTestEnv` in TestMain
  (which also sets `COMMS_MAIL_DNS=127.0.0.1:1`, so the real resolver is
  never used), and, for the keyring, a bus in the test's own process
  (system-dbus's dbustest; no dbus-daemon since 2026-11-11).
  internal/cms runs `openssl` locally. Run them with a short TMPDIR
  (`TMPDIR=$(mktemp -d /tmp/cm.XXXX)`): a Unix socket's path is at most
  107 bytes, and a deep TMPDIR fails every socket test with "bind:
  invalid argument".
- **The race is gone (2026-11-11):** the keyring and its fake are on
  system-dbus, every object exported up front; `go test -race ./...`
  passes whole.
- **mailui's tests were not run this session.** They build real widget
  trees headlessly against `StartDemo` and touch the tray's D-Bus path.
  The README and docs/testing.md say to run them as
  `tools/testenv.sh go test ./...`; the suite's rule puts bus tests in the
  VMs. Read them first, then run them in a VM or under the `env -i` form.
- The docs' check `go list -deps ./... | grep desktop-ui | grep internal`
  ("expect no output") now prints two of desktop-ui's own internal
  packages (`internal/urilist`, `platform/internal/hooks`), reached
  through its public `platform` and `widget`. That is not a violation;
  the `.Imports` check above is the right one. Update docs/testing.md and
  README.md when convenient.
- The Makefile's `test` target is a bare `go test ./...`, which
  docs/testing.md calls unsafe on a desktop. `make build` writes bin/ and
  share/ (not run today; `make -n build` shows it builds the three
  binaries, then copies desktop-ui-icons' packs, which resolve to the
  workspace folder).

Running, only when the owner asks (not done this session):

```sh
COMMS_MAIL=memory bin/comms-maild &   # seeded in-memory store, Unix socket only
bin/comms-mail-gui                      # the window
bin/comms-mail-demo                   # (make demo) both in one process, no account needed
```

The socket is `$COMMS_MAIL_SOCK`, else `$XDG_RUNTIME_DIR/comms-maild.sock`.
A real account lives in `~/.config/comms-mail/mail.json` (0600), the
cache in `~/.data/comms-mail`: never point a test or a scratch run at
them. Use temp XDG folders, as `IsolateTestEnv` does.

## Where it stands (2026-11-10; see the 2026-11-11 rounds at the end)

- **Uncommitted (2026-11-10), for the coordinator to commit: R43, the
  socket's peer check on goframework's `connections.PeerOf`.** The Linux
  `peerAllowed` (SO_PEERCRED through syscall, socklock.go) and the
  let-everyone-in one of every other system (socklock_other.go) are gone;
  one `peerAllowed` in `mailcore/peer.go` compares `PeerOf`'s UID with
  xtend-user's `Current().EffectiveID` (root's "0" still let in, a pipe
  still unchecked). **New on macOS, the BSDs and Windows: the check is
  enforced** (before, anyone who reached the socket got in); a system
  PeerOf cannot read refuses every connection. Test:
  `TestPeerAllowedOnASocketPairOfOurOwn` (both ends of a socket pair in
  this process pass). Checked: build; vet on linux, windows, darwin,
  freebsd, openbsd, netbsd; `go test -race ./mailcore` passes but for
  `TestKeyringSecretService` (the fake's race, below, unchanged), with
  TMPDIR and XDG under a temp folder. mailcore now imports two
  goframework modules (networking-connections, xtend-user), through
  go.work; go.mod still names none. The ledger row (R43) moves to Closed
  once committed.
- `dev`: 7f8bd5d (2026-11-09, goframework-gaps.md retired), not pushed. Untracked, ignored: go.work, go.work.sum, .vscode/, the
  old root binary.
- Builds and vets on four systems against workspace 6227181 (through
  go.work). mailcore and internal/cms tests pass; mailcore fails under
  `-race` (the test fake, above).
- **Gaps:** Open: none. Fixed: #1 (the porting guide's old variable
  names, 2c0be7b), #2 (a selected browser tab unreadable in the light
  pack, desktop-ui 5cb5da4 and others), #3 (the e2e rig's KWin screenshot
  options, d87921d). All three were checked at **065d26a (2026-10-23)**;
  the workspace is now 638 commits further, at 6227181. The file has not
  been re-checked against it.
- Two "Not gaps" entries in goframework-gaps.md are now out of date:
  the go.mod-replace route (reworded in bb1c695), and "No
  printing": goframework has **desktop-ui-print** (print portal on Linux,
  else CUPS), so printing through the browser (mailui/print.go) can go.
- The framework's notes on us: networking.md's "networking-smtp" section
  (it names comms-mail's own SMTP code and offers codecs-text-email
  reading "if comms-mail asks"), todo.md's "the owner's ports" (nothing
  open for comms-mail), desktop-ui-porting.md (our variables).
- Open product work is in BACKLOG.md: a move waiting for Undo is missing from its
  destination, no HTML engine (HTML is drawn as rich text, no CSS
  backgrounds or SVG), no spell check or HTML compose, IDLE only for
  Inbox, Sent and the folder showing, every message held in memory.

## Framework modules

**Used** (window side only): desktop-ui (style, widget, platform, layout,
a11y, diag, appicon), desktop-ui-widgets, desktop-ui-richtext,
desktop-ui-platform-all, desktop-ui-themes-all, desktop-ui-text-complex,
graphics-paint2d, desktop-ui-print (Print, since 2026-11-11), system-dbus
(the tray test). The daemon, `mailcore`, uses networking-connections
(`PeerOf`, the socket's peer check, since 2026-11-10), xtend-user, and
since 2026-11-11 networking-smtp (sending), codecs-text-email (writing
messages) and system-dbus (the Secret Service keyring); godbus is gone
from go.mod. Since the third-party round (2026-11-11, below): data-sql
(mail.db, the importers' SQLite reads), networking-dns (the sender-domain
check), cryptography-kdf-argon2 (the vault's key), codecs-text-charsets
(8-bit charsets; since R80 the multibyte ones and UTF-16 too, through its
package all); the window codecs-image-webp. Since R73 (2026-11-11)
messages are read by codecs-text-email/reader (mime.go, images.go,
originalhtml.go). Since R83 (2026-11-12) HTML is read by codecs-text-html
(htmltext.go's tokenizer; content.go's and markdown.go's tree, package
dom); golang.org/x/net is gone from go.mod. Since 2026-11-14 (525a79a,
9cd7a3a) OAuth is auth-oauth2's, the sign-in's browser system-open's, and
Find settings asks networking-dns for SRV and MX records.

**Could use, and doesn't yet** (each one replaces own code or a
third-party module; check its readme before adopting, and file a gap
where it falls short):

| Module | Would replace | Notes |
| --- | --- | --- |
| codecs-text-icalendar | mailcore/ical.go (1,027 lines) | invitations, recurrence through xtend-time |
| codecs-text-markdown | mailcore/markdown_render.go (Markdown to the rich-text subset) | markdown.go goes the other way (HTML to Markdown): no module for that |
| codecs-text-unicode | NFC for addresses and search | |
| ~~auth-oauth2~~ | adopted 2026-11-14 (525a79a): oauth.go on Config, Loopback, Device, Source | auth-oidc not needed (no ID token used) |
| data-search | search.go and the FTS5 table | from:, in:, has:, before: operators |
| graphics-svg | BACKLOG's "SVG not drawn" in messages | |
| config-json, vfs-statefile | config.go's own JSON load and save, UI prefs | |
| app / app-as-service, cliflags, system-service-all/manage | cmd/*'s signal handling, `flag`, `comms-maild install` (manage since 2026-11-13) | |
| logging-*, xtend-errors | logfile.go | |

**Not in goframework at all**: an IMAP client, a POP3 client, an HTML
engine for mail; CMS (internal/cms, the app's own, standard library only,
until a second suite app needs it: R85's decision). OpenPGP and PKCS #12
are the framework's since R85 (cryptography-openpgp, cryptography-pkcs12;
see "R85 adopted" below); the PGP/MIME and S/MIME wrappings and key
discovery (Autocrypt) stay here.

## Checking for framework changes

When the owner asks "check for framework changes":

1. `git log 065d26a..` in ~/go/src/goframework.io (its notes), and
   `git log --since=2026-10-23` in each module folder (each is its own
   repo). Grep the notes (todo.md, networking.md, desktop-ui.md) for
   "comms-mail".
2. Rerun app-workspace.py, then build, vet on four systems and test
   against the new workspace.
3. Report what is ready to adopt. Adopt it when asked, then move the
   ledger row to Closed with how it was checked.

## Next steps, in order (ask the owner before each)

**Since 2026-11-12 night the list at the end of "the three front ends
round" comes first;** the old list below is history.

1. ~~Wiring~~: done in bb1c695.
2. **Re-check goframework-gaps.md against 6227181** and move "No printing"
   and the go.mod-replace bullet out of "Not gaps".
3. **Fix the `-race` failure** in TestKeyringSecretService; then run
   mailui's tests (in a VM, or under the safe prefix after reading them)
   and make `make test` call tools/testenv.sh.
4. **Move the mail code onto the framework,** smallest risk first, each
   step with tests and a gap for whatever falls short: networking-smtp
   and codecs-text-email for sending; system-dbus for the keyring;
   codecs-text-icalendar; auth-oauth2; data-sql and data-search;
   networking-dns; desktop-ui-print; the smaller ones in the table.
5. **File the missing-module gaps** (#4 onward): IMAP client, POP3
   client, reading messages in codecs-text-email, multibyte charsets, an
   HTML view, IDNA. (Multibyte charsets, the HTML parser, IDNA, OpenPGP/
   CMS/PKCS #12 and data-sql's Unix-socket MySQL filed 2026-11-11 as
   R80-R85.)
6. **BACKLOG.md's items,** the owner's pick: a real attachment list in
   Write, the Undo move, toasts for status lines, icons still missing.
7. At the end of the session: update this file and comms-mail's row in
   `../suite-handover.md` (it already says "handover: yes").

## goframework round, 2026-11-11 (R65, R66, R68)
- 2824905: mailui imports desktop-ui/fonts/jetbrainsmono for the raw source, since JetBrains Mono is opt-in by import (R66). The card list's title, subject, date and snippet are lifted to 4.5:1 on the field and on a selected card (R68).

## goframework round, 2026-11-11 (R20, R33, R34; 92752dc)
- **R20, adopted.** Sending is networking-smtp's (mailcore/smtp.go): TLS by
  the account's mode, STARTTLS required, credentials in cleartext only to
  loopback, PLAIN else LOGIN, XOAUTH2 with the token got at sign-in, CRLF
  and dot-stuffing by the client; comms-mail's own words kept for a
  stripped STARTTLS and for cleartext credentials. **Behaviour change:**
  a server that refuses some recipients now gets the message for the
  others (pipelined, as the module does): `SendSMTP` returns a
  `*PartlySentError`, never retried; the message goes to Sent and the user
  is told who did not get it. Before, one refused RCPT sent nothing.
  Writing is codecs-text-email's (mime.go, `BuildRFC822Strict`): 7-bit
  bodies (quoted-printable or base64), RFC 2047 Q or B headers, RFC 2231
  file names. Kept of our own: drafts whose
  addresses are as typed (`BuildRFC822Draft`, app-only); that writer is
  7-bit now too. Reading stays on the standard library (ledger R73). The
  keyring is system-dbus (keyring_linux.go), its test on dbustest. Print
  is desktop-ui-print (mailui/print.go): subject, headers, text, laid out
  for the paper the dialog chose (R74, below); inline images are
  not printed (the browser page printed them). **Printing itself was not
  run:** it needs a display and a print service (a VM: tools/print-e2e.sh
  in goframework). Unit-tested: the layout, the pagination, and the job's
  PDF read back on A4 and Letter (print_test.go). New tests:
  smtp_test.go (partial delivery, AUTH PLAIN, XOAUTH2, 7-bit through a
  server without 8BITMIME, drafts).
- **R33:** the tray tests use `platform.EnvTray`. The docs keep the spelled
  names in shell commands; sample.go's GOFRAMEWORK_DESKTOP_UI_SCENE is
  sample text and has no constant.
- **R34:** workarounds tagged: `// R72` (mime.go, rfc822legacy.go), `// R73`
  (mime.go's reading), `// R74` (print.go), `// R28` (desktop.go,
  themes-all). R72 and R74 adopted since (below): their tags are gone.
- **R74 adopted (2026-11-11):** mailui/print.go's job paginates for the
  page setup the dialog chose (desktop-ui-print's `Job.Paginate`): the
  message is laid out again for that paper, turned, with its margins, the
  dialog told the A4 count as an estimate; the shrinking of an A4 column
  is gone. Checked: print_test.go (A4, Letter and A4 turned each written
  as as many pages as laid out for it, every page's text read back; A4
  turned has more pages than A4); printing itself not run (a VM).
- **R72 adopted (2026-11-11):** a message with a calendar object is
  written by codecs-text-email (`Message.Alternatives`: text/plain, then
  `text/calendar; charset=utf-8; method=...`), in BuildRFC822Strict.
  legacyRFC822 stays for drafts whose addresses are as typed (app-only),
  calendar or not. Checked: TestBuildRFC822WithCalendar (alternative at
  the top, mixed with an attachment, FindInvite reads it back, the
  method's CRLF refused, not the old writer's boundaries),
  TestBuiltMessagesAreSevenBit (through a server without 8BITMIME),
  `go test -race ./...`, vet on linux, windows, darwin, freebsd. The uitoolkit-gaps.md references are history, not
  workarounds.
- Third-party modules still linked, and what should replace them (done or
  filed since: see "Third-party round" below):
  golang.org/x/net/html (content.go, htmltext.go, markdown.go: no
  framework HTML parser yet), golang.org/x/net/dns/dnsmessage
  (domaincheck.go → networking-dns), golang.org/x/net/idna (sender.go: done,
  codecs-text-unicode/idna, R84), golang.org/x/text
  (mime.go's charsets → codecs-text-charsets, R73), golang.org/x/crypto
  argon2 (vault.go → cryptography-kdf-argon2), golang.org/x/image/webp
  (htmlview.go → codecs-image-webp), modernc.org/sqlite (sqlstore.go →
  data-sql, the driver kept), github.com/go-sql-driver/mysql
  (import_kmail_filters.go, Akonadi's database → data-sql if it has a
  MySQL driver, else a gap), ProtonMail go-crypto (OpenPGP) and go-pkcs12
  (S/MIME): no framework module (networking.md says they are a mail
  client's). go-text/typesetting comes in through desktop-ui-text-complex.

## Third-party round, 2026-11-11 (ce8fe26..f9bc327; ledger R80-R85)
The suite's rule: no third-party module for what a goframework module
does. Each switch kept the formats on disk and was checked against what
the old code made (mailcore/testdata/compat, written by 8261dd3 before
any switch; the generator was a one-off test, not kept, since it needed
the old modules).
- **ce8fe26 vault.go → cryptography-kdf-argon2.** Keys byte for byte as
  x/crypto's IDKey: 40 vectors over ten costs (TestVaultKeysAsXCryptoDerivedThem);
  two old vaults (real cost and the tests') unlock, write, unlock again.
  Memory under 8 KiB a lane (x/crypto took it, RFC 9106 does not; never
  written by comms-mail) is refused as unreadable.
- **1ae343d domaincheck.go → networking-dns's client** (udp://, the
  caller's context, RD+AD+DO, EDNS 4096; TCP on truncation, tested).
  Answers that are not to the query are now ignored, not fatal.
- **28337ca htmlview.go → codecs-image-webp** (pixels as x/image's on a
  lossy and a lossless image).
- **b04052b mime.go's 8-bit charsets → codecs-text-charsets.** Same
  output as x/text outside 0x80-0x9F (29 labels compared in the test);
  inside it WHATWG's reading (ISO-8859-1 and ASCII aliases as
  windows-1252, C1 controls not U+FFFD): a deliberate change, as
  Thunderbird reads. Multibyte charsets and UTF-16 stay on x/text (`R80`).
- **f9bc327 mail.db → data-sql** (WAL, NORMAL, busy 5 s, one writer, one
  reader; migrations 0001/0002 embedded, old caches baselined from their
  tables; user_version > 2 refused as before), and the importers'
  read-only SQLite opens. data-sql is an API over database/sql with no
  driver or engine (data.md): modernc.org/sqlite stays, behind it. A
  file the new code touched gains only `schema_migrations`; the old
  comms-maild still opens it (its CREATE ... IF NOT EXISTS and
  user_version 2: read, not run). Akonadi's MySQL keeps
  go-sql-driver/mysql directly (`R82`: data-sql's mysql:// is TCP only).
  **Cost: R81**, a framework bug: data-sql's KindOf uses reflect's
  MethodByName with a non-constant name, so the linker keeps every
  exported method: comms-maild +1.89 MB, the window +4.05 MB from this
  commit alone. Drop nothing when R81 is fixed; just measure again.
- go.mod's direct requirements, before: ProtonMail/go-crypto,
  go-sql-driver/mysql, x/crypto, x/image, x/net, x/text, modernc sqlite,
  go-pkcs12. After: the same less x/crypto and x/image, now indirect
  (go-crypto and go-pkcs12 link x/crypto; desktop-ui-text-complex's
  go-text/typesetting links x/image). Linked modules unchanged per
  binary; x/net/dns/dnsmessage, x/image/webp and x/crypto/argon2's
  direct use gone (go-crypto's s2k still links argon2).
- Sizes, stripped, linux/amd64, CGO_ENABLED=0, -trimpath: comms-maild
  18.73 → 20.79 MB, comms-mail 41.49 → 45.72, comms-mail-demo 41.48 →
  45.72; data-sql (R81) is +1.89 / +4.05 of it, networking-dns +0.10,
  argon2 +0.05, charsets +0.02 (daemon, each change alone).
- Checked: vet on linux, windows, darwin, freebsd; `go test -race ./...`
  whole (mailui's included, under the safe prefix with a short TMPDIR);
  goframework's footprint.py --check passes (no framework change).
- Left: R80 (multibyte charsets), R81 (data-sql's size), R82 (MySQL over
  a socket), R83 (HTML parser), R84 (IDNA, done since) are framework work; R85
  (OpenPGP, CMS, PKCS #12) waits for the owner. Each tagged in code where
  a workaround stays (`R80` mime.go, `R81` sqlstore.go, `R82`
  import_kmail_filters.go).

## R81 and R82 fixed, 2026-11-11 (framework data-sql d4de26a, ad7e8e0)
- **R81** (data-sql d4de26a): KindOf no longer looks methods up by a name
  given at run time. Measured with this tree's code, the workspace of
  the day, stripped, linux/amd64, CGO_ENABLED=0, -trimpath: comms-maild
  20.79 -> 19.12 MB, comms-mail 45.72 -> 41.78. Before data-sql at all
  (f9bc327^, same workspace): 18.90 and 41.68, so data-sql now costs
  +0.22 and +0.10 MB (its code, resilience and the migrations), not
  +1.89 and +4.05. The R81 tag in sqlstore.go is gone.
- **R82** (data-sql ad7e8e0): mysql://user@localhost/name?socket=/path.
  openAkonadiMySQL now opens Akonadi's MySQL through data-sql
  (go-sql-driver/mysql stays the driver, imported blank), one connection,
  `SET SESSION TRANSACTION READ ONLY` as data-sql's Setup on each
  connection (before: run once, its error ignored; now a server refusing
  it fails the open: MySQL 5.6.5+ and MariaDB 10.0+ take it). sqlReader
  is gone: both importers' databases are *datasql.DB.
  TestAkonadiMySQLThroughItsSocket: a listener on a Unix socket in a
  temporary folder sees the driver connect. No real Akonadi server run.
- Checked: vet on linux, windows, darwin, freebsd; `go test -race ./...`
  whole (TMPDIR short: Unix socket paths); goframework's footprint.py
  --check passes.

## R80 and R73 adopted, 2026-11-11 (codecs-text-charsets 759ac3a, codecs-text-email 932fe7f)
- **R80:** mime.go's charsetReader reads every charset through
  codecs-text-charsets: the 8-bit pages as before, and the multibyte ones
  (ISO-2022-JP, Shift_JIS, EUC-JP, GBK/GB2312, GB18030, Big5, EUC-KR) and
  UTF-16 through `codecs-text-charsets/all`, as WHATWG's encoding standard
  reads them. x/text's ianaindex and htmlindex are gone; golang.org/x/text
  is now an indirect requirement in go.mod, there only because
  x/net/idna (sender.go, R84) imports it (`go mod why -m`). charset_test.go
  pins the 8-bit pages to what x/text read (0xA0 to 0xFF of 28 labels,
  recorded before x/text left) and checks the multibyte ones, RFC 2047 in
  ISO-2022-JP included.
- **R73:** ParseRFC822, PartFromRaw's sectionBytes, InlineImages and
  OriginalHTML walk codecs-text-email/reader's tree (reader.Parse, within
  its DefaultLimits: 32 levels, 1,000 parts, 256 KiB a header) instead of
  net/mail, mime/multipart and the app's own transfer decoding
  (decodeTransfer and decodeBase64 are gone); part IDs are the reader's
  sections, the same RFC 3501 numbers. decodeRFC2047 is reader.DecodeHeader.
- Behaviour kept: a temporary differential test (not committed) ran the
  old and the new ParseRFC822, PartFromRaw of every part, InlineImages and
  OriginalHTML over 18 messages (comms-mail's own BuildRFC822Strict output
  with attachments and an invitation; alternative, related, mixed with a
  message/rfc822, signed, encrypted, LF-only with KOI8-R and Shift_JIS
  parts, a multipart without a boundary, HTML alone, QP in Latin-1) and
  3,000 mutations of them: the 18 identical; where the old code read a
  mutation, 999 of 1,822 identical, the rest the reader's leniency
  (base64 with stray characters decoded past them, parts after a broken
  part header or boundary still read, a last part without its closing line
  without its last line end); 853 mutations net/mail refused now read (a
  header line that is no field is skipped). Text without a header field
  and without an empty first line is still refused (errNoHeader), as
  net/mail refused it. Changed on purpose: an encoded-word in a charset
  nobody reads gives its bytes (as before) and RFC 2231 file names in
  charsets other than UTF-8 are now decoded (mime.ParseMediaType dropped
  them); maxPartBytes (64 MiB) now cuts a part after its transfer
  decoding, not before.
- Sizes, stripped, linux/amd64, CGO_ENABLED=0, -trimpath, the same
  workspace: comms-maild 19,120,288 -> 18,391,200 bytes (-0.73 MB),
  comms-mail 41,779,360 -> 41,054,368 (-0.72 MB): x/text's encoding
  indexes (every charset it has) left; the CJK tables are 73 KB.
- Checked: vet on linux, windows, darwin, freebsd; `go test -race ./...`
  whole (mailui's included, under the safe prefix with a short TMPDIR).
- Left: R83 (HTML parser), R85.
- **R84 (2026-11-11):** sender.go's displayDomain (the sender checks' and
  content.go's link checks' domain as a person reads it) on goframework's
  codecs-text-unicode/idna (8cbab88, UTS #46's Lookup) in place of
  x/net/idna. x/net's ToUnicode only decoded Punycode; Lookup also
  checks the labels, so a domain it refuses (not Punycode, letters IDNA
  does not allow, a broken bidi rule) is shown as it came, xn-- and all.
  golang.org/x/text left go.mod (nothing imports it now; it stays in the
  module graph through x/net's go.mod). x/net stays for html (R83).
  Size (stripped, linux/amd64): comms-maild 18.44 -> 18.68 MB, comms-mail
  41.35 -> 41.55: the module's NFC tables, made for speed, are larger than
  x/text's norm that x/net/idna brought. Checked: vet on linux, windows,
  darwin, freebsd; `go test -race ./...` whole.

## R83 adopted, 2026-11-12 (codecs-text-html 68d7169)
- HTMLToText (htmltext.go) reads tokens from codecs-text-html's tokenizer;
  CheckContent (content.go) and HTMLToMarkdown (markdown.go) walk its
  tree (`dom.Parser{Scripting: true}`, as x/net's Parse read
  `<noscript>`: its content text, neither shown nor checked; HTMLToText
  sets the tokenizer to raw text after `<noscript>` for the same).
  atom's constants are names (`n.Data == "img"`), attributes Name and
  Value. A template's markup is in `Node.Content` (x/net put it among the
  template's children): walkHTML walks it, so its links are checked as
  before. golang.org/x/net left go.mod and go.sum (`go list -deps`: only
  the standard library's vendored copies; x/crypto's go.mod still names
  it, so it stays in the module graph, unused). htmlTextVersion stays 1:
  the text made is the same.
- Behaviour kept: a temporary differential test (not committed) ran the
  old (x/net v0.59.0) and the new HTMLToText, HTMLToMarkdown and
  CheckContent over html5lib-tests' 1,792 tree-construction inputs, the
  security primer, the WHATWG parsing chapter (855 KB) and five mail-like
  documents (Outlook's conditional comments, tracking pixels, forms,
  noscript, template, svg, select, entities): 1,799 of 1,799 identical;
  and over 3,000 mutations of them: 2,998 identical, the two others a
  `<template>` inside a `<pre>`, whose content (which a browser does not
  show) x/net's tree gave the Markdown's code block.
- Sizes, stripped, linux/amd64, CGO_ENABLED=0, -trimpath, the same
  workspace: comms-maild 18,624,672 -> 18,657,440 bytes (+32 kB),
  comms-mail 41,332,896 -> 41,283,744 (-49 kB).
- Checked: vet on linux, windows, darwin, freebsd; `go test -race ./...`
  whole (mailui's included, under the safe prefix with a short TMPDIR).
- Left: R85 (OpenPGP, CMS, PKCS #12) for the owner.

## R85 adopted, 2026-11-12 (cryptography-openpgp, cryptography-pkcs12)
- The owner approved R85: OpenPGP and PKCS #12 moved to the framework, CMS
  stays in internal/cms, and the PGP/MIME (RFC 3156) and S/MIME (RFC 8551)
  wrappings and key discovery stay here. pgpown.go, pgpdetail.go and
  smimeown.go are on goframework's cryptography-openpgp (packages openpgp,
  armor, message, secret, packet) and cryptography-pkcs12 in place of
  ProtonMail's go-crypto and go-pkcs12. go.mod: github.com/ProtonMail/go-crypto,
  software.sslmate.com/src/go-pkcs12, github.com/cloudflare/circl and
  golang.org/x/crypto gone (`go list -deps -test ./...`: no package of
  theirs left; go.sum pruned by hand, no tidy).
- Behaviour kept: keys made as before (version 4, Ed25519 to sign, ECDH on
  Curve25519 to encrypt, `pgpKeyOptions`); kept with their secret part
  unprotected where comms-mail keeps keys (an imported locked key is
  unlocked, then `secret.Unprotect`); backups locked as GnuPG locks a
  version 4 key (CFB, SHA-1 check, iterated SHA-256); signatures SHA-256
  (`pgp-sha256`), and SHA-384/512 with their micalg for P-384/P-521 keys
  (go-crypto signed those with SHA-256, too short for the curve);
  encryption in v1 SEIPD as before, which every mail client reads (v2 only
  when a recipient's key is version 6, which takes nothing else); the
  reading pane's statuses, hash names ("SHA-256") and algorithm names
  unchanged. May differ: a key's KeyBits is the curve's size for elliptic
  curve keys (255 for Ed25519), not checked against go-crypto's count.
- Checked against what the old code wrote: mailcore/testdata/r85 (made by
  a one-off program calling go-crypto v1.5.2 and go-pkcs12 v0.7.3 as these
  files did, not kept: it needed the old modules) and
  TestR85OldOpenPGPReads, TestR85OldSMIMEBackupReads: a kept key, its
  public half, a signature, a signed and encrypted message, a locked
  backup (and a wrong passphrase), an S/MIME .p12 backup. That found a
  framework bug at once (go-crypto's salt notation was misread, so its
  keys did not load; cryptography-openpgp f82730f). TestOwnOpenPGPWithGnuPG
  and TestOwnSMIMEWithOpenSSL pass as before.
- Sizes, stripped, linux/amd64, CGO_ENABLED=0, -trimpath, the same
  workspace: comms-maild 18,657,440 -> 17,559,712 bytes (-1.10 MB),
  comms-mail 41,283,744 -> 40,243,360 (-1.04 MB).
- Checked: vet on linux, windows, darwin, freebsd; `go test -race ./...`
  whole (under the safe prefix with a short TMPDIR): mailui and
  internal/cms passed, mailcore passed on its own run. Found on the way,
  not R85's: TestFocusedFolderIsWatched is flaky (it failed once in the
  whole run, and fails about one run in four of -count=5 at e42bfd0 too,
  before any of this): its 5 s wait for the fake server's EXAMINE of the
  focused folder sometimes never sees it. **Fixed (2026-11-12):** a real
  bug, not the test: LocalStore.focusChanged started nil, so a watcher
  that read it before the first Focus waited on a nil channel, and that
  Focus woke nobody: the folder went unwatched until the 30 s look.
  idleAccount now makes the channel (syncsup.go). New test
  TestFirstFocusAfterTheWatcherStarted fails without the fix every time;
  both tests passed 20 of 20 under -race; vet on four systems and
  `go test -race ./...` whole pass.

## the cheap sweep, 2026-11-12 (release-gaps.md)
- Version 0.0.1: `mailcore.Version` (a var, ldflags-ready: `-X github.com/codemodify/comms-mail/mailcore.Version=...`; in mailcore, not the root package, so the daemon does not carry the logos). `comms-maild version` (and `-version`, `--version`), `comms-mail -version`, `comms-mail-demo -version`. The windows' status bars and title bars show it where they showed desktop-ui's version; About Mail says what the app is today (the daemon, HTML shown formatted, Open HTML), no more "MemoryStore dogfood" or "plain text only".
- Write: the file dialog is the framework's (desktop-ui-widgets ShowFileDialog, the desktop's own where the look asks), in the home folder, several files at once, from Attach and from Insert › File… (which said "FileDialog is a stub in v1"). What is attached is listed under the fields ("Attached", hidden when empty), each file a button that removes it; the status bar counts them; a file dropped twice is attached once. Gone: "Offline demo", "Plain text (demo)" (the View menu did nothing: the body is always plain text), "Send Now (demo: file in Sent)", "Attach file (stub)", the demo Store in About Write, and the Edit menu's Undo that was always disabled. Test: TestWriteListsAndRemovesAttachments (list, remove, the dialog in the home folder, the message sent with the one file left).
- Not built in Write, said so in BACKLOG.md: HTML compose, spell check. (Undo in the body came with goframework R104, 2026-11-13: Ctrl+Z, Ctrl+Shift+Z and Ctrl+Y in every field, typing undone a word at a time; Edit › Undo and Redo act on the body; TestWriteBodyUndoes. Not done: the From change's signature swap uses SetText, which clears the body's history; SetTextUndoable would keep it as one step.) The pending move held in the GUI (BACKLOG) is unchanged.
- README: HTML mail is drawn formatted (it said tag-stripped), and Windows/macOS are untried rather than "a stub in the toolkit".
- Checked: vet on linux, windows, darwin, freebsd; `go test -race ./mailui` (whole package, 302 s) and ./cmd/....

## R106 adopted, 2026-11-12 (goframework's data-sql-mysql 1ecadf4, data-sql c6ec741)
- Akonadi's MySQL is read through goframework's own MySQL driver,
  data-sql-mysql (the owner's decision of 2026-11-12: a MySQL client of the
  framework's own), in place of github.com/go-sql-driver/mysql.
  import_kmail_filters.go imports it and names it with
  `datasql.Driver(mysql.DriverName)`; data-sql gives it the mysql://
  URL as it is (the socket, `timeout=3s`, `readTimeout=10s`, the
  read-only session as before). go-sql-driver/mysql and its
  filippo.io/edwards25519 are out of go.mod and go.sum (`go mod why -m`:
  not needed). The only third-party module left: modernc.org/sqlite (the
  owner's exception).
- New test: TestKMailFiltersWithAkonadiOnARealMySQL, skipped unless
  `COMMS_MAIL_TEST_AKONADI_SOCKET` names a MySQL server's socket. Run
  2026-11-12 in goframework's Debian VM (deb, under its lock) against
  MariaDB 11.8.6 started as Akonadi starts its own (`mariadbd
  --skip-grant-tables --skip-networking --socket=...` in a scratch
  folder, removed after), Akonadi's tables in their MySQL types
  (VARBINARY, LONGBLOB): the filters read are the same as from the SQLite
  fixture, and a DELETE through openAkonadiMySQL's session is refused
  (read-only). To run it again: goframework's tools/sql-servers.sh in deb
  (MariaDB installed); `CGO_ENABLED=0 GOOS=linux go test -c ./mailcore`,
  pushed with tools/vm.py push; in the VM, as the mysql user,
  `mariadb-install-db --no-defaults --datadir=<dir>/data` then mariadbd as
  above with `--datadir=<dir>/data --innodb-log-file-size=8M`; run the
  binary with `-test.run 'KMail|Akonadi'`, TMPDIR short and the variable
  set; stop the server and remove the folder.
- Sizes, stripped, linux/amd64, CGO_ENABLED=0, -trimpath, the same
  workspace: comms-maild 17,739,936 -> 17,604,768 bytes (-135 kB),
  comms-mail 40,415,392 -> 40,284,320 (-131 kB).
- Checked: vet on linux, windows, darwin, freebsd; `go test -race` of
  mailcore, internal/..., cmd/..., the root package and mailui, a package
  group at a time, under the safe prefix with a short TMPDIR. Still not
  run against a real Akonadi (BACKLOG).


## R115 adopted, 2026-11-12 (goframework's app-plugin/client/ensure, 44d30b7, d628d46, d844c17)

- mailcore.EnsureDaemon(sock, starting) is folded into goframework's
  `ensure.Daemon` (mailcore/daemon.go): the user's service first for the
  default socket (`userservice.Starter("comms-maild")`: the unit
  `comms-maild install` writes, or any user service system-service
  knows; until now the unit alone, and only if its file was in place),
  else comms-maild beside the program or on PATH, detached
  (startDaemon, daemonBinary and detach_*.go are gone), `COMMS_MAIL_SOCK`
  set to the socket, its output appended to `logs/comms-maild.out` in the
  data folder (`Options.Output`: comms-maild.log is the daemon's own,
  rotated), the lock `<socket>.start.lock` (one start for windows
  starting together), waited for until the socket answers (15 s; comms-maild
  says no READY=1). Errors are ensure's sentences: "comms-maild not found
  next to this program or on PATH", its exit and last line with the log,
  "not ready ... and was stopped".
- The window comes first (cmd/comms-mail/main.go, mailui/starting.go
  `Start`): "Connecting to comms-maild…", or "Starting comms-maild…" when
  it is started, then Mail; on failure "Mail cannot reach comms-maild",
  ensure's sentence and Retry. Until now main's log.Fatal ended the
  program with no window. `--headless` waits for the attempt and paints
  whichever state it reached.
- Tests: TestEnsureDaemon (a running demo used at once, never told of a
  start; nowhere: the exact sentence), TestEnsureDaemonAsks (ensure
  replaced: the options, the service for the default socket alone),
  mailui's TestTheWindowSaysWhyCommsMaildCannotStart (headless: starting,
  the failure and Retry, then Mail). None starts a real daemon or reaches
  a service manager.
- Checked: vet on linux, windows, darwin, freebsd; `go test -race` of
  mailcore (38 s) and mailui (170 s), one at a time, under the safe
  prefix. Not tried: a real first run (no UI is launched on the host);
  the TUI and WUI do not exist yet: they call mailcore.EnsureDaemon too.


## the three front ends round, 2026-11-12 night (release-gaps "comms-mail")

Commits (dev, not pushed): af2739f (fuzzing), 474161c (the API on app-spec),
faf61b7 (the undo window in the daemon), 70b697e (comms-mail-tui), dd23da7
(comms-mail-wui), e1979b0 (a server's line bounded), 60cddbd (e2e).

- **The API (474161c).** `mailcore.Mail` (api.go) is what every front end
  may ask; `go generate ./mailcore` writes the Go stub, its method table
  and its drift test (mail_stub_test.go), and the web UI's TypeScript.
  The interface lives in mailcore, beside its types and the Server, since
  a package of its own would cycle (it needs mailcore's types, mailcore's
  Server needs it). Lists of messages and images are streams
  (iter.Seq2), sources, raw messages and parts are buffers, and Send's
  attachments one buffer cut by their sizes: a JSON message is at most
  16 MiB (app-plugin's client has no option for more; the old line limit
  was 64 MiB). The Client keeps the old methods, so mailui changed in two
  files only; it reconnects by itself. comms-maild is on cliflags and
  app-as-service (READY=1); a second daemon still exits with 3 (checked
  before app.Run with `mailcore.DaemonRunning`). The socket's lock is
  vfs-source-disk's on every system now (socklock_other.go, which locked
  nothing off Linux, is gone).
- **The undo window (faf61b7).** `Remove`, `Undo`, `Commit`, `Pending`
  and the `mail.pending` event: comms-maild holds a move or delete for
  its window (6 s), lists leave it out for everyone, any front end
  undoes it, a stopping daemon sends it on. The window shows and undoes
  the daemon's (a window started while one waits shows it too).
- **comms-mail-tui (70b697e).** mutt/aerc keys, `?` the help screen,
  Ctrl+K the palette; reader with HTML as text (h), attachments listed,
  saved (never over a file) or opened (v), E checks and opens a signed or
  encrypted message; Write with To/Cc/Bcc, attachments (Ctrl+O, Ctrl+R),
  the address book (Ctrl+L), drafts (Ctrl+P) and send (Ctrl+S);
  accounts: add/edit (hosts guessed, Test, a masked PasswordField), sign
  in with Google or Microsoft (the browser through system-open where one
  can show, else the device code, which works over ssh), the secret store
  chosen or unlocked first. Two daemon calls came with it so the three
  front ends write alike: `Prepare` (replies and forwards) and
  `EditAccount` (mailui's editedAccount moved to mailcore.EditedAccount).
  terminal-ui-widgets' SecretInput (R125, wipeable bytes) came the same
  night: the account form's password and the passphrase still go to
  comms-maild as strings in the API, so it would gain little until the
  API takes bytes; F4 is not needed for comms-mail.
- **comms-mail-wui (dd23da7).** Its own program (127.0.0.1:47785) on
  networking-http-server's Launch (R112), Hosts, Origins, Forward and a
  strict policy (mailwui.Policy: default-src 'none', nothing inline). The
  message's HTML is never in the page: a sandboxed iframe (no scripts, no
  same origin) loads /mail/html, made by the server from comms-maild's
  message under its own policy (HTMLPolicy: nothing from the network,
  data: images only); scripts, frames and on… attributes stripped first
  (mailcore.SanitizeHTMLKeepingStyles, which keeps <style>); cid: images
  put in as data:; remote images blocked by default and, when asked,
  fetched by comms-maild (public addresses only), never by the browser.
  Attachments from /mail/part (attachment, octet-stream, sandbox). The
  page has the window's main tasks and the terminal's keys; ARIA roles
  for the tree, the listbox, the reader, live regions. **Not run in a
  browser** (none on the host; no VM round this time): its protocol path
  is tested in Node (mailwui/testdata/stub.ts through the generated stub
  and goframework's TypeScript client against a real comms-maild).
  Rebuild the page with `mailwui/web/build.sh` (tsc and esbuild; it
  rebuilds the committed app.js byte for byte).
- **Fuzzing (af2739f, by a helper agent; e1979b0).** 30 fuzz targets over
  the app's own parsers (imapc, ical, bplist, pop3, mbox and mail files,
  the importers, the security report, mimeraw, headers, markdown,
  internal/cms); seven panics, four hangs and three quadratic readers
  fixed, each with a regression seed or test. e1979b0 bounds a server's
  line (16 MiB), which the round left open. codecs-text-icalendar could
  replace ical.go's line reading, unescaping, durations, offsets, zones
  and writer, but not yet: it refuses a whole object on one bad line or
  non-UTF-8 value, does not read VTIMEZONE, reads floating times as UTC
  (the helper's report, with file:lines, is summarised in the session's
  final report; no ledger row filed: the owner's call whether ical.go
  should move).
- **e2e (60cddbd).** apptest builds comms-maild and comms-mail-wui (with
  -race when the test runs with it) and starts them in the test's own
  folders against internal/mailtest (IMAP and SMTP on 127.0.0.1): sync,
  read, reply with a file through SMTP, undo, archive on the server; the
  web UI's link, session and WebSocket through to comms-maild; a second
  daemon's exit 3.

Sizes (stripped, linux/amd64, CGO_ENABLED=0, -trimpath): comms-maild 17.64
-> 19.24 MB (the WebSocket server, clienthost, app-as-service, cliflags),
comms-mail 39.16 -> 40.49 MB, comms-mail-tui 14.85 MB, comms-mail-wui 14.17
MB (both link mailcore whole, SQLite included, for the API's types and
client; app.js 65.5 kB).

Checked (each step): `go vet ./...` on linux, windows, darwin, freebsd;
`go test -race` one package at a time (mailcore ~50 s, mailui ~210 s,
mailtui, mailwui, e2e ~22 s, internal/..., cmd/...); goframework's
footprint.py --check passes (no framework change).

Ledger: R112 closed for comms-mail-wui; R129 filed (a client's Connect
returns before clienthost counts it among those taking events: a change
published in that instant is missed; tagged R129 in listen_test.go and
mailtui's Start).

**Next, in order:**
1. A browser run of comms-mail-wui in a VM (desk), and screenshots of the
   three UIs; a real first run of the TUI and the WUI starting comms-maild.
2. Split the API's types and client out of mailcore (a package the front
   ends link without the store, SQLite and the mail protocols): the TUI
   and the WUI would lose most of their 14-15 MB.
3. The window could take Prepare and EditAccount's siblings (it still
   writes replies itself, as before, the same rules).
4. ical.go onto codecs-text-icalendar, if the owner wants it (above: the
   codec needs a lenient mode and VTIMEZONE first).
5. release-gaps' other comms-mail rows: OAuth client IDs (the owner's registration; the code is done 2026-11-14, see the end),
   VMs on six systems, start time and memory, user guide, screenshots,
   toasts (R28 is decided: themes-all stays, the owner 2026-11-12).

## the first browser round, 2026-11-12 (desk VM)
- Headless Chromium 156 in the desk VM (Debian 13), driven over the DevTools protocol from Node 24 (the round's scripts: the coordinating session's scratchpad, wuib/); the programs built for linux/amd64 into that scratchpad, never into bin/; run as an unprivileged user with its own HOME and XDG_RUNTIME_DIR. Collected: console errors, exceptions, failed loads and CSP violations (a securitypolicyviolation listener and Chromium's own log entries).
- Before goframework app-spec 5ed414d no web UI connected: the page's WebSocket opened (the proxy presents the daemon's token at the handshake) and its plugin.connect, which carries none, was refused "no token or certificate"; clienthost now admits it by the handshake's token (R132). Rebuild the daemon against the workspace.
- comms-mail-wui passes against internal/mailtest's IMAP and SMTP (a test binary
  of a copy of the repository, holding the servers; mail.json written as e2e
  does): launch link and session, Get messages, the Inbox's three messages, the
  reader, Write and Send (the SMTP server got it), a archives with the undo bar
  (the IMAP server's Archive got it), search, help, Sign out then the page
  refused; no console error, no CSP violation. Not seen there: an HTML message
  in the sandboxed frame (the test server's messages are plain text).
- Seen: a daemon started on an account written to mail.json by hand shows no
  folders until its first poll (2 minutes) or Get messages: the push watchers
  start for folders already known. A first run through Accounts syncs; worth a
  sync at start in comms-maild if the owner wants one.
- R129 (an event published as a front end connects) is fixed on the framework
  side (app-spec a6ff7bc, app-plugin 6de02ea, app-client-typescript 9f36d67):
  adopting it is in goframework's ledger, "Apps to adopt" (listen_test.go's
  repeated change, the TUI's and the page's re-read on connect; the page's
  bundle needs rebuilding with web/build.sh to carry the TypeScript client's
  plugin.ready).

## R129 adopted, 2026-11-13
- goframework's plugin.ready (app-spec a6ff7bc, app-plugin 6de02ea,
  app-client-typescript 9f36d67): a front end's Connect returns, and the
  page's `connect` resolves, only once comms-maild counts it among the
  clients taking events.
- mailcore/listen_test.go `TestEventsReachEveryFrontEnd` makes its change
  once and waits up to 5 s for the other front end to hear it (it made it
  again every 200 ms before). Checked: -race -count=200, all pass; the same
  200 against app-plugin before 6de02ea (a go.work of the session's
  pointing at that tree): 13 fail.
- No re-read was there for R129 alone: mailtui's Start reads everything
  once, after setting its event handler (the client was connected before
  the handler was set; that ordering stays, its R129 comment is gone), and
  re-reads only on a connection made again after a gap (AutoReconnect);
  the page reads everything in `onReload`, which with comms-maild keeping
  no events is its first read and its read after a gap. Both stay.
- The page's bundle (mailwui/frontend/app.js, 65.8 kB) rebuilt with the
  workspace's TypeScript client, so it asks for plugin.ready. First checked:
  esbuild 0.28.2 with app-client-typescript at fed14c0 (the client before
  9f36d67) rebuilt the committed app.js byte for byte. web/src is unchanged;
  tsc passes. Built by hand (build.sh's tsc and esbuild lines), into
  frontend/ only.
- Checked: go vet on linux, windows, darwin, freebsd; go test -race one
  package at a time (e2e included; mailwui's Node test of the stub through
  the new client against a real comms-maild). Not run: a browser (none on
  the host).

## R84 and R28, 2026-11-13 (the adoption round)
- **R84 (networking-smtp's ToASCII):** mailcore/smtp.go's SendSMTP gives
  `smtp.Settings.ToASCII = idna.ToASCII` (codecs-text-unicode/idna, linked
  already for displayDomain), so an internationalized domain goes in the
  envelope as A-labels. `Envelope.UTF8` (SMTPUTF8 asked) is now set by
  what needs it: a local part not in ASCII, or a header holding 8-bit
  bytes (headerIsASCII), no longer by any address not in ASCII. Today
  that lets a Bcc (not in the header) at bücher.example reach a server
  without SMTPUTF8; a To or Cc at such a domain is written as typed in
  the header by codecs-text-email, so that message still needs SMTPUTF8,
  as before (ErrNoUTF8 from a server without it, nothing sent). Whether
  to write header domains as A-labels when sending, so every such message
  goes through any server, is a question for the owner (below).
  Checked: TestSendSMTPInternationalDomainWithoutSMTPUTF8 against the
  loopback scriptSMTP without SMTPUTF8 (RCPT TO:<zoe@xn--bcher-kva.example>,
  no SMTPUTF8 in MAIL FROM; a UTF-8 local part and a UTF-8 header refused
  with nothing sent) and with it (SMTPUTF8 asked for the UTF-8 header).
- **R28 closed as decided:** the owner kept desktop-ui-themes-all
  (2026-11-12): mailui/desktop.go's import says why and no longer carries
  the R28 tag.
- Checked: go vet on linux, windows, darwin, freebsd; go test -race of
  mailcore and mailui.
- Open, for the owner: header domains as A-labels when sending? (a) keep
  them as typed (UTF-8 mail, needs SMTPUTF8; today's behaviour);
  (b) A-labels always in the header (any server takes it; readers show
  xn-- unless they decode IDN); (c) as typed, and A-labels only on a
  retry after ErrNoUTF8 (needs the message built again, not possible for
  a signed or encrypted one). Recommended: (a) for now, (c) later.

## History rewrite, 2026-11-13 (the owner: "Yes, now, with backups")
- **Removed from every commit** (all branches and refs, git-filter-repo
  `--invert-paths`): email-clients-report/ (the whole folder: index.md and its screenshots, 86 paths over its history). The commit that only added it (b5ea593, 2026-10-06) is gone (empty).
- **Backup** of the whole history before it: `/tmp/claude-1000/-home-user-go-src-github-com-codemodify/7b809a20-a0ed-4fba-a142-31a73b50fbf4/scratchpad/history-backup/comms-mail.bundle`
  (`git bundle create --all`, verified with `git bundle verify` and a
  mirror clone's fsck; checksums in bundles.sha256; the refs before in
  comms-mail-refs-before.txt). `git clone comms-mail.bundle` restores it.
  The folder is under /tmp: copy it somewhere kept before tmp cleaning.
- **Every commit ID changed** (dev was c0f4bf5, is 89358d9 before this
  section's commit). Commit IDs quoted above this section, in
  suite-handover.md and in goframework.io's app-requests.md predate the
  rewrite: translate them with `/tmp/claude-1000/-home-user-go-src-github-com-codemodify/7b809a20-a0ed-4fba-a142-31a73b50fbf4/scratchpad/history-backup/comms-mail-commit-map.txt`
  (old new, one commit a line; filter-repo's own map).
- origin re-added with its URL as it was; the remote-tracking refs are
  gone (filter-repo drops them).
- GitHub's dev is still 9a2fd82 of 2026-10-23, which holds email-clients-report/: the rewrite does not reach it. What to do there is the owner's.
- .git: 25.6 MB -> 4.0 MB (after `git gc --prune=now`).
- Checked: `git log --all -- <path>` empty for every removed path, no object of theirs reachable; go build and go vet on linux, windows, darwin, freebsd pass (only documents were removed; no Go file names them).

## WUI sign out, 2026-11-13 (suite queue item 4)
- **The item:** the header's "Sign out" (nav.actions, after Help) is now a
  button (`id="sign-out"`, its text its accessible name, no keyboard
  shortcut). It used to be `<form action="/logout">`, which left the page
  for Launch's 303. The page POSTs /logout itself (same origin, credentials
  same-origin, redirect manual) and then shows the ended notice whatever
  the answer.
- **The ended notice:** `#session-ended` (a section, role="alert", in
  mailwui/web/index.html, styled `.ended` in app.css): "Session ended" and
  "This page's session has ended. To open a new one, run `comms-mail-wui
  open` in a terminal." The program's subcommand is `open`. When it shows,
  the header, main, footer (with its "connecting…"), toast and skip link
  are hidden, and the dialogs closed.
- **How an ended session is detected** (web/src/main.ts, "the session"):
  connect's `onStatus`. On "waiting" or "closed" the page probes
  `fetch("/", {cache: "no-store", redirect: "manual"})` beside its
  checkDaemon. A 401, a 403 or an opaque redirect means the session ended.
  The page then aborts connect's `signal` (no more dials), closes the
  connection, drops its Mail client and clears the refresh, OAuth-poll and
  toast timers; `run` and the keys do nothing after that. Any other answer,
  or a network error, keeps the existing reconnect and "can't reach
  comms-maild" words. That covers signed out here or in another tab (the
  session's end closes the proxied WebSocket), comms-mail-wui restarted,
  and an expired session.
- **Bundle:** first checked that the old source rebuilds the committed
  frontend/ byte for byte with web/build.sh (tsc and esbuild, offline,
  app-client-typescript 9f36d67), then rebuilt with it.
- **Tests:** mailwui TestThePageCanSignOut (the embedded page has the item,
  no logout form, the notice's exact text naming `comms-mail-wui open`, and
  app.js POSTs /logout and probes with redirect manual; fails 10 ways on the
  old page). TestTheSession now also covers logout: another site's 403, the
  page's 303, then /, /daemon and the WebSocket are 401. e2e
  TestTheWebUIReachesTheDaemon: the real comms-mail-wui serves the item and
  the notice, and its POST /logout ends the session (/ 401 after it).
- Checks: go vet ./... on linux, windows, darwin, freebsd (clean);
  go test -race of mailwui (its Node test of the stub against a real
  comms-maild included) and e2e, one at a time (pass). Not run: a browser.
  The coordinator's round (desk VM) drives it with wuib's mail.mjs, which
  now calls common.mjs's signout.

## browser round, 2026-11-13 (apps round: Sign out)
- comms-mail-wui against mailtest's IMAP/SMTP: 20/20 (Get messages, read, send, archive + undo, search, help, Sign out: Session ended naming `comms-mail-wui open`), SENT and ARCHIVE seen on the servers; no console/CSP problem.
- How: headless Chromium in the desk VM (Debian 13, Node 22.23 restored there: the VM had lost /opt/wuib-node), each app at HEAD (git archive, built on the host with GOPROXY=off); the drive scripts and shots: the coordinating session's scratchpad, wuib/drive and wuib/shots/<app>.

## Sign out at once, and comms-maild install through manage, 2026-11-13 (suite item 6b)
- **Sign out shows "Session ended" on the click** (the owner, 2026-11-13): mailwui/web/src/main.ts's click handler fires POST /logout (`keepalive: true`, so it outlives a tab closed right after; not awaited; its failure dropped) and ends the page's session in the same task; it used to wait for the answer (the button is no longer disabled first: the notice hides it). A logout that fails leaves the page ended all the same: the person asked to leave and the page has given up its connection; the session then lives on at the server until it expires or comms-mail-wui restarts (the page cannot clear its HttpOnly cookie), so a reload of that tab would get back in. The bundle rebuilt with web/build.sh's own tsc and esbuild commands (offline, not build.sh itself), after the committed source was checked to rebuild the committed app.js byte for byte. Test: mailwui TestThePageSignsOut also matches the minified handler (the logout with keepalive, `.catch`, then the end call; no `await fetch("/logout"`). Browser check: office-calculator-wui's, same handler (desk VM, 19/19: the notice up while the logout is held, the page refused once let go, the page still ended when it fails).
- **`comms-maild install` / `uninstall` through goframework's system-service-all/manage** (cmd/comms-maild/install.go, office-calculator's 4369e27 shape): the hand-written systemd unit, the XDG autostart entry, systemctl and their helpers are gone from mailcore/daemon.go (ServiceName and ServiceInstalled with them; nothing else used them). `spec.Service{Name: "comms-maild", Executable: <os.Executable, symlinks resolved>, Scope: ScopeUser, StartAtBoot: true, Restart: RestartOnFailure, RestartDelaySec: 5, Extras systemd Service.RestartPreventExitStatus=3 (ensure.ExitAnother)}`; Install, then Start unless a daemon answers on the default socket ("Installed <unit file>; comms-maild starts at every login. Started it now." or "... is running now, so the service was not started; ..."). The name is the one the front ends' ensure starts first (`userservice.Starter("comms-maild")`). The rendered systemd unit says what the hand-written one said (ExecStart quoted, Restart=on-failure, RestartSec=5s, RestartPreventExitStatus=3, WantedBy=default.target, the same Documentation).
- Workarounds kept, tagged: (1) R173: a manager whose user services refuse Restart (the Windows Run key) is asked again without it. (2) The restart-prevent status on launchd (new ledger row, "exit statuses that prevent a restart"): spec.Service has no portable field for it and launchd's KeepAlive cannot tell exit 3 from a failure, so on launchd (`manage.System() == "launchd"`) the agent is asked without Restart (serviceOn). The Run key and cron restart nothing anyway.
- Behaviour that changed with manage (decided as office-calculator's): `uninstall` stops a daemon the service ran (spec's Uninstall stops first; the next window starts one); without a systemd user manager the user service is manage's for that system: an `@reboot` crontab line under OpenRC/SysV (started at boot, not at the desktop's login, where the autostart entry was), a launchd agent on macOS (the old code wrote an XDG autostart entry there, which macOS ignores), the Run key on Windows (the old code wrote an autostart entry that Windows ignores). A system where manage finds no service manager (a container without init) gets the error.
- Tests (stand-ins for manage.New/Open/System and the socket check: the user's service manager is never reached): cmd/comms-maild TestInstallService, TestInstallServiceWithADaemonRunning, TestInstallServiceWithoutRestarts (R173), TestTheServiceOnLaunchd (the workaround; launchd's Render: RunAtLoad, no KeepAlive), TestUninstallServiceNotInstalled, TestTheSystemdUnit (systemd's Render, nothing written). mailcore's TestInstallServiceSystemd and TestInstallServiceAutostartWithoutSystemd are gone with the code. docs/mail.md's "Starting the daemon" says what install makes per system.
- Size: comms-maild stripped linux/amd64 19.33 -> 19.68 MB (+344 kB: manage's systemd, OpenRC and SysV backends, as office-calculatord's +323 kB).
- Not run: a real install against a service manager (no user manager is touched on the host; a VM round could: desk for systemd --user, the Mac for launchd).

## the folders, 2026-11-13 (suite-handover 6c, the owner's decision)
goframework's UserPlaces now keeps every app in ~/.config/<app> and
~/.data/<app> on every system (vfs-source-disk 8ca9fc0), the decision
comms-mail already followed (mailcore.ConfigDir, DataDir). The share folder for
icon packs ($XDG_DATA_HOME/comms-mail, an install location) and the other
clients' folders read by the importers stay as they are.

**Done 2026-11-13 (suite item 6d), fbb86a8:** ConfigDir and DataDir are
UserPlaces' Config and Data (`mailcore.PlacesName` "comms-mail"; the
TempDir fallback kept for a process with no home); XDG_CONFIG_HOME moves
nothing; COMMS_MAIL_CONFIG and COMMS_MAIL_DATA as before. IsolateTestEnv
and IsolateTestEnvTB move HOME and USERPROFILE to `<dir>/home` (every
test package with a TestMain calls the first; XDG_CONFIG_HOME stays for
desktop-ui's look.json, which still follows it). mailui's tests that
wanted settings of their own call `isolateConfig(t)` / `isolateConfigAt`
(main_test.go: XDG_CONFIG_HOME, HOME, USERPROFILE to one folder).
Checked: every test package under a decoy HOME (go run with HOME at an
empty scratch folder, GOPATH/GOCACHE the real ones), which held nothing
of comms-mail's after; the real ~/.config/comms-mail and
~/.data/comms-mail unchanged; `go test -race` of mailcore, mailui (whole,
169 s), mailtui, mailwui, cmd/comms-maild; e2e (no -race); vet linux,
windows, darwin, freebsd. No migration (the owner: nothing released, and
the default was already ~/.config/comms-mail unless XDG_CONFIG_HOME was
set).

## 2026-11-13: goframework fonts (fonts.md 2.3), step A and B (one commit)
- **WUI fonts (step A):** the web UI serves goframework's graphics-fonts/webfonts under /fonts/ (mailwui/server.go): each face of `webfonts.Default()` (GoFrameworkUI-* and GoFrameworkCode-*, Regular, Italic, Bold, Bold Italic; font/woff2, cached a year) and `/fonts/fonts.css`, the `webfonts.CSS("/fonts/", faces)` @font-face rules (no-cache). The page links it (`<link rel="stylesheet" href="fonts/fonts.css">`) and names "GoFramework UI" first in its UI stacks and "GoFramework Code" first in its monospaced ones (mailwui/web/index.html and app.css; the copy under the embedded frontend folder is the same file, as build.sh copies it: no bundle rebuilt). Policy's font-src and style-src 'self' hold them; a message's HTML frame (HTMLPolicy) is unchanged. Test: mailwui TestThePagesFonts.
- **monospace (step B):** mailui/mono.go imports `goframework.io/desktop-ui/fonts/monospace` (GoFramework Code) in place of the deprecated `jetbrainsmono` alias; the Source tab's status ("Source  ·  GoFramework Code") and Message Source's About text name the new face.
- mailui's tests not run (the bus, as before); vet covers it.
- Checked: vet on linux, windows, darwin, freebsd (./...); `go test -race`, one package at a time, of every package the change reaches and the handover calls safe: all pass; no font-only failures.

## Release cleanups, 2026-11-13 (the owner's D6, D7)
- D7: comms-mail-demo is not part of the release. The Makefile's build and
  install make the four release programs (comms-maild, comms-mail,
  comms-mail-tui, comms-mail-wui) and `make demo` makes the demo; the
  README's table and build lines say so. The folder stays where it was,
  and `go build ./...` and the tests still cover it.

## 2026-11-13: the front ends link no SQLite (the owner's D3)
- The only third-party code the front ends carried was SQLite, and it came
  in through one line: sqlstore.go's blank import of modernc.org/sqlite.
  The rest of the store is goframework's data-sql over database/sql
  (standard library). That import now lives in **internal/sqlite**, which
  only the programs that own the store import: cmd/comms-maild/sqlite.go
  and cmd/comms-mail-demo/sqlite.go (the demo runs the daemon in its own
  process). mailcore names no driver. The test packages that run a
  LocalStore (mailcore, mailui) import it from sqlite_test.go.
- I cut at the driver rather than moving the API types out of mailcore:
  the TUI and WUI use about 70 mailcore names and the GUI about 240,
  including the MIME, HTML and Markdown helpers and methods on the API
  types. A package split would move thousands of lines for no change in
  what is linked. The linker already leaves out the store code the front
  ends never reach.
- If a program runs a LocalStore without linking the driver, it now gets
  a health error ("cache database: … no driver …; running without a
  cache") and **mail.db is left where it is**. Before, any open error set
  the file aside as corrupt (mailcore/local.go, loadLocked;
  `errors.Is(err, datasql.ErrNoDriver)`).
- **TestFrontEndsLinkNoSQLite** (mailcore/frontends_test.go) walks the
  app's imports from cmd/comms-mail, -tui and -wui. It fails if any of
  them reaches modernc.org/… or internal/sqlite. Checked: it catches the
  import put back in sqlstore.go.
- go.mod: tidy (offline, `GOWORK=off GOPROXY=off go mod tidy -e`) dropped
  go-text/typesetting and golang.org/x/image; go.sum follows.
- `go list -deps` of the programs, outside goframework and the app:
  comms-mail, comms-mail-tui, comms-mail-wui: **none**; comms-maild and
  comms-mail-demo: modernc sqlite/libc/mathutil/memory, go-humanize,
  google/uuid, bigfft, x/sys/unix (as before).
- Sizes (stripped, `-trimpath -ldflags='-s -w'`, CGO_ENABLED=0,
  linux/amd64), before → after: comms-maild 19,693,728 → 19,693,728
  (unchanged); comms-mail 40,980,640 → 37,212,320 (−3.77 MB);
  comms-mail-tui 14,856,352 → 11,239,584 (−3.62 MB); comms-mail-wui
  15,040,672 → 11,419,808 (−3.62 MB).
- Checked: vet on linux, windows, darwin, freebsd (./...); `go test -race
  -count=1 ./...`: everything passes but mailui's three known failures,
  TestEducateFitsSettings, TestEducateIsOnePicture (R179a font) and
  TestPrintJobWritesTheMessage's page-count check (not fixed). The tree
  had other agents' work in flight (Makefile, README, cmd/comms-mail and
  -demo main.go, mailui/logo.go, share.go); those were left alone.
  README.md:50 still says the cache is SQLite through modernc, which is
  still true, of the daemon.

## 2026-11-13: no upstream icon sets (the owner: no third-party notices)
- What came from goframework.io/desktop-ui-icons: (1) `icons.AppIconSizes`
  in mailui/logo.go, a list of sizes (no art: the logo is comms-mail's own
  logo-normal.png); (2) the Makefile's `icons` target, which copied all
  five upstream packs (Lucide ISC, Phosphor MIT, Tabler MIT, Heroicons MIT,
  Material Symbols Apache-2.0; 88 stems each) into
  bin/../share/comms-mail/icons, and `mailui.UseShippedArt`, which added
  that folder to desktop-ui's search path, so the five were listed in
  Settings › Appearance and, once picked, drew mail's 46 stock icons.
- Now: logo.go takes `appicon.Sizes` (goframework desktop-ui/appicon
  e42c14d; the same eight sizes); the `icons` target, SHARE, ICON_SETS and
  the install/clean steps for share/ are gone; share.go, share_test.go
  and both mains' UseShippedArt call are gone. comms-mail ships no pack:
  its icons are desktop-ui's own drawings (Classic, the default, and
  Sharp), each of the 46 stems it uses drawn there (contact sheet), or a
  pack the user installs themselves. `go list -deps -test ./...` names no
  desktop-ui-icons. README (the icons paragraph, make install).
- Screenshots and goldens: none change (they draw the Classic set, which
  never read the shipped packs; the window icon is not in them).
- Checked: vet linux, windows, darwin, freebsd (./mailui/... ./cmd/...);
  `go test -race -count=1 ./mailui/ ./cmd/...`: all pass but mailui's
  three known failures (TestEducateFitsSettings, TestEducateIsOnePicture,
  TestPrintJobWritesTheMessage, as before). `make -n build install clean`
  shows the four builds, the install and rm of bin alone.

## 2026-11-13 night: the suite's auto-names (R210)
- e0fec7f: attachments saved under a name taken get goframework `vfs.AutoName`'s name: the TUI's save logo-01.png (was "logo (2).png"), the GUI's Save all a-01.txt (was "a-2.txt"). Checked: vet on linux, windows, darwin, freebsd; `go test -race ./...` passes but mailui's TestEducateFitsSettings, TestEducateIsOnePicture (layout) and TestPrintJobWritesTheMessage (R196), which fail the same at 55542bb. The footprint baseline was not recorded again: another session's uncommitted OAuth work was in the tree.

## 2026-11-14: the owner's 0.0.1 musts: OAuth out of the box, and Find settings
Commits 525a79a (OAuth) and 9cd7a3a (Find settings), from the owner's
picks of 2026-11-13 in ../rival-comparison.md.

**OAuth (525a79a)**, see docs/oauth.md for the whole of it:
- mailcore/oauth.go is on goframework's auth-oauth2 (was 630 lines of its
  own): the code grant with PKCE through the system browser
  (system-open) and auth-oauth2's Loopback on
  `http://127.0.0.1:<port>/oauth/callback`; Microsoft's device grant
  (Google's is refused: Google gives `https://mail.google.com/` to no
  device client); refresh through one auth-oauth2 Source per account
  (secret.go resolveAccessToken), once for every IMAP/SMTP connection,
  the rotated refresh token saved in the secret store first; a refused
  grant says "sign in with Google/Microsoft again". IMAP and SMTP sign in
  by XOAUTH2 as before.
- The client (mailcore/oauthclients.go): the form's own, then
  `COMMS_MAIL_OAUTH_*`, then `~/.config/comms-mail/oauth-clients.json`,
  then the build's `-ldflags -X mailcore.oauthGoogleClientID`,
  `oauthGoogleClientSecret`, `oauthMicrosoftClientID`. The Makefile passes
  `OAUTH_GOOGLE_CLIENT_ID`, `OAUTH_GOOGLE_CLIENT_SECRET`,
  `OAUTH_MICROSOFT_CLIENT_ID` from the environment to comms-maild and
  comms-mail-demo only. **Nothing is in the repository.** Checked: `make
  build` with a dummy Microsoft id put it in comms-maild (and not in the
  front ends, which never sign in).
- Microsoft's /common names no issuer: an iss under
  login.microsoftonline.com in the answer is taken (acceptTenantIssuer;
  ledger R213 asks auth-oauth2 for an issuer pattern).

**Find settings (9cd7a3a)**, mailcore/autoconfig.go, `Mail.DiscoverHosts`
(APIVersion 1.1.0): the known providers (no network), then autoconfig
(`https://autoconfig.<domain>/mail/config-v1.1.xml`, then
`https://<domain>/.well-known/autoconfig/mail/config-v1.1.xml`; https
only), then RFC 6186 SRV (networking-dns), then the MX (Google Workspace,
Microsoft 365 and four more by their MX names; else the common names on
their TLS ports). Never plaintext: such a server is left out and the note
says so. Each front end shows what was found (protocol, hosts, username,
a summary) to confirm or edit: the window's account form (Find settings),
the TUI's (Find), the WUI's dialog (Find settings; page rebuilt). The TLS
mode found goes with the host while it is left as found (AccountEdit's
IncomingTLS, SMTPTLS). Asked only on the button: the domain is not looked
up as you type. No ISPDB (autoconfig.thunderbird.net): it would tell
Mozilla every domain set up; the owner may want it as a step between
.well-known and SRV.

**Checked:** vet on linux, windows, darwin, freebsd (./...); `go test
-race -count=1` of every package: all pass but mailui's known
TestEducateFitsSettings, TestEducateIsOnePicture (R179a) and
TestPrintJobWritesTheMessage's page count. Every new test runs against
servers on 127.0.0.1 only (OAuth, IMAP, SMTP, HTTPS for autoconfig, a
fake DNS resolver, listeners for guessed hosts); FuzzParseAutoconfig ran
20 s clean. Sizes (footprint-apps --update, recorded in goframework's
tools/footprint/apps-baseline.json, uncommitted there for its
coordinator): comms-maild 19.69 → 19.90 MB (auth-oauth2,
cryptography-jose, system-open); comms-mail 37.44, -tui 11.26, -wui
11.42 MB (they link auth-oauth2 and jose through mailcore: the
"split the API's types out of mailcore" step would drop them).

**Ledger** (goframework app-requests.md, added, uncommitted there): R212
networking-dns has no "the system's resolvers" (resolverAddr's
resolv.conf parse kept, Go's resolver elsewhere); R213 above.

**Not checked against Google's or Microsoft's servers:** that needs the
owner's registered clients, then one real sign-in of each (a VM with a
browser: the loopback, the consent screens, IMAP and SMTP with the token,
a refresh an hour later).

### The owner's registration checklist (OAuth)
Microsoft (Entra ID, App registrations):
1. New registration "comms-mail", account types "any organizational
   directory and personal Microsoft accounts".
2. Platform "Mobile and desktop applications", redirect URI
   `http://127.0.0.1/oauth/callback` (the port is ignored for loopback).
3. Authentication: "Allow public client flows" = Yes (device code). No
   client secret.
4. API permissions, delegated: Office 365 Exchange Online
   `IMAP.AccessAsUser.All` and `SMTP.Send`; Microsoft Graph
   `offline_access`.
5. Optional: publisher verification (no "unverified" on the consent
   screen). Note for users: their admin must allow IMAP and SMTP AUTH on
   Microsoft 365 mailboxes, and may need to consent once.
6. Hand over the Application (client) ID.

Google (Cloud console, Google Auth Platform):
1. A project; enable the Gmail API.
2. Consent screen: External; name, support email, home page, privacy
   policy, authorised domain.
3. Scope `https://mail.google.com/` (restricted): until verified, only
   listed test users (up to 100), grants lasting 7 days in Testing. To
   publish: Google's verification **and a yearly CASA security
   assessment**; start it before the release.
4. Client: Application type **Desktop app** (no redirect URI to
   register: any 127.0.0.1 port is allowed).
5. Hand over its client ID and client "secret" (non-confidential by
   Google's own account; never committed).

Release build: put the three values in the release machine's
environment (`OAUTH_GOOGLE_CLIENT_ID`, `OAUTH_GOOGLE_CLIENT_SECRET`,
`OAUTH_MICROSOFT_CLIENT_ID`), then `make build` / `make install`; not on
make's command line (process list, history). They end up in the binary
and its build info, which is what a public client is.

**Next:** the owner registers; a live sign-in of each in a VM; then
release-gaps' remaining rows (VMs on six systems, start time and memory,
user guide, screenshots).

## 2026-11-14: the web UI's sign-in off by default (the owner; goframework R216)
- **The launch-link sign-in is off by default.** `comms-mail-wui open` opens `http://127.0.0.1:47785/`, `link` prints it, the start line on a terminal prints it; no key file is made. Any user account on the machine reaches the page (and the mail, as the user); Hosts (421) and Origins (403) stay on, on or off.
- **Turning it on:** `"signIn": true` in `~/.config/comms-mail/comms-mail-wui.json` (new: the web UI had flags only; read with config-json and config-source-file from mailcore.ConfigDir, a missing file is the defaults), `COMMS_MAIL_WUI_SIGNIN=true`, or the `--sign-in` flag (global, before or after `link`/`open`; they need it when the setting is not in the file). On, behaviour is exactly as before (R112).
- **How:** cmd/comms-mail-wui/main.go (`Flags.SignIn`, `FileConfig`/`loadFileConfig`, `settings.withFile`, `give` printing or opening the plain address with off, `openAddress` through system-open's URI); mailwui/server.go (`Config.SignIn` → `LaunchSettings.Off: !SignIn`, networking-http-server 0ab4307; `GET /sign-in` answers `{"on": bool}`, no-store, behind Require). The page: `#sign-out` is `hidden` in index.html; `askSignIn()` (its flag `pageSignIn`, beside the OAuth `signIn(provider)`) fetches /sign-in at start and shows Sign out only when on (a 401 is a session already over); `sessionEnded` and `checkSession` do nothing unless sign-in is on. Bundle rebuilt with mailwui/web/build.sh (the committed source rebuilt the committed bundle byte for byte first; no sourcemap).
- **Tests:** mailwui TestSignInOff (every path 200 without a cookie, /sign-in off, the link plain, the WebSocket reaches comms-maild with its token and no cookie, logout harmless, another name 421, another site's WebSocket 403), TestSignInOnTellsThePage; every older server test sets `SignIn: true`; TestThePageCanSignOut checks the button `hidden`, the bundle's `/sign-in` and the guarded sessionEnded; a new cmd/comms-mail-wui/main_test.go: TestSignInSettings (the flag before/after open, the file, the environment over it), TestTheLinkCommandsBothWays; e2e TestTheWebUIReachesTheDaemon now runs the built programs with `--sign-in` (as before), the new TestTheWebUIWithSignInOff the default (plain link, page and WebSocket with no session or cookie, Sign out hidden, logout ends nothing, another site 403). Checks: vet linux, windows, darwin, freebsd; `go test -race ./...` passes but mailui's three known failures (TestEducateFitsSettings, TestEducateIsOnePicture, TestPrintJobWritesTheMessage, R196), untouched here. README says it is off by default, how to turn it on and why.
- **Not run:** a browser.

## No Sign out in the web UI, 2026-11-14 (the owner)
- **The page has no Sign out, in either mode** (the owner, 2026-11-14). `#sign-out` and its click handler are gone from mailwui/web (index.html, src/main.ts); the bundle rebuilt with mailwui/web/build.sh (no sourcemap). With sign-in on, a session still ends by Idle (12 h) and Lifetime (7 days), or a restart; the "Session ended" notice and its guarded detection stay (GET /sign-in, sessionEnded only with sign-in on).
- **The server keeps `POST /logout`** (behind Origins, harmless, unlinked): the e2e test and mailwui's session test still end a session through it and check the page is refused after.
- Tests: mailwui TestThePageHasNoSignOut (replaces TestThePageCanSignOut: no `#sign-out`, no `"/logout"` in app.js, the notice, `/sign-in`, sessionEnded guarded); e2e TestTheWebUIReachesTheDaemon and TestTheWebUIWithSignInOff check the page has no `#sign-out`. README and the program's doc say a session ends by idle or lifetime.

## The pre-try gate, 2026-11-15 (the owner's rule: basic functionality works before the owner tries an app)
The same smoke tests are the app's regression tests. **After every change: `go test ./e2e/`** (TestSmoke, ~25 s). **Before a hand-off: `python3 ~/go/src/goframework.io/tools/pretry.py comms-mail`** (the race suite, the programs built as try/build.sh builds them, then the smoke in desk; its docstring is the manual).

- `e2e/mailserver`: internal/mailtest's IMAP and SMTP as a program (never shipped): on 127.0.0.1, IMAP over TLS and SMTP with STARTTLS on a self-signed certificate written to `--cert`, which comms-maild is told to trust with `SSL_CERT_FILE` (so an account is added through the forms exactly as a real one; a form never picks plain text for a port of no convention). The Inbox is seeded (three messages, one with notes.txt); mail sent lands in `--spool` as n.eml; `GET /boxes` and `POST /deliver` on `--control`. mailtest gained `ListenIMAP`/`ListenSMTP` (a program's, with TLS), `Close`, `DeliverRaw`, `SMTP.OnMessage` and `Certificate`; NewIMAP/NewSMTP unchanged.
- `e2e/smoke_test.go` TestSmoke (host, 17 steps): the mail server, comms-maild in an empty home, the TUI in a pty (e2e/tty_test.go, comms-chat-lan's copy until goframework R236): no-account screen, the account form (the place for passwords chosen first: an encrypted file), $ fetch, read with its file, reply, a new message with a file (Ctrl+O), search, delete and undo, delete and move reaching the server, the Archive folder, q; the WUI's page with sign-in off; the GUI's headless frame. The form's Test is left out here (bug 2 below).
- `e2e/smoke/smoke.json` (the four programs of try/build.sh, plus mailserver) and `e2e/smoke/vm.py` (38 steps): the GUI adds the account (form, Test, where passwords are kept: a plain file, Account saved), Fetch, read, reply, write, write with a file (Attach's path typed), search, delete and archive reaching the server, the message menu's Move to, the Archive folder, new mail fetched, Settings and Appearance (a theme kept in mailui.json); the TUI (resized to the screen, R239): read, reply, search, quit; the WUI: read, reply, write with a file, search, Move to Junk, delete, the Junk folder, dark; closing the GUI leaves comms-maild serving; no console errors.
- **The gate's last VM run (run 10): FAIL, 35 of 38 steps ok, each failure the app's.** Found (not fixed; the gate agent fixes only accessible names, and none were needed):
  1. GUI "Test connection" on a server at a port of no convention (127.0.0.1:47993) tries it in **plain text** (mailcore/probe.go tlsModeForHost: plain), while the account saved uses implicit TLS there (tlsmode.go Mode): Test fails where the account works. And with the address typed, the GUI's Test tries nine candidates (guessed hosts, DNS lookups of mail.example.org) and shows the **last** one's error, not the typed server's ("Test failed: pop3: connect mail.example.org:110: … no such host"). Shot vm/gui-account-tested-2.png.
  2. "Where should comms-mail keep your passwords?" asks for 620x800 (mailui/vault.go openStoreChooser): larger than a 768-pixel screen (sway cuts it to 624x770 with its frame). Shot vm/gui-passwords-*.png.
  3. Settings opens at 964x770 with its frame on the 1366x768 screen: its status bar is cut at the bottom. Shot vm/gui-settings-3.png.
  Seen, not failed: the main window asks for 1280x800 (cmd/comms-mail/main.go), more than the screen; sway shows it a moment and cuts it to 1280x768 (the step checks it once settled). "Account saved" says "Its password is locked with your passphrase" when a plain file was chosen (mailui/account.go). The TUI's / finds only what is downloaded: a word of an unread message's text is not found (by design: the GUI's search has "On the server too").
  Not run after run 10: the full gate (tests, build, vm) end to end. Its tests part will fail on mailui's three known failures (TestEducateFitsSettings, TestEducateIsOnePicture, TestPrintJobWritesTheMessage, R196) until they are fixed.
- Ledger: R254 (a clipped field's accessible box), R255 (pretry's main window and first size; (1) fixed in tools/pretry.py, goframework f9caebf). Filed as R249 and R250, renumbered 2026-11-15 (the framework's rows had those numbers first).

## The gate's findings fixed, 2026-11-15 (9160514, 26fe263, 4e230a1, 3188f38)
- **Test connection = the account's connection.** One function decides both: the form's server is tried as `ServerConfig.Mode`/`HostPort` resolve it, with the mode the account will have (`AccountConfig.IncomingTLS`, `IncomingHostPort`). The GUI sends `ProbeRequest.TLSMode` from its formConfig. The TUI and the page send `ProbeRequest.Account` (their AccountEdit), which the daemon turns into the account the way EditAccount does (`Server.editedConfig`). `tlsModeForHost` (plain on a port of no convention) and autoconfig's `smtpModeForHost` are gone. A failure names the server and mode (`IMAP 127.0.0.1:47993 (ssl): …`). With several servers tried (the autodetect's guesses), `ProbeResult.Tried` lists each one and the error is the form's server's, or, with no server typed, the one that got furthest (`probeReach`: sign-in refused > answered > nothing listening > no such name). The GUI's Test tries the form's server alone and silences a running autodetect. Tests: mailcore probe_test.go (five tests, one checking for a TLS ClientHello on the wire), mailui accounttest_test.go (the form's Test headless, the note per store, the failure list).
- **Sizes:** the password question 620x600 (was 620x800, its choices scroll), Settings 960x640 (was 960x900), the main window 1200x700 (was 1280x800; tray.go too). The Educate page pins its picture only at about 840 high, which no 768-line screen gave anyway. TestEducateFitsSettings keeps 960x900 as "a tall screen's" size.
- **Account saved** names the store actually chosen (passwordKeptNote). The form's OAuth note no longer claims "locked with your passphrase".
- **OAuth:** Google's revocation endpoint is out of oauthServer. TestOAuthNeverRevokes: no endpoint for either provider, a Revoke makes no request, and no Revoke call in mailcore.
- **Known tests:** TestPrintJobWritesTheMessage passes. Its "A4 turned takes more pages" check was the face's property, not the job's, so it was dropped (4e230a1; R196 noted, goframework 61fc907). TestEducateFitsSettings (only the 9th tick wraps at 960x900) and TestEducateIsOnePicture (465 > 460) still fail, both on font metrics after R226. Left for the owner's font look.
- **Driver:** the Attach chooser takes the typed path on Return (R242). The Test step checks `IMAP 127.0.0.1:47993 (ssl)`, and the saved step checks that the note names the plain file. R240: the driver aims at no menu button, so nothing to drop.
- **Gate run 11 (full: tests, build, vm): FAIL on tests only**, the two font-only Educate tests. **VM 38/38 ok**, build ok. The main window opens 1204x727 and settles at 1200x700.

## The TUI's folder cursor, and the gate's PASS, 2026-11-15 (89b6075)
- e2e TestSmoke's "terminal UI: the Archive folder shows the message moved" was flaky (1 in 4 under -race). The cause was in the app: `reloadFolders` (mailtui/tui.go), which runs on every Changed, Fetched or Synced event, put the folder list's cursor back on the open folder. The events after a move come once the daemon has synced it, often after the server already has the message, so one landing between the click on Archive and Enter took the cursor back and Enter reopened the Inbox. A person moving through the folders as mail arrives hit the same thing. Now the cursor stays on its row while that row exists. The timeout was not the cause and is unchanged. Test: mailtui TestARefreshKeepsTheFolderCursor (fails without the fix). `go test -race ./e2e/` passed 6 of 6 under load 4 to 10.
- **Gate run 12 (full): PASS.** Tests ok (the Educate tests fixed in 7dadf91), build ok, VM 38/38.

## No window-menu button on any window, 2026-11-15 (1277f6a; the owner: no suite app shows it)
- Open already called noWindowMenu (Application.SetHideWindowMenu: app-wide and pinned, look.json does not undo it), but only once Mail was built, so the main window's first screen (Start: "Connecting to comms-maild…", or why not, with Retry) had the button. Start now calls it, and every other window opens through mailui's newWindow (theme.go), which calls it before NewWindow: Write, Settings, the tag editor, Filters, Import, the account form, the message source, the passphrase windows, the tray's reopened main window. shot.go's headless pictures are left as they were.
- Tests: TestNoWindowMenuWhileConnecting, TestADialogOnItsOwnHasNoWindowMenu (headless, desktop-ui's frame forced, a layout asking for the button; both fail without the change); TestNoWindowMenuButton and TestNoWindowMenuOutlastsLookJSON still pass. e2e/smoke/vm.py checks no "Window Menu" on the accessibility tree (main window, account form); under sway the desktop draws the frames, so in the VM it passes trivially (the notes say so).
- The pre-try gate: tests and build ok; the VM's first run failed at "Write a new message; Send sends it" (Send clicked while the To field's suggestion list was still open; the Write window stayed, and the later GUI steps waited on it), the second run passed 40/40. A flake to watch: the step could close the suggestions (Escape) before Send.


## The TUI and the web UI in step with the signed-off window, 2026-11-17 (parity round)
The owner signed the window off; the terminal and the web page now do more of what it does, each in its own medium. The three-way table and the owner's questions: the coordinator's scratchpad, `parity/comms-mail.md`.
- **Shared, the window identical:** `mailcore/wording.go`: `PasswordKeptNote` and `ProbeFailure` (moved from mailui/account.go, which now calls them; same words).
- **TUI:** Test connection fails in the window's words, each server tried on its line; adding an account says where its password went; the window's folder and message menus as palette commands (Ctrl+K; no new keys): Mark Folder Read, New Folder…, New Subfolder…, Rename Folder…, Delete Folder…, Compact Folder, Mute Thread, Add sender to VIP (mailtui/folders.go); the window's keys a terminal has too: Ctrl+F search, Ctrl+U the source (list and reader), # delete (the list; the reader's viewer keeps # for line numbers), e read; help text.
- **Web UI:** Folder… beside the folders (the same folder actions), the reader's Mute thread, Add sender to VIP and Source (Mail.Source, a dialog), Accounts › Where passwords are kept…, Test and Account saved in the window's words, keys Ctrl+F, Ctrl+U, Ctrl+Z, #, e; help text. Bundle rebuilt with build.sh (the committed one first rebuilt byte for byte).
- **Tests:** mailtui TestTheWindowsMenusAndKeys, TestATestThatFailsSaysTheServersTried; mailwui TestThePageHasTheWindowsMenus. The gate's vm.py: a TUI step (Ctrl+U source, the palette's Mark Folder Read) and a web step (Folder… makes Receipts on the server, Source shows the message, Mute thread).
- **Not done, for the owner** (questions in the parity file): the TUI/WUI letter keys (mutt's and aerc's) against the window's (C, M, S, J, N/P, T); send/draft keys (TUI Ctrl+S sends where the window's Ctrl+S keeps a draft; Ctrl+Enter is Enter to a terminal; Ctrl+P is the window's Print); the scope of the window's settings, view options, tags, server search, invitations, print and save-as, Empty Trash, move folder, the Security tab; the window's own help listing keys it does not handle (F5, Ctrl+N, Ctrl+L, F7/F8: a GUI change, not made).
- **Checks:** vet ./... on linux, windows, darwin, freebsd; mailtui, mailwui tests; the pre-try gate **PASS** (tests ok, build ok, VM 42 of 42 steps); the new TUI and web screenshots looked at (the palette's Mark Folder Read, the Source views, the Folder… menu).

## Parity round 2: the owner's answers, 2026-11-18 (1225987..)
The owner answered every round-1 question (coordinator's scratchpad, `parity-brief-2.md`; the three-way table's "Round 2" part in `parity/comms-mail.md`). The TUI and the page are the signed-off window, each in its medium.
- **The one GUI change approved:** `mailui/keys.go` ShortcutHelp: F5, Ctrl+N, Ctrl+L, F7/F8 out (no code handles them); e, d, t, a, Shift+R, Ctrl+Shift+R, Ctrl+Z, Ctrl+P in; docs/mail.md's table likewise (1225987). It still lists "Ctrl+R Reply", which no code handles either (not in the approved list: a question).
- **Shared, the window identical (its tests pass):** `internal/secwords` (every word of the Security tab and the chips, as marked lines; `Tab` for text media), `internal/mailprint` (the printed layout, `WritePDF`, `EMLFileName`), `internal/mailwords` (invitation words, Filters' words and `BuildRule`/`RuleTests`/`RuleDos`, Import's words, the Open HTML page), `internal/educate` (Educate's steps, problems, ports; mailui/educate.go converts them for its picture).
- **TUI (mailtui, rewritten):** the window's keys only (keys.go): no mutt/aerc keys, the viewer's letters unbound, terminal-ui's Ctrl+Z suspend and Ctrl+C quit unbound (Ctrl+L redraw kept: a question). Without the kitty keyboard protocol (`App.Terminal().Capabilities.KittyKeyboard`, terminal-ui's probe; no framework gap) Alt+Shift+R, Alt+, Alt+Tab, Alt+Enter do what the terminal cannot send, listed in Keys only then. Title bar Menu/Fetch/Write/Search; the Mail tab (folder pane as the window's, list, reading pane, Vertical or Classic) and message tabs (Ctrl+Tab, Ctrl+W); reader tabs Message/Security/Source/Markdown, invitations, attachments, Open HTML; folder and message menus (Shift+F10); Search dialog with the server; Settings' six tabs (settings.go), Import, the rule editor, Keys and Passwords pages; Write with Security, × per file, suggestions, autosave; Print as a PDF (print.go); Light (default) or Dark in `comms-mail-tui.json` beside mail.json (prefs.go).
- **Web page (mailwui, the fork's commits eeec3a6, 1d22d72):** the same, in a browser: the window's keys with preventDefault, the in-page tab strip, menus (menu.ts), Settings with Educate (`GET /mail/educate`), `GET /mail/security|markdown|open|print|eml|invite|rules`, `POST /mail/rule` (Origins). Secrets never stored in the browser (localStorage holds only `comms-mail-view`: theme and view options); a key backup and a .p12 go over the page's authenticated WebSocket only, the backup's bytes zeroed after the download starts.
- **Tests:** mailtui's 20 tests for the window's keys and parts (incl. Alt+Enter only in a legacy terminal); e2e TestSmoke drives the new keys (Ctrl+, and Ctrl+Enter kitty-encoded: terminaltest answers the probe); e2e/smoke/vm.py's TUI and web steps rewritten (Menu, message menu, Source, Security, Search, Settings, Dark, Educate, folder menu with Empty Trash, Move to via the menu).
- **Questions for the owner:** the GUI help's Ctrl+R; the TUI's Menu › Keys and the page's Menu › Keyboard shortcuts (the window shows no keys list); the TUI's Ctrl+L redraw; the page's Print opening the PDF in a tab; Open HTML in the page getting remote images through comms-maild (the window's browser loads them itself); the page's Import taking typed paths.
- **Checks:** vet of mailui, mailtui, mailwui, internal/..., e2e, cmd on linux, windows, darwin, freebsd; mailtui, mailui, internal tests; e2e TestSmoke on the host. **The pre-try gate: tests ok and build ok (run 3), VM 44 of 44 steps ok (run 4) → PASS.** Runs 1-3's VM failures were the driver's: the web Educate step clicked its topic before it was drawn; the folder menu waited for Move Folder To on Junk (a folder of the account's, which has none: now checked on Receipts); the TUI's Settings tabs: Ctrl+Tab never reaches the TUI in desktop-ui-sample-terminal, so the step goes as the window's tab bar is used (Shift+Tab to the bar, Right, Tab), which the TUI now does (the tab bar a focus stop, the first tab's table focused on open). TUI and web screenshots looked at (main, read, menus, Settings › Appearance Dark, Educate, folder menu).
- **Ledger:** R314 (terminal-ui-widgets List/Table extended selection; the TUI's workaround: mailtui/tui.go `picked`, `extend`, `selectAll`), goframework 10fc2f2. The TUI's Save As and Print pick a folder, then the name (no save mode in terminal-ui-widgets' FilePicker: R313's ask covers it).

## Parity round 3: the owner's answers, 2026-11-18
The owner answered round 2's questions (coordinator's scratchpad, `parity/owner-answers-2026-11-18.md`; the table's "Round 3" part in `parity/comms-mail.md`).
- **TUI:** Alt+X quits (every suite TUI; the window has no Alt+X), with Ctrl+Q, the window's; terminal-ui's Ctrl+L redraw unbound (Ctrl+C quit and Ctrl+Z suspend were already); both from the starting screen on (`terminalKeys` in mailtui/keys.go, called by NewStarting and bindKeys). Menu › Keys removed (the window shows no keys list): the Alt fallbacks of an older terminal stay, the Menu names Alt+, there.
- **Web page:** Menu › Keyboard shortcuts, its dialog and text removed; bundle rebuilt with web/build.sh (the committed one rebuilt byte for byte first).
- **The one GUI change approved (answer 21):** `mailui/keys.go` ShortcutHelp: "Ctrl+R Reply" out (no code handles it).
- **No change:** the page's Open HTML gets remote images through comms-maild (answer 22).
- **Documented (answer 25):** docs/mail.md › Keyboard: the TUI's keys, and the page's accepted limits (no Quit, typed Import paths, Print as a PDF tab, downloads under the browser's permissions). README's TUI line no longer says "? lists the keys".
- **Tests:** mailtui TestTheWindowsKeysOnly (Ctrl+C, Ctrl+L do nothing; app.redraw and app.suspend keyless; app.quit on Ctrl+Q and Alt+X), TestAltXQuits, TestTheMenus (no Keys), TestAltEnterSendsOnlyInAnOldTerminal (the Menu's Alt+, only in a legacy terminal); mailwui TestThePageIsTheWindow (no dlg-help, no "Keyboard shortcuts"); e2e TestSmoke ends with Ctrl+L, Ctrl+C (still running), then Alt+X (kitty-encoded); vm.py: the Menu without Keys, the page's Menu without #am-keys, the TUI's last step Ctrl+L/Ctrl+C then Alt+X.
- **Checks:** vet ./... on linux, windows, darwin, freebsd; `go test -race ./...` ok. **The pre-try gate: tests ok, build ok, VM ok → PASS** (run 1, the coordinator's scratchpad `parity/gates/mail-r3`). Screenshots looked at (the TUI's Menu: View, Notify, Settings, Quit, no Keys; the page in Dark).
- **Open:** none for this round. Without a keys list, an older terminal's Alt fallbacks (Alt+Shift+R, Alt+Tab, Alt+Enter) are said nowhere but the Menu's Alt+, (docs/mail.md has them).

## R314 adopted, 2026-11-18 (goframework terminal-ui-widgets 8466b40, 0fe6e31)
- **The TUI's extended selection is the list's own:** the message table and the cards are `widgets.SelectExtended` (a move or a click selects one row, Shift+Up/Down/Page/Home/End and Shift+click extend from the anchor, Ctrl+Up/Down/Home/End move without selecting, Ctrl+Space and Ctrl+click select or unselect one, Ctrl+A every row; Ctrl+Page Up/Down stay the tabs' switch). mailtui/tui.go `selectionChanged` keeps `picked` (the primary last) from `OnSelectionChange` and the other view (table or cards) in step; `showPicked` gives the widgets the selection back after a listing; `markReadAlone` marks a message read where it is selected alone (a click, a plain move, the program's setCursor), not as a selection grows over it. Gone: `extend`, `selectAll`, `anchor`, `extending`, the keys mail.selectAll/extendDown/extendUp, rowStyle's Reverse mark (the list draws the rows selected).
- **Checks:** TestSelectingSeveral (Shift+Down and a delete of both, Ctrl+click, Ctrl+Space, Shift+click from the anchor, the cards in step, a plain move one alone, Ctrl+A); vet on linux, windows, darwin, freebsd; `go test -race ./...`; vm.py's new TUI step (Shift+Down "2 selected", Home one alone, Ctrl+A all shown) in a real terminal: the pre-try gate PASS (screenshot tui-selected: both rows drawn selected).
- **Next:** the TUI's Save As and Print could take terminal-ui-widgets' FilePicker save mode (R313, `ChooseSave`, 1e8b8c1) in place of folder-then-name.

## Save As and Print in the save dialog; owntheme, 2026-11-18
- Save As… (the message, .eml), an attachment's Save, and Print's Save
  as PDF… ask where in terminal-ui-widgets' file picker in its save mode
  (goframework R313; mailtui/reader.go chooseSave): the Downloads folder
  (else home) browsed, the name under the list chosen up to its
  extension, a question before a file there is replaced, a full path
  typed (/…, ~/…) taken as typed; written with WriteFileAtomic where the
  dialog says, as the window's Save As (no more numbered names for
  these; Save All and the settings backup keep chooseFolder and
  writeNew). TestSaveAsAndPrintAreTheSaveDialog.
- Settings › Appearance is terminal-ui-widgets/owntheme's page (R301),
  its note hidden, the words as before ("The look of comms-mail-tui:",
  Light, Dark), kept in comms-mail-tui.json's dark as before; the start
  and applyTheme use owntheme.Theme.

## Save All and the key's backup as the window's, 2026-11-18 (the owner)
- The owner: the TUI's Save All and the settings backup do exactly what
  the GUI does. Read from mailui: Save All (mailui/reader.go
  saveAllAttachments) collects the attachments, then asks for a folder
  (FileOpenFolder) and writes each there under its own name with
  WriteFileAtomic, over a file of that name (no question, no numbered
  name), two of one name in the message numbered (uniqueFileName). The
  backup (mailui/ownkeys.go backupButton) is a save dialog (FileSave) in
  the home folder with the backup's name, written with os.WriteFile 0600,
  the data cleared after or on cancel.
- The TUI now does the same: mailtui/reader.go saveAll (collect first,
  then chooseFolder, WriteFileAtomic, uniqueAttachName with vfs.AutoName);
  mailtui/settings.go saveBackup (terminal-ui-widgets' save dialog from
  the home folder, the backup's name under the list; its question before
  a file there is replaced is the picker's own, which the GUI's dialog
  does not ask: see the questions). writeNew is gone.
- The WUI does not apply: the page hands both to the browser's downloads.
- goframework terminal-ui-widgets bcb35f6 (a full path and ~ work by
  default on an os.DirFS: chooseSave's SetSystemRoot("/") dropped) and
  45537e3 (the save name is SetFileName: chooseSave and saveBackup).
- Checks: TestSaveAllAndTheBackupAreTheWindows (over a file there, two of
  one name numbered, the backup in home 0600, replaced after the
  question, the data cleared); e2e TestSmoke's new TUI step (Save All in
  Downloads over an older notes.txt); vet on four systems; -race ./...;
  the pre-try gate.
- Questions for the owner: the GUI's Save All and Save As start in
  os.TempDir() (the TUI starts in Downloads, else home); the GUI's save
  dialog never asks before replacing a file, the TUI's always does.

## GUI saves start in Downloads and ask before replacing, 2026-11-18 (the owner; goframework R329)
- Answers the two questions above. f3a56cf: Save As of an attachment and
  Save All (a folder pick) started in os.TempDir(), Save message as and
  the key backup in home; all four start in `widgets.SaveFolder()`
  (Downloads, else home), as the TUI's do (mailui/reader.go, print.go,
  ownkeys.go).
- The toolkit's save dialog now asks "<name> is there already. Replace
  it?" before taking a file that is there (desktop-ui-widgets d8e6b9c, the
  framework's default for every app); the desktop's own dialogs ask by
  themselves. Save As given a folder still writes the attachment's name in
  it without asking (OnPick's join), as before.
- Checks: TestMailAttachmentSelectOpenSaveAs (both dialogs start in
  SaveFolder; Save As over a file there: No keeps the file and the dialog,
  Yes replaces it); vet on four systems; `go test -race ./...` passes
  whole; the pre-try gate PASS (2026-11-18).
- Follow-up (the coordinator, 2026-11-18): the TUI's pickers start where
  the window's save dialogs do, by one rule in the framework:
  mailtui `downloads()` is `userdirs.SaveFolder()` (goframework
  xtend-user/userdirs: the Downloads folder the desktop names, in the
  user's language, else home); isDir gone. TestThePickersStartInTheNamedDownloads.
  Gate PASS (2026-11-19).

## Print without desktop-ui in the terminal and web UIs (goframework R334, 2026-11-19)
- internal/mailprint lays a message out in any `Face` (Advance, Wrap,
  Height, Draw). WritePDF (the TUI's Save as PDF, the WUI's /print) draws
  it in `PDFFonts`: graphics-paint2d-glyphs' `Face` over GoFramework UI
  Regular and Bold (graphics-fonts' WOFF2, decoded once), written with
  graphics-pdf's Writer directly. Layout, DrawPage, Page, A4, Title are
  shared; the window's job (printJob, printFonts, printPage) moved to
  mailui/print.go, on desktop-ui's faces and desktop-ui-print as before.
- Neither comms-mail-tui nor -wui links a desktop-ui package now: TUI
  14.91 to 14.36 MB, WUI 14.37 to 14.06 MB, the GUI 39.97 to 40.02 MB
  (both faces' code). mailprint itself was 2.19 MB of the TUI (12.72 MB
  without any print); the rest is the PDF writer (R335: its reader's image
  decoders) and the two faces.
- Checked: five sample mails written by WritePDF before and after: the
  same pages and lines (pdftotext -layout identical); the raw text
  differs only by 81 spaces the old PDFs lost (graphics-pdf took kerning
  under a unit as snapping: "AVTo"; fixed for exact runs, graphics-pdf
  740c69b); pages rendered alike but for missing characters, the face's
  .notdef in place of the toolkit's box. vet on four systems; the gate
  PASS (2026-11-19).

## The framework's own theme page and the adoption round (2026-11-19)
- **R218 adopted (90679ce):** Settings › Appearance is
  desktop-ui-widgets/owntheme's page (`prefsAppearance` is one line); the
  pick is desktop-ui's application level of the theme cascade
  (`ui.Options.Theme` at start, `Application.SetTheme` after), kept in
  `~/.config/comms-mail/comms-mail-gui-theme.json` (`mailui.ThemeFile`,
  `style.SaveThemeOverride`). With no file the window follows look.json,
  as it did before (not breeze6: see "For the owner" below). A pick an
  older comms-mail kept in mailui.json's `"theme"` moves to the file once
  at the next start (`mailui.StartTheme`), and mailui.json's field is
  cleared. Gone: effectiveAppearance, setOwnTheme, keepOwnTheme (the
  OnLookChange re-apply), the page's own copy. cmd/comms-mail starts with
  no Look of its own (the toolkit reads and watches look.json) unless
  `-light`. The page adds owntheme's Icons picker under the shades and
  Use the shared theme row. Tests: TestAppearanceTabGivesCommsMailItsOwnTheme
  (on the file), TestStartThemeMovesTheOldPickOnce (no file, the move,
  a kept "" wins, the start over a dark look.json), TestMailViewLightKeepsItsOwnTheme,
  TestSettingsLayout (owntheme's "Icons" label allowed); vm.py's
  Appearance step checks the new file.
- **R102 (optional) adopted in mailui:** its TestMain runs
  `platformtest.Isolate(dir)` and then `mailcore.IsolateTestEnv(dir)` (the
  same folder layout; the mail variables, no bus, no resolver, no
  secretvault over it). mailcore keeps IsolateTestEnv: it is mail-only and
  mailcore links no desktop-ui. mailtui and mailwui link no desktop-ui.
- Nothing to adopt: R135 (search.go is the message search dialog, no
  command set or palette); R134 (the composer is a plain TextArea, no
  format buttons); R282 (no restore action in Trash: Move to is the
  way back); R248 (vm.py has no fits_or_resize-style workaround; the
  first window is checked strictly by `gui.fits`); R196 (TestPrintJob*
  pass).
- **For the owner:** the suite rule says Breeze light (breeze6) is every
  app's default; comms-mail with no pick kept still follows look.json, as
  before this round. Making it breeze6 is a one-line default in
  StartTheme (as comms-chat-team's gui.StartTheme), not done unasked.
- Checks: vet on linux, windows, darwin, freebsd; `go test -race ./...`;
  the pre-try gate (below).

## Destructive questions default to No (goframework R211, 2026-11-20)
- **3b21306**: in the GUI (mailui), Empty Trash?, Delete folder?, Remove
  account?, Remove tag, Delete rule, Remove <key>? and Forget the saved
  passwords? take `widgets.DefaultButton(widgets.ResultNo)`; in the TUI
  (mailtui) the six of those it asks (all but Forget the saved
  passwords), terminal-ui-widgets' `DefaultButton(1)` (No, or Keep it); in the page (mailwui/web/src),
  `confirmChoice(..., def)` draws the default primary and focuses it,
  `confirmLoss` for these. Left as they were: the write window's Save
  as a draft? (Yes keeps the work), Open link?, the first run's
  question, keys' place change (nothing is lost). Tests: mailui and
  mailtui TestDestructiveQuestionsDefaultToNo; the gate's page step
  opens Delete Folder… on Receipts, waits for No focused, Enter keeps
  it. The bundle rebuilt with web/build.sh (the framework's TypeScript
  client renamed some minified names since the last build).
- Rechecked this round: R135 (no command palette; search.go is the
  message search), R134 (the composer is a plain text area with no
  format buttons), R282 (no restore action in Trash), R218/R102 as in
  90679ce.
- Checks: go test -race ./...; vet on linux, windows, darwin, freebsd;
  the pre-try gate PASS. Its Settings › Appearance step (90679ce's)
  failed at first: NeXTSTEP Night's row in owntheme's table, which
  lists every theme, was clicked where its box said, out of view, and
  nothing was picked; it is picked by its AT-SPI action now, as
  office-calculator's gate does.

## The gate and the TUI smoke on the framework's helpers (goframework R254, R255, R236; 2026-11-20)
- **R236 (2d03011)**: e2e/tty_test.go's copy went; the smoke drives the
  TUI through goframework.io/app-plugin/apptest/terminal (started on the
  parent test, each step through `tui.In(t)`, keys by name), button and
  clickRight functions over it.
- **R255 (a0162f9)**: the gate's first-window step checks `gui.asked`,
  the size comms-mail asked for, within the screen, then the settled
  window as before.
- **R254 (a0162f9)**: the account form's password field is clicked where
  its (now clipped) box shows, else reached by Tab when told offscreen;
  its box and states are noted in the gate's report.
- Checked: go test -race ./e2e/; vet on linux, windows, darwin, freebsd;
  the pre-try gate PASS (the password field was told offscreen, its box
  [12, 564, 556, 30] not showing, so Tab reached it; asked 1200x700).

## The system's resolvers, Microsoft's issuer template, Empty Trash's focus (goframework R212, R213, R350/R352; 2026-11-20)
- **R212 (53a9252)**: the DNS checks and the account discovery ask the
  system's resolvers through networking-dns (dns.NewSystemClient:
  resolv.conf on Unix, the adapters' servers on Windows, in order);
  COMMS_MAIL_DNS still names one server; none, Go's own lookups.
  resolverAddr went. TestCheckDomainAsksCOMMS_MAIL_DNS.
- **R213 (8187850)**: Microsoft's Server names the issuer template
  https://login.microsoftonline.com/{tenantid}/v2.0; acceptTenantIssuer
  went. TestOAuthMicrosoftTenantIssuer (loopback provider only).
- **Gate**: Empty Trash in the window's folder menu asks with No the
  default; No shows its focus as the question opens (checked whatever the
  look draws: No's pixels change when Tab takes the focus to Yes, and
  Yes's then), No keeps the trash. The vault window's question
  (mailui/vault.go, Forget the saved passwords?) is not reached by the
  gate (its accounts keep passwords in a plain file).
- R256: no test relied on the old menu-letter rule. R267: no caption
  label of ours sets its own ink.
- Seen once: e2e failed in a whole run beside a gate (passed alone).
- Checks: go test -race ./...; vet on linux, windows, darwin, freebsd;
  pretry.py comms-mail PASS (gate16).

## The Windows 11 smoke in the pre-try gate (2026-11-20)
- `python3 ~/go/src/goframework.io/tools/pretry.py comms-mail --steps w11`
  (or `--steps all`; the default stays tests, build, vm): smoke.json's
  "w11" entry builds comms-maild, comms-mail and comms-mail-wui for
  windows/amd64, and e2e/smoke/w11.py drives them in the w11 VM
  (goframework's tools/pretry_w11.py: an agent in the desktop session,
  UI Automation, keys, clicks, pictures). No mail server: the fresh
  home's .config\comms-mail\mail.json holds one account (plain secret
  store), so nothing is fetched. comms-maild starts (47784), the GUI
  opens with the account listed and fits the screen; Settings (Ctrl+,) ›
  Accounts › the account's row › Remove asks "Remove account?" with No
  focused, Enter keeps the account (listed, still in mail.json); asked
  again, No shows its focus (the Tab-diff: No 82, Yes 88 pixels) and No
  keeps it; the web page opens in w11's Edge (headless). PASS.
- Seen on Windows, not failures (notes in the report): the main window
  opens 1200x700 where Windows cascades it (52,52 or 64,61), not centred,
  its bottom up to 9 px under the taskbar (the VM's work area is 752
  high); Settings opens 962x672 at 137,121, its bottom (and its Close
  button's lower edge) about 40 px under the taskbar. Account Central's
  Remove account… did not show on picking the account in the folders
  while nothing was fetched, hence Settings.

## The owner's answers (2026-11-20, evening)
- **Breeze light by default (7ccb99a):** with no theme picked comms-mail
  starts in breeze6 (mailui.DefaultThemePack), a dark look.json
  notwithstanding; a kept pick wins; "Use the shared theme" (a kept {})
  follows look.json. This replaces the earlier "follows look.json"
  default noted above.
- **Destructive questions keep the action's accent (940b2e0):** No (or
  Keep it) stays the default (focus, Return), Yes is drawn as the main
  action: GUI confirmLoss (mailui/confirm.go), TUI keepActionAccent
  (mailtui/folders.go), the page's confirmChoice(…, def, accent). The
  framework's DefaultButton moves the accent to the default
  (desktop-ui-widgets messagebox.go actionButtons; terminal-ui-widgets
  Confirm): workaround kept, a framework row asked.
- **R359 (decd598):** desktop-ui-widgets 0a6a569 keeps the accepting
  button Primary with Default = No: the GUI's workaround (confirm.go)
  went; the TUI's keepActionAccent stays until R363. Seen in the gate's
  gui-empty-trash-asked (Yes accented, No with its ring); pretry.py
  comms-mail PASS (gate18).
- **R363 (de4088f):** the TUI's destructive questions take
  terminal-ui-widgets' PrimaryButton(0) and DefaultButton(1);
  keepActionAccent went. **R368:** the file pickers' "Replace it?" opens
  on No now; no test or gate step of ours answers it with Return alone
  (mailui's TestSave... presses Yes/No by name). pretry.py comms-mail
  PASS, desk and w11 (gate19).
- **R370 (2026-11-21):** no owned dialog window without a title bar in
  the GUI at its sizes: Settings and the other windows are windows of
  their own (no owner), so Windows' frame (R364: no icon; UI Automation
  still lists the system menu, for Alt+Space); the file chooser is an
  overlay where it fits. The w11 smoke notes Settings' frame. R368: the
  TUI tests that answered "Replace it?" with Enter now choose Yes
  (Shift+Tab, Enter). pretry.py comms-mail PASS, desk and w11 (gate26).

## R179: the faces (the owner's "Yes, re-record", 2026-11-21)
- Nothing of this app's to re-record: no golden or test screenshot of its
  own changed by GoFramework UI and Code. Its tests pass as they are and
  again with the bundled faces alone (GOFRAMEWORK_DESKTOP_UI_SYSTEM_FONTS=0
  in the env -i).

## comms-maild install on SupportsIn (goframework R173, R183; 2026-11-22)
- **5e52ea0:** the user service is asked as the system's manager can run
  it, told by manage.SupportsIn(ScopeUser) before anything is made:
  restarted after a failure but not after exit 3
  (RestartPreventExitStatus []int{ensure.ExitAnother}) where both are
  supported (systemd); not restarted where the manager restarts nothing
  for a user (the Windows Run key, cron's @reboot) or cannot tell exit 3
  apart (launchd). systemd's Extras, the launchd case and the retry after
  ErrUnsupported went.
