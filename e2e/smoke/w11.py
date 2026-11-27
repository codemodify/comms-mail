"""comms-mail on Windows 11, run by goframework's tools/pretry.py --steps
w11 (its docstring says what `s` gives): comms-maild in a fresh home in
the desktop session, with one account already in its mail.json (no mail
server: nothing is fetched); the desktop UI opens within the screen with
the account listed; in Settings › Accounts, Remove asks "Remove account?"
with No focused and its focus
shown (the Tab-diff: No's pixels change when Tab takes the focus to Yes,
and Yes's then); Enter, and No, keep the account; the web page opens in
w11's Edge.

    python3 ~/go/src/goframework.io/tools/pretry.py comms-mail --steps w11
"""

import json
import time

PAGE = "http://127.0.0.1:47785/"
ACCOUNT = {"id": "ada", "name": "Ada Lovelace", "address": "ada@example.org",
           "imap": {"host": "127.0.0.1:47993", "user": "ada", "tlsMode": "ssl"},
           "smtp": {"host": "127.0.0.1:47587", "user": "ada", "tlsMode": "starttls"}}



def frame_checks(s, gui, window, what, owned=True):
    """A window owned by the main one, without a title bar of its own
    (goframework R370): one caption (the owner's frame) and no Windows
    system menu in its UI Automation tree; noted with its frame. A window
    of its own (owned=False: Settings) keeps Windows' frame, its icon left
    out (R364) and its system menu still there for Alt+Space: noted."""
    index = next(i for i, w in enumerate(gui.windows()) if w["id"] == window["id"])
    mine = [n for n in gui.dump(what) if n["path"][0] == index]
    bars = [n["name"] for n in mine if n["role"] == "titlebar"]
    s.note(f"gui: {what}: {window['caption']!r} at {window['frame']}, its title bars {bars}")
    menus = [(n["role"], n["name"]) for n in mine if n["role"] in ("menubar", "menuitem") and n["name"].startswith("System")]
    if owned:
        s.check(not menus, f"{what}: no system menu", menus)
    else:
        s.note(f"gui: {what}: a window of its own (no owner): Windows' frame, its system menu {menus}")
    s.check(len(bars) <= 1, f"{what}: one caption", bars)
    gui.fits(what)

def smoke(s):
    ada = s.home("ada")
    config = rf"{ada.folder}\.config\comms-mail\mail.json"
    env = {"COMMS_MAIL_DNS": "127.0.0.1:1",       # the sender checks never reach a real resolver
           "COMMS_MAIL_NO_NOTIFY": "1",
           "GOFRAMEWORK_SYSTEM_OPEN": "off"}      # no browser opened
    gui = None

    def question():
        """The question's No and Yes, where the window draws them."""
        return [n for n in gui.find("No", "button") if n["box"][2] > 0], [n for n in gui.find("Yes", "button") if n["box"][2] > 0]

    with s.step("comms-maild starts in a fresh home, one account in its mail.json", critical=True):
        s.write_file(config, json.dumps({"accounts": [ACCOUNT], "secretStore": "plain"}, indent=1))
        s.program("maild", "comms-maild", home=ada, env=env)
        s.wait_port(47784, timeout=30)
    with s.step("GUI: the window opens, the account listed", critical=True, timeout=90):
        gui = s.gui("gui", "comms-mail-gui", home=ada, env=env)
        s.wait("the account", lambda: gui.find("ada@example.org", exact=False), timeout=30, seen=lambda: gui.texts()[:40])
        gui.dump("first")
    with s.step("GUI: its window fits the screen"):
        gui.shot("main")

    def settings():
        """Settings (Ctrl+,), its index among the GUI's windows and itself."""
        def find():
            found = [(i, w) for i, w in enumerate(gui.windows()) if w["caption"] == "Settings"]
            return found[0] if found else None
        if not find():
            gui.key("comma", mods=["ctrl"])
        return s.wait("Settings", find, timeout=10, seen=lambda: [w["caption"] for w in gui.windows()])

    def ask():
        """In Settings › Accounts the account's row picked, Remove pressed;
        once the question shows with No focused. Its window."""
        index, w = settings()
        rows = s.wait("the account's row", lambda: [n for n in gui.tree() if n["path"][0] == index and "ada@example.org" in n["name"]
                                                    and n["role"] not in ("text", "window")], timeout=10)
        x, y, width, height = rows[-1]["box"]
        gui.click(x + min(width // 2, 60), y + height // 2, window=w)
        remove = s.wait("Remove", lambda: [n for n in gui.find("Remove", "button") if n["path"][0] == index], timeout=10)[0]
        gui.act(remove)
        s.wait("the question", lambda: gui.find("Remove account?") and all(question()), timeout=10, seen=lambda: gui.texts()[-12:])
        s.wait("No focused", lambda: question()[0] and "focused" in question()[0][0]["states"], timeout=10,
               seen=lambda: [(n["name"], n["states"]) for n in gui.find("No") + gui.find("Yes")])
        time.sleep(0.5)  # the frame drawn
        return w

    def kept(how):
        s.wait("the question gone", lambda: not gui.find("Remove account?"), timeout=10, seen=lambda: gui.texts()[-8:])
        time.sleep(1)
        s.check(gui.find("ada@example.org", exact=False), f"{how}: the account still listed", gui.texts()[:30])
        s.check("ada@example.org" in s.read_file(config), f"{how}: the account still in mail.json")

    with s.step("GUI: Settings › Accounts: Remove asks, No focused; Enter keeps the account", timeout=90):
        w = ask()
        gui.shot("remove-asked", window="all")
        frame_checks(s, gui, w, "settings", owned=False)
        gui.key("Return", window=w)
        kept("Enter")
    with s.step("GUI: Remove again: No shows its focus as the question opens (the Tab-diff: its pixels change when "
                "Tab takes the focus to Yes, and Yes's then); No keeps the account", timeout=90):
        w = ask()
        no, yes = question()
        gui.focus_ring(no[0], yes[0], window=w)
        gui.press("No", "button")
        kept("No")

    with s.step("web: the page opens in Edge"):
        s.program("wui", "comms-mail-wui", home=ada, env=env)
        s.wait_port(47785, timeout=30)
        dom = s.page(PAGE, "wui-main")
        s.check('id="list"' in dom or 'id="folders"' in dom, "the page's folders and list", dom[:600])
