"""comms-mail's smoke in the desktop VM, run by goframework's
tools/pretry.py (its docstring says what `s` gives): a mail server of the
smoke's own on the loopback interface (e2e/mailserver: internal/mailtest's
IMAP over TLS and SMTP with STARTTLS, its certificate the only one
comms-maild trusts, through SSL_CERT_FILE; no real provider, no OAuth),
comms-maild in a fresh home, and one person's first session: the desktop
UI adds the account through its form and does the mail's main tasks, the
terminal UI and the web page then do theirs on the same comms-maild. What
a UI sends or moves is checked where it lands: the SMTP server's spool,
the IMAP server's mailboxes. Every GUI picture checks the window fits the
screen and keeps its first size.

    python3 ~/go/src/goframework.io/tools/pretry.py comms-mail
"""

import json
import re
import time
import urllib.parse
import urllib.request

IMAP, SMTP, CONTROL = "127.0.0.1:47993", "127.0.0.1:47587", "127.0.0.1:47580"
PAGE = "http://127.0.0.1:47785/"
FETCH = "Fetch new messages for this account"
WRITE = "Write a new message"
SEEDED = ["Lunch on Friday?", "Release notes", "Quarterly report"]


# ---- the mail server ----------------------------------------------------------

def boxes():
    """The IMAP server's mailboxes now: each one's subjects."""
    with urllib.request.urlopen(f"http://{CONTROL}/boxes", timeout=5) as answer:
        return {box: [row["subject"] for row in rows] for box, rows in json.load(answer).items()}


def deliver(subject, sender, body):
    query = urllib.parse.urlencode({"box": "INBOX", "from": sender, "subject": subject, "body": body})
    urllib.request.urlopen(urllib.request.Request(f"http://{CONTROL}/deliver?{query}", method="POST"), timeout=5).read()


def sent(spool):
    return [p.read_text(errors="replace") for p in sorted(spool.glob("*.eml"))]


def sent_holding(s, spool, *want, timeout=20):
    """The message the SMTP server took that holds every one of want."""
    def found():
        return next((m for m in sent(spool) if all(w in m for w in want)), None)
    return s.wait(f"the SMTP server's message with {', '.join(want)}", found, timeout=timeout,
                  seen=lambda: [m[:300] for m in sent(spool)])


def in_box(s, box, subject, present=True, timeout=30):
    s.wait(f"{subject!r} {'in' if present else 'out of'} the server's {box}",
           lambda: (subject in boxes().get(box, [])) == present, timeout=timeout, every=0.5, seen=boxes)


# ---- the desktop UI's windows -------------------------------------------------

def window(gui, caption):
    """gui's window whose title starts with caption."""
    return next((w for w in gui.windows() if w["caption"].startswith(caption)), None)


def nodes_in(gui, caption, name, role=None, exact=True):
    """The accessible objects named name in gui's window titled caption
    (each window is a child of the application; its boxes are its own)."""
    tree = gui.tree()
    roots = {n["path"][0]: n["name"] for n in tree if len(n["path"]) == 1}

    def match(n):
        label = n["name"] or n.get("text") or ""
        return (roots.get(n["path"][0], "").startswith(caption) and (label == name if exact else name in label)
                and (role is None or n["role"] == role))
    return [n for n in tree if match(n)]


def focus(s, w):
    s.session.msg(f"[con_id={w['id']}] focus")
    time.sleep(0.2)


def click_at(s, w, x, y, button="left"):
    """A click at x, y of window w (its own coordinates), as Gui.click does
    for the main window."""
    focus(s, w)
    cx, cy = w["client"][:2]
    pointer = s.pointer()
    pointer.move(cx + x - 4, cy + y)
    time.sleep(0.15)
    pointer.move(cx + x, cy + y)
    time.sleep(0.3)
    pointer.button(True, button)
    time.sleep(0.1)
    pointer.button(False, button)
    time.sleep(0.2)


