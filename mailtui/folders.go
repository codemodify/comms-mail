package mailtui

import (
	"fmt"

	widgets "goframework.io/terminal-ui-widgets"

	"github.com/codemodify/comms-mail/mailcore"
)

// What the window does to folders and threads from its menus, which have
// no key there: here commands of the palette (Ctrl+K), in the window's
// words, through the same comms-maild calls (the owner signed the window
// off, 2026-11-17).

// folderCommands are the window's folder menu and message menu entries.
func (u *UI) folderCommands() []struct {
	name, title string
	run         func()
} {
	return []struct {
		name, title string
		run         func()
	}{
		{"mail.markFolderRead", "Mark Folder Read", u.markFolderRead},
		{"mail.newFolder", "New Folder…", func() { u.newFolder(false) }},
		{"mail.newSubfolder", "New Subfolder…", func() { u.newFolder(true) }},
		{"mail.renameFolder", "Rename Folder…", u.renameFolder},
		{"mail.deleteFolder", "Delete Folder…", u.deleteFolder},
		{"mail.compactFolder", "Compact Folder", u.compactFolder},
		{"mail.muteThread", "Mute Thread", u.muteThread},
		{"mail.addVIP", "Add sender to VIP", u.addVIP},
	}
}

// openFolder is the folder shown, when it is one the window's folder menu
// acts on.
func (u *UI) openFolder(what string) (mailcore.Folder, bool) {
	if u.folder.ID == "" || u.folder.Virtual {
		u.say(what + ": open a folder first")
		return mailcore.Folder{}, false
	}
	return u.folder, true
}

func (u *UI) markFolderRead() {
	f, ok := u.openFolder("Mark Folder Read")
	if !ok || f.NoSelect {
		return
	}
	u.say("Marking read…")
	u.async(func() (any, error) { return nil, u.cli.MarkFolderRead(f.ID) }, func(_ any, err error) {
		if err != nil {
			u.fail("Mark Folder Read", err)
			return
		}
		u.reloadAll()
		u.say("Folder marked read")
	})
}

// newFolder makes a folder in the open folder's account: at the top, or
// (sub) inside the open folder.
func (u *UI) newFolder(sub bool) {
	account, parent, title := "", mailcore.FolderID(""), "New Folder"
	switch {
	case sub:
		f, ok := u.openFolder("New Subfolder")
		if !ok {
			return
		}
		account, parent, title = f.AccountID, f.ID, "New Folder in “"+f.Name+"”"
	case u.folder.AccountID != "":
		account = u.folder.AccountID
	case len(u.accounts) > 0:
		account = u.accounts[0].ID
	default:
		u.say("No account yet: A adds one.")
		return
	}
	u.prompt(title+": folder name", "", func(name string) {
		u.async(func() (any, error) { return u.cli.CreateFolder(account, name, parent) }, func(_ any, err error) {
			if err != nil {
				u.fail("New Folder", err)
				return
			}
			u.reloadAll()
			u.say("Created " + name)
		})
	})
}

func (u *UI) renameFolder() {
	f, ok := u.openFolder("Rename Folder")
	if !ok {
		return
	}
	if f.Kind != mailcore.FolderCustom {
		u.say("Rename Folder: " + f.Name + " is the account's own; only folders of yours are renamed")
		return
	}
	u.prompt("Rename Folder: new name for “"+f.Name+"”", f.Name, func(name string) {
		if name == f.Name {
			return
		}
		u.async(func() (any, error) { return u.cli.RenameFolder(f.ID, name) }, func(_ any, err error) {
			if err != nil {
				u.fail("Rename Folder", err)
				return
			}
			u.reloadAll()
			u.say("Renamed " + f.Name + " to " + name)
		})
	})
}

func (u *UI) deleteFolder() {
	f, ok := u.openFolder("Delete Folder")
	if !ok {
		return
	}
	if f.Kind != mailcore.FolderCustom {
		u.say("Delete Folder: " + f.Name + " is the account's own; only folders of yours are deleted")
		return
	}
	widgets.Confirm(u.app, "Delete folder?", fmt.Sprintf("Delete %q and its messages from the server? This cannot be undone.", f.Name),
		[]string{"Delete", "Keep it"}, func(i int) {
			if i != 0 {
				return
			}
			u.async(func() (any, error) { return nil, u.cli.DeleteFolder(f.ID) }, func(_ any, err error) {
				if err != nil {
					u.fail("Delete Folder", err)
					return
				}
				u.reloadAll()
				u.say("Deleted " + f.Name)
			})
		})
}

func (u *UI) compactFolder() {
	f, ok := u.openFolder("Compact Folder")
	if !ok || f.NoSelect {
		return
	}
	u.say("Compacting " + f.Name + "…")
	u.async(func() (any, error) { return nil, u.cli.CompactFolder(f.ID) }, func(_ any, err error) {
		if err != nil {
			u.fail("Compact Folder", err)
			return
		}
		u.reloadAll()
		u.say("Compacted " + f.Name)
	})
}

func (u *UI) muteThread() {
	m, ok := u.current()
	if !ok {
		u.say("No message")
		return
	}
	tid := m.ThreadID
	if tid == "" {
		tid = mailcore.ThreadIDOf(m)
	}
	if err := u.cli.MuteThread(tid, true); err != nil {
		u.fail("Mute Thread", err)
		return
	}
	u.say("Muted thread")
	u.reloadMessages()
}

func (u *UI) addVIP() {
	m, ok := u.current()
	if !ok {
		u.say("No message")
		return
	}
	v, err := u.cli.PutVIP(mailcore.VIP{Address: mailcore.ExtractAddr(m.From), Name: mailcore.DisplayName(m.From)})
	if err != nil {
		u.fail("Add sender to VIP", err)
		return
	}
	u.say("VIP: " + v.Address)
}
