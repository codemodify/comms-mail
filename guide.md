# comms-mail: first steps

A mail client: your folders, your messages in threads and a preview, over
IMAP or POP3 to receive and SMTP to send. Gmail, Microsoft 365 and
Outlook accounts sign in through your browser. Your mail is kept on disk,
so it is there when the network is not. The window, the terminal and the
browser show the same mailbox and may be open at once.

## starting it

- **In a window:** pick **Mail** in your desktop's menu, or run
  `comms-mail-gui`.
- **In a terminal** (or over SSH): **Mail (terminal)** in the menu, or
  `comms-mail-tui`. `Ctrl+Q` or `Alt+X` quits it.
- **In a browser:** run `comms-mail-wui &`, then `comms-mail-wui open`,
  which opens `http://127.0.0.1:47785/`.

Behind them runs `comms-maild`, the daemon: it alone talks to the mail
servers and keeps the cache, and each UI starts it when it is not
running. To have it start at every login: `comms-maild install`
(`comms-maild uninstall` undoes it).

## first things to do

1. **Add your account.** On the first run you are offered **Add account**
   (later: Settings › Accounts). Type your address and press **Find
   settings**: comms-mail finds your provider's servers and shows them to
   confirm or edit. For Google or Microsoft, press **Sign in with
   Google** (or Microsoft) and finish in your browser.
2. **Get your mail.** Press **Fetch** in the title bar. Pick a folder on
   the left, then a message in the list to read it in the preview.
3. **Write a message.** Press **Write** (or `c` in the message list).
   `Ctrl+Enter` sends it, `Ctrl+S` keeps it as a draft.
4. **Reply and tidy up.** With a message chosen: `r` replies, `Shift+R`
   replies to all, `f` forwards, `a` archives, `#` deletes. `Ctrl+Z`
   takes the last move or delete back.
5. **Find a message.** `Ctrl+F` opens Search.

## where your data lives

Your accounts are in `~/.config/comms-mail/mail.json` (only you can read
it), and the cache of your mail in `~/.data/comms-mail`.

## keys

The same keys in the window, the terminal and the browser. The letters
work in the message list, not while you type in a text field.

| Key | Does |
| --- | --- |
| `n` `p` | next, previous message |
| `e` | open the message in a tab of its own |
| `r` | reply |
| `Shift+R` or `Ctrl+Shift+R` | reply all |
| `f` | forward |
| `c` | write a new message |
| `m` | mark as read |
| `s` | star, unstar |
| `t` | tag the message |
| `a` | archive |
| `j` | junk |
| `#`, `d` or `Delete` | delete |
| `Ctrl+Z` | undo the last move or delete |
| `Ctrl+F` | search |
| `Ctrl+P` | print the message |
| `Ctrl+U` | the message's source |
| `Ctrl+,` | Settings |
| `F10` | the menu |
| `Shift+F10` or the Menu key | the menu of what has the focus |
| `Ctrl+Tab` `Ctrl+Shift+Tab` | the next tab, the tab before |
| `Ctrl+W` | close the tab |
| `Ctrl+Q` | quit |
| `Escape` | close a popup or dialog |

While writing a message: `Ctrl+Enter` sends it and `Ctrl+S` saves it as a
draft. In a terminal without the kitty keyboard protocol, `Ctrl+Shift+R`,
`Ctrl+,`, `Ctrl+Tab`, `Ctrl+Shift+Tab` and Write's `Ctrl+Enter` are also
on `Alt` with the same key. In the terminal, `Alt+X` quits too.

## help

- Each program prints its options with `--help`, for example
  `comms-mail-gui --help`.
- [`README.md`](README.md), and [`docs/mail.md`](docs/mail.md) for
  every feature in detail.
- The source: https://github.com/codemodify/comms-mail
