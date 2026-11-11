# Handover: comms-mail (as of 2026-11-09, commit 9a2fd82)

For whoever picks this up next, a Claude session or a person: what this
is, the rules the owner set, how to build and check it, where it stands,
and what comes next. Read this first, then [README.md](README.md),
[docs/mail.md](docs/mail.md) (the long, per-feature version),
[docs/testing.md](docs/testing.md) (the mail safety rules) and
[goframework-gaps.md](goframework-gaps.md). The suite's rules are in
`~/go/src/github.com/codemodify/CLAUDE.md` and its status in
`suite-handover.md` beside it.

> **Since 2026-11-09 goframework-gaps.md is retired** (its last version is at
> bb1c695; a "goframework-gaps.md #N" in the code or the docs means that file).
> What comms-mail needs from the framework, and what it still has to adopt,
> is in the framework's one ledger, `/home/user/go/src/goframework.io/app-requests.md`.
> New needs go by message to the framework session, with a row added
> there (../CLAUDE.md, "The loop"). Read every "log a gap in
> goframework-gaps.md" below that way.

## What it is

A desktop mail client for Linux in Go, Thunderbird-shaped: folder tree,
thread list, message preview. IMAP (IDLE, QRESYNC, CONDSTORE) or POP3 in,
SMTP out, OAuth for Google and Microsoft, an on-disk cache, an offline
outbox, threading, tags, filters, smart folders, full-text search,
calendar invitations, PGP and S/MIME, sender checks and a Security tab.
It is split in two processes that talk NDJSON JSON-RPC 2.0 over a Unix
socket (0600 in a 0700 folder, checked by the kernel's peer credentials
through goframework's `connections.PeerOf`, with a lock file):

- `comms-maild`, the daemon: the only process that speaks IMAP, POP3,
  SMTP or OAuth and touches the cache. It links no GUI code.
- `comms-mail`, the window and the tray item. It never connects to a mail
  server.
- `comms-mail-demo`: both in one process, over a temp socket, against a
  seeded in-memory store.

The UI was ported from uitoolkit to goframework.io's desktop-ui on
2026-10-23 (fe30fcf). The mail code was not ported: it is still the
app's own, on the standard library and a few third-party modules (see
"Framework modules" below).

## Where the code is

| Path | What |
| --- | --- |
| `cmd/comms-maild`, `cmd/comms-mail`, `cmd/comms-mail-demo` | the three binaries (`comms-maild install` / `uninstall` writes a systemd user unit or XDG autostart entry) |
| `mailcore/` | everything without a UI: `Store` and its backends (`memory.go`, `sqlstore.go` on SQLite with FTS5), accounts and config (`config.go`), MIME (`mime.go`, `mimeraw.go`), IMAP (`imap.go`, `imapc.go`, `utf7.go`), POP3, SMTP (`smtp.go`, net/smtp), OAuth (`oauth.go`), the protocol and socket server (`proto.go`, `server.go`, `sock.go`, `daemon.go`), filters, search, threading, tags, iCalendar (`ical.go`), HTML to text and Markdown, sender and domain checks (`sender.go`, `domaincheck.go`), keys and secrets (`keyring_*.go`, `vault.go`, `secretvault.go`, `pgp*.go`, `smime*.go`), imports from Thunderbird, KMail, Apple Mail and other clients (`import_*.go`) |
| `mailui/` | the three-pane window, the Write, account, settings and filter dialogs, the Security tab, the tray (`tray.go`), printing through the browser (`print.go`) |
| `internal/cms` | the app's own CMS (S/MIME), standard library only |
| `internal/svtest` | a fake secretvault for tests |
| `tools/testenv.sh` | runs a command with no display, a private D-Bus bus that starts no services, and temp XDG folders |
| `docs/` | `mail.md`, `tray.md`, `testing.md`, `security/` (the security primer, also as PDF and HTML), `screenshots/mail.png` |
| `email-clients-report/` | research: mail client layouts 1971–2026, 79 screenshots of about 70 clients. Many images are not freely licensed: keep it private |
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
5. **Gaps go in goframework-gaps.md**: what we need and why, what the
   framework does today (file:line), the workaround kept (file:line), a
   suggested API. New gaps go under **Open** as `### N. title`; an entry
   moves to the **Fixed** table only once the fix holds in our own use,
   with a line on how that was checked. If a fix does not hold, it goes
   back to Open with the same number. **Numbers are never reused**; the
   next free number is **#4**. (The "uitoolkit-gaps.md #N" cited in code
   and BACKLOG.md is the older file, in git history up to f8f7cdc.)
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
  never used), and one private `dbus-daemon` of their own
  (keyring_linux_test.go). internal/cms runs `openssl` locally.
