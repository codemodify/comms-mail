package mailtui

import "github.com/codemodify/comms-mail/mailcore"

// helpText is the help screen (? or F1): every key, mutt's and aerc's
// where they have one.
const helpText = `The list
  j k  Up Down       the next and the previous message
  g G  Home End      the first and the last
  Enter  e           read it
  Tab                the folders, or the messages
  c                  the folders (Enter opens one)
  /  Ctrl+F          search this folder; \ every folder; Escape clears
  $  F5              get messages
  m  C               write a message
  r  R  f            reply, reply to all, forward
  d  Delete  #       delete
  a                  archive
  !                  junk
  s                  move to a folder
  u  Ctrl+Z          undo the last delete or move (for a few seconds;
                     the window and the web page offer the same Undo)
  N                  read or unread
  F                  star
  A                  accounts: add, edit, remove, sign in with Google
                     or Microsoft, where passwords are kept
  Ctrl+U             the source
  Ctrl+K             every command, by name; the window's menus too:
                     Mark Folder Read, New Folder…, New Subfolder…,
                     Rename Folder…, Delete Folder…, Compact Folder,
                     Mute Thread, Add sender to VIP
  q                  quit

Reading
  Space  b           a page down, a page up
  j k                a line down, up
  /  n  N            search the text, the next, the previous match
  w                  wrap long lines or not
  J  K               the next and the previous message
  h                  the HTML part as text, or the plain part
  v                  the attachments: save one or all, or open one
  E                  check a signed message, open an encrypted one
  S  Ctrl+U          the source
  r  R  f  d  a  !  s  F  u   as in the list
  q  Escape          back to the list

Write
  Tab  Shift+Tab     the next and the previous field
  Ctrl+S             send
  Ctrl+P             keep it as a draft (in Drafts: Enter goes on)
  Ctrl+O             attach files (Space marks several)
  Ctrl+R             take an attachment off
  Ctrl+L             the address book, for the address being typed
  Escape             close (asking first, when something is written)

comms-mail-tui shows what comms-maild has, as the window does: both may
be open at once, and agree.`

func (u *UI) showHelp() {
	u.showText("Keys · comms-mail "+mailcore.Version, helpText)
}