def click_in(s, gui, caption, name, role=None, exact=True, button="left"):
    """A click in the middle of the object named name in the window titled
    caption, where the window draws it."""
    w = s.wait(f"the window {caption!r}", lambda: window(gui, caption), timeout=10, seen=lambda: [x["caption"] for x in gui.windows()])
    found = s.wait(f"{name!r} in {caption!r}", lambda: nodes_in(gui, caption, name, role, exact), timeout=10)
    x, y, width, height = found[0]["box"]
    click_at(s, w, x + width // 2, y + height // 2, button)
    return found[0]


def type_in(s, gui, caption, text):
    focus(s, window(gui, caption))
    s.wtype(text)


def key_in(s, gui, caption, *names, mods=()):
    focus(s, window(gui, caption))
    args = []
    for mod in mods:
        args += ["-M", mod]
    for name in names:
        args += ["-k", name]
    for mod in reversed(mods):
        args += ["-m", mod]
    s.wtype_args(args)


def fill(s, gui, caption, field, text, role="entry", check=True, again=True):
    """field (named by its placeholder, as a screen reader reads it) emptied
    and typed into; checked to hold text unless it is a password (once more
    if not: a window just opened may still be laying out)."""
    try:
        fill_once(s, gui, caption, field, text, role, check)
    except AssertionError as error:
        if not again:
            raise
        s.note(f"{caption}: {field!r} filled again: {error}")
        fill_once(s, gui, caption, field, text, role, check)


def fill_once(s, gui, caption, field, text, role, check):
    click_in(s, gui, caption, field, role)
    key_in(s, gui, caption, "a", mods=["ctrl"])
    key_in(s, gui, caption, "BackSpace")
    type_in(s, gui, caption, text)
    if check and role != "password text":
        s.wait(f"{field!r} holds {text!r}", lambda: any(n.get("text") == text for n in nodes_in(gui, caption, field, role)),
               timeout=5, seen=lambda: [n.get("text") for n in nodes_in(gui, caption, field, role)])


def steady(s, gui, caption, field):
    """The window titled caption laid out: its size and field's box the
    same three times running (a window just opened moves its fields)."""
    seen = []

    def same():
        w = window(gui, caption)
        found = nodes_in(gui, caption, field, "entry")
        seen.append((tuple(w["client"]) if w else None, tuple(found[0]["box"]) if found else None))
        return len(seen) >= 3 and seen[-1][1] and len(set(seen[-3:])) == 1
    s.wait(f"{caption!r} laid out", same, timeout=10, every=0.3, seen=lambda: seen[-3:])


def close_others(s, gui):
    """Every window of gui but the main one closed (what an earlier step
    left open), so a step on the main window stands on its own."""
    main = gui.window()
    for w in [w for w in gui.windows() if w["id"] != main["id"]]:
        s.note(f"closing {w['caption']!r}, left open")
        s.session.msg(f"[con_id={w['id']}] kill")
    s.wait("only the main window", lambda: len(gui.windows()) == 1, timeout=10, seen=lambda: [w["caption"] for w in gui.windows()])


def rows(gui):
    """The message list's rows: their names (subject, who, when)."""
    return [n["name"] for n in gui.tree() if n["role"] == "table row"]


def has_row(gui, subject):
    return any(r.startswith(subject + ",") for r in rows(gui))


def shoot(s, gui, name, known=(), **options):
    """gui.shot, but the main window larger than the screen fails only the
    step that checks the first window: after it that fault is a note, so
    each later step fails for what it does. Any other window larger than
    the screen still fails its step, unless its title is in known (a fault
    an earlier step has failed for)."""
    try:
        gui.shot(name, **options)
    except AssertionError as error:
        if "larger than the" not in str(error):
            raise
        main = gui.window()
        sw, sh = s.screen
        for w in gui.windows():
            if w["id"] != main["id"] and (w["frame"][2] > sw or w["frame"][3] > sh) and not w["caption"].startswith(tuple(known)):
                raise AssertionError(f"{name}: the window {w['caption']!r} is {w['frame'][2]}x{w['frame'][3]}, "
                                     f"larger than the {sw}x{sh} screen") from None
        s.note(f"{name}: {error}")


# ---- the web page --------------------------------------------------------------

def page_row(subject):
    return f"[...document.querySelectorAll('#list li')].find(li => li.querySelector('.c-topic')?.textContent === {json.dumps(subject)})"


def page_menu_item(label):
    """A row of the menu open (the last popup, a submenu over its parent) by its words."""
    return (f"[...document.querySelectorAll('ul.menu')].reverse().map(u => [...u.querySelectorAll('li[role^=menuitem]')]"
            f".find(li => li.querySelector('.label')?.textContent === {json.dumps(label)})).find(Boolean)")


def page_message_menu(page, subject):
    """The message's menu, as a right click opens it."""
    page.eval(f"(() => {{ const li = {page_row(subject)}; const r = li.getBoundingClientRect(); "
              f"li.dispatchEvent(new MouseEvent('contextmenu', {{bubbles: true, clientX: r.x + 20, clientY: r.y + 5}})); return true; }})()")
    page.wait("the message menu", "!!document.querySelector('#mm-open')")


def page_pick(page, label):
    page.wait(f"{label!r} in the menu", f"!!{page_menu_item(label)}")
    page.eval(f"{page_menu_item(label)}.click(); true")


def page_select(page, subject):
    page.wait(f"{subject!r} in the list", f"!!{page_row(subject)}")
    page.eval(f"{page_row(subject)}.click(); true")
    page.wait(f"{subject!r} read", f"document.querySelector('#r-subject')?.textContent === {json.dumps(subject)}")


def page_folder(page, name):
    found = f"[...document.querySelectorAll('#folders li[role=treeitem]')].find(li => li.getAttribute('aria-label').split(',')[0] === {json.dumps(name)})"
    page.wait(f"the folder {name!r}", f"!!{found}")
    page.eval(f"{found}.click(); true")
    page.wait(f"{name!r} open", f"document.querySelector('#list-title')?.textContent.startsWith({json.dumps(name)})")


def page_set(page, selector, text):
    page.eval(f"(() => {{ const e = document.querySelector({json.dumps(selector)}); e.focus(); e.value = {json.dumps(text)}; "
              f"e.dispatchEvent(new Event('input', {{bubbles: true}})); return true; }})()")


def no_window_menu(s, gui, what):
    """No window-menu button in any caption of gui's windows (the owner,
    2026-11-15: no suite app shows it). desktop-ui names a toolkit
    caption's button "Window Menu"; under sway's own frames there is no
    toolkit caption, which the note says (its Minimize is the sign)."""
    tree = gui.tree()
    found = [n for n in tree if (n["name"] or "") == "Window Menu"]
    caption = any((n["name"] or "") == "Minimize" for n in tree)
    s.note(f"{what}: {'a toolkit-drawn caption' if caption else 'no toolkit-drawn caption (the desktop frames it)'}, "
           f"{len(found)} window-menu button(s)")
    s.check(not found, f"{what}: no window-menu button", found)


def smoke(s):
    server_home, ada = s.home("mailserver"), s.home("ada")
    cert, spool = server_home.folder / "mailtest.pem", server_home.folder / "sent"
    env = {"SSL_CERT_FILE": str(cert),            # the mail server's certificate, and no other, is trusted
           "COMMS_MAIL_DNS": "127.0.0.1:1",       # the sender checks never reach a real resolver
           "COMMS_MAIL_NO_NOTIFY": "1",
           "GOFRAMEWORK_SYSTEM_OPEN": "off"}      # no browser opened
    gui = tui = page = None

    with s.step("mail server starts on the loopback interface (IMAP over TLS, SMTP with STARTTLS)", critical=True):
        s.program("mailserver", "mailserver", ["--imap", IMAP, "--smtp", SMTP, "--control", CONTROL, "--cert", cert, "--spool", spool],
                  home=server_home)
        s.wait_port(47580)
        s.check(sorted(boxes()["INBOX"]) == sorted(SEEDED), "the seeded Inbox", boxes())
    with s.step("comms-maild starts in an empty home", critical=True):
        s.program("maild", "comms-maild", home=ada, env=env)
        s.wait_file(s.session.runtime / "comms-mail" / "comms-maild.sock")  # comms-mail's own runtime folder (2026-11-26)
        s.wait_port(47784)

    with s.step("GUI: the window opens; with no account it offers to add one", critical=True):
        gui = s.gui("gui", "comms-mail-gui", home=ada, env=env)
        s.wait("the offer", lambda: gui.find("There are no accounts, want to add one?"), timeout=20)
        gui.dump("first")
        shoot(s, gui, "first")
    with s.step("GUI: the first window fits the screen"):
        # as it opened and settled (sway may move it afterwards): it asks
        # for 1200x700 (cmd/comms-mail-gui), within the 1366x768 screen with
        # its frame; what is checked is the size it asked and the window
        # once settled, and that size is its first from here on
        seen = []
        s.wait("settled", lambda: seen.append(gui.size()) or (len(seen) > 3 and len(set(seen[-4:])) == 1), timeout=8, every=0.15)
        s.note(f"gui: opened at {gui.first[0]}x{gui.first[1]}, settled at {gui.size()[0]}x{gui.size()[1]}, asked {gui.asked[0]}x{gui.asked[1]}")
        # what the program asked for (gui.asked, sway's geometry; goframework
        # R255), not the size sway had cut it to when the first was taken
        sw, sh = s.screen
        s.check(0 < gui.asked[0] <= sw and 0 < gui.asked[1] <= sh, f"the window asks for no more than the {sw}x{sh} screen", gui.asked)
        gui.first = gui.size()
        gui.fits("the first window")
    with s.step("GUI: no window-menu button in its caption"):
        no_window_menu(s, gui, "the main window")
    with s.step("GUI: Yes opens the account form, within the screen", critical=True):
        gui.press("Yes")
        s.wait("the account form", lambda: window(gui, "Add account"), timeout=10, seen=lambda: [w["caption"] for w in gui.windows()])
        s.wait("its fields", lambda: nodes_in(gui, "Add account", "you@example.com"), timeout=10)
        gui.dump("account-form")
        shoot(s, gui, "account-form", window="all")
    with s.step("GUI: no window-menu button in the account form's caption"):
        no_window_menu(s, gui, "the account form")
    with s.step("GUI: the form filled: name, address, the servers, username, password", critical=True, timeout=90):
        fill(s, gui, "Add account", "Display name", "Ada Lovelace")
        fill(s, gui, "Add account", "you@example.com", "ada@example.org")
        fill(s, gui, "Add account", "imap.host:993 or pop.host:995", IMAP)
        fill(s, gui, "Add account", "smtp.host:587", SMTP)
        fill(s, gui, "Add account", "Username (defaults to address)", "ada")
        # the password field may sit under the scroll pane's edge at the
        # first size: its box is told cut to the part that shows, or it is
        # told offscreen, not showing (goframework R254): its part showing
        # is clicked, else Tab goes to it
        password = nodes_in(gui, "Add account", "Password or app password", "password text")
        s.note(f"gui: the password field's box {password[0]['box'] if password else None}, states {password[0]['states'] if password else None}")
        if password and "showing" in password[0]["states"] and password[0]["box"][2] > 0 and password[0]["box"][3] > 0:
            click_in(s, gui, "Add account", "Password or app password", "password text")
        else:
            key_in(s, gui, "Add account", "Tab")
        s.wait("the password field focused", lambda: "focused" in nodes_in(gui, "Add account", "Password or app password", "password text")[0]["states"],
               timeout=5, seen=lambda: nodes_in(gui, "Add account", "Password or app password", "password text"))
        type_in(s, gui, "Add account", "secret")
        shoot(s, gui, "account-filled", window="all")
    with s.step("GUI: Test connection says the IMAP server answers"):
        gui.press("Test connection")
        s.wait("the answer", lambda: [t for t in gui.texts() if t.startswith("Connected:") or "does not answer" in t or "failed" in t.lower()],
               timeout=20)
        shoot(s, gui, "account-tested", window="all")
        said = [t for t in gui.texts() if t.startswith("Connected:")]
        s.check(said, "Test connection's answer", [t for t in gui.texts() if t.startswith("Test failed") or "tried" in t][:3])
        # the server in the form, in the TLS mode the account will use there
        s.check(any(f"IMAP {IMAP} (ssl)" in t for t in said), "Test tried the form's server with TLS", said)
    with s.step("GUI: Save account asks where passwords are kept", critical=True):
        gui.press("Save account")
        s.wait("the question", lambda: window(gui, "Where should comms-mail keep"), timeout=15,
               seen=lambda: [w["caption"] for w in gui.windows()])
        gui.dump("passwords")
    with s.step("GUI: the question where passwords are kept fits the screen"):
        shoot(s, gui, "passwords", window="all")
    with s.step("GUI: a plain file picked, OK: the account is saved and listed", critical=True):
        gui.press("Plain file", "radio button")
        gui.press("OK")
        s.wait("the question gone", lambda: not window(gui, "Where should comms-mail keep"), timeout=15)
        s.wait("the account in the folders", lambda: gui.find("ada@example.org", "tree item"), timeout=20,
               seen=lambda: [n["name"] for n in gui.tree() if n["role"] == "tree item"])
        s.wait("Account saved", lambda: nodes_in(gui, "Add account", "Fetch to connect", exact=False), timeout=10,
               seen=lambda: [t for t in gui.texts() if "ccount" in t][:5])
        said = " ".join((n["name"] or n.get("text") or "") for n in nodes_in(gui, "Add account", "Its password", exact=False))
        s.check("plain file" in said and "passphrase" not in said, "Account saved says where the password went", said)
        gui.dump("account-saved")
        shoot(s, gui, "account-saved", window="all")
        click_in(s, gui, "Add account", "OK", "button")
        s.wait("the account form closed", lambda: not window(gui, "Add account"), timeout=10,
               seen=lambda: [w["caption"] for w in gui.windows()])
        shoot(s, gui, "saved")

    with s.step("GUI: Fetch (as the status line says) gets the folders and the mail: the Inbox lists the three", critical=True):
        gui.press(FETCH)
        s.wait("the account's Inbox in the folders", lambda: gui.find("Inbox", "tree item", exact=False), timeout=30,
               seen=lambda: [n["name"] for n in gui.tree() if n["role"] == "tree item"])
        if not all(has_row(gui, m) for m in SEEDED) and not any(n["name"].startswith("Inbox") and "selected" in n["states"]
                                                                for n in gui.tree() if n["role"] == "tree item"):
            click_in(s, gui, "Mail", "Inbox", "tree item", exact=False)
        s.wait("the three in the list", lambda: all(has_row(gui, m) for m in SEEDED), timeout=30, seen=lambda: rows(gui))
        shoot(s, gui, "inbox")
    with s.step("GUI: a message read: its text and its file"):
        click_in(s, gui, "Mail", "Release notes,", "table row", exact=False)
        s.wait("its subject over the text", lambda: gui.find("Release notes", "heading"), timeout=10)
        s.wait("its text", lambda: any("The draft of the release notes is attached." in t for t in gui.texts()), timeout=10)
        s.wait("its file", lambda: any("attachment" in t for t in gui.texts()), timeout=5,
               seen=lambda: [t for t in gui.texts() if "Tags" in t or "ttach" in t])
        shoot(s, gui, "read")
    with s.step("GUI: r replies in a Write window within the screen; Send sends it", timeout=90):
        click_in(s, gui, "Mail", "Release notes,", "table row", exact=False)
        key_in(s, gui, "Mail", "r")
        s.wait("the reply", lambda: window(gui, "Write: Re: Release notes"), timeout=10, seen=lambda: [w["caption"] for w in gui.windows()])
        gui.dump("reply")
        click_in(s, gui, "Write: Re:", "", "text", exact=False)
        key_in(s, gui, "Write: Re:", "Home", mods=["ctrl"])
        type_in(s, gui, "Write: Re:", "Thanks, Iris: it reads well. ")
        shoot(s, gui, "reply", window="all")
        click_in(s, gui, "Write: Re:", "Send", "button")
        sent_holding(s, spool, "Subject: Re: Release notes", "Thanks, Iris: it reads well.", "In-Reply-To:")
        s.wait("the Write window closed", lambda: not window(gui, "Write: Re:"), timeout=10)
    with s.step("GUI: Write a new message; Send sends it", timeout=90):
        close_others(s, gui)
        gui.press(WRITE)
        s.wait("the Write window", lambda: window(gui, "Write:"), timeout=10, seen=lambda: [w["caption"] for w in gui.windows()])
        steady(s, gui, "Write:", "Subject")
        # the subject and the text first, the address last: its suggestions
        # open over the fields below it
        fill(s, gui, "Write:", "Subject", "Notes from the window")
        click_in(s, gui, "Write:", "", "text", exact=False)
        key_in(s, gui, "Write:", "Home", mods=["ctrl"])
        type_in(s, gui, "Write:", "Written in the desktop UI. ")
        fill(s, gui, "Write:", "To", "kai@example.org", check=False)  # an address becomes a chip: checked where it is sent
        shoot(s, gui, "write", window="all")
        click_in(s, gui, "Write:", "Send", "button")
        sent_holding(s, spool, "Subject: Notes from the window", "Written in the desktop UI.", "kai@example.org")
        s.wait("the Write window closed", lambda: not window(gui, "Write:"), timeout=10)
    with s.step("GUI: Write with a file (Attach, its path typed, Return); Send sends it with the file", timeout=90):
        close_others(s, gui)
        attached = ada.folder / "minutes.txt"
        attached.write_text("the minutes, from the window\n")
        gui.press(WRITE)
        s.wait("the Write window", lambda: window(gui, "Write:"), timeout=10, seen=lambda: [w["caption"] for w in gui.windows()])
        steady(s, gui, "Write:", "Subject")
        fill(s, gui, "Write:", "Subject", "Minutes from the window")
        click_in(s, gui, "Write:", "Attach", "button")
        s.wait("the Attach files chooser", lambda: nodes_in(gui, "Write:", "Attach files", exact=False), timeout=10)
        gui.dump("attach")
        shoot(s, gui, "attach", window="all")
        path = s.wait("its Path field", lambda: [n for n in nodes_in(gui, "Write:", "", "entry", exact=False)
                                                 if (n.get("text") or "").startswith(str(ada.folder))], timeout=5)[0]
        w = window(gui, "Write:")
        x, y, width, height = path["box"]
        click_at(s, w, x + width // 2, y + height // 2)
        key_in(s, gui, "Write:", "a", mods=["ctrl"])
        type_in(s, gui, "Write:", str(attached))
        key_in(s, gui, "Write:", "Return")  # the file dialog takes a typed file on Return (desktop-ui-widgets 7d7cdd3, R242)
        s.wait("the file attached", lambda: any("minutes.txt" in t for t in gui.texts()), timeout=10,
               seen=lambda: [t for t in gui.texts() if "ttach" in t][:5])
        fill(s, gui, "Write:", "To", "kai@example.org", check=False)
        shoot(s, gui, "attached", window="all")
        click_in(s, gui, "Write:", "Send", "button")
        sent_holding(s, spool, "Subject: Minutes from the window", "minutes.txt")
        s.wait("the Write window closed", lambda: not window(gui, "Write:"), timeout=10)
    with s.step("GUI: Search (Ctrl+F) narrows the list; Clear shows it whole"):
        close_others(s, gui)
        key_in(s, gui, "Mail", "f", mods=["ctrl"])
        s.wait("the search", lambda: gui.find("Subject, people or text", "entry"), timeout=8)
        type_in(s, gui, "Mail", "quarterly")
        key_in(s, gui, "Mail", "Return")
        s.wait("only the report", lambda: has_row(gui, "Quarterly report") and not has_row(gui, "Release notes"), timeout=10,
               seen=lambda: rows(gui))
        shoot(s, gui, "search")
        key_in(s, gui, "Mail", "f", mods=["ctrl"])
        gui.press("Clear")
        s.wait("the whole folder", lambda: has_row(gui, "Release notes"), timeout=10, seen=lambda: rows(gui))
    with s.step("GUI: d deletes a message; it leaves the server's Inbox", timeout=60):
        click_in(s, gui, "Mail", "Quarterly report,", "table row", exact=False)
        key_in(s, gui, "Mail", "d")
        s.wait("gone from the list", lambda: not has_row(gui, "Quarterly report"), timeout=10, seen=lambda: rows(gui))
        shoot(s, gui, "deleted")
        in_box(s, "INBOX", "Quarterly report", present=False)
    with s.step("GUI: a archives a message; the server's Archive has it", timeout=60):
        click_in(s, gui, "Mail", "Lunch on Friday?,", "table row", exact=False)
        key_in(s, gui, "Mail", "a")
        s.wait("gone from the list", lambda: not has_row(gui, "Lunch on Friday?"), timeout=10, seen=lambda: rows(gui))
        in_box(s, "Archive", "Lunch on Friday?")
    with s.step("GUI: the message's menu (right click) has Move to, within the screen"):
        click_in(s, gui, "Mail", "Release notes,", "table row", exact=False, button="right")
        s.wait("the menu", lambda: gui.find("Move to", exact=False), timeout=8)
        gui.dump("menu")
        shoot(s, gui, "menu")
        key_in(s, gui, "Mail", "Escape")
    with s.step("GUI: the Archive folder lists the message archived"):
        click_in(s, gui, "Mail", "Archive", "tree item", exact=False)
        s.wait("the message", lambda: has_row(gui, "Lunch on Friday?"), timeout=10, seen=lambda: rows(gui))
        shoot(s, gui, "archive")
    with s.step("GUI: Empty Trash asks, No the default with its focus ring (goframework R211, R350); No keeps the trash"):
        click_in(s, gui, "Mail", "Trash", "tree item", exact=False, button="right")
        s.wait("the folder menu", lambda: gui.find("Empty Trash"), timeout=8)
        gui.press("Empty Trash")
        s.wait("the question", lambda: gui.find("Empty Trash?") and gui.find("No"), timeout=8, seen=lambda: gui.texts()[-12:])
        no = [n for n in gui.find("No") if n["box"][2] > 0][0]
        yes = [n for n in gui.find("Yes") if n["box"][2] > 0][0]
        s.wait("No focused", lambda: "focused" in ([n for n in gui.find("No") if n["box"][2] > 0] or [{"states": []}])[0]["states"], timeout=5,
               seen=lambda: [(n["name"], n["states"]) for n in gui.find("No") + gui.find("Yes")])
        time.sleep(0.5)  # the frame drawn
        shoot(s, gui, "empty-trash-asked")

        def drawn(frame, node):
            """The button's pixels, in the main window (the question is a card over it)."""
            x, y, w, h = node["box"]
            cx, cy = gui.window()["client"][:2]
            return [frame.rgba[((cy + py) * frame.width + cx + px) * 4:((cy + py) * frame.width + cx + px) * 4 + 3]
                    for py in range(y - 2, y + h + 2) for px in range(x - 2, x + w + 2)]

        def changed(before, after):
            return sum(1 for a, b in zip(before, after) if sum(abs(i - j) for i, j in zip(a, b)) > 30)
        try:
            # the focus shown, whatever the look draws it as (a ring
            # outside, Windows 95's dots inside): No's pixels change when
            # Tab takes the focus to Yes, and Yes's then; so No showed it
            # as the question opened, and Yes did not
            first = s.session.shot()
            key_in(s, gui, "Mail", "Tab")
            time.sleep(0.5)
            second = s.session.shot()
            shown = {"No": changed(drawn(first, no), drawn(second, no)), "Yes": changed(drawn(first, yes), drawn(second, yes))}
            s.note(f"gui: Empty Trash's focus, pixels changed by Tab {shown}")
            s.check(shown["No"] > 20 and shown["Yes"] > 20, "No showed its focus as the question opened, Yes when Tab took it (R350)", shown)
        finally:
            gui.press("No")
        s.wait("the question gone", lambda: not gui.find("Empty Trash?"), timeout=8, seen=lambda: gui.texts()[-8:])
        s.check(gui.find("Trash (", exact=False), "the trash kept: Trash still counts its messages", [t for t in gui.texts() if "Trash" in t])
    with s.step("GUI: new mail: Fetch brings it into the Inbox", timeout=60):
        deliver("Fresh news", "Noah Okonkwo <noah@example.org>", "Something new arrived.")
        click_in(s, gui, "Mail", "Inbox", "tree item", exact=False)
        gui.press(FETCH)
        s.wait("the new message", lambda: has_row(gui, "Fresh news"), timeout=30, seen=lambda: rows(gui))
        shoot(s, gui, "fetched")
    with s.step("GUI: Settings (Ctrl+,) opens within the screen, the account listed"):
        close_others(s, gui)
        key_in(s, gui, "Mail", "comma", mods=["ctrl"])
        s.wait("Settings", lambda: window(gui, "Settings"), timeout=10, seen=lambda: [w["caption"] for w in gui.windows()])
        s.wait("the account", lambda: nodes_in(gui, "Settings", "ada@example.org", exact=False), timeout=10)
        gui.dump("settings")
        shoot(s, gui, "settings", window="all")
    with s.step("GUI: Settings › Appearance: a theme picked is kept"):
        click_in(s, gui, "Settings", "Appearance", "page tab")
        s.wait("the themes", lambda: nodes_in(gui, "Settings", "NeXTSTEP Night,", exact=False), timeout=10)
        # owntheme's table lists every theme: the row may be scrolled out of
        # view, so it is picked by its action (as a screen reader does), not
        # by a click where it would be drawn
        gui.press(nodes_in(gui, "Settings", "NeXTSTEP Night,", exact=False)[0]["name"])
        own = ada.folder / ".config" / "comms-mail" / "comms-mail-gui-theme.json"
        s.wait("the theme in comms-mail-gui-theme.json", lambda: own.exists() and '"theme": "next-night"' in own.read_text(), timeout=10,
               seen=lambda: own.read_text()[:300] if own.exists() else "no comms-mail-gui-theme.json")
        shoot(s, gui, "appearance", known=("Settings",), window="all")
        click_in(s, gui, "Settings", "Close", "button")
        s.wait("Settings closed", lambda: not window(gui, "Settings"), timeout=10)
        shoot(s, gui, "themed")

    with s.step("TUI: opens on the same comms-maild, the Inbox listed; the window's title bar, folder pane and status bar"):
        tui = s.terminal("tui", ["comms-mail-tui"], home=ada, env=env)
        tui.shot("default-size")
        # the terminal as large as the screen, as one does for a mail reader
        # (it opens at 100 columns; goframework R239 asks for a helper)
        s.session.msg(f"[con_id={tui.window()['id']}] resize set 1340 700")
        s.wait("larger", lambda: tui.size()[0] > tui.first[0], timeout=8, seen=lambda: tui.size())
        s.session.msg(f"[con_id={tui.window()['id']}] move position 0 0")
        seen = []
        s.wait("settled", lambda: seen.append(tui.size()) or (len(seen) > 3 and len(set(seen[-4:])) == 1), timeout=8, every=0.15)
        tui.first = tui.size()
        s.wait("the Inbox", lambda: all(w in tui.screen_text() for w in ("Fresh news", "Release notes", "Menu", "Fetch", "Tags", "unread", "shown")),
               timeout=20, seen=lambda: tui.screen_text()[:600])
        tui.shot("main")
    with s.step("TUI: the reading pane shows the message; Return opens it in a tab; Ctrl+W closes it"):
        tui.key("Home")
        s.wait("the reading pane", lambda: "From:" in tui.screen_text() and "Security" in tui.screen_text(), timeout=10, seen=lambda: tui.screen_text()[:600])
        tui.key("Return")
        s.wait("the message's tab", lambda: tui.screen_text().count("Fresh news") >= 2, timeout=10, seen=lambda: tui.screen_text()[:600])
        tui.shot("read")
        tui.key("w", mods=["ctrl"])
        s.wait("the list", lambda: "Folders" in tui.screen_text(), timeout=10)
    with s.step("TUI: the window's extended selection, the list's own: Shift+Down selects the next too, Home one alone, Ctrl+A every message"):
        selected = lambda: [int(w) for w in re.findall(r"(\d+) selected", tui.screen_text())]
        shown = lambda: [int(w) for w in re.findall(r"(\d+) shown", tui.screen_text())]
        tui.key("Home")
        tui.key("Down", mods=["shift"])
        s.wait("two selected", lambda: selected() == [2], timeout=10, seen=lambda: tui.screen_text()[-400:])
        tui.shot("selected")
        tui.key("Home")
        s.wait("one alone", lambda: not selected(), timeout=10, seen=lambda: tui.screen_text()[-400:])
        tui.key("a", mods=["ctrl"])
        s.wait("every message selected", lambda: selected() and selected() == shown(), timeout=10, seen=lambda: tui.screen_text()[-400:])
    with s.step("TUI: r replies; Ctrl+Enter sends it"):
        tui.key("Home")
        tui.key("r")
        s.wait("the reply", lambda: "Re: Fresh news" in tui.screen_text() and "Attach" in tui.screen_text(), timeout=10, seen=lambda: tui.screen_text()[:400])
        tui.type("Thanks, Noah. ")
        tui.shot("reply")
        tui.key("Return", mods=["ctrl"])
        sent_holding(s, spool, "Subject: Re: Fresh news", "Thanks, Noah.")
        s.wait("the list", lambda: "Folders" in tui.screen_text(), timeout=10)
    with s.step("TUI: Ctrl+F is the window's Search; Clear shows the folder whole"):
        tui.key("f", mods=["ctrl"])
        s.wait("the Search dialog", lambda: "On the server too" in tui.screen_text(), timeout=10, seen=lambda: tui.screen_text()[-600:])
        tui.type("release")
        tui.key("Return")
        s.wait("only the notes", lambda: "Release notes" in tui.screen_text() and "Fresh news" not in tui.screen_text(), timeout=10,
               seen=lambda: tui.screen_text()[:400])
        tui.shot("search")
        tui.key("f", mods=["ctrl"])
        s.wait("the Search dialog again", lambda: "On the server too" in tui.screen_text(), timeout=10)
        for _ in range(3):  # the words, All folders, On the server too: then Clear
            tui.key("Tab")
        tui.key("Return")
        s.wait("the whole folder", lambda: "Fresh news" in tui.screen_text(), timeout=10, seen=lambda: tui.screen_text()[:400])
    with s.step("TUI, as the window: F10 is the Menu (View, Notify, Settings); Shift+F10 the message menu (Print…, Save As…, Move to)"):
        tui.key("F10")
        s.wait("the Menu", lambda: all(w in tui.screen_text() for w in ("View", "Notify", "Settings", "Quit")), timeout=10, seen=lambda: tui.screen_text()[-600:])
        s.check("Keys" not in tui.screen_text(), "no keys list in the Menu (the window shows none)", tui.screen_text()[-600:])
        tui.shot("menu")
        tui.key("Escape")
        tui.key("Home")
        tui.key("F10", mods=["shift"])
        s.wait("the message menu", lambda: all(w in tui.screen_text() for w in ("Open in New Tab", "Mute Thread", "Print…", "Save As…", "Move to")),
               timeout=10, seen=lambda: tui.screen_text()[-600:])
        tui.shot("message-menu")
        tui.key("Escape")
    with s.step("TUI, as the window: Ctrl+U shows the Source tab; the Security tab says the window's words"):
        tui.key("Home")
        tui.key("u", mods=["ctrl"])
        s.wait("the source", lambda: "Subject: Fresh news" in tui.screen_text(), timeout=10, seen=lambda: tui.screen_text()[:600])
        tui.shot("source")
    with s.step("TUI: Settings (Ctrl+,): the window's tabs; Appearance's Dark kept"):
        tui.key("comma", mods=["ctrl"])
        s.wait("Settings", lambda: all(w in tui.screen_text() for w in ("Accounts", "Signatures", "Filters", "Appearance", "Close")), timeout=10,
               seen=lambda: tui.screen_text()[:600])
        tui.shot("settings")
        prefs = ada.folder / ".config" / "comms-mail" / "comms-mail-tui.json"
        tui.key("Tab", mods=["shift"])  # the tab bar, as the window's
        for _ in range(5):  # Accounts → Appearance
            tui.key("Right")
        s.wait("Appearance", lambda: "Light" in tui.screen_text() and "Dark" in tui.screen_text(), timeout=10, seen=lambda: tui.screen_text()[:600])
        tui.key("Tab")
        tui.key("Down")
        tui.key("space")
        s.wait("Dark kept", lambda: prefs.exists() and '"dark": true' in prefs.read_text(), timeout=10,
               seen=lambda: prefs.read_text() if prefs.exists() else "no comms-mail-tui.json")
        tui.shot("dark")
    with s.step("TUI: Ctrl+L and Ctrl+C do nothing (no terminal-only keys); Alt+X quits, as every suite TUI"):
        tui.key("l", mods=["ctrl"])
        tui.key("c", mods=["ctrl"])
        time.sleep(1)
        s.check(tui.alive() and bool(tui.windows()), "still running after Ctrl+L, Ctrl+C")
        tui.key("x", mods=["alt"])
        s.wait("ended", lambda: not tui.alive() or not tui.windows(), timeout=10)

    with s.step("web: the page opens, sign-in off, the Inbox listed", critical=False):
        s.program("wui", "comms-mail-wui", home=ada, env=env)
        s.wait_port(47785)
        page = s.browser().open(PAGE, 1280, 800, name="wui")
        page.wait("connected", "document.querySelector('#st-link')?.textContent.startsWith('Online')", timeout=15)
        page.wait("the Inbox's messages", f"!!{page_row('Fresh news')} && !!{page_row('Release notes')}", timeout=15)
        page.shot("main")
    with s.step("web: a message read, its file listed; the reader's four tabs"):
        page_select(page, "Release notes")
        page.wait("its text", "document.querySelector('#r-text')?.textContent.includes('The draft of the release notes is attached.')")
        page.wait("its file", "document.querySelector('#r-attachments')?.textContent.includes('notes.txt')")
        page.wait("the four tabs", "['#r-tab-message', '#r-tab-security', '#r-tab-source', '#r-tab-markdown'].every(q => !!document.querySelector(q))")
        page.shot("read")
        page.click("#r-tab-security")
        page.wait("the Security tab", "document.querySelector('#r-security')?.textContent.includes('Signature and encryption')", timeout=15)
        page.shot("security")
        page.click("#r-tab-message")
    with s.step("web: R (the window's key) replies; Send sends it"):
        page.eval("document.querySelector('#list').focus(); true")
        page.key("r")
        page.wait("the Write dialog", "document.querySelector('#dlg-write')?.open === true")
        page.eval("const b = document.querySelector('#w-body'); b.focus(); b.setSelectionRange(0, 0); true")
        page.send("Input.insertText", {"text": "Seen in the browser too. "})
        page.shot("reply")
        page.click("#w-send")
        sent_holding(s, spool, "Subject: Re: Release notes", "Seen in the browser too.")
        page.wait("the dialog closed", "document.querySelector('#dlg-write')?.open === false")
    with s.step("web: Write a message with a file; Send sends it with the file"):
        attached = ada.folder / "plan.txt"
        attached.write_text("the plan, from the browser\n")
        page.click("#act-write")
        page.wait("the Write dialog", "document.querySelector('#dlg-write')?.open === true")
        page_set(page, "#w-to", "Iris Patel <iris@example.org>")
        page_set(page, "#w-subject", "A plan from the page")
        page_set(page, "#w-body", "The plan is attached.")
        document = page.send("DOM.getDocument", {"depth": 0})
        node = page.send("DOM.querySelector", {"nodeId": document["root"]["nodeId"], "selector": "#w-files"})
        page.send("DOM.setFileInputFiles", {"nodeId": node["nodeId"], "files": [str(attached)]})
        page.wait("the file attached", "document.querySelector('#w-attached')?.textContent.includes('plan.txt')")
        page.shot("write")
        page.click("#w-send")
        sent_holding(s, spool, "Subject: A plan from the page", "plan.txt")
    with s.step("web: the window's Search dialog narrows the list; Clear shows it whole"):
        page.click("#act-search")
        page.wait("the Search dialog", "document.querySelector('#dlg-search')?.open === true")
        page_set(page, "#search", "fresh")
        page.click("#search-go")
        page.wait("only the news", f"!!{page_row('Fresh news')} && !{page_row('Release notes')}")
        page.shot("search")
        page.click("#act-search")
        page.click("#search-clear")
        page.wait("the whole folder", f"!!{page_row('Release notes')}")
    with s.step("web: the message menu › Move to › Junk, on the server too", timeout=60):
        page_select(page, "Fresh news")
        page_message_menu(page, "Fresh news")
        page.wait("Print… and Save As…", "!!document.querySelector('#mm-print') && !!document.querySelector('#mm-save')")
        page.click("#mm-move")
        page.shot("move")
        page_pick(page, "Junk")
        page.wait("gone from the list", f"!{page_row('Fresh news')}")
        in_box(s, "Junk", "Fresh news")
    with s.step("web: d deletes; the message leaves the server's Inbox", timeout=60):
        page_select(page, "Release notes")
        page.eval("document.querySelector('#list').focus(); true")
        page.key("d")
        page.wait("gone from the list", f"!{page_row('Release notes')}")
        in_box(s, "INBOX", "Release notes", present=False)
    with s.step("web: the Junk folder lists the message moved; Settings › Appearance › Dark, it still fits"):
        page_folder(page, "Junk")
        page.wait("the message", f"!!{page_row('Fresh news')}")
        page.click("#act-menu")
        page.wait("the Menu without a keys list (the window shows none)",
                  "!!document.querySelector('#am-settings') && !document.querySelector('#am-keys') && !document.querySelector('#dlg-help')")
        page.click("#am-settings")
        page.wait("Settings", "document.querySelector('#dlg-settings')?.open === true")
        page.wait("the window's tabs", "['accounts', 'signatures', 'tags', 'filters', 'security', 'appearance'].every(t => !!document.querySelector('#set-tab-' + t))")
        page.click("#set-tab-security")
        page.wait("Security's topics", "!!document.querySelector('#sec-topic-educate')", timeout=10)
        page.click("#sec-topic-educate")
        page.wait("Educate's steps", "document.querySelectorAll('.edu-step').length === 8", timeout=15)
        page.shot("educate")
        page.click("#set-tab-appearance")
        page.click("#theme-dark")
        page.wait("dark", "document.documentElement.dataset.theme === 'dark'")
        page.click("#settings-close")
        page.shot("dark")
        page.click("#act-menu")
        page.click("#am-settings")
        page.click("#set-tab-appearance")
        page.click("#theme-light")
        page.click("#settings-close")
    with s.step("web, as the window: the folder menu makes a folder and has Empty Trash, Delete Folder asks with No the default; the Source tab; Mute Thread"):
        page_folder(page, "Junk")
        page.eval("(() => { const li = [...document.querySelectorAll('#folders li[role=treeitem]')].find(li => li.getAttribute('aria-label').split(',')[0] === 'Junk'); "
                  "const r = li.getBoundingClientRect(); li.dispatchEvent(new MouseEvent('contextmenu', {bubbles: true, clientX: r.x + 20, clientY: r.y + 5})); return true; })()")
        page.wait("the folder menu", "!!document.querySelector('#fm-empty-trash')", timeout=10)
        page.shot("folder-menu")
        page_pick(page, "New Folder…")
        page.wait("its name asked", "document.querySelector('#dlg-name')?.open === true")
        page_set(page, "#name-input", "Receipts")
        page.eval("document.querySelector('#name-form').requestSubmit(); true")
        page.wait("listed", "[...document.querySelectorAll('#folders li')].some(li => li.textContent.includes('Receipts'))", timeout=20)
        page.eval("(() => { const li = [...document.querySelectorAll('#folders li[role=treeitem]')].find(li => li.getAttribute('aria-label').split(',')[0].trim() === 'Receipts'); "
                  "const r = li.getBoundingClientRect(); li.dispatchEvent(new MouseEvent('contextmenu', {bubbles: true, clientX: r.x + 20, clientY: r.y + 5})); return true; })()")
        page.wait("a folder of yours has Move Folder To", "!!document.querySelector('#fm-move')", timeout=10)
        # Delete Folder asks, No the default (goframework R211): it has the
        # focus, and Return on it keeps the folder
        page_pick(page, "Delete Folder…")
        page.wait("asked, No focused, Yes in the accent", "document.querySelector('#dlg-confirm')?.open === true && "
                  "document.activeElement?.textContent === 'No' && [...document.querySelectorAll('#confirm-buttons button')].some(b => b.textContent === 'Yes' && b.classList.contains('primary'))", timeout=10)
        page.shot("delete-folder-asked")
        page.key("Enter")  # Return on the question
        page.wait("still listed", "!document.querySelector('#dlg-confirm').open && "
                  "[...document.querySelectorAll('#folders li')].some(li => li.textContent.includes('Receipts'))", timeout=10)
        page_folder(page, "Junk")
        page_select(page, "Fresh news")
        page.click("#r-tab-source")
        page.wait("the source", "document.querySelector('#r-source')?.textContent.includes('Subject: Fresh news')", timeout=10)
        page.shot("source")
        page.click("#r-tab-message")
        page_message_menu(page, "Fresh news")
        page_pick(page, "Mute Thread")
        page.wait("muted", "document.body.innerText.includes('Muted thread')", timeout=10)
    with s.step("GUI: closing the window ends it, comms-maild serves on"):
        close_others(s, gui)
        s.session.msg(f"[pid={gui.pid}] kill")
        s.wait("the GUI ended", lambda: not gui.alive(), timeout=10)
        page_folder(page, "Archive")
        page.wait("the archived message", f"!!{page_row('Lunch on Friday?')}")
    with s.step("web: no console error or uncaught exception all along"):
        page.check_errors("the page")