- **The race:** `TestKeyringSecretService` fails under `-race` every time
  (twice today). The race is in the test's fake Secret Service: it calls
  godbus's `Conn.Export` from inside a method handler
  (keyring_linux_test.go:196) while the test goroutine exports too
  (:102); godbus v5.1.0's default handler is not guarded. Without
  `-race` it passes. Fix the fake (export everything up front) or move the
  keyring to system-dbus (below).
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
bin/comms-mail                        # the window
bin/comms-mail-demo                   # or both in one process, no account needed
```

The socket is `$COMMS_MAIL_SOCK`, else `$XDG_RUNTIME_DIR/comms-maild.sock`.
A real account lives in `~/.config/comms-mail/mail.json` (0600), the
cache in `~/.data/comms-mail`: never point a test or a scratch run at
them. Use temp XDG folders, as `IsolateTestEnv` does.

## Where it stands (2026-11-10)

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
- Open product work is in BACKLOG.md: Attach in Write is still a stub
  (mailui/compose.go:542), a move waiting for Undo is missing from its
  destination, no HTML engine (HTML is drawn as rich text, no CSS
  backgrounds or SVG), no spell check or HTML compose, IDLE only for
  Inbox, Sent and the folder showing, every message held in memory.

## Framework modules

**Used** (window side only): desktop-ui (style, widget, platform, layout,
a11y, diag), desktop-ui-widgets, desktop-ui-richtext, desktop-ui-icons,
desktop-ui-platform-all, desktop-ui-themes-all, desktop-ui-text-complex,
graphics-paint2d. The daemon, `mailcore`, uses networking-connections
(`PeerOf`, the socket's peer check, since 2026-11-10) and xtend-user.

**Could use, and doesn't yet** (each one replaces own code or a
third-party module; check its readme before adopting, and file a gap
where it falls short):

| Module | Would replace | Notes |
| --- | --- | --- |
| networking-smtp | mailcore/smtp.go (net/smtp, own LOGIN and XOAUTH2 Auths), the outbox's sending | STARTTLS or implicit TLS, PLAIN, LOGIN, OAUTHBEARER, XOAUTH2, pipelining, a `Queue` on vfs |
| codecs-text-email | message writing in mailcore (compose, reply, forward) | writes RFC 5322 and MIME. It does not read yet: ask for reading (its notes offer it), a gap |
| codecs-text-charsets | part of mime.go's golang.org/x/text decoding | 8-bit code pages only; multibyte charsets (ISO-2022-JP, GB18030, Big5) would be a gap |
| codecs-text-icalendar | mailcore/ical.go (1,027 lines) | invitations, recurrence through xtend-time |
| codecs-text-markdown | mailcore/markdown_render.go (Markdown to the rich-text subset) | markdown.go goes the other way (HTML to Markdown): no module for that |
| codecs-text-unicode | NFC for addresses and search | |
| auth-oauth2 (and auth-oidc) | mailcore/oauth.go (630 lines) | PKCE, refresh rotation, RFC 8414 metadata |
| data-sql | sqlstore.go's direct database/sql and migrations | keeps modernc.org/sqlite as the driver |
| data-search | search.go and the FTS5 table | from:, in:, has:, before: operators |
| networking-dns | domaincheck.go's golang.org/x/net dnsmessage client | TLSA, DNSSEC flag, DoT/DoH |
| system-dbus | keyring_linux.go's godbus (Secret Service), and the tests' fakes | would drop github.com/godbus/dbus from go.mod |
| cryptography-kdf-argon2 | vault.go's golang.org/x/crypto/argon2 | |
| codecs-image-webp | mailui/htmlview.go's golang.org/x/image/webp | |
| graphics-svg | BACKLOG's "SVG not drawn" in messages | |
| desktop-ui-print | mailui/print.go (printing through the browser) | settles the old uitoolkit-gaps.md #52 |
| config-json, vfs-statefile | config.go's own JSON load and save, UI prefs | |
| app / app-as-service, cliflags, system-service-* | cmd/*'s signal handling, `flag`, `comms-maild install` | |
| logging-*, xtend-errors | logfile.go | |

**Not in goframework at all** (gaps to file before writing more of our
own): an IMAP client, a POP3 client, an HTML engine for mail, IDNA
(sender.go uses golang.org/x/net/idna), OpenPGP (ProtonMail go-crypto),
S/MIME's CMS (internal/cms) and PKCS #12 (go-pkcs12). For PGP and S/MIME
networking.md says they are "a mail client's"; argue it in a gap if the
framework should still carry them.

## Checking for framework changes

When the owner asks "check for framework changes":

1. `git log 065d26a..` in ~/go/src/goframework.io (its notes), and
   `git log --since=2026-10-23` in each module folder (each is its own
   repo). Grep the notes (todo.md, networking.md, desktop-ui.md) for
   "comms-mail".
2. Rerun app-workspace.py, then build, vet on four systems and test
   against the new workspace.
3. Report what is ready to adopt. Adopt it when asked, then update
   goframework-gaps.md (Fixed rows, the "checked against" line).

The framework reads every app's gaps file with
`python3 ~/go/src/goframework.io/tools/app-gaps.py scan`; that is the
framework session's job, not ours.

## Next steps, in order (ask the owner before each)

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
   HTML view, IDNA.
6. **BACKLOG.md's items,** the owner's pick: a real attachment list in
   Write, the Undo move, toasts for status lines, icons still missing.
7. At the end of the session: update this file and comms-mail's row in
   `../suite-handover.md` (it already says "handover: yes").

## goframework round, 2026-11-11 (R65, R66, R68)
- 2824905: mailui imports desktop-ui/fonts/jetbrainsmono for the raw source, since JetBrains Mono is opt-in by import (R66). The card list's title, subject, date and snippet are lifted to 4.5:1 on the field and on a selected card (R68).
