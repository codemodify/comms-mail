// comms-mail's web UI: the mail comms-maild owns, in a browser, as the
// window shows it (the owner signed the window off; the page is the same
// app in a web page, 2026-11-18: the window's keys, menus, panes, tabs,
// settings and words). The page reaches comms-maild through the server that
// serves it (/clients, which presents comms-maild's token: the page holds
// none), reads what it shows with comms-maild's calls, follows its events,
// and passes on what is done. What the window says in words made in Go
// (the Security tab, an invitation, Filters' lines, Print's pages) comes
// from that same server's /mail/* addresses, read from comms-maild. A
// message's HTML is never part of the page: it shows in a sandboxed frame
// the server makes, which loads nothing from the network; its remote
// images come only when asked, fetched by comms-maild. Nothing of the mail
// is kept in the browser: only the Light or Dark choice and the View
// options, this browser's own conveniences.

import { connect, NotConnectedError, RefusedError, RemoteError, type Connection, type Status } from "app-client-typescript";
import { mailEvents, newMail } from "./mailapi.ts";
import type {
	Account, AccountConfig, Contact, EventData, FilterRule, FilterSet, LocalMailStore, Folder, Identity, ImportSource, KeysView, Mail, Message, NotifyPrefs, Pending, SecretsStatus, SigningKeys, Tag,
} from "./mailapi.ts";
import { closeMenus, menuOpen, showMenu, showMenuUnder, type MenuItem } from "./menu.ts";

const $ = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T;
const input = (id: string) => $<HTMLInputElement>(id);

// The folder kinds, as mailcore numbers them.
const Kind = { Custom: 0, Inbox: 1, Drafts: 2, Sent: 3, Junk: 4, Trash: 5, Archive: 6 } as const;
const OUTBOX = "virtual/outbox";
const tagFolder = (name: string) => "tag/" + name;
const isVirtual = (id: string) => id.startsWith("virtual/") || id.startsWith("tag/") || id.startsWith("smart/");
const isSystemTag = (name: string) => ["unread", "starred", "attachment"].includes(name.trim().toLowerCase());

// --- the model on screen -------------------------------------------------------

let mail: Mail | undefined;
let up = false;
let link = { text: "connecting…", problem: false };
let accounts: Account[] = [];
let folders = new Map<string, Folder[]>(); // account → its folders
let folderNames = new Map<string, string>();
let unread: Record<string, number> = {};
let unreadTotal = 0;
let tags: Tag[] = [];
let outbox: Folder | undefined;
let folderID = "";
let account = "";
let kind: number = Kind.Inbox;
const pins = { unread: false, starred: false, attachment: false };
let rows: Message[] = [];
let cursor = -1; // the primary row
let anchor = -1; // where Shift extends from
let selected = new Set<string>();
let muted = new Set<string>();
let query = "";
let searchAll = false;
const srv = { on: false, key: "", hits: [] as Message[], asked: "", gen: 0, timer: 0, added: 0 };
let pending: Pending[] = [];
let tagUndo: { before: Map<string, string[]>; label: string } | undefined;
let online = true;
let backend = "comms-maild";
let queued = 0;
let version = "";

// the View menu and Appearance: this browser's own conveniences
const view = {
	layout: "vertical", cards: false, density: "default", threaded: false, hideMuted: false,
	sortCol: 5, sortAsc: false, inviteCompact: false, theme: "light",
};
function loadView(): void {
	try {
		Object.assign(view, JSON.parse(localStorage.getItem("comms-mail-view") ?? "{}"));
	} catch {
		// private window or blocked storage: the defaults
	}
	if (view.theme !== "dark") view.theme = "light";
}
function saveView(): void {
	try {
		localStorage.setItem("comms-mail-view", JSON.stringify(view));
	} catch {
		// not kept: fine
	}
}
function applyView(): void {
	document.documentElement.dataset.theme = view.theme;
	document.body.classList.toggle("classic", view.layout === "classic");
	document.body.classList.toggle("cards", view.cards);
	document.body.classList.toggle("compact", view.density === "compact");
	document.body.classList.toggle("relaxed", view.density === "relaxed");
}

// --- calls ---------------------------------------------------------------------

function words(error: unknown): string {
	if (error instanceof NotConnectedError) return "not connected to comms-maild";
	if (error instanceof RemoteError) {
		const prefix = error.function ? error.function + ": " : "";
		return error.message.startsWith(prefix) ? error.message.slice(prefix.length) : error.message;
	}
	return error instanceof Error ? error.message : String(error);
}

async function run<T>(what: string, work: (m: Mail) => Promise<T>): Promise<T | undefined> {
	if (ended) return undefined;
	if (!mail) {
		toast(`${what}: not connected to comms-maild`);
		return undefined;
	}
	try {
		return await work(mail);
	} catch (error) {
		toast(`${what}: ${words(error)}`);
		return undefined;
	}
}

// done runs a call that answers nothing, and says whether it went.
async function done(what: string, work: (m: Mail) => Promise<unknown>): Promise<boolean> {
	if (ended || !mail) {
		if (!ended) toast(`${what}: not connected to comms-maild`);
		return false;
	}
	try {
		await work(mail);
		return true;
	} catch (error) {
		toast(`${what}: ${words(error)}`);
		return false;
	}
}

async function all<T>(items: Promise<AsyncIterable<T>>): Promise<T[]> {
	const out: T[] = [];
	for await (const item of await items) out.push(item);
	return out;
}

// getJSON reads one of this server's /mail/* answers.
async function getJSON<T>(path: string): Promise<T | undefined> {
	try {
		const answer = await fetch(path, { cache: "no-store", credentials: "same-origin" });
		if (!answer.ok) return undefined;
		return (await answer.json()) as T;
	} catch {
		return undefined;
	}
}

// --- helpers -------------------------------------------------------------------

function el<K extends keyof HTMLElementTagNameMap>(tag: K, props: Partial<HTMLElementTagNameMap[K]> = {}, ...children: (Node | string)[]): HTMLElementTagNameMap[K] {
	const element = document.createElement(tag);
	Object.assign(element, props);
	element.append(...children);
	return element;
}

function button(label: string, onClick: () => void, props: Partial<HTMLButtonElement> = {}): HTMLButtonElement {
	const b = el("button", { type: "button", textContent: label, ...props });
	b.addEventListener("click", onClick);
	return b;
}

function displayName(address: string): string {
	const at = address.indexOf("<");
	const name = at > 0 ? address.slice(0, at).trim().replace(/^"|"$/g, "") : address.trim();
	return name || address;
}

function firstAddress(list: string): string {
	return (list.split(",")[0] ?? "").trim();
}

function bareAddress(from: string): string {
	const m = /<([^>]+)>/.exec(from);
	return (m ? m[1] : from).trim().toLowerCase();
}

function pluralize(n: number, word: string): string {
	return n === 1 ? "1 " + word : `${n} ${word}s`;
}

// when is a message's date as the window's list says it (mailcore.FormatDate).
function when(date: string): string {
	const d = new Date(date);
	if (isNaN(d.getTime())) return "";
	const now = new Date();
	if (d.toDateString() === now.toDateString()) return d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
	if (d.getFullYear() === now.getFullYear()) return d.toLocaleDateString([], { month: "short", day: "numeric" });
	return d.toLocaleDateString();
}

function size(n: number | undefined): string {
	if (!n) return "";
	if (n >= 2 ** 20) return (n / 2 ** 20).toFixed(1) + " MB";
	if (n >= 2 ** 10) return Math.round(n / 2 ** 10) + " KB";
	return n + " bytes";
}

function b64(bytes: Uint8Array): string {
	let s = "";
	for (const b of bytes) s += String.fromCharCode(b);
	return btoa(s);
}
const textB64 = (text: string) => b64(new TextEncoder().encode(text));

let toastTimer = 0;
function toast(text: string): void {
	const element = $("toast");
	element.textContent = text;
	element.classList.add("shown");
	clearTimeout(toastTimer);
	toastTimer = window.setTimeout(() => element.classList.remove("shown"), 4500);
}

// mark is the status bar's first part, as the window's mark: a word until
// the next refresh of the counts.
let marked = "";
function mark(text: string): void {
	marked = text;
	$("st-note").textContent = text;
}
const note = mark;

// confirmChoice asks, with buttons; it resolves to the index chosen, -1 on
// Escape.
function confirmChoice(title: string, text: string, buttons: string[]): Promise<number> {
	const dialog = $<HTMLDialogElement>("dlg-confirm");
	$("confirm-title").textContent = title;
	$("confirm-text").textContent = text;
	const row = $("confirm-buttons");
	row.replaceChildren();
	return new Promise((resolve) => {
		buttons.forEach((label, i) => {
			const b = el("button", { type: "button", textContent: label, className: i === 0 ? "primary" : "" });
			b.addEventListener("click", () => {
				dialog.close();
				resolve(i);
			});
			row.append(b);
		});
		dialog.addEventListener("cancel", () => resolve(-1), { once: true });
		dialog.showModal();
		(row.firstElementChild as HTMLElement | null)?.focus();
	});
}
const confirmYes = async (title: string, text: string) => (await confirmChoice(title, text, ["Yes", "No"])) === 0;
const warn = (title: string, text: string) => confirmChoice(title, text, ["OK"]);

// askPass asks for a passphrase (twice when twice), as the window's
// askSecret; it resolves to what was typed, undefined on Cancel. The
// fields are emptied at once.
function askPass(title: string, lead: string, twice: boolean, label = "Passphrase", ok = "OK"): Promise<string | undefined> {
	const dialog = $<HTMLDialogElement>("dlg-pass");
	$("pass-title").textContent = title;
	$("pass-lead").textContent = lead;
	$("pass-label-1").textContent = label;
	$("pass-ok").textContent = ok;
	$("pass-row-2").hidden = !twice;
	const one = input("pass-1"), two = input("pass-2");
	one.value = two.value = "";
	return new Promise((resolve) => {
		$<HTMLFormElement>("pass-form").onsubmit = (e) => {
			e.preventDefault();
			if (twice && one.value !== two.value) {
				void warn(title, "The two passphrases are not the same.");
				return;
			}
			const value = one.value;
			one.value = two.value = "";
			dialog.close();
			resolve(value);
		};
		dialog.addEventListener("close", () => {
			one.value = two.value = "";
			resolve(undefined);
		}, { once: true });
		dialog.showModal();
		one.focus();
	});
}

// download saves a same-origin address's answer as the browser saves a
// file (the server names it).
function download(path: string): void {
	const a = el("a", { href: path });
	a.setAttribute("download", "");
	document.body.append(a);
	a.click();
	a.remove();
}

function saveBytes(name: string, data: Uint8Array, mime = "application/octet-stream"): void {
	const url = URL.createObjectURL(new Blob([data as BlobPart], { type: mime }));
	const a = el("a", { href: url, download: name });
	document.body.append(a);
	a.click();
	a.remove();
	setTimeout(() => URL.revokeObjectURL(url), 1000);
}

function fromB64(text: string | null | undefined): Uint8Array {
	const s = atob(text ?? "");
	const out = new Uint8Array(s.length);
	for (let i = 0; i < s.length; i++) out[i] = s.charCodeAt(i);
	return out;
}

// --- loading ---------------------------------------------------------------------

const kindRank: Record<number, number> = { [Kind.Inbox]: 0, [Kind.Drafts]: 1, [Kind.Sent]: 2, [Kind.Archive]: 3, [Kind.Junk]: 4, [Kind.Trash]: 5, [Kind.Custom]: 6 };

function ordered(list: Folder[]): { folder: Folder; depth: number }[] {
	const ids = new Set(list.map((f) => f.id));
	const children = new Map<string, Folder[]>();
	for (const f of list) {
		if (f.virtual) continue;
		const parent = f.parent && ids.has(f.parent) ? f.parent : "";
		children.set(parent, [...(children.get(parent) ?? []), f]);
	}
	const out: { folder: Folder; depth: number }[] = [];
	const walk = (parent: string, depth: number) => {
		const items = [...(children.get(parent) ?? [])].sort((a, b) =>
			kindRank[a.kind] !== kindRank[b.kind] ? kindRank[a.kind] - kindRank[b.kind] : a.name.localeCompare(b.name));
		for (const f of items) {
			out.push({ folder: f, depth });
			walk(f.id, depth + 1);
		}
	};
	walk("", 0);
	return out;
}

function findFolder(id: string): Folder | undefined {
	for (const list of folders.values()) {
		const f = list.find((x) => x.id === id);
		if (f) return f;
	}
	if (outbox?.id === id) return outbox;
	if (id.startsWith("tag/")) return { id, accountId: "tags", name: id.slice(4), kind: Kind.Custom, virtual: true, tag: id.slice(4) };
	return undefined;
}

function accountID(): string {
	if (account) return account;
	return findFolder(folderID)?.accountId ?? accounts[0]?.id ?? "";
}

async function reloadFolders(): Promise<void> {
	const got = await run("Accounts", (m) => m.Accounts());
	if (!got) return;
	accounts = got;
	const next = new Map<string, Folder[]>();
	folderNames = new Map();
	for (const a of accounts) {
		const list = (await run("Folders", (m) => m.Folders(a.id))) ?? [];
		next.set(a.id, list);
		for (const f of list) folderNames.set(f.id, f.name);
	}
	folders = next;
	const counts = await run("Unread", (m) => m.UnreadAll());
	unread = counts?.counts ?? {};
	unreadTotal = counts?.total ?? 0;
	tags = (await run("Tags", (m) => m.Tags())) ?? [];
	outbox = ((await run("Folders", (m) => m.VirtualFolders())) ?? []).find((f) => f.id === OUTBOX);
	if (!folderID || (!findFolder(folderID) && !isVirtual(folderID))) {
		folderID = "";
		for (const list of folders.values()) {
			const inbox = list.find((f) => f.kind === Kind.Inbox) ?? list[0];
			if (inbox && !folderID) {
				folderID = inbox.id;
				account = inbox.accountId;
			}
		}
	}
	drawFolders();
	void refreshStatus();
}

function sortMessages(list: Message[], col: number, asc: boolean): Message[] {
	const sent = kind === Kind.Sent || kind === Kind.Drafts;
	const who = (m: Message) => displayName(firstAddress(sent ? m.To : m.From)).toLowerCase();
	const rank = (m: Message) => (!m.Read ? 3 : m.forwarded ? 2 : m.answered ? 1 : 0);
	const key = (m: Message): number | string => {
		switch (col) {
			case 0: return m.Starred ? 1 : 0;
			case 1: return m.HasAttach ? 1 : 0;
			case 2: return rank(m);
			case 3: return m.Subject.toLowerCase();
			case 4: return who(m);
		}
		return Date.parse(m.Date) || 0;
	};
	return [...list].sort((a, b) => {
		const x = key(a), y = key(b);
		const c = x < y ? -1 : x > y ? 1 : 0;
		return asc ? c : -c;
	});
}

// threaded is the window's Threaded view (mailcore.GroupThreaded): each
// thread under its newest message's place, oldest first inside it, the
// first with the count and the replies indented.
function threadedOf(list: Message[]): Message[] {
	const groups = new Map<string, Message[]>();
	for (const m of list) {
		const id = m.threadId || m.ID;
		groups.set(id, [...(groups.get(id) ?? []), m]);
	}
	const heads = [...groups.values()].map((g) => g.reduce((a, b) => (Date.parse(b.Date) > Date.parse(a.Date) ? b : a)));
	const out: Message[] = [];
	for (const h of sortMessages(heads, view.sortCol, view.sortAsc)) {
		const g = [...(groups.get(h.threadId || h.ID) ?? [])].sort((a, b) => Date.parse(a.Date) - Date.parse(b.Date));
		g.forEach((m, i) => {
			const c = { ...m };
			if (i > 0) c.Subject = "      " + m.Subject.trimStart();
			else if (g.length > 1) c.Subject = `${m.Subject}  (${g.length})`;
			out.push(c);
		});
	}
	return out;
}

function mixedFolders(): boolean {
	return (searchAll && query !== "") || isVirtual(folderID);
}

async function reloadList(): Promise<void> {
	if (!mail) return;
	const f = findFolder(folderID);
	kind = f?.kind ?? Kind.Inbox;
	const searching = searchAll && query !== "";
	const filter = { query: query || undefined, unread: pins.unread || undefined, starred: pins.starred || undefined, attachment: pins.attachment || undefined };
	let got: Message[];
	try {
		if (searching) got = await all(mail.Search({ filter }));
		else if (folderID) got = await all(mail.Messages({ folderId: folderID, filter }));
		else got = [];
	} catch (error) {
		toast("Messages: " + words(error));
		return;
	}
	// what the server found too (serversearch.go)
	srv.added = 0;
	const key = (searchAll ? "" : folderID) + "\u0000" + query;
	if (srv.on && srv.key === key && srv.hits.length) {
		const have = new Set(got.map((m) => m.ID));
		for (const m of srv.hits) {
			if (have.has(m.ID)) continue;
			if ((pins.unread && m.Read) || (pins.starred && !m.Starred) || (pins.attachment && !m.HasAttach)) continue;
			have.add(m.ID);
			got.push(m);
			srv.added++;
		}
	}
	maybeSearchServer();
	muted = new Set((await run("Muted threads", (m) => m.MutedThreads())) ?? []);
	if (view.hideMuted && muted.size) got = got.filter((m) => !m.threadId || !muted.has(m.threadId));
	const hiding = new Set(pending.flatMap((p) => p.ids ?? []));
	got = got.filter((m) => !hiding.has(m.ID));
	const keep = rows[cursor]?.ID;
	rows = view.threaded && !searching ? threadedOf(got) : sortMessages(got, view.sortCol, view.sortAsc);
	const ids = new Set(rows.map((m) => m.ID));
	selected = new Set([...selected].filter((id) => ids.has(id)));
	cursor = rows.findIndex((m) => m.ID === keep);
	if (cursor < 0 && rows.length) {
		cursor = 0;
		if (!selected.size) selected.add(rows[0].ID);
	}
	if (cursor >= 0 && !selected.size) selected.add(rows[cursor].ID);
	drawList();
	void refreshStatus();
	if (!activeTab()) {
		const p = rows[cursor];
		if (p && p.ID !== shown?.ID) void showMessage(p);
		else if (!p) clearReader();
	}
}

function maybeSearchServer(): void {
	const folder = searchAll ? "" : folderID;
	const key = folder + "\u0000" + query;
	if (!srv.on || !query || isVirtual(folder) || key === srv.asked) return;
	srv.asked = key;
	const gen = ++srv.gen;
	clearTimeout(srv.timer);
	srv.timer = window.setTimeout(async () => {
		if (gen !== srv.gen) return;
		mark(`Searching the server for “${query}”…`);
		let hits: Message[] | undefined;
		try {
			hits = await all(mail!.SearchServer({ folderId: folder || undefined, query }));
		} catch (error) {
			if (gen === srv.gen) mark("Server search: " + words(error));
			return;
		}
		if (gen !== srv.gen) return;
		srv.key = key;
		srv.hits = hits;
		await reloadList();
		mark(srv.added === 0 ? "The server found nothing more" : srv.added === 1 ? "The server found 1 more message" : `The server found ${srv.added} more messages`);
	}, 700);
}

async function reloadAll(): Promise<void> {
	await reloadFolders();
	pending = (await run("Undo", (m) => m.Pending())) ?? [];
	drawUndo();
	await reloadList();
	if (accounts.length === 0) note("No account yet: Settings › Accounts › Add.");
}

async function refreshStatus(): Promise<void> {
	const st = await run("Status", (m) => m.Status());
	if (st) {
		backend = st.backend || "comms-maild";
		online = st.online;
	}
	queued = ((await run("Outbox", (m) => m.Outbox())) ?? []).length;
	drawStatus();
}

// --- drawing ---------------------------------------------------------------------

function treeItem(label: string, level: number, isSelected: boolean, onClick: () => void, extra: { count?: number; color?: string; check?: boolean; data?: string; root?: boolean } = {}): HTMLLIElement {
	const row = el("div", { className: "row" });
	if (extra.color) {
		const sw = el("span", { className: "swatch" });
		sw.style.background = extra.color;
		row.append(sw);
	}
	row.append(el("span", { textContent: "  ".repeat(level) + label + (extra.count ? ` (${extra.count})` : "") }));
	if (extra.check) row.append(el("span", { className: "check", textContent: "✓" }));
	const item = el("li", { className: (extra.count ? "unread " : "") + (extra.root ? "root" : "") }, row);
	item.setAttribute("role", "treeitem");
	item.setAttribute("aria-level", String(level + 1));
	item.setAttribute("aria-selected", String(isSelected));
	item.setAttribute("aria-label", label + (extra.count ? `, ${extra.count} unread` : "") + (extra.check ? ", on" : ""));
	if (extra.data) item.dataset.folder = extra.data;
	item.tabIndex = -1;
	item.addEventListener("click", onClick);
	return item;
}

const pinOf: Record<string, "unread" | "starred" | "attachment"> = { unread: "unread", starred: "starred", attachment: "attachment" };

function drawFolders(): void {
	const tree = $("folders");
	tree.replaceChildren();
	for (const a of accounts) {
		const head = treeItem(a.address, 0, false, () => void openAccountInbox(a.id), { root: true });
		head.dataset.account = a.id;
		head.addEventListener("contextmenu", (e) => {
			e.preventDefault();
			account = a.id;
			showMenu(folderMenuItems(undefined), e.clientX, e.clientY);
		});
		tree.append(head);
		for (const { folder: f, depth } of ordered(folders.get(a.id) ?? [])) {
			const item = treeItem(f.name, depth + 1, f.id === folderID, () => {
				if (!f.noSelect) void openFolder(f.id);
			}, { count: unread[f.id], data: f.id });
			item.addEventListener("contextmenu", (e) => {
				e.preventDefault();
				void openFolder(f.id).then(() => showMenu(folderMenuItems(f), e.clientX, e.clientY));
			});
			tree.append(item);
		}
	}
	// Tags: the system pins narrow the list; each tag of yours is a folder.
	const root = treeItem("Tags", 0, false, () => {}, { root: true });
	tree.append(root);
	for (const t of tags) {
		const pin = pinOf[t.name.trim().toLowerCase()];
		if (pin || t.system) {
			if (!pin) continue;
			tree.append(treeItem(t.name, 1, false, () => {
				pins[pin] = !pins[pin];
				drawFolders();
				void reloadList();
			}, { color: t.color, check: pins[pin], data: "pin:" + pin }));
			continue;
		}
		const id = tagFolder(t.name);
		const item = treeItem(t.name, 1, id === folderID, () => void openFolder(id), { count: unread[id], color: t.color, data: id });
		item.addEventListener("contextmenu", (e) => {
			e.preventDefault();
			void openFolder(id).then(() => showMenu(folderMenuItems(undefined), e.clientX, e.clientY));
		});
		tree.append(item);
	}
	const box = $("outbox");
	box.hidden = !outbox;
	box.replaceChildren();
	if (outbox) {
		const n = unread[outbox.id];
		box.append(treeItem(outbox.name, 0, outbox.id === folderID, () => void openFolder(OUTBOX), { count: n, data: OUTBOX }));
	}
}

const columns = [
	{ title: "★", name: "Starred" }, { title: "📎", name: "Attachment" }, { title: "✉", name: "Status" },
	{ title: "Topic", name: "Topic" }, { title: "Who", name: "Who" }, { title: "When", name: "When" },
];

function drawHead(): void {
	const head = $("list-head");
	head.replaceChildren(...columns.map((c, i) => {
		const title = i === 4 && mixedFolders() ? "Who · Folder" : c.title;
		const b = button(title, () => {
			if (view.sortCol === i) view.sortAsc = !view.sortAsc;
			else {
				view.sortCol = i;
				view.sortAsc = i === 3 || i === 4;
			}
			saveView();
			void reloadList();
		}, { title: "Sort by " + (i === 4 && mixedFolders() ? "Who · Folder" : c.name) });
		b.setAttribute("aria-label", "Sort by " + c.name);
		if (view.sortCol === i) b.setAttribute("aria-sort", view.sortAsc ? "ascending" : "descending");
		return b;
	}));
}

function correspondent(m: Message): string {
	return displayName(firstAddress(kind === Kind.Sent || kind === Kind.Drafts ? m.To : m.From));
}

function drawList(): void {
	drawHead();
	const list = $("list");
	list.replaceChildren();
	const mixed = mixedFolders();
	rows.forEach((m, i) => {
		const status = !m.Read ? "●" : m.forwarded ? "↪" : m.answered ? "↩" : "";
		let who = correspondent(m);
		if (mixed && folderNames.get(m.Folder)) who += "  ·  " + folderNames.get(m.Folder);
		const topic = (m.threadId && muted.has(m.threadId) ? "🔕 " : "") + (m.Subject.trim() ? m.Subject : "(no subject)");
		const item = el("li", { className: m.Read ? "" : "unread" },
			el("span", { className: "c-star star", textContent: m.Starred ? "★" : "" }),
			el("span", { className: "c-att", textContent: m.HasAttach ? "📎" : "" }),
			el("span", { className: "c-status", textContent: status }),
			el("span", { className: "c-topic", textContent: topic }),
			el("span", { className: "c-who", textContent: who }),
			el("span", { className: "c-when when", textContent: when(m.Date) }));
		item.id = "row-" + i;
		item.setAttribute("role", "option");
		item.setAttribute("aria-selected", String(selected.has(m.ID)));
		item.setAttribute("aria-label", `${m.Read ? "" : "unread, "}${m.Starred ? "starred, " : ""}${who}, ${m.Subject || "no subject"}, ${when(m.Date)}`);
		item.addEventListener("click", (e) => clickRow(i, e.ctrlKey || e.metaKey, e.shiftKey));
		item.addEventListener("dblclick", () => openInTab());
		item.addEventListener("contextmenu", (e) => {
			e.preventDefault();
			if (!selected.has(m.ID)) clickRow(i, false, false);
			showMenu(messageMenuItems(), e.clientX, e.clientY);
		});
		list.append(item);
	});
	if (cursor >= 0) list.setAttribute("aria-activedescendant", "row-" + cursor);
	else list.removeAttribute("aria-activedescendant");
	$("list-empty").hidden = rows.length > 0;
	$("list-title").textContent = `${findFolder(folderID)?.name ?? "Messages"} · ${rows.length}`;
}

function drawSelection(): void {
	for (const item of $("list").children) {
		const i = Number(item.id.slice(4));
		item.setAttribute("aria-selected", String(selected.has(rows[i]?.ID)));
	}
	if (cursor >= 0) {
		$("list").setAttribute("aria-activedescendant", "row-" + cursor);
		document.getElementById("row-" + cursor)?.scrollIntoView({ block: "nearest" });
	}
	drawStatus();
}

function drawUndo(): void {
	const last = pending[pending.length - 1];
	const text = last ? (last.ids && last.ids.length > 1 ? `${last.done} · ${last.ids.length} messages` : last.done) : tagUndo?.label;
	$("undo").hidden = !text;
	if (text) $("undo-text").textContent = text;
}

function drawStatus(): void {
	const n = selected.size;
	if (!marked) $("st-note").textContent = `${unreadTotal} unread${n > 1 ? `  ·  ${n} selected` : ""}`;
	const f = findFolder(folderID);
	const name = f ? (f.virtual ? "Virtual · " + f.name : f.name) : folderID;
	$("st-shown").textContent = `${name}  ·  ${rows.length} shown${srv.added > 0 ? ` (${srv.added} from the server)` : ""}`;
	const element = $("st-link");
	if (up) {
		element.textContent = `${online ? "Online" : "Offline"} · ${backend}${queued ? ` · ${queued} queued` : ""}`;
		element.className = "";
	} else {
		element.textContent = link.text;
		element.className = link.problem ? "problem" : "";
	}
	$("st-version").textContent = version;
	$<HTMLButtonElement>("act-search").setAttribute("aria-pressed", String(query !== ""));
	$("act-search").title = !query ? "Search (Ctrl+F)" : searchAll ? `Searching all folders for “${query}” — click to change or clear` : `Searching for “${query}” — click to change or clear`;
}

// --- selection -------------------------------------------------------------------

function clickRow(i: number, toggle: boolean, extend: boolean): void {
	if (i < 0 || i >= rows.length) return;
	marked = "";
	if (extend && anchor >= 0) {
		selected = new Set(rows.slice(Math.min(anchor, i), Math.max(anchor, i) + 1).map((m) => m.ID));
	} else if (toggle) {
		if (selected.has(rows[i].ID) && selected.size > 1) selected.delete(rows[i].ID);
		else selected.add(rows[i].ID);
		anchor = i;
	} else {
		selected = new Set([rows[i].ID]);
		anchor = i;
	}
	cursor = i;
	drawSelection();
	if (!activeTab()) void showMessage(rows[i], !rows[i].Read);
}

function moveSel(by: number, extend = false): void {
	if (!rows.length) return;
	const i = Math.max(0, Math.min(rows.length - 1, cursor + by));
	if (extend) {
		if (anchor < 0) anchor = cursor;
		clickRow(i, false, true);
		cursor = i;
	} else clickRow(i, false, false);
}

function selectAll(): void {
	selected = new Set(rows.map((m) => m.ID));
	drawSelection();
	mark(`${selected.size} selected`);
}

// ids are what an action applies to: the open message tab's message, else
// every selected message (the window's s.ids()).
function ids(): string[] {
	const t = activeTab();
	if (t) return [t.msg.ID];
	return rows.filter((m) => selected.has(m.ID)).map((m) => m.ID);
}

// primary is the message an action on one acts on.
function primary(): Message | undefined {
	const t = activeTab();
	if (t) return shown?.ID === t.msg.ID ? shown : t.msg;
	const row = rows[cursor];
	if (row && shown?.ID === row.ID) return shown;
	return row;
}

function messageByID(id: string): Message | undefined {
	return rows.find((m) => m.ID === id) ?? (shown?.ID === id ? shown : undefined) ?? tabs.find((t) => t.msg.ID === id)?.msg;
}

// --- tabs (the window's title-bar tabs: Mail, then a message each) -----------

const tabs: { msg: Message }[] = [];
let tabAt = 0; // 0: Mail

function activeTab(): { msg: Message } | undefined {
	return tabAt > 0 ? tabs[tabAt - 1] : undefined;
}

function drawTabs(): void {
	const strip = $("tabs");
	strip.replaceChildren();
	strip.hidden = tabs.length === 0;
	const mk = (label: string, i: number) => {
		const t = el("div", { className: "tab" });
		t.setAttribute("role", "tab");
		t.setAttribute("aria-selected", String(i === tabAt));
		t.tabIndex = i === tabAt ? 0 : -1;
		t.append(el("span", { textContent: label }));
		t.addEventListener("click", () => selectTab(i));
		if (i > 0) {
			const x = button("×", () => closeTab(i), { className: "x", title: "Close Tab" });
			x.setAttribute("aria-label", "Close " + label);
			x.addEventListener("click", (e) => e.stopPropagation());
			t.append(x);
			t.addEventListener("contextmenu", (e) => {
				e.preventDefault();
				showMenu([
					{ label: "Close Tab", key: "Ctrl+W", run: () => closeTab(i) },
					{ label: "Close Other Tabs", run: () => closeOtherTabs(i) },
				], e.clientX, e.clientY);
			});
		}
		strip.append(t);
	};
	mk("Mail", 0);
	tabs.forEach((t, i) => mk(t.msg.Subject.trim() || "(no subject)", i + 1));
}

function selectTab(i: number): void {
	tabAt = Math.max(0, Math.min(i, tabs.length));
	document.body.classList.toggle("tabbed", tabAt > 0);
	drawTabs();
	const t = activeTab();
	if (t) void showMessage(t.msg, true);
	else if (rows[cursor]) void showMessage(rows[cursor]);
	else clearReader();
}

function closeTab(i: number): void {
	if (i <= 0 || i > tabs.length) return;
	tabs.splice(i - 1, 1);
	selectTab(tabAt >= i ? tabAt - 1 : tabAt);
}

function closeOtherTabs(i: number): void {
	const keep = tabs[i - 1];
	tabs.splice(0, tabs.length, keep);
	selectTab(1);
}

// openInTab is E (and Return, a double click, Open in New Tab): the
// message in a tab of its own.
function openInTab(): void {
	if (activeTab()) return;
	const m = rows[cursor];
	if (!m) return mark("No message");
	if (folderID && kind === Kind.Drafts && !searchAll) {
		void openDraft(m);
		return;
	}
	const at = tabs.findIndex((t) => t.msg.ID === m.ID);
	if (at >= 0) return selectTab(at + 1);
	tabs.push({ msg: m });
	selectTab(tabs.length);
}

// --- reading -----------------------------------------------------------------------

let shown: Message | undefined; // the message the reader shows, loaded
let shownGen = 0;
let readerPane = 0; // Message, Security, Source, Markdown
let attSel = -1;
type Security = {
	chips: { tone: number; mark: number; text: string; section: string }[];
	sections: { name: string; title: string; lines: { mark: number; text: string }[] }[];
	notes: { mark: number; text: string }[] | null;
	subject?: string; body?: string; opened?: boolean; encrypted?: boolean; locked?: boolean; keysLocked?: string;
	domain?: string; lookUp?: string; remote: number; confirmed: boolean; sender?: string; allowed: boolean;
};
let security: Security | undefined;
let remoteShown = false;
let looking = false;
let sourceFor = "";

const markGlyph = ["ℹ", "✓", "✗", "⚠", "?", "✉", "🔑", "🔒", "↪"];
const markClass = ["info", "check", "error", "warning", "question", "mail", "key", "lock", "forward"];
const toneClass = ["neutral", "good", "warn", "bad"];

function lineList(target: HTMLElement, lines: { mark: number; text: string }[]): void {
	target.replaceChildren(...lines.map((l) => {
		const li = el("li", {}, el("span", { className: "mark " + (markClass[l.mark] ?? "info"), textContent: markGlyph[l.mark] ?? "ℹ" }), el("span", { textContent: l.text }));
		li.setAttribute("aria-label", l.text);
		return li;
	}));
	target.hidden = lines.length === 0;
}

function clearReader(): void {
	shownGen++;
	shown = undefined;
	security = undefined;
	$("r-subject").textContent = "No message selected";
	for (const id of ["r-from", "r-to", "r-cc", "r-date", "r-extra"]) $(id).textContent = "";
	$("r-cc").hidden = true;
	for (const id of ["r-chips", "r-notes", "r-crypto", "r-unlocks", "r-invite", "r-actions", "r-attachments", "r-retry"]) $(id).hidden = true;
	$("r-text").textContent = "";
	$("r-text").dataset.placeholder = "Select a message (plain text)";
	$("r-security").replaceChildren();
	$("r-source").textContent = "";
	sourceFor = "";
	$<HTMLIFrameElement>("r-frame").removeAttribute("src");
	$("r-images").hidden = true;
}

function attachmentsOf(m: Message): string[] {
	return [...(m.Attachments ?? [])];
}

function attachPartID(m: Message, i: number): string {
	const names = attachmentsOf(m);
	const parts = (m.parts ?? []).filter((p) => (p.filename ?? "").trim() !== "");
	const p = parts.find((x) => x.filename === names[i] && x.id) ?? parts[i];
	return p?.id || `att-${i + 1}`;
}

function repliedForwarded(m: Message): string {
	if (m.answered && m.forwarded) return "You replied and forwarded";
	if (m.answered) return "You replied";
	if (m.forwarded) return "You forwarded";
	return "";
}

function drawHeaders(m: Message): void {
	$("r-subject").textContent = security?.subject || m.Subject;
	$("r-from").textContent = "From: " + m.From;
	$("r-to").textContent = "To: " + m.To;
	$("r-cc").textContent = "Cc: " + m.Cc;
	$("r-cc").hidden = !m.Cc.trim();
	const d = new Date(m.Date);
	$("r-date").textContent = "Date: " + (isNaN(d.getTime()) ? m.Date : d.toLocaleString());
	const extra: string[] = [];
	const own = (m.Tags ?? []).filter((t) => !isSystemTag(t));
	if (own.length) extra.push("Tags: " + own.join(", "));
	if (attachmentsOf(m).length) extra.push(pluralize(attachmentsOf(m).length, "attachment"));
	const did = repliedForwarded(m);
	if (did) extra.push(did);
	$("r-extra").textContent = extra.join("  ·  ");
	drawAttachments(m);
}

function drawAttachments(m: Message): void {
	const names = attachmentsOf(m);
	if (attSel >= names.length) attSel = names.length ? 0 : -1;
	if (attSel < 0 && names.length) attSel = 0;
	const list = $("r-attachments");
	list.replaceChildren(...names.map((name, i) => {
		const li = el("li", { textContent: name, tabIndex: 0 });
		li.setAttribute("role", "option");
		li.setAttribute("aria-selected", String(i === attSel));
		li.addEventListener("click", () => {
			attSel = i;
			drawAttachments(m);
			mark("Attachment: " + name);
		});
		li.addEventListener("dblclick", () => void openAttachment(i));
		li.addEventListener("keydown", (e) => {
			if (e.key === "Enter") void openAttachment(i);
		});
		return li;
	}));
	list.hidden = names.length === 0;
	const html = !!(m.html ?? "").trim();
	for (const id of ["r-att-open", "r-att-save", "r-att-all"]) $(id).hidden = names.length === 0;
	$("r-open-html").hidden = !html;
	$("r-actions").hidden = names.length === 0 && !html;
}

function setText(placeholder: string, text: string): void {
	const pre = $("r-text");
	pre.dataset.placeholder = placeholder;
	pre.textContent = text || placeholder;
}

// showMessage loads m and shows it in the reader: its header, then its
// text, its invitation, what the security checks say.
async function showMessage(row: Message, read = false): Promise<void> {
	const gen = ++shownGen;
	if (row.ID !== shown?.ID) {
		security = undefined;
		remoteShown = false;
		looking = false;
		sourceFor = "";
		attSel = -1;
		$("r-security").replaceChildren();
		$("r-chips").hidden = $("r-notes").hidden = $("r-crypto").hidden = $("r-unlocks").hidden = true;
		$("r-invite").hidden = true;
	}
	drawHeaders(row);
	setText("Loading message…", "");
	let m: Message | undefined;
	try {
		m = await mail?.Message(row.ID);
	} catch (error) {
		if (gen !== shownGen) return;
		setText("This message cannot be read", "Couldn't load the message.\n\n" + words(error));
		$("r-retry").hidden = false;
		return;
	}
	if (!m || gen !== shownGen) return;
	$("r-retry").hidden = true;
	shown = m;
	drawHeaders(m);
	if (m.encrypted) setText("This message is encrypted. Asking secretvault to open it…", "");
	else setText("This message has no text", displayBody(m));
	// read as the window marks it: a click on it, a move to it, a tab
	if (read && !m.Read) {
		void done("Read", (c) => c.SetFlags({ id: m!.ID, patch: { read: true } }));
	}
	void loadInvite(m);
	await loadSecurity(m, gen);
	showPane(readerPane);
}

// displayBody is what the Message tab shows (mailcore.DisplayBody): the
// plain text, else the HTML part as text.
function displayBody(m: Message): string {
	if (m.Body.trim()) return m.Body;
	if (m.html) {
		const doc = new DOMParser().parseFromString(m.html, "text/html");
		return (doc.body.innerText || doc.body.textContent || "").trim();
	}
	return "";
}

async function loadSecurity(m: Message, gen: number): Promise<void> {
	const sec = await getJSON<Security>("/mail/security?id=" + encodeURIComponent(m.ID));
	if (gen !== shownGen || !sec) return;
	security = sec;
	if (sec.subject) $("r-subject").textContent = sec.subject;
	const chips = $("r-chips");
	chips.replaceChildren(...sec.chips.map((c) => {
		const b = button(`${markGlyph[c.mark] ?? ""} ${c.text}`, () => {
			showPane(1);
			document.getElementById("sec-" + c.section)?.scrollIntoView();
		}, { className: "chip " + toneClass[c.tone], title: "Shows the Security tab" });
		return b;
	}));
	chips.hidden = sec.chips.length === 0;
	lineList($("r-notes"), sec.notes ?? []);
	$("r-unlocks").hidden = !sec.locked && !sec.keysLocked;
	$("r-unlock").hidden = !sec.locked;
	$("r-unlock-keys").hidden = !sec.keysLocked || !!sec.locked;
	if (sec.opened && sec.body !== undefined) setText("The decrypted message has no text", sec.body);
	else if (m.encrypted) setText("This message is encrypted, and was not opened.", "");
	drawSecurity();
}

function drawSecurity(): void {
	const box = $("r-security");
	box.replaceChildren();
	const sec = security;
	if (!sec) return;
	for (const s of sec.sections) {
		const section = el("section", { id: "sec-" + s.name }, el("h3", { textContent: s.title }));
		if (s.name === "domain" && sec.domain) {
			const b = button(looking ? `Looking up ${sec.domain}…` : sec.lookUp ?? "", () => void lookUpDomain(sec.domain!), { id: "r-lookup" });
			b.disabled = looking;
			section.append(el("p", {}, b));
		}
		const ul = el("ul", { className: "lines" });
		lineList(ul, s.lines);
		section.append(ul);
		box.append(section);
	}
}

async function lookUpDomain(domain: string): Promise<void> {
	const m = shown;
	if (!m) return;
	looking = true;
	drawSecurity();
	await run("Look up", (c) => c.CheckDomain(domain));
	looking = false;
	if (shown?.ID !== m.ID) return;
	await loadSecurity(m, shownGen);
	document.getElementById("sec-domain")?.scrollIntoView();
}

function showPane(i: number): void {
	readerPane = i;
	const names = ["message", "security", "source", "markdown"];
	names.forEach((n, j) => {
		$("r-tab-" + n).setAttribute("aria-selected", String(i === j));
		$("r-pane-" + n).hidden = i !== j;
	});
	const m = shown;
	switch (i) {
		case 0: mark("Message"); break;
		case 1: mark("Security"); break;
		case 2:
			mark("Source  ·  GoFramework Code");
			if (m && sourceFor !== m.ID) void loadSource(m);
			break;
		case 3:
			mark("Markdown");
			drawMarkdown();
			break;
	}
}

async function loadSource(m: Message): Promise<void> {
	sourceFor = m.ID;
	$("r-source").textContent = "Loading source…";
	try {
		const raw = await mail!.Source(m.ID);
		if (shown?.ID === m.ID) $("r-source").textContent = new TextDecoder().decode(raw);
	} catch (error) {
		sourceFor = "";
		$("r-source").textContent = "Couldn't load the source.\n\n" + words(error);
	}
}

const remoteImagesNotice = "Remote images are not shown — loading them tells the sender you opened this.";
const unconfirmedImagesNote = "This sender's images load by themselves only when your mail server confirms the message came from them, and it did not confirm this one.";

function drawMarkdown(): void {
	const m = shown;
	const frame = $<HTMLIFrameElement>("r-frame");
	if (!m) {
		frame.removeAttribute("src");
		return;
	}
	const sec = security;
	const sender = sec?.sender ?? "";
	const confirmed = !!sec?.confirmed;
	const auto = !!sec?.allowed && confirmed;
	const remote = remoteShown || auto;
	const bar = $("r-images");
	bar.hidden = !sec || sec.remote === 0 || remote;
	$("r-images-notice").textContent = sec?.allowed && !confirmed ? remoteImagesNotice + " " + unconfirmedImagesNote : remoteImagesNotice;
	$("r-always").hidden = !(sender.includes("@") && confirmed);
	$("r-always").title = "Load remote images in every message from " + sender;
	frame.src = `/mail/markdown?id=${encodeURIComponent(m.ID)}${remote ? "&remote=1" : ""}${m.encrypted ? "&decrypt=1" : ""}`;
}

async function openAttachment(i: number): Promise<void> {
	const m = shown;
	if (!m) return;
	const name = attachmentsOf(m)[i];
	if (name === undefined) return;
	mark("Opening " + name + "…");
	const p = await run("Open", (c) => c.OpenPart({ id: m.ID, partId: attachPartID(m, i) }));
	if (!p) return;
	mark(p.path ? "Opened " + p.path : "Attachment: " + name);
}

function saveAttachment(i: number): void {
	const m = shown;
	if (!m || i < 0) return;
	download(`/mail/part?id=${encodeURIComponent(m.ID)}&part=${encodeURIComponent(attachPartID(m, i))}`);
}

function saveAllAttachments(): void {
	const m = shown;
	if (!m) return;
	const n = attachmentsOf(m).length;
	for (let i = 0; i < n; i++) saveAttachment(i);
	mark(`Saved ${n} attachment(s)`);
}

// --- the invitation (the window's invite card, its words from mailwords) -----

type InviteWords = {
	has: boolean; heading?: string; summary?: string; when?: string; who?: string; state?: string; note?: string;
	canOpen?: boolean; needsReply?: boolean; counter?: boolean; answer?: string; you?: string; partId?: string; messageId?: string;
	answered?: string; sending?: string;
};
let invite: InviteWords | undefined;
let inviteIdentities: Identity[] = [];
let inviteSending = false;

async function loadInvite(m: Message): Promise<void> {
	$("r-invite").hidden = true;
	invite = undefined;
	const hasPart = (m.parts ?? []).some((p) => /text\/calendar|application\/ics/i.test(p.mimeType)) || /\.ics$/i.test((m.Attachments ?? []).join(" "));
	if (!hasPart) return;
	const got = await getJSON<InviteWords>("/mail/invite?id=" + encodeURIComponent(m.ID));
	if (!got?.has || shown?.ID !== m.ID) return;
	invite = got;
	inviteIdentities = (await run("Identities", (c) => c.Identities(""))) ?? [];
	input("i-tell").checked = true;
	input("i-note").value = "";
	drawInvite();
}

function drawInvite(): void {
	const inv = invite;
	if (!inv?.has) return;
	const compact = view.inviteCompact;
	$("i-what").textContent = `${inv.heading}: ${inv.summary}`;
	$("i-when").textContent = inv.when ?? "";
	$("i-who").textContent = inv.who ?? "";
	$("i-who").hidden = compact;
	$("i-state").textContent = inviteSending ? $("i-state").textContent : (inv.state ?? "") + (inv.note ? " " + inv.note : "");
	$("i-more").textContent = compact ? "More" : "Less";
	$("i-calendar").hidden = !inv.canOpen;
	const needs = !!inv.needsReply, counter = !!inv.counter;
	$("i-buttons").hidden = !needs && !counter;
	for (const [id, ps] of [["i-yes", "ACCEPTED"], ["i-maybe", "TENTATIVE"], ["i-no", "DECLINED"]] as const) {
		const b = $<HTMLButtonElement>(id);
		b.hidden = !needs;
		b.disabled = !needs || inviteSending || inv.answer === ps;
		b.className = ps === "ACCEPTED" && inv.answer !== ps ? "primary" : "";
	}
	$("i-decline-counter").hidden = !counter;
	$<HTMLButtonElement>("i-decline-counter").disabled = inviteSending;
	const pick = needs && !inv.you && inviteIdentities.length > 1;
	const as = $<HTMLSelectElement>("i-as");
	if (pick && as.options.length !== inviteIdentities.length) {
		as.replaceChildren(...inviteIdentities.map((id) => el("option", { value: id.id, textContent: `${id.name} <${id.address}>` })));
	}
	$("i-as-row").hidden = !pick;
	$("i-tell").parentElement!.hidden = !needs;
	$("i-opts").hidden = compact || (!needs && !counter);
	$("r-invite").hidden = false;
}

async function answerInvite(ps: string): Promise<void> {
	const m = shown;
	const inv = invite;
	if (!m || !inv || inviteSending) return;
	const noSend = ps !== "DECLINECOUNTER" && !$("i-tell").parentElement!.hidden && !input("i-tell").checked;
	const as = $<HTMLSelectElement>("i-as");
	const identityId = !$("i-as-row").hidden ? as.value : undefined;
	const q = `/mail/invite?id=${encodeURIComponent(m.ID)}${noSend ? "&nosend=1" : ""}`;
	inviteSending = true;
	const before = await getJSON<InviteWords>(q + "&sending=" + ps);
	$("i-state").textContent = before?.sending ?? "";
	drawInvite();
	const got = await run("Invitation", (c) => c.AnswerInvite({ id: m.ID, partstat: ps, comment: input("i-note").value.trim() || undefined, noSend, identityId }));
	inviteSending = false;
	if (!got) {
		drawInvite();
		return;
	}
	input("i-note").value = "";
	const after = await getJSON<InviteWords>(q + "&answered=" + ps);
	if (after?.has) invite = after;
	drawInvite();
	if (after?.answered) mark(after.answered);
}

async function openInCalendar(): Promise<void> {
	const inv = invite;
	if (!inv?.messageId || !inv.partId) return;
	if (await run("Open in Calendar", (c) => c.OpenPart({ id: inv.messageId!, partId: inv.partId! }))) mark(`Opened “${inv.summary}” in your calendar application`);
}

// --- acting ------------------------------------------------------------------------

async function removeLater(targets: string[], dest: string, what: string, doneWord: string): Promise<void> {
	if (!targets.length) return;
	tagUndo = undefined;
	const at = cursor;
	const p = await run(what, (c) => c.Remove({ ids: targets, dest, what, done: doneWord }));
	if (!p) return;
	pending = [p];
	drawUndo();
	for (const id of targets) {
		const t = tabs.findIndex((x) => x.msg.ID === id);
		if (t >= 0) closeTab(t + 1);
	}
	selected = new Set();
	await reloadList();
	if (rows.length) clickRow(Math.min(Math.max(at, 0), rows.length - 1), false, false);
	else clearReader();
	mark(doneWord);
}

function special(accountId: string, k: number): Folder | undefined {
	return (folders.get(accountId) ?? []).find((f) => f.kind === k && !f.parent) ?? (folders.get(accountId) ?? []).find((f) => f.kind === k);
}

function messageAccount(): string {
	return primary()?.AccountID || accountID();
}

const deleteSel = () => void removeLater(ids(), "", "Delete", "Deleted");
function archive(): void {
	const a = special(messageAccount(), Kind.Archive);
	if (!a) return mark("No Archives folder");
	void removeLater(ids(), a.id, "Archive", "Archived");
}
function junk(): void {
	const j = special(messageAccount(), Kind.Junk);
	if (!j) return mark("No Junk folder");
	void removeLater(ids(), j.id, "Junk", "Moved to Junk");
}

async function undoLast(): Promise<void> {
	const last = pending[pending.length - 1];
	if (!last && tagUndo) {
		const u = tagUndo;
		tagUndo = undefined;
		for (const [id, before] of u.before) await done("Tag", (c) => c.SetFlags({ id, patch: { tags: before } }));
		drawUndo();
		await reloadList();
		if (shown && u.before.has(shown.ID)) {
			shown.Tags = u.before.get(shown.ID) ?? null;
			drawHeaders(shown);
		}
		return mark("Undone: " + u.label);
	}
	if (!last) return;
	if (!(await run("Undo", (m) => m.Undo(last.id)))) return;
	pending = [];
	drawUndo();
	await reloadList();
	const i = rows.findIndex((r) => last.ids?.includes(r.ID));
	if (i >= 0) clickRow(i, false, false);
	mark("Undone: " + last.done);
}

async function setFlags(patch: { read?: boolean; starred?: boolean }): Promise<void> {
	for (const id of ids()) await done("Flags", (c) => c.SetFlags({ id, patch }));
	if (shown && ids().includes(shown.ID)) {
		if (patch.read !== undefined) shown.Read = patch.read;
		if (patch.starred !== undefined) shown.Starred = patch.starred;
	}
	await reloadList();
}
const setRead = (read: boolean) => void setFlags({ read });
function toggleStar(): void {
	const m = primary();
	if (m) void setFlags({ starred: !m.Starred });
}

function tagNames(): string[] {
	const out = tags.filter((t) => !t.system && !isSystemTag(t.name)).map((t) => t.name);
	return out;
}

function tagMenuItems(): MenuItem[] {
	const m = primary();
	const has = new Set(m?.Tags ?? []);
	const items: MenuItem[] = tagNames().map((name) => ({ label: name, checked: has.has(name), run: () => void toggleTag(name) }));
	if (!items.length) items.push({ label: "(no tags — add them in Settings)", disabled: true });
	return items;
}

function showTagMenu(): void {
	if (!ids().length) return mark("No selection");
	const row = document.getElementById("row-" + cursor);
	const r = (activeTab() || !row ? $("r-text") : row).getBoundingClientRect();
	showMenu(tagMenuItems(), r.left + 24, activeTab() || !row ? r.top + 8 : r.bottom);
}

async function toggleTag(tag: string): Promise<void> {
	const targets = ids();
	if (!targets.length) return mark("No selection");
	const before = new Map<string, string[]>();
	let added = false;
	for (const id of targets) {
		const m = messageByID(id);
		if (!m) continue;
		const now = [...(m.Tags ?? [])];
		before.set(id, now);
		const next = now.some((t) => t.toLowerCase() === tag.toLowerCase()) ? now.filter((t) => t.toLowerCase() !== tag.toLowerCase()) : [...now, tag];
		added ||= next.includes(tag);
		await done("Tag", (c) => c.SetFlags({ id, patch: { tags: next } }));
		m.Tags = next;
		if (shown?.ID === id) shown.Tags = next;
	}
	if (shown) drawHeaders(shown);
	let label = (added ? "Tagged " : "Took off ") + tag;
	if (before.size > 1) label = `${label} · ${before.size} messages`;
	pending = [];
	tagUndo = { before, label };
	drawUndo();
	mark(label);
	await reloadList();
}

async function muteThread(): Promise<void> {
	const m = primary();
	if (!m) return mark("No message");
	const tid = m.threadId || m.ID;
	if (!(await done("Mute Thread", (api) => api.MuteThread({ threadId: tid, muted: true })))) return;
	mark("Muted thread");
	await reloadList();
}

async function addVIP(): Promise<void> {
	const m = primary();
	if (!m) return mark("No message");
	const v = await run("Add sender to VIP", (api) => api.PutVIP({ address: bareAddress(m.From), name: displayName(m.From) }));
	if (v) mark("VIP: " + v.address);
}

async function viewSource(): Promise<void> {
	const m = primary();
	if (!m) return mark("No message");
	mark("Message Source: loading…");
	const raw = await run("Message Source", (api) => api.Source(m.ID));
	if (!raw) return;
	$("source-text").textContent = new TextDecoder().decode(raw);
	$<HTMLDialogElement>("dlg-source").showModal();
	$("source-text").focus();
	mark("Message Source");
}

function printMessage(): void {
	const m = primary();
	if (!m) return mark("No message");
	// the message laid out as the window prints it, as a PDF: the browser
	// shows it in a tab of its own, and prints it from there
	window.open("/mail/print?id=" + encodeURIComponent(m.ID), "_blank", "noopener");
	mark("Print: the message opens as a PDF to print");
}

function saveMessageAs(): void {
	const m = primary();
	if (!m) return mark("No message");
	download("/mail/eml?id=" + encodeURIComponent(m.ID));
	mark("Saved " + (m.Subject || "message") + ".eml");
}

function openHTML(): void {
	const m = shown;
	if (!m) return;
	window.open("/mail/open?id=" + encodeURIComponent(m.ID), "_blank", "noopener");
	mark("Opened in your browser");
}

async function fetchMail(): Promise<void> {
	const acct = accountID();
	mark("Fetching…");
	const res = await run("Fetch", (m) => m.Sync(acct));
	await reloadAll();
	if (!res) return;
	if (res.error) return mark("Sync: " + res.error);
	mark(res.new === 0 ? "No new messages on " + acct : `Downloaded ${res.new} message(s)`);
}

function moveMenuItems(): MenuItem[] {
	const acct = primary()?.AccountID || accountID();
	const items: MenuItem[] = ordered(folders.get(acct) ?? []).map(({ folder: f, depth }) => ({
		label: "    ".repeat(depth) + f.name, disabled: f.id === folderID,
		run: () => void removeLater(ids(), f.id, "Move", "Moved to " + f.name),
	}));
	return items.length ? items : [{ label: "(no folders)", disabled: true }];
}

// messageMenuItems is the window's message menu (ui.go messageMenu).
function messageMenuItems(): MenuItem[] {
	const m = primary();
	return [
		{ label: "Open in New Tab", key: "E", run: openInTab, id: "mm-open" },
		{ sep: true },
		{ label: "Reply", key: "R", run: () => void prepare("reply") },
		{ label: "Reply All", key: "Shift+R", run: () => void prepare("replyAll") },
		{ label: "Forward", key: "F", run: () => void prepare("forward") },
		{ sep: true },
		{ label: "Mark as Read", key: "M", run: () => setRead(true) },
		{ label: "Mark as Unread", run: () => setRead(false) },
		{ label: m?.Starred ? "Unstar" : "Star", key: "S", run: toggleStar },
		{ sep: true },
		{ label: "Tag", key: "T", sub: tagMenuItems, id: "mm-tag" },
		{ label: "Mute Thread", run: () => void muteThread() },
		{ label: "Add sender to VIP", run: () => void addVIP() },
		{ label: "Archive", key: "A", run: archive },
		{ label: "Move to", sub: moveMenuItems, id: "mm-move" },
		{ label: "Junk", key: "J", run: junk },
		{ label: "Delete", key: "D", run: deleteSel },
		{ sep: true },
		{ label: "Print…", key: "Ctrl+P", run: printMessage, id: "mm-print" },
		{ label: "Save As…", run: saveMessageAs, id: "mm-save" },
	];
}

// --- folders (the window's folder menu) --------------------------------------

function askName(title: string, label: string, value: string, ok: string, then: (name: string) => Promise<boolean>): void {
	$("name-title").textContent = title;
	$("name-label").textContent = label;
	$("name-ok").textContent = ok;
	const field = input("name-input");
	field.value = value;
	$<HTMLFormElement>("name-form").onsubmit = async (e) => {
		e.preventDefault();
		const name = field.value.trim();
		if (!name) return;
		if (await then(name)) $<HTMLDialogElement>("dlg-name").close();
	};
	$<HTMLDialogElement>("dlg-name").showModal();
	field.select();
}

function newFolder(parent?: Folder): void {
	const accountId = parent?.accountId ?? accountID();
	if (!accountId) return note("No account yet: Settings › Accounts › Add.");
	askName(parent ? `New Folder in “${parent.name}”` : "New Folder", "Folder name", "", "Create", async (name) => {
		if (!(await run("New Folder", (m) => m.CreateFolder({ accountId, name, parent: parent?.id })))) return false;
		mark("Created " + name);
		await reloadAll();
		return true;
	});
}

function folderMoveItems(f: Folder): MenuItem[] {
	const list = (folders.get(f.accountId) ?? []).filter((x) => !x.virtual);
	const inside = (x: Folder): boolean => {
		for (let p = x.parent, hops = 0; p && hops < 64; p = list.find((y) => y.id === p)?.parent, hops++) if (p === f.id) return true;
		return false;
	};
	const items: MenuItem[] = [{ label: "Top Level", disabled: !f.parent, run: () => void moveFolder(f, "") }, { sep: true }];
	for (const { folder: x, depth } of ordered(list)) {
		if (x.id === f.id || inside(x)) continue;
		items.push({ label: "    ".repeat(depth) + x.name, disabled: x.id === f.parent, run: () => void moveFolder(f, x.id) });
	}
	return items;
}

async function moveFolder(f: Folder, parent: string): Promise<void> {
	if (!(await run("Move Folder", (m) => m.MoveFolder({ folderId: f.id, parent: parent || undefined })))) return;
	await reloadAll();
	mark("Moved " + f.name);
}

async function emptyTrash(): Promise<void> {
	const trash = special(accountID(), Kind.Trash);
	if (!trash) return mark("No Trash");
	const list = (await run("Empty Trash", (m) => all(m.Messages({ folderId: trash.id })))) ?? [];
	if (!list.length) return mark("Trash is empty");
	if ((await confirmChoice("Empty Trash?", `Permanently delete ${list.length} messages? (demo store only)`, ["Yes", "No"])) !== 0) return mark("Kept trash");
	mark("Emptying Trash…");
	if (await done("Empty Trash", (m) => m.Delete(list.map((x) => x.ID)))) mark("Trash emptied");
	selected = new Set();
	await reloadAll();
}

async function removeCurrentAccount(): Promise<void> {
	const a = accounts.find((x) => x.id === accountID());
	if (!a) return void warn("Remove account", "There is no account to remove.");
	if (!(await confirmAccountRemoval(a))) return;
	if (await done("Remove account", (m) => m.DeleteAccount(a.id))) mark("Account removed");
	account = "";
	folderID = "";
	await reloadAll();
}

async function confirmAccountRemoval(a: Account): Promise<boolean> {
	return confirmYes("Remove account?", `Remove ${a.name} <${a.address}> (${protocolLabel(a)})?\n\nThis deletes the account from mail.json and the local cache. Messages on the server are not deleted.`);
}

function protocolLabel(a: Account): string {
	if (a.id === "local" || (a.protocol ?? "").toLowerCase() === "local") return "Local (no server)";
	const pop = (a.protocol ?? "").toLowerCase().startsWith("pop") || (!a.protocol && (a.transport === "pop3" || a.transport === "pop"));
	if (a.transport === "memory") return pop ? "POP3 (demo)" : "IMAP (demo)";
	return pop ? "POP3" : "IMAP";
}

// folderMenuItems is the window's folder menu (ui.go's tree OnContext): f
// the folder it was opened on, undefined on an account or a tag.
function folderMenuItems(f: Folder | undefined): MenuItem[] {
	const items: MenuItem[] = [
		{ label: "Fetch", run: () => void fetchMail() },
		{ label: "New Folder…", run: () => newFolder() },
	];
	if (f && !f.virtual) {
		if (!f.noSelect) {
			items.push({
				label: "Mark Folder Read", run: async () => {
					mark("Marking read…");
					if (!(await done("Mark Folder Read", (m) => m.MarkFolderRead(f.id)))) return;
					await reloadAll();
					mark("Folder marked read");
				},
			});
		}
		items.push({ label: "New Subfolder…", run: () => newFolder(f) });
		if (f.kind === Kind.Custom) {
			items.push(
				{
					label: "Rename Folder…", run: () => askName("Rename Folder", `New name for “${f.name}”`, f.name, "Rename", async (name) => {
						if (name !== f.name && !(await run("Rename Folder", (m) => m.RenameFolder({ folderId: f.id, name })))) return false;
						await reloadAll();
						mark(`Renamed ${f.name} to ${name}`);
						return true;
					}),
				},
				{ label: "Move Folder To", sub: () => folderMoveItems(f), id: "fm-move" },
				{
					label: "Delete Folder…", run: async () => {
						if (!(await confirmYes("Delete folder?", `Delete “${f.name}” and its messages from the server? This cannot be undone.`))) return;
						if (!(await done("Delete Folder", (m) => m.DeleteFolder(f.id)))) return;
						mark("Deleted " + f.name);
						folderID = "";
						await reloadAll();
					},
				},
			);
		}
		if (!f.noSelect) {
			items.push({
				label: "Compact Folder", run: async () => {
					mark(`Compacting ${f.name}…`);
					if (!(await done("Compact Folder", (m) => m.CompactFolder(f.id)))) return;
					await reloadAll();
					mark("Compacted " + f.name);
				},
			});
		}
	}
	items.push({ sep: true }, { label: "Remove Account…", run: () => void removeCurrentAccount() }, { label: "Empty Trash", run: () => void emptyTrash(), id: "fm-empty-trash" });
	return items;
}

async function openFolder(id: string): Promise<void> {
	folderID = id;
	const f = findFolder(id);
	if (f && f.accountId && !["tags", "unified"].includes(f.accountId) && !isVirtual(id)) account = f.accountId;
	if (searchAll) searchAll = false;
	selected = new Set();
	cursor = -1;
	marked = "";
	drawFolders();
	await reloadList();
	if (!isVirtual(id)) void done("Focus", (m) => m.FocusFolder(id));
}

async function openAccountInbox(acct: string): Promise<void> {
	account = acct;
	const inbox = special(acct, Kind.Inbox);
	if (inbox) await openFolder(inbox.id);
}

// --- search (the window's search dialog) --------------------------------------

function openSearch(): void {
	input("search").value = query;
	input("search-all").checked = searchAll;
	input("search-server").checked = srv.on;
	$<HTMLDialogElement>("dlg-search").showModal();
	input("search").select();
}

function setSearch(q: string, everywhere: boolean, server: boolean): void {
	query = q.trim();
	searchAll = everywhere && query !== "";
	if (server !== srv.on) {
		srv.on = server;
		srv.asked = srv.key = "";
		srv.hits = [];
	}
	selected = new Set();
	cursor = -1;
	void reloadList();
	mark(!query ? "Search cleared" : searchAll ? `Searching all folders for “${query}”` : `Searching for “${query}”`);
}

// --- writing (the window's Write) ------------------------------------------------

let identities: Identity[] = [];
let attached: { name: string; mime: string; data: Uint8Array }[] = [];
let draftID = "";
let forwardOf = "";
let base: Message | undefined;
let written = "";
let signingKeys: SigningKeys | undefined;
let signTouched = false;
let autosaveTimer = 0;

function writtenNow(): string {
	return ["w-to", "w-cc", "w-bcc", "w-subject", "w-body"].map((id) => input(id).value).join("\u0000") + attached.length;
}

async function checkKeys(): Promise<void> {
	const id = identities[$<HTMLSelectElement>("w-from").selectedIndex];
	const from = id ? `${id.name} <${id.address}>` : "";
	const keys = await run("Keys", (c) => c.SigningKeys(from));
	signingKeys = keys;
	const sign = input("w-sign");
	$("w-security-row").hidden = !keys?.available;
	if (!keys) return;
	if (keys.locked) {
		$("w-keynote").textContent = "secretvault is locked: signed if it holds a key for this address";
		sign.disabled = false;
	} else if (keys.canSign) {
		$("w-keynote").textContent = "";
		sign.disabled = false;
		if (!signTouched) sign.checked = true;
	} else {
		$("w-keynote").textContent = "secretvault holds no key for this address";
		sign.checked = false;
		sign.disabled = true;
	}
}

async function openWrite(m: Partial<Message>, forward: string, title: string, draft = ""): Promise<void> {
	identities = (await run("Identities", (c) => c.Identities(""))) ?? [];
	const from = $<HTMLSelectElement>("w-from");
	from.replaceChildren(...identities.map((id) => el("option", { value: id.id, textContent: `${id.name} <${id.address}>` })));
	let pick = identities.findIndex((id) => id.id === m.identityId);
	if (pick < 0) pick = identities.findIndex((id) => id.accountId === accountID());
	from.selectedIndex = Math.max(pick, 0);
	input("w-to").value = m.To ?? "";
	input("w-cc").value = m.Cc ?? "";
	input("w-bcc").value = m.Bcc ?? "";
	input("w-subject").value = m.Subject ?? "";
	let body = m.Body ?? "";
	const id = identities[from.selectedIndex];
	if (!m.Body && !draft && id?.signature) body = "\n\n-- \n" + id.signature + "\n";
	$<HTMLTextAreaElement>("w-body").value = body;
	attached = [];
	drawAttached();
	draftID = draft;
	forwardOf = forward;
	base = m as Message;
	signTouched = !!m.protect;
	input("w-sign").checked = !!(m.protect?.sign || m.protect?.signIfKey);
	input("w-encrypt").checked = !!m.protect?.encrypt;
	$("write-title").textContent = title;
	written = writtenNow();
	$<HTMLDialogElement>("dlg-write").showModal();
	(m.To ? $("w-body") : $("w-to")).focus();
	void checkKeys();
	clearInterval(autosaveTimer);
	autosaveTimer = window.setInterval(() => void autosave(), 10_000);
	mark("Write");
}

// autosave keeps what is written in Drafts as it goes, as the window's
// Write does every ten seconds.
async function autosave(): Promise<void> {
	if (!$<HTMLDialogElement>("dlg-write").open) {
		clearInterval(autosaveTimer);
		return;
	}
	if (writtenNow() === written) return;
	await keepDraft(true);
}

function drawAttached(): void {
	const list = $("w-attached");
	list.replaceChildren(...attached.map((f, i) => {
		const off = button("×", () => {
			attached.splice(i, 1);
			drawAttached();
		}, { title: "Take it off" });
		off.setAttribute("aria-label", "Take off " + f.name);
		return el("li", {}, el("span", { textContent: `${f.name} ${size(f.data.length)}` }), off);
	}));
	$("w-attached-row").hidden = attached.length === 0;
}

function protection() {
	if (!signingKeys?.available) return base?.protect ?? undefined;
	const p: { sign?: boolean; signIfKey?: boolean; encrypt?: boolean } = { encrypt: input("w-encrypt").checked || undefined };
	if (input("w-sign").checked) {
		if (signTouched || signingKeys.canSign) p.sign = true;
		else p.signIfKey = true;
	}
	return p.sign || p.signIfKey || p.encrypt ? p : undefined;
}

function composed(): { accountId: string; identityId: string; message: Message } {
	const id = identities[$<HTMLSelectElement>("w-from").selectedIndex];
	const accountId = id?.accountId ?? accountID();
	const message = {
		ID: "", Folder: "", AccountID: accountId, From: id ? `${id.name} <${id.address}>` : "",
		To: input("w-to").value.trim(), Cc: input("w-cc").value.trim(),
		Bcc: input("w-bcc").value.trim(), Subject: input("w-subject").value.trim(),
		Date: new Date().toISOString(), Size: 0, Read: true, Starred: false, HasAttach: attached.length > 0, Tags: null,
		Body: $<HTMLTextAreaElement>("w-body").value, Attachments: null, identityId: id?.id,
		inReplyTo: base?.inReplyTo, references: base?.references, signatureInBody: true, protect: protection(),
	} as Message;
	return { accountId, identityId: id?.id ?? "", message };
}

async function send(): Promise<void> {
	const { accountId, identityId, message } = composed();
	if (!message.To && !message.Cc && !message.Bcc) {
		toast("Who is it to? To is empty");
		$("w-to").focus();
		return;
	}
	if (!message.Subject && (await confirmChoice("No subject", "Send it without a subject?", ["Send", "Write one"])) !== 0) {
		$("w-subject").focus();
		return;
	}
	const total = attached.reduce((n, f) => n + f.data.length, 0);
	const buffer = new Uint8Array(total);
	let at = 0;
	for (const f of attached) {
		buffer.set(f.data, at);
		at += f.data.length;
	}
	mark("Sending…");
	const sent = await run("Send", (m) => m.Send({
		accountId, identityId, message, id: draftID || undefined, forwardOf: forwardOf || undefined,
		attachments: attached.map((f) => ({ name: f.name, mime: f.mime, size: f.data.length })),
	}, buffer));
	if (!sent) return;
	mark(sent.queued ? "Not sent now, kept in the Outbox: " + sent.queued : "Sent");
	written = writtenNow();
	clearInterval(autosaveTimer);
	$<HTMLDialogElement>("dlg-write").close();
	await reloadAll();
}

async function keepDraft(quiet = false): Promise<boolean> {
	const { accountId, message } = composed();
	const kept = await run("Draft", (m) => m.SaveDraft({ accountId, message, id: draftID || undefined }));
	if (!kept) return false;
	draftID = kept.id;
	written = writtenNow();
	if (!quiet) mark(attached.length ? "Saved to Drafts (attachments are kept only when it is sent)" : "Saved to Drafts");
	return true;
}

async function closeWrite(): Promise<void> {
	if (writtenNow() !== written) {
		const choice = await confirmChoice("Close Write", "Keep what is written as a draft?", ["Keep as a draft", "Discard", "Go on writing"]);
		if (choice === 2 || choice === -1) return;
		if (choice === 0 && !(await keepDraft())) return;
	}
	clearInterval(autosaveTimer);
	$<HTMLDialogElement>("dlg-write").close();
}

async function prepare(k: "reply" | "replyAll" | "forward"): Promise<void> {
	const m = primary();
	if (!m) return mark("No message");
	const p = await run("Write", (c) => c.Prepare({ kind: k, id: m.ID }));
	if (!p) return;
	const title = k === "forward" ? "Forward" : k === "replyAll" ? "Reply All" : "Reply";
	await openWrite(p.message, p.forwardOf ?? "", title);
}

async function openDraft(row: Message): Promise<void> {
	const draft = await run("Draft", (m) => m.Message(row.ID));
	if (draft) await openWrite(draft, "", "Write", row.ID);
}

async function suggest(field: HTMLInputElement): Promise<void> {
	const typed = field.value;
	const token = typed.slice(typed.lastIndexOf(",") + 1).trim();
	if (token.length < 2) return;
	const found = (await run("Address book", (m) => m.SuggestContacts({ query: token, limit: 8 }))) ?? [];
	const head = typed.lastIndexOf(",") >= 0 ? typed.slice(0, typed.lastIndexOf(",") + 1) + " " : "";
	$("w-contacts").replaceChildren(...found.map((c) => el("option", { value: head + (c.name ? `${c.name} <${c.address}>` : c.address) })));
}

// --- the app menu ----------------------------------------------------------------

async function notifyPrefs(): Promise<NotifyPrefs> {
	return (await run("Notify", (m) => m.NotifyPrefs())) ?? { enabled: true, vipOnly: false, desktop: true };
}

async function openAppMenu(): Promise<void> {
	const p = await notifyPrefs();
	const toggleNotify = (change: (n: NotifyPrefs) => void) => async () => {
		const now = await notifyPrefs();
		change(now);
		await run("Notify", (m) => m.PutNotifyPrefs(now));
	};
	const set = (change: () => void, list = false) => () => {
		change();
		saveView();
		applyView();
		if (list) void reloadList();
	};
	const items: MenuItem[] = [
		{
			label: "View", id: "am-view", sub: () => [
				{ label: "Vertical (3-pane)", checked: view.layout !== "classic", run: set(() => (view.layout = "vertical")) },
				{ label: "Classic (preview below)", checked: view.layout === "classic", run: set(() => (view.layout = "classic")) },
				{ sep: true },
				{ label: "Table view", checked: !view.cards, run: set(() => (view.cards = false)) },
				{ label: "Card view", checked: view.cards, run: set(() => (view.cards = true)) },
				{ sep: true },
				{ label: "Compact", checked: view.density === "compact", run: set(() => (view.density = "compact")) },
				{ label: "Default density", checked: view.density === "default", run: set(() => (view.density = "default")) },
				{ label: "Relaxed", checked: view.density === "relaxed", run: set(() => (view.density = "relaxed")) },
				{ sep: true },
				{ label: "Threaded", checked: view.threaded, run: set(() => (view.threaded = !view.threaded), true) },
				{ label: "Hide muted threads", checked: view.hideMuted, run: set(() => (view.hideMuted = !view.hideMuted), true) },
			],
		},
		{ sep: true },
		{
			label: "Notify", id: "am-notify", sub: () => [
				{ label: "Notify on new mail", checked: p.enabled, run: toggleNotify((n) => (n.enabled = !n.enabled)) },
				{ label: "VIP senders only", checked: p.vipOnly, run: toggleNotify((n) => (n.vipOnly = !n.vipOnly)) },
				{ label: "Desktop notifications", checked: p.desktop, run: toggleNotify((n) => (n.desktop = !n.desktop)) },
			],
		},
		{ sep: true },
		{ label: "Settings", key: "Ctrl+,", run: () => void openSettings(), id: "am-settings" },
		{ label: "Keyboard shortcuts", run: showHelp, id: "am-keys" },
	];
	showMenuUnder(items, $("act-menu"));
}

const helpText = `The message list (not a text field)
  n  p                next, previous message
  ↑  ↓  Home  End     move; Shift with an arrow selects more
  Ctrl+A              select every message
  e  Return           open the message in a tab of its own
  r                   reply
  Shift+R  Ctrl+Shift+R   reply all
  f                   forward
  c                   compose (Write)
  m                   mark as read
  s                   star, unstar
  t                   tag the message (the tag menu)
  a                   archive
  j                   junk
  d  #  Delete        delete
  Ctrl+Z              undo the last move, delete or tag

Anywhere
  Ctrl+F              Search
  Ctrl+U              Message Source
  Ctrl+P              Print the message
  Ctrl+,              Settings
  F10                 the app menu
  Shift+F10, Menu     the message's or the folder's menu
  Escape              closes a menu or a dialog

Write
  Ctrl+Enter          Send Now
  Ctrl+S              Save as Draft
  Escape              close (asking first, when something is written)

A browser keeps Ctrl+N, Ctrl+T, Ctrl+W, Ctrl+Tab and Ctrl+Q for itself: the
tabs' × and the buttons do what they do in the window.`;

function showHelp(): void {
	$("help-text").textContent = helpText;
	$<HTMLDialogElement>("dlg-help").showModal();
}

// --- settings ----------------------------------------------------------------------

function settingsStatus(text: string): void {
	$("settings-status").textContent = text;
}

async function openSettings(tab = "set-accounts"): Promise<void> {
	const dialog = $<HTMLDialogElement>("dlg-settings");
	if (!dialog.open) dialog.showModal();
	const st = await run("Status", (m) => m.Status());
	settingsStatus(st?.socket ? "comms-maild: " + st.socket : "");
	await showSettingsTab(tab);
}

async function showSettingsTab(pane: string): Promise<void> {
	for (const t of $("set-tabs").querySelectorAll<HTMLElement>("[role=tab]")) {
		const on = t.dataset.pane === pane;
		t.setAttribute("aria-selected", String(on));
		$(t.dataset.pane!).hidden = !on;
	}
	switch (pane) {
		case "set-accounts": return drawAccountsTab();
		case "set-signatures": return drawSignaturesTab();
		case "set-tags": return drawTagsTab();
		case "set-filters": return drawFiltersTab();
		case "set-security": return drawSecurityTab();
		case "set-appearance":
			input("theme-light").checked = view.theme !== "dark";
			input("theme-dark").checked = view.theme === "dark";
			return;
	}
}

// table builds a table of rows, one selected; onPick hears a new pick,
// onOpen a double click or Return.
function table(headers: string[], cells: string[][], pick: number, onPick: (i: number) => void, onOpen?: (i: number) => void, label = ""): HTMLTableElement {
	const t = el("table", { className: "grid" });
	if (label) t.setAttribute("aria-label", label);
	t.append(el("thead", {}, el("tr", {}, ...headers.map((h) => el("th", { textContent: h })))));
	const body = el("tbody");
	cells.forEach((row, i) => {
		const tr = el("tr", { tabIndex: 0 }, ...row.map((c) => el("td", { textContent: c })));
		tr.setAttribute("aria-selected", String(i === pick));
		tr.addEventListener("click", () => {
			for (const x of body.children) x.setAttribute("aria-selected", "false");
			tr.setAttribute("aria-selected", "true");
			onPick(i);
		});
		tr.addEventListener("dblclick", () => onOpen?.(i));
		tr.addEventListener("keydown", (e) => {
			if (e.key === "Enter") onOpen?.(i);
			if (e.key === "ArrowDown" || e.key === "ArrowUp") {
				e.preventDefault();
				const next = (e.key === "ArrowDown" ? tr.nextElementSibling : tr.previousElementSibling) as HTMLElement | null;
				next?.click();
				next?.focus();
			}
		});
		body.append(tr);
	});
	t.append(body);
	return t;
}

async function drawAccountsTab(): Promise<void> {
	const pane = $("set-accounts");
	const list = (await run("Accounts", (m) => m.Accounts())) ?? [];
	const st = await run("Status", (m) => m.Status());
	let pick = list.length ? 0 : -1;
	const proto = (a: Account) => protocolLabel(a) || (a.transport ? a.transport : st?.backend ?? "");
	const editRow = async (i: number) => {
		if (i < 0 || i >= list.length) return void warn("Edit account", "Select an account first.");
		await editAccount(list[i]);
	};
	pane.replaceChildren(
		table(["Name", "Address", "Protocol", "ID"], list.map((a) => [a.name, a.address, proto(a), a.id]), pick, (i) => (pick = i), (i) => void editRow(i), "Accounts"),
		el("div", { className: "buttons-row" },
			button("Add", () => void editAccount(), { title: "Set up an account", id: "acc-add" }),
			button("Edit", () => void editRow(pick), { title: "Change the selected account's settings", id: "acc-edit" }),
			button("Remove", async () => {
				if (pick < 0 || pick >= list.length) return void warn("Remove account", "Select an account first.");
				if (!(await confirmAccountRemoval(list[pick]))) return;
				await done("Remove account", (m) => m.DeleteAccount(list[pick].id));
				await reloadAll();
				await drawAccountsTab();
			}, { title: "Remove the selected account", id: "acc-remove" }),
			button("Import", () => void startImport(), { title: "Bring accounts in from Thunderbird or KMail", id: "acc-import" })));
}

async function drawSignaturesTab(): Promise<void> {
	const pane = $("set-signatures");
	const idents = (await run("Identities", (m) => m.Identities(""))) ?? [];
	if (!idents.length) {
		pane.replaceChildren(el("p", { textContent: "Add an account first; each address you send from gets its own signature." }));
		return;
	}
	let cur = 0;
	const area = el("textarea", { placeholder: "Signature (plain text)", value: idents[0].signature ?? "", id: "sig-text" });
	area.setAttribute("aria-label", "Signature (plain text)");
	let timer = 0;
	const save = async (i: number, text: string) => {
		const next = { ...idents[i], signature: text.replace(/\n+$/, "") };
		if (next.signature === (idents[i].signature ?? "")) return;
		idents[i].signature = next.signature;
		const got = await run("Signature", (m) => m.PutIdentity(next));
		if (got) idents[i] = got;
	};
	const flush = () => {
		clearTimeout(timer);
		void save(cur, area.value);
	};
	area.addEventListener("input", () => {
		clearTimeout(timer);
		const i = cur;
		timer = window.setTimeout(() => {
			if (i === cur) flush();
		}, 600);
	});
	area.addEventListener("blur", flush);
	pane.replaceChildren(el("div", { className: "split" },
		table(["From"], idents.map((id) => [`${id.name} <${id.address}>`]), 0, (i) => {
			if (i === cur) return;
			flush();
			cur = i;
			area.value = idents[i].signature ?? "";
		}, undefined, "From"),
		area));
}

function openTagEditor(initial: Tag, locked: boolean, onSave: (t: Tag) => Promise<void>): void {
	const title = initial.name.trim() ? "Edit tag" : "Add tag";
	$("tag-title").textContent = title;
	const name = input("tag-name"), color = input("tag-color");
	name.value = initial.name;
	name.disabled = locked;
	color.value = initial.color;
	$("tag-hint").textContent = locked ? initial.name + " is a system tag. You can change its color." : "Color is #rrggbb. Unread, Starred, and Attachment cannot be renamed or removed.";
	$<HTMLFormElement>("tag-form").onsubmit = async (e) => {
		e.preventDefault();
		const t: Tag = { name: name.value.trim(), color: color.value.trim() || "#7f8c8d", system: initial.system || locked };
		if (!t.name) return void warn(title, "Name is required.");
		$<HTMLDialogElement>("dlg-tag").close();
		await onSave(t);
	};
	$<HTMLDialogElement>("dlg-tag").showModal();
	(locked ? color : name).focus();
}

async function drawTagsTab(): Promise<void> {
	const pane = $("set-tags");
	const list = (await run("Tags", (m) => m.Tags())) ?? [];
	let pick = list.length ? 0 : -1;
	const refresh = async () => {
		await reloadFolders();
		await drawTagsTab();
	};
	const removeBtn = button("Remove", async () => {
		const t = list[pick];
		if (!t) return void warn("Tags", "Select a tag first.");
		if (t.system || isSystemTag(t.name)) return void warn("Tags", t.name + " is a system tag and cannot be removed.");
		if (!(await confirmYes("Remove tag", "Remove " + t.name + "?"))) return;
		if (await done("Tags", (m) => m.DeleteTag(t.name))) await refresh();
	}, { id: "tag-remove" });
	const sync = () => {
		const t = list[pick];
		removeBtn.disabled = !t || !!t.system || isSystemTag(t.name);
	};
	sync();
	pane.replaceChildren(
		table(["Tag", "Color"], list.map((t) => [t.name, t.color]), pick, (i) => {
			pick = i;
			sync();
		}, undefined, "Tags"),
		el("div", { className: "buttons-row" },
			button("Add", () => openTagEditor({ name: "", color: "#7f8c8d" }, false, async (t) => {
				if (await run("Tags", (m) => m.PutTag(t))) await refresh();
			}), { id: "tag-add" }),
			button("Edit", () => {
				const t = list[pick];
				if (!t) return void warn("Tags", "Select a tag first.");
				const locked = !!t.system || isSystemTag(t.name);
				openTagEditor(t, locked, async (next) => {
					if (locked) {
						next.name = t.name;
						next.system = true;
					} else if (next.name.toLowerCase() !== t.name.toLowerCase()) next.previous = t.name;
					if (await run("Tags", (m) => m.PutTag(next))) await refresh();
				});
			}, { id: "tag-edit" }),
			removeBtn));
}

// --- Filters: the lines and the editor's Save come from /mail/rules ---------

type Choice = { Key: string; Label: string };
type RuleTest = { Field: string; Op: string; Value: string; Header: string };
type RuleDo = { Type: string; Folder: string; Path: string; Account: string; Tag: string };
type RulesAnswer = {
	rules: { rule: FilterRule; summary: string; editable: boolean; tests: RuleTest[] | null; acts: RuleDo[] | null; inbox: boolean; stop: boolean }[];
	fields: Choice[]; ops: Choice[]; actions: Choice[]; folders: { id: string; label: string }[] | null; tags: string[] | null;
};

async function drawFiltersTab(): Promise<void> {
	const pane = $("set-filters");
	const got = await getJSON<RulesAnswer>("/mail/rules");
	if (!got) {
		pane.replaceChildren(el("p", { textContent: "Could not ask comms-maild for the filters." }));
		return;
	}
	const list = got.rules;
	let pick = list.length ? 0 : -1;
	const toggle = button("Turn Off", async () => {
		const r = list[pick];
		if (!r) return;
		if (await run("Filters", (m) => m.PutRule({ ...r.rule, enabled: !r.rule.enabled }))) await drawFiltersTab();
	}, { id: "rule-toggle" });
	const edit = button("Edit…", () => {
		const r = list[pick];
		if (r) openRuleEditor(got, r);
	}, { title: "Change what the rule looks for and what it does", id: "rule-edit" });
	const del = button("Delete", async () => {
		const r = list[pick];
		if (!r) return;
		if (!(await confirmYes("Delete rule", `Delete “${r.rule.name}”?`))) return;
		if (await done("Filters", (m) => m.DeleteRule(r.rule.id))) await drawFiltersTab();
	}, { id: "rule-delete" });
	const sync = () => {
		const r = list[pick];
		toggle.disabled = del.disabled = !r;
		edit.disabled = !r || !r.editable;
		toggle.textContent = r && !r.rule.enabled ? "Turn On" : "Turn Off";
	};
	sync();
	pane.replaceChildren(
		table(["Rule", "On", "What it does"], list.map((r) => [r.rule.name, r.rule.enabled ? "yes" : "no", r.summary]), pick, (i) => {
			pick = i;
			sync();
		}, (i) => {
			if (list[i]?.editable) openRuleEditor(got, list[i]);
		}, "Filters"),
		el("div", { className: "buttons-row" },
			button("Add…", () => openRuleEditor(got), { id: "rule-add" }), edit, toggle, del,
			button("Run Now", async () => {
				let n = 0;
				for (const a of accounts) {
					const inbox = special(a.id, Kind.Inbox);
					if (!inbox) continue;
					const c = await run("Filters", (m) => m.ApplyRules(inbox.id));
					if (c === undefined) return;
					n += c;
				}
				await warn("Filters", `The rules acted on ${n} message(s) in your Inboxes.`);
			}, { title: "Run the rules over the mail already in each Inbox", id: "rule-run" })));
}

function select(options: { value: string; label: string }[], value: string, label: string): HTMLSelectElement {
	const s = el("select");
	s.setAttribute("aria-label", label);
	s.append(...options.map((o) => el("option", { value: o.value, textContent: o.label })));
	s.value = value;
	if (s.selectedIndex < 0) s.selectedIndex = 0;
	return s;
}

function openRuleEditor(data: RulesAnswer, row?: RulesAnswer["rules"][number]): void {
	const rule: FilterRule = row?.rule ?? { id: "", name: "", enabled: true, stop: false, conditions: [{ field: "inbox", op: "" }] };
	$("rule-title").textContent = rule.id ? "Edit Rule" : "New Rule";
	input("rule-name").value = rule.name;
	$<HTMLSelectElement>("rule-match").value = rule.any ? "any" : "all";
	const testsUl = $("rule-tests"), actsUl = $("rule-acts");
	testsUl.replaceChildren();
	actsUl.replaceChildren();
	const fieldOpts = data.fields.map((c) => ({ value: c.Key, label: c.Label }));
	const opOpts = data.ops.map((c) => ({ value: c.Key, label: c.Label }));
	const actOpts = data.actions.map((c) => ({ value: c.Key, label: c.Label }));
	const addTest = (t: RuleTest) => {
		const field = select(fieldOpts, t.Field, "Test");
		const header = el("input", { type: "text", placeholder: "List-Id", value: t.Header });
		header.setAttribute("aria-label", "Header");
		const op = select(opOpts, t.Op || "contains", "How");
		const value = el("input", { type: "text", placeholder: "text", value: t.Value });
		value.setAttribute("aria-label", "Text");
		const li = el("li", {}, field, header, op, value);
		const remove = button("🗑", () => {
			if (testsUl.children.length <= 1) return; // a rule needs a test
			li.remove();
		}, { title: "Remove this test" });
		li.append(remove);
		const sync = () => {
			const k = field.value;
			header.hidden = k !== "header";
			op.hidden = k === "attachment" || k === "unread" || k === "tag";
			value.hidden = k === "attachment" || k === "unread";
			value.placeholder = k === "tag" ? "tag" : "text";
		};
		field.addEventListener("change", sync);
		sync();
		li.dataset.kind = "test";
		testsUl.append(li);
	};
	const addAct = (a: RuleDo) => {
		const action = select(actOpts, a.Type, "Action");
		const target = el("select");
		target.setAttribute("aria-label", "Where");
		const li = el("li", {}, action, target);
		const fill = () => {
			target.replaceChildren();
			const k = action.value;
			if (k === "move") {
				if (a.Path && !a.Folder) target.append(el("option", { value: "path:", textContent: "(on the server) " + a.Path }));
				target.append(...(data.folders ?? []).map((f) => el("option", { value: f.id, textContent: f.label })));
				if (a.Folder) target.value = a.Folder;
			} else if (k === "tag") {
				target.append(...(data.tags ?? []).map((t) => el("option", { value: t, textContent: t })));
				if (a.Tag) target.value = a.Tag;
			}
			target.hidden = k !== "move" && k !== "tag";
		};
		action.addEventListener("change", fill);
		fill();
		li.append(button("🗑", () => {
			if (actsUl.children.length <= 1) return; // a rule needs an action
			li.remove();
		}, { title: "Remove this action" }));
		li.dataset.path = a.Path;
		li.dataset.account = a.Account;
		actsUl.append(li);
	};
	const tests = row?.tests ?? [];
	const acts = row?.acts ?? [];
	for (const t of tests) addTest(t);
	for (const a of acts) addAct(a);
	if (!tests.length) addTest({ Field: "from", Op: "contains", Value: "", Header: "" });
	if (!acts.length) addAct({ Type: "move", Folder: "", Path: "", Account: "", Tag: "" });
	input("rule-inbox").checked = row ? row.inbox : true;
	input("rule-stop").checked = row ? row.stop : false;
	input("rule-on").checked = rule.enabled || !rule.id;
	const scope = (rule.conditions ?? []).find((c) => c.field.toLowerCase() === "account");
	$("rule-scope").hidden = !scope;
	$("rule-scope").textContent = scope ? `Only for account ${scope.value} (as it was imported).` : "";
	$("rule-add-test").onclick = () => addTest({ Field: "subject", Op: "contains", Value: "", Header: "" });
	$("rule-add-act").onclick = () => addAct({ Type: "tag", Folder: "", Path: "", Account: "", Tag: "" });
	$<HTMLFormElement>("rule-form").onsubmit = async (e) => {
		e.preventDefault();
		const readTests: RuleTest[] = [...testsUl.children].map((li) => {
			const [field, header, op, value] = li.querySelectorAll<HTMLInputElement | HTMLSelectElement>("select, input");
			return { Field: field.value, Header: header.value, Op: op.value, Value: value.value };
		});
		const readActs: RuleDo[] = [...actsUl.children].map((li) => {
			const [action, target] = li.querySelectorAll("select");
			const t = (li as HTMLElement).dataset;
			const d: RuleDo = { Type: action.value, Folder: "", Path: "", Account: "", Tag: "" };
			if (d.Type === "move") {
				if (target.value === "path:") {
					d.Path = t.path ?? "";
					d.Account = t.account ?? "";
				} else d.Folder = target.value;
			}
			if (d.Type === "tag") d.Tag = target.value;
			return d;
		});
		const body = {
			base: rule, name: input("rule-name").value, any: $<HTMLSelectElement>("rule-match").value === "any",
			inboxOnly: input("rule-inbox").checked, stop: input("rule-stop").checked, on: input("rule-on").checked, tests: readTests, acts: readActs,
		};
		let answer: Response;
		try {
			answer = await fetch("/mail/rule", { method: "POST", credentials: "same-origin", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
		} catch (error) {
			return void warn($("rule-title").textContent ?? "", words(error));
		}
		if (!answer.ok) {
			const why = ((await answer.json().catch(() => ({}))) as { error?: string }).error ?? answer.statusText;
			return void warn($("rule-title").textContent ?? "", why);
		}
		$<HTMLDialogElement>("dlg-rule").close();
		await drawFiltersTab();
	};
	$<HTMLDialogElement>("dlg-rule").showModal();
	input("rule-name").focus();
}

// --- Security: Passwords, Keys, Remote images, Educate --------------------------

const storeTitles: Record<string, string> = { keyring: "System Keyring", secretvault: "Secret Vault", encrypted: "Encrypted file", plain: "Plain file" };
let secTopic = 0;

async function drawSecurityTab(): Promise<void> {
	const st = await run("Passwords", (m) => m.SecretsStatus());
	const topics: [string, () => Promise<void>][] = [];
	if (st?.supported) topics.push(["Passwords", () => drawPasswords()]);
	topics.push(["Keys", () => drawKeys()], ["Remote images", () => drawRemoteImages()], ["Educate", () => drawEducate()]);
	secTopic = Math.min(secTopic, topics.length - 1);
	const list = $("sec-topics");
	list.replaceChildren(...topics.map(([name], i) => {
		const li = el("li", { textContent: name, tabIndex: 0, id: "sec-topic-" + name.toLowerCase().replace(/ /g, "-") });
		li.setAttribute("role", "option");
		li.setAttribute("aria-selected", String(i === secTopic));
		const go = () => {
			secTopic = i;
			for (const x of list.children) x.setAttribute("aria-selected", String(x === li));
			void topics[i][1]();
		};
		li.addEventListener("click", go);
		li.addEventListener("keydown", (e) => {
			if (e.key === "Enter" || e.key === " ") go();
		});
		return li;
	}));
	await topics[secTopic][1]();
}

// storeChoices is the choice of where secrets are kept (the window's
// storeChoices): each place with what it is, the one in use picked, the
// passphrase fields while the encrypted file is picked to move to.
function storeChoices(st: SecretsStatus, purpose: string, current: string, under: HTMLElement | undefined, onPick: () => void) {
	const opts = [
		{ kind: "keyring", what: st.keyringBackend ?? "", path: "", problem: st.keyringProblem ?? "", available: st.keyringAvailable },
		{ kind: "secretvault", what: purpose === "passwords" ? "" : "keeps the keys and does the work", path: "", problem: st.secretVaultProblem ?? "", available: st.secretVaultAvailable },
		{ kind: "encrypted", what: "Argon2id hashing + AES-256-GCM encryption", path: st.encryptedFile ?? "", problem: "", available: true },
		{ kind: "plain", what: "open to anyone", path: purpose === "passwords" ? st.plainFile ?? "" : st.keysFile ?? "", problem: "", available: true },
	];
	const box = el("div");
	const name = "store-" + purpose;
	for (const o of opts) {
		const radio = el("input", { type: "radio", name, value: o.kind, checked: o.kind === current, disabled: !o.available });
		radio.addEventListener("change", onPick);
		const label = el("label", { className: "check" }, radio, " " + storeTitles[o.kind] + (o.kind === current ? " (in use)" : ""));
		const div = el("div", { className: "store" }, label);
		if (o.what) div.append(el("small", { textContent: "(" + o.what + ")" }));
		if (o.path) div.append(el("small", { textContent: o.path }));
		if (!o.available && o.problem) div.append(el("small", { textContent: "Not available: " + o.problem }));
		if (o.kind === "secretvault") {
			const vault = el("input", { type: "text", placeholder: "its default vault", value: st.secretVault ?? "" });
			vault.setAttribute("aria-label", "secretvault's vault");
			vault.className = "vault";
			div.append(el("label", {}, "Vault ", vault));
		}
		if (o.kind === current && under) div.append(under);
		box.append(div);
	}
	const shared = (st.encryptedUsers ?? []).some((u) => u !== purpose);
	const first = el("input", { type: "password", autocomplete: "off" });
	const again = el("input", { type: "password", autocomplete: "off" });
	first.setAttribute("aria-label", "Passphrase");
	again.setAttribute("aria-label", "Type it again");
	const passBox = el("div");
	if (shared && st.encryptedOpen) passBox.append(el("p", { textContent: "The encrypted file is open: they are added to it." }));
	else if (shared) passBox.append(el("p", { textContent: "The encrypted file already keeps other secrets: they are added to it, locked with its passphrase." }), el("label", {}, "The encrypted file's passphrase ", first));
	else passBox.append(el("label", {}, "Passphrase (at least 8 characters) ", first), el("label", {}, " Type it again ", again));
	const chosen = () => box.querySelector<HTMLInputElement>(`input[name=${name}]:checked`)?.value ?? "";
	const sync = () => (passBox.hidden = !(chosen() === "encrypted" && current !== "encrypted"));
	box.addEventListener("change", sync);
	sync();
	return {
		box, passBox, chosen,
		vault: () => box.querySelector<HTMLInputElement>("input.vault")?.value.trim() ?? "",
		moving: () => chosen() !== "" && chosen() !== current,
		passphrase: (): [string, string] => {
			if (chosen() !== "encrypted" || current === "encrypted" || (shared && st.encryptedOpen)) return ["", ""];
			if (shared) return [first.value, ""];
			if (first.value.length < 8) return ["", "The passphrase must be at least 8 characters."];
			if (first.value !== again.value) return ["", "The two passphrases are not the same."];
			return [first.value, ""];
		},
		clear: () => (first.value = again.value = ""),
	};
}

async function drawPasswords(): Promise<void> {
	const page = $("sec-page");
	const st = await run("Passwords", (m) => m.SecretsStatus());
	if (!st) return;
	const inUse = el("div");
	if (st.store && !st.ready) {
		inUse.append(el("p", { textContent: st.locked ? "🔒 Locked now." : "⚠ It cannot be read now: " + (st.problem ?? "") }),
			button(st.store === "secretvault" ? "Unlock secretvault…" : "Unlock…", async () => {
				if (st.store === "encrypted") {
					const p = await askPass("Unlock your passwords", "Your passwords and sign-ins are in an encrypted file: its passphrase opens it for this run of comms-maild.", false);
					if (p === undefined) return;
					await run("Unlock", (m) => m.UnlockSecrets({ passphrase: p }));
				} else await run("Unlock", (m) => m.UnlockSecrets({}));
				await drawPasswords();
			}));
	}
	if (st.store === "encrypted") {
		inUse.append(button("Change passphrase…", async () => {
			const old = await askPass("Change passphrase", "The passphrase the encrypted file has now:", false);
			if (old === undefined) return;
			const next = await askPass("Change passphrase", "The new passphrase (at least 8 characters):", true);
			if (next === undefined) return;
			if (await run("Change passphrase", (m) => m.ChangePassphrase({ passphrase: old, next }))) toast("Passphrase changed");
			await drawPasswords();
		}));
	}
	const apply = button("Apply", () => void 0, { title: "Move your passwords and sign-ins to the place picked", id: "pw-apply" });
	apply.disabled = true;
	const c = storeChoices(st, "passwords", st.store, inUse.childElementCount ? inUse : undefined, () => (apply.disabled = !c.moving()));
	apply.onclick = async () => {
		const [p, problem] = c.passphrase();
		if (problem) return void warn("Passphrase", problem);
		apply.disabled = true;
		const done = await run("Passwords", (m) => m.UseSecrets({ store: c.chosen(), vault: c.chosen() === "secretvault" ? c.vault() || undefined : undefined, passphrase: p || undefined }));
		c.clear();
		if (done) toast("Passwords: " + passwordKeptNote(done).replace("Its password is", "kept"));
		await drawPasswords();
	};
	page.replaceChildren(el("h3", { textContent: "Passwords" }), c.box, c.passBox, el("div", { className: "buttons-row" }, apply));
}

let keysFormat = "openpgp";

async function drawKeys(): Promise<void> {
	const page = $("sec-page");
	const seg = el("div", { className: "buttons-row" }, ...(["openpgp", "smime"] as const).map((f) => {
		const b = button(f === "openpgp" ? "OpenPGP" : "S/MIME", () => {
			keysFormat = f;
			void drawKeys();
		}, { id: "keys-" + f });
		b.setAttribute("aria-pressed", String(keysFormat === f));
		return b;
	}));
	const format = keysFormat;
	const name = format === "smime" ? "S/MIME" : "OpenPGP";
	const st = await run("Keys", (m) => m.SecretsStatus());
	const v = await run("Keys", (m) => m.KeysView(format));
	if (!st || !v) {
		page.replaceChildren(seg, el("p", { textContent: "Could not ask comms-maild." }));
		return;
	}
	const own = v.place.engine === "own";
	const body = el("div");
	if (st.supported) body.append(keysPlace(v, st, name, format), el("hr"));
	body.append(yourKeys(v, name, format, own));
	if (own) body.append(el("hr"), othersKeys(v, name, format));
	page.replaceChildren(seg, body);
}

function keysPlace(v: KeysView, status: SecretsStatus, name: string, format: string): HTMLElement {
	const place = v.place;
	const st = { ...status, store: place.store, secretVault: place.vault ?? "", plainFile: status.keysFile, ready: !!place.ready, locked: !!place.locked, problem: place.problem };
	const under = el("div");
	if (place.locked || place.problem) {
		under.append(el("p", { textContent: place.locked ? "🔒 Locked now." : "⚠ It cannot be read now: " + place.problem }),
			button(place.store === "secretvault" ? "Unlock secretvault…" : "Unlock…", () => void unlockKeys(format, place.store)));
	}
	if (place.store === "encrypted") {
		under.append(button("Change passphrase…", async () => {
			const old = await askPass("Change passphrase", "The passphrase the encrypted file has now:", false);
			if (old === undefined) return;
			const next = await askPass("Change passphrase", "The new passphrase (at least 8 characters):", true);
			if (next === undefined) return;
			await run("Change passphrase", (m) => m.ChangePassphrase({ passphrase: old, next }));
			await drawKeys();
		}));
	}
	const apply = button("Apply", () => void 0, { title: `Keep the ${name} keys where picked` });
	apply.disabled = true;
	const c = storeChoices(st as SecretsStatus, format, place.store, under.childElementCount ? under : undefined, () => (apply.disabled = !c.moving()));
	apply.onclick = async () => {
		if (!c.moving()) return;
		const kind = c.chosen();
		const [p, problem] = c.passphrase();
		if (problem) return void warn("Passphrase", problem);
		const left = leftBehind(v, status, name, format, kind);
		if (left && !(await confirmYes(left[0], left[1]))) return;
		apply.disabled = true;
		const ok = await done(name, (m) => m.UseKeys({ format, store: kind, vault: kind === "secretvault" ? c.vault() || undefined : undefined, passphrase: p ? textB64(p) : undefined }));
		c.clear();
		if (!ok) apply.disabled = false;
		await drawKeys();
	};
	return el("div", {}, c.box, c.passBox, el("div", { className: "buttons-row" }, apply));
}

function leftBehind(v: KeysView, st: SecretsStatus, name: string, format: string, kind: string): [string, string] | undefined {
	const place = v.place;
	if (place.engine !== "secretvault" || kind === "secretvault") return undefined;
	let n = 0;
	for (const ak of v.addresses ?? []) n += (ak.pgp ? 1 : 0) + (ak.smime?.length ?? 0);
	if (!n) return undefined;
	const from = place.vault || st.secretVaultDefault || "";
	let what = format === "smime" ? "Your S/MIME certificate stays" : `Your ${name} key stays`, stay = "it";
	if (n > 1) {
		what = format === "smime" ? `Your ${n} S/MIME certificates stay` : `Your ${n} ${name} keys stay`;
		stay = "them";
	}
	const inV = from ? `secretvault’s vault “${from}”` : "secretvault’s default vault";
	const quote = from ? `“${from}”` : "its default vault";
	return ["Leave the keys behind?", `${what} in ${inV}: keys kept by secretvault never leave it. comms-mail uses keys of its own there instead. Choosing Secret Vault and ${quote} again finds ${stay}. Use ${storeTitles[kind]} anyway?`];
}

async function unlockKeys(format: string, store: string): Promise<void> {
	if (store === "encrypted") {
		const p = await askPass("Unlock your keys", "The passphrase of the encrypted file your keys are in:", false);
		if (p === undefined) return;
		await done("Your keys", (m) => m.UnlockKeys({ format, passphrase: textB64(p) }));
	} else if (!(await done("Your keys", (m) => m.UnlockKeys({ format })))) return;
	if ($<HTMLDialogElement>("dlg-settings").open) await drawKeys();
}

function yourKeys(v: KeysView, name: string, format: string, own: boolean): HTMLElement {
	const col = el("div", {}, el("h3", { textContent: "Your keys" }));
	if (v.locked) {
		col.append(el("p", { textContent: "secretvault is locked, so your keys cannot be shown." }), button("Unlock secretvault…", async () => {
			if (await done("secretvault", (m) => m.UnlockKeys({ format }))) await drawKeys();
		}));
		return col;
	}
	if (!v.available || v.why) {
		col.append(el("p", { textContent: v.why ?? "" }));
		return col;
	}
	if (!(v.addresses ?? []).length) {
		col.append(el("p", { textContent: "Add an account first: keys are made for the addresses you send from." }));
		return col;
	}
	const day = (d?: string) => (d && !d.startsWith("0001") ? new Date(d).toLocaleDateString([], { day: "numeric", month: "short", year: "numeric" }) : "");
	const group = (fp: string) => fp.toUpperCase().replace(/[ :]/g, "").replace(/(.{4})(?=.)/g, "$1 ");
	const cn = (dn: string) => dn.split(",").map((p) => p.trim()).find((p) => p.startsWith("CN="))?.slice(3) ?? dn;
	for (const ak of v.addresses ?? []) {
		const box = el("div", { className: "store" }, el("p", { textContent: ak.address }));
		const lines = el("ul", { className: "lines" });
		const buttons = el("div", { className: "buttons-row" });
		const add = (mark: number, text: string) => lines.append(el("li", {}, el("span", { className: "mark " + markClass[mark], textContent: markGlyph[mark] }), el("span", { textContent: text })));
		if (format === "openpgp") {
			const key = ak.pgp;
			if (key) {
				let text = "OpenPGP key " + group(key.fingerprint);
				if (day(key.created)) text += ", made " + day(key.created);
				if (day(key.expires)) text += ", until " + day(key.expires);
				add(6, text);
				if (key.publicKey) {
					const cp = button("Copy public key", async () => {
						try {
							await navigator.clipboard.writeText(key.publicKey!);
							cp.textContent = "Copied";
						} catch {
							toast("The browser did not let the page copy");
						}
					}, { title: "Copy your public key, to give to the people who write to you" });
					buttons.append(cp);
				}
				if (own) buttons.append(backupButton(format, key.fingerprint), removeButton(format, key.fingerprint, "your OpenPGP key " + group(key.fingerprint)));
			} else {
				add(0, "No OpenPGP key");
				const mk = button("Make an OpenPGP key", async () => {
					mk.disabled = true;
					if (await run(name, (m) => m.MakePGPKey(ak.address))) await drawKeys();
					mk.disabled = false;
				}, { title: own ? "Make a key for this address and keep it" : "secretvault makes a key for this address and keeps it" });
				buttons.append(mk);
			}
		} else {
			for (const c of ak.smime ?? []) {
				add(6, "S/MIME certificate from " + cn(c.issuer) + (day(c.notAfter) ? ", valid until " + day(c.notAfter) : ""));
				for (const w of c.warnings ?? []) add(3, w);
				if (own) buttons.append(backupButton(format, c.sha256), removeButton(format, c.sha256, "your S/MIME certificate from " + cn(c.issuer)));
			}
			if (!(ak.smime ?? []).length) add(0, "No S/MIME certificate");
		}
		box.append(lines);
		if (buttons.childElementCount) box.append(buttons);
		col.append(box);
	}
	if (format === "smime") col.append(el("div", { className: "buttons-row" }, fileButton("Import S/MIME…", ".p12,.pfx", "Bring in a certificate and its key from a .p12 or .pfx file", importP12)));
	else if (own) col.append(el("div", { className: "buttons-row" }, fileButton("Import a key…", "", "Bring in an OpenPGP key from a file: yours (its private half), or someone else's", (f) => importKeyFile(f, format))));
	return col;
}

// fileButton picks a file (read in this page only, then sent to
// comms-maild over the page's own connection, never kept).
function fileButton(label: string, accept: string, title: string, then: (file: File) => void): HTMLElement {
	const picker = el("input", { type: "file", accept, className: "sr" });
	picker.addEventListener("change", () => {
		const f = picker.files?.[0];
		picker.value = "";
		if (f) then(f);
	});
	const l = el("label", { className: "file-button", title }, label, picker);
	return l;
}

function backupButton(format: string, id: string): HTMLButtonElement {
	return button("Save a backup…", async () => {
		const p = await askPass("Save a backup", "The backup is locked with a passphrase you choose now. Keep both safe, apart.", true);
		if (p === undefined) return;
		const got = await run("Save a backup", (m) => m.KeyBackup({ format, id, passphrase: textB64(p) }));
		if (!got) return;
		const data = fromB64(got.data);
		saveBytes(got.name, data);
		data.fill(0);
	}, { title: "Save your key, locked with a passphrase, to keep somewhere safe: without it, encrypted mail cannot be opened again if this computer is lost" });
}

function removeButton(format: string, id: string, what: string): HTMLButtonElement {
	return button("Remove…", async () => {
		if (!(await confirmYes("Remove " + what + "?", "Its private half is deleted. Mail encrypted to it can no longer be opened, unless you have a backup."))) return;
		if (await done(format === "smime" ? "S/MIME" : "OpenPGP", (m) => m.RemoveKey({ format, id, own: true }))) await drawKeys();
	});
}

async function importP12(file: File): Promise<void> {
	const data = new Uint8Array(await file.arrayBuffer());
	const pw = await askPass("Import S/MIME", "The password that opens " + file.name + ":", false, "Password", "Import");
	if (pw === undefined) {
		data.fill(0);
		return;
	}
	const ok = await run("Import S/MIME", (m) => m.ImportSMIME({ pkcs12: b64(data), password: pw ? textB64(pw) : undefined }));
	data.fill(0);
	if (ok) await drawKeys();
}

async function importKeyFile(file: File, format: string, passphrase?: string): Promise<void> {
	const data = new Uint8Array(await file.arrayBuffer());
	if (!mail) return;
	let n: number;
	try {
		n = await mail.ImportKeys({ format, data: b64(data), passphrase: passphrase ? textB64(passphrase) : undefined });
	} catch (error) {
		if (words(error).includes("passphrase")) {
			const p = await askPass("Import", "The key in " + file.name + " is locked with a passphrase:", false);
			data.fill(0);
			if (p !== undefined) await importKeyFile(file, format, p);
			return;
		}
		data.fill(0);
		return void warn("Import", words(error));
	}
	data.fill(0);
	if (n === 0) await warn("Import", "There was nothing in " + file.name + " to bring in.");
	await drawKeys();
}

function othersKeys(v: KeysView, _name: string, format: string): HTMLElement {
	const how: Record<string, string> = { autocrypt: "Autocrypt", attached: "attached", signed: "signed mail", imported: "imported by you" };
	const rowsOf: { addr: string; name: string; how: string; seen: string; id: string }[] = [];
	for (const c of v.contacts ?? []) {
		for (const a of c.addresses ?? []) rowsOf.push({ addr: a, name: c.name ?? "", how: how[c.source ?? ""] ?? "", seen: c.lastSeen ? new Date(c.lastSeen).toLocaleDateString() : "", id: c.id });
	}
	const col = el("div", {}, el("h3", { textContent: "Other people's keys" }));
	let pick = rowsOf.length ? 0 : -1;
	if (!rowsOf.length) col.append(el("p", { textContent: "None yet. Keys come with signed mail and Autocrypt headers, or bring them in from a file." }));
	else col.append(table(["Address", "Name", "Came", "Last seen"], rowsOf.map((r) => [r.addr, r.name, r.how, r.seen]), 0, (i) => (pick = i), undefined, "Other people's keys"));
	const remove = button("Remove", async () => {
		const r = rowsOf[pick];
		if (r && (await done("Keys", (m) => m.RemoveKey({ format, id: r.id, own: false })))) await drawKeys();
	});
	remove.disabled = !rowsOf.length;
	col.append(el("div", { className: "buttons-row" }, fileButton("Import…", "", "Bring in someone's public key or certificate from a file", (f) => importKeyFile(f, format)), remove));
	return col;
}

async function drawRemoteImages(): Promise<void> {
	const page = $("sec-page");
	const senders = (await run("Remote images", (m) => m.RemoteImageSenders())) ?? [];
	let pick = senders.length ? 0 : -1;
	const remove = button("Remove", async () => {
		const s = senders[pick];
		if (s === undefined) return;
		if (await done("Remote images", (m) => m.AllowRemoteImages({ address: s, allow: false }))) await drawRemoteImages();
	}, { id: "ri-remove" });
	remove.disabled = !senders.length;
	page.replaceChildren(
		el("p", { textContent: "Images on the web are not loaded unless you ask: loading one tells the sender you opened the message, and from where. These senders' images load without asking (Always, in the reading pane). Remove one to be asked again." }),
		table(["Sender"], senders.map((s) => [s]), pick, (i) => (pick = i), undefined, "Senders"),
		el("div", { className: "buttons-row" }, remove));
}

type EducateAnswer = {
	lesson: Record<string, boolean>;
	problems: { Text: string; Sub: string[] | null }[];
	steps: { title: string; tags: string[] | null; points: { Text: string; Sub: string[] | null }[] | null }[];
	ports: { Tag: string; Says: string[] | null }[];
	none: string[];
};
let educateLesson: Record<string, boolean> | undefined;

// drawEducate is Settings › Security › Educate in words (internal/educate,
// as the window's picture says it): the ticks, what goes wrong, the eight
// steps with their standards and points, and email's ports.
async function drawEducate(): Promise<void> {
	const page = $("sec-page");
	const q = educateLesson ? "?" + Object.entries(educateLesson).map(([k, v]) => `${k}=${v ? 1 : 0}`).join("&") : "";
	const got = await getJSON<EducateAnswer>("/mail/educate" + q);
	if (!got) {
		page.replaceChildren(el("p", { textContent: "Could not ask comms-mail-wui." }));
		return;
	}
	educateLesson = got.lesson;
	const tick = (key: string, label: string) => {
		const box = el("input", { type: "checkbox", checked: !!got.lesson[key], id: "edu-" + key });
		box.addEventListener("change", () => {
			educateLesson = { ...got.lesson, [key]: box.checked };
			void drawEducate();
		});
		return el("label", { className: "check" }, box, " " + label);
	};
	const subs = (items: string[] | null, mark: string) => el("ul", { className: "plain sub" }, ...(items ?? []).map((t) => el("li", { textContent: mark + " " + t })));
	const wrong = el("section", { id: "edu-wrong" }, el("h3", { textContent: "What goes wrong" }));
	if (!got.problems.length) wrong.append(el("p", { textContent: "✓ " + got.none[0] }), subs([got.none[1]], ""));
	for (const p of got.problems) wrong.append(el("p", { textContent: "! " + p.Text }), subs(p.Sub, ""));
	const steps = got.steps.map((st, i) => {
		const sec = el("section", { className: "edu-step" }, el("h3", { textContent: `${i + 1}. ${st.title}` }));
		if ((st.tags ?? []).length) sec.append(el("p", { className: "tags", textContent: (st.tags ?? []).join("  ·  ") }));
		const ul = el("ul", { className: "plain" });
		for (const p of st.points ?? []) ul.append(el("li", {}, el("span", { textContent: "• " + p.Text }), subs(p.Sub, "–")));
		sec.append(ul);
		return sec;
	});
	const ports = el("section", { id: "edu-ports" }, el("h3", { textContent: "Ports, then and now" }),
		...got.ports.map((p) => el("div", {}, el("strong", { textContent: p.Tag }), subs(p.Says, ""))));
	page.replaceChildren(el("h3", { textContent: "Educate" }),
		el("div", { className: "inline", id: "edu-ticks" }, tick("signed", "Signed"), tick("encrypted", "Encrypted"), tick("tls", "TLS"), tick("mtasts", "MTA-STS"), tick("dane", "DANE")),
		el("div", { className: "inline" }, tick("mx", "MX"), tick("spf", "SPF"), tick("dkim", "DKIM"), tick("dmarc", "DMARC")),
		wrong, ...steps, ports);
}

// --- accounts (the window's account form, OAuth, the place for passwords) -----

let editing = "";
// what Find settings found: its TLS modes go with the hosts left as found
let found = { incoming: "", incomingTls: "", smtp: "", smtpTls: "" };

async function editAccount(a?: Account): Promise<void> {
	editing = a?.id ?? "";
	const cfg = a ? await run("Account", (m) => m.AccountConfig(a.id)) : undefined;
	if (a && !cfg) return;
	const pop = cfg?.protocol === "pop3";
	const incoming = pop ? cfg?.pop : cfg?.imap;
	input("a-name").value = cfg?.name ?? "";
	input("a-address").value = cfg?.address ?? "";
	$<HTMLSelectElement>("a-protocol").value = pop ? "pop3" : "imap";
	input("a-incoming").value = incoming?.host ?? "";
	input("a-smtp").value = cfg?.smtp.host ?? "";
	input("a-user").value = incoming?.user ?? "";
	const pass = input("a-password");
	pass.value = "";
	pass.required = !a;
	pass.placeholder = a ? "leave empty to keep the one saved" : "password or app password";
	$("account-title").textContent = a ? "Edit " + (cfg?.address ?? "") : "Add an account";
	$("a-note").textContent = "";
	found = { incoming: "", incomingTls: "", smtp: "", smtpTls: "" };
	$<HTMLDialogElement>("dlg-account").showModal();
	(a ? pass : $("a-address")).focus();
}

function foundTls(host: string, foundHost: string, mode: string): string | undefined {
	return foundHost && host.trim().toLowerCase() === foundHost.toLowerCase() ? mode : undefined;
}

function accountEdit() {
	const incoming = input("a-incoming").value.trim();
	const smtp = input("a-smtp").value.trim();
	return {
		id: editing || undefined,
		name: input("a-name").value.trim(),
		address: input("a-address").value.trim(),
		protocol: $<HTMLSelectElement>("a-protocol").value,
		incoming,
		smtp,
		user: input("a-user").value.trim() || undefined,
		password: input("a-password").value || undefined,
		incomingTls: foundTls(incoming, found.incoming, found.incomingTls),
		smtpTls: foundTls(smtp, found.smtp, found.smtpTls),
	};
}

const sourceLabels: Record<string, string> = {
	builtin: "a provider comms-mail knows", autoconfig: "the provider's configuration",
	"well-known": "the provider's configuration", srv: "the domain's SRV records",
	mx: "the domain's mail servers", guess: "common server names that answered",
};
const tlsLabel = (mode: string) => (mode === "ssl" ? "TLS" : mode === "starttls" ? "STARTTLS" : mode);

// findSettings asks comms-maild to find the address's servers and fills the
// form with them, to check or edit; it never picks a server without TLS.
async function findSettings(): Promise<void> {
	const address = input("a-address").value.trim();
	if (!address.includes("@")) {
		$("a-note").textContent = "Type the address first.";
		return;
	}
	$("a-note").textContent = "Looking up the settings…";
	const d = await run("Find settings", (m) => m.DiscoverHosts(address));
	if (!d) return;
	const notes = (d.notes ?? []).join(" ");
	const inc = d.incoming?.[0], out = d.outgoing?.[0];
	if (!inc || !out) {
		$("a-note").textContent = "No settings found for this address: type the servers. " + notes;
		return;
	}
	$<HTMLSelectElement>("a-protocol").value = inc.protocol === "pop3" ? "pop3" : "imap";
	input("a-incoming").value = inc.host;
	input("a-smtp").value = out.host;
	if (inc.user) input("a-user").value = inc.user;
	found = { incoming: inc.host, incomingTls: inc.tlsMode, smtp: out.host, smtpTls: out.tlsMode };
	const provider = d.provider === "google" ? "Google" : d.provider === "microsoft" ? "Microsoft" : "";
	$("a-note").textContent = `Found (${sourceLabels[d.source ?? ""] ?? d.source}): ${inc.protocol.toUpperCase()} ${inc.host} (${tlsLabel(inc.tlsMode)}), sending ${out.host} (${tlsLabel(out.tlsMode)}).` +
		(d.oauth && provider ? ` Sign in with ${provider} works for this address.` : "") +
		(notes ? " " + notes : "") + " Check them, edit them if needed, then Test or Save.";
}

async function guessHosts(): Promise<void> {
	const address = input("a-address").value.trim();
	if (editing || !address.includes("@")) return;
	const g = await run("Hosts", (m) => m.GuessHosts(address));
	if (!g) return;
	const pop = $<HTMLSelectElement>("a-protocol").value === "pop3";
	input("a-incoming").value = (pop ? g.pop : g.imap) ?? "";
	input("a-smtp").value = g.smtp ?? "";
	$("a-note").textContent = "Guessed from the address; Test tries them." + (g.authHint ? " " + g.authHint : "");
}

// withVault runs then once secrets can be kept: the store chosen the first
// time, a locked one unlocked.
async function withVault(then: () => Promise<void>): Promise<void> {
	const st = await run("Passwords", (m) => m.SecretsStatus());
	if (!st || !st.supported || (st.ready && st.store)) return then();
	if (!st.store) return askSecrets(st, "choose", then);
	if (st.locked) {
		if (st.store !== "encrypted") {
			if (await run("Unlock", (m) => m.UnlockSecrets({}))) return then();
			return;
		}
		return askSecrets(st, "unlock", then);
	}
	return then();
}

function askSecrets(st: SecretsStatus, modeOf: "choose" | "unlock", then: () => Promise<void>): void {
	const stores = $("secret-stores");
	stores.replaceChildren();
	const choices: [string, string, string][] = [];
	if (modeOf === "choose") {
		if (st.keyringAvailable) choices.push(["keyring", st.keyringName || "The desktop's keyring", "unlocked with your session"]);
		if (st.secretVaultAvailable) choices.push(["secretvault", "secretvault", "it asks before comms-maild reads"]);
		choices.push(["encrypted", "An encrypted file", "locked with a passphrase of yours"]);
		choices.forEach(([value, label, hint], i) => {
			const radio = el("input", { type: "radio", name: "store", value, checked: i === 0 });
			stores.append(el("label", {}, radio, el("span", {}, label, " ", el("small", { textContent: hint }))));
		});
	}
	const form = $<HTMLFormElement>("secret-form");
	const passRow = $("secret-pass-row"), againRow = $("secret-again-row");
	const pass = input("secret-pass"), again = input("secret-again");
	pass.value = again.value = "";
	const chosen = () => form.querySelector<HTMLInputElement>("input[name=store]:checked")?.value ?? "";
	const draw = () => {
		const needs = modeOf === "unlock" || chosen() === "encrypted";
		passRow.hidden = !needs;
		againRow.hidden = modeOf === "unlock" || !needs;
	};
	stores.onchange = draw;
	draw();
	$("secret-title").textContent = modeOf === "unlock" ? "Unlock your passwords" : "Where passwords are kept";
	$("secret-lead").textContent = modeOf === "unlock"
		? "Your passwords and sign-ins are in an encrypted file: its passphrase opens it for this run of comms-maild."
		: "Passwords and sign-ins are kept by comms-maild. Where, from now on:";
	form.onsubmit = async (e) => {
		e.preventDefault();
		if (modeOf === "choose" && chosen() === "encrypted" && pass.value !== again.value) {
			toast("The passphrases are not the same");
			return;
		}
		const ok = modeOf === "unlock"
			? await run("Unlock", (m) => m.UnlockSecrets({ passphrase: pass.value }))
			: await run("Passwords", (m) => m.UseSecrets({ store: chosen(), passphrase: pass.value || undefined }));
		pass.value = again.value = "";
		if (!ok) return;
		$<HTMLDialogElement>("dlg-secret").close();
		await then();
	};
	$<HTMLDialogElement>("dlg-secret").showModal();
	(modeOf === "unlock" ? pass : (stores.querySelector("input") as HTMLElement | null) ?? pass).focus();
}

let oauthSession = "";
let oauthTimer = 0;

function signIn(provider: "google" | "microsoft"): void {
	const name = provider === "google" ? "Google" : "Microsoft";
	$("signin-title").textContent = "Sign in with " + name;
	$("s-note").textContent = "comms-maild opens the sign-in; the page it gives opens in a new tab.";
	$("s-link").hidden = true;
	$("s-start").hidden = false;
	input("s-address").value = input("a-address").value;
	const form = $<HTMLFormElement>("signin-form");
	form.onsubmit = async (e) => {
		e.preventDefault();
		const address = input("s-address").value.trim();
		await withVault(async () => {
			const st = await run("Sign in", (m) => m.StartOAuth({ provider, address, flow: "loopback" }));
			if (!st) return;
			oauthSession = st.sessionId;
			$("s-start").hidden = true;
			$("s-note").textContent = st.message + (st.userCode ? `  The code: ${st.userCode}` : "") + "  Waiting for the sign-in…";
			const anchor = $<HTMLAnchorElement>("s-link");
			anchor.href = st.authUrl || st.verificationUrl || "";
			anchor.hidden = !anchor.href;
			if (anchor.href) window.open(anchor.href, "_blank", "noopener,noreferrer");
			const deadline = Date.now() + 5 * 60 * 1000;
			clearInterval(oauthTimer);
			oauthTimer = window.setInterval(async () => {
				if (!oauthSession || Date.now() > deadline) {
					clearInterval(oauthTimer);
					return;
				}
				const poll = await run("Sign in", (m) => m.PollOAuth(st.sessionId));
				if (!poll || poll.pending) return;
				clearInterval(oauthTimer);
				oauthSession = "";
				if (poll.error) {
					$("s-note").textContent = "The sign-in failed: " + poll.error;
					return;
				}
				$<HTMLDialogElement>("dlg-signin").close();
				$<HTMLDialogElement>("dlg-account").close();
				mark("Signed in: " + (poll.account?.address ?? address));
				await reloadAll();
				if ($<HTMLDialogElement>("dlg-settings").open) await drawAccountsTab();
			}, 1000);
		});
	};
	$<HTMLDialogElement>("dlg-signin").showModal();
	$("s-address").focus();
}

function cancelSignIn(): void {
	clearInterval(oauthTimer);
	if (oauthSession) void run("Sign in", (m) => m.CancelOAuth(oauthSession));
	oauthSession = "";
	$<HTMLDialogElement>("dlg-signin").close();
}

// passwordKeptNote says where an account's password was just kept, in the
// window's words (mailcore.PasswordKeptNote, its copy here).
function passwordKeptNote(st: SecretsStatus): string {
	switch (st.store) {
		case "encrypted": return "Its password is in the encrypted file, locked with your passphrase.";
		case "keyring": return `Its password is in ${st.keyringName || "the desktop keyring"}.`;
		case "secretvault": return "Its password is in secretvault.";
		case "plain": return "Its password is in a plain file, not encrypted: anyone who can read your files can read it.";
	}
	if (!st.supported) return "Its password is kept for this run only.";
	return "Its password is in mail.json, readable: no place for passwords is chosen yet.";
}

// --- Import (the window's Import window) -----------------------------------------

let importSources: ImportSource[] = [];

async function startImport(): Promise<void> {
	mark("Looking for other mail clients…");
	const got = await run("Import", (m) => m.ImportScan());
	if (!got) return;
	importSources = got;
	drawImport();
	$<HTMLDialogElement>("dlg-import").showModal();
}

function drawImport(): void {
	const box = $("import-sources");
	box.replaceChildren();
	const have = new Set(accounts.map((a) => a.address.toLowerCase()));
	if (!importSources.length) box.append(el("p", { textContent: "No other mail client was found. Add a folder or mailbox file below — an mbox, a maildir, an MH folder, or .eml / .emlx files." }));
	importSources.forEach((src, i) => {
		const sec = el("div", { className: "importsrc" }, el("strong", { textContent: src.source }));
		const fresh = (src.accounts ?? []).filter((a) => !have.has(a.Account.address.toLowerCase()));
		const check = (key: string, text: string) => sec.append(el("label", {}, el("input", { type: "checkbox", checked: true, name: `${key}-${i}` }), " " + text));
		if ((src.accounts ?? []).length) {
			if (fresh.length) check("cfg", `Config — ${fresh.length} account(s): servers, identities, signatures`);
			else sec.append(el("p", { textContent: "Config — every account here is already set up." }));
		}
		if ((src.mail ?? []).length) check("mail", `Emails — ${src.mail!.length} folder(s) kept on disk`);
		if ((src.contacts ?? []).length) check("contacts", `Contacts — ${src.contacts!.length} people from its address book`);
		const nf = (src.filters ?? []).reduce((n, s) => n + (s.filters?.length ?? 0), 0);
		if (nf) check("filters", `Filters — ${nf}, as rules (the Filters tab in Settings)`);
		if (src.note) sec.append(el("p", { className: "lead", textContent: src.note }));
		box.append(sec);
	});
}

async function addImportPath(title: string): Promise<void> {
	askName(title, "Path on this computer", "", "Add", async (path) => {
		$("import-status").textContent = "Looking for mail in " + path + "…";
		const src = await run("Import", (m) => m.ImportScanPath(path));
		$("import-status").textContent = "";
		if (!src) return false;
		if (!(src.mail ?? []).length && src.note) {
			await warn("Import", src.note);
			return true;
		}
		importSources.push(src);
		drawImport();
		return true;
	});
}

async function runImport(): Promise<void> {
	const ticked = (key: string, i: number) => !!document.querySelector<HTMLInputElement>(`#import-sources input[name="${key}-${i}"]:checked`);
	const have = new Set(accounts.map((a) => a.address.toLowerCase()));
	const accts: AccountConfig[] = [], stores: LocalMailStore[] = [], people: Contact[] = [], filterSets: FilterSet[] = [];
	for (const [i, src] of importSources.entries()) {
		if (ticked("cfg", i)) accts.push(...(src.accounts ?? []).filter((a) => !have.has(a.Account.address.toLowerCase())).map((a) => a.Account));
		if (ticked("mail", i)) stores.push(...(src.mail ?? []));
		if (ticked("contacts", i)) people.push(...(src.contacts ?? []));
		if (ticked("filters", i)) filterSets.push(...(src.filters ?? []));
	}
	if (!accts.length && !stores.length && !people.length && !filterSets.length) return void warn("Import", "Nothing is ticked.");
	$("import-status").textContent = "Importing…";
	const lines: string[] = [];
	let added = 0;
	for (const a of accts) if (await run("Import", (m) => m.PutAccount(a))) added++;
	if (added) lines.push(`Added ${added} account(s) — set a password for each in Accounts (or sign in).`);
	if (stores.length) {
		try {
			const r = await mail!.ImportMail(stores);
			lines.push(`Imported ${r.messages} message(s) into ${r.folders} folder(s) under “Local”.`);
		} catch (error) {
			lines.push("Emails: " + words(error));
		}
	}
	if (people.length) {
		const n = await run("Contacts", (m) => m.ImportContacts(people));
		if (n !== undefined) lines.push(`Added ${n} contact(s) to the address book (the rest it already had).`);
	}
	if (filterSets.length) {
		const f = await run("Filters", (m) => m.ImportFilters(filterSets));
		if (f) {
			lines.push(`Added ${f.added} filter(s) as rules (the Filters tab in Settings).`);
			for (const s of f.skipped ?? []) lines.push(`Not imported: ${s}.`);
		}
	}
	$("import-status").textContent = "";
	$<HTMLDialogElement>("dlg-import").close();
	await warn("Import", lines.join("\n"));
	await reloadAll();
	if ($<HTMLDialogElement>("dlg-settings").open) await drawAccountsTab();
}

// --- keys --------------------------------------------------------------------------

function typing(target: EventTarget | null): boolean {
	const element = target as HTMLElement | null;
	return !!element && (element.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(element.tagName));
}

function contextMenuFromKeys(): void {
	const active = document.activeElement as HTMLElement | null;
	if (active && $("folders").contains(active) || active === $("folders")) {
		const f = findFolder(folderID);
		const row = document.querySelector<HTMLElement>(`#folders li[aria-selected=true]`) ?? $("folders");
		const r = row.getBoundingClientRect();
		showMenu(folderMenuItems(f && !f.virtual ? f : undefined), r.left + 16, r.bottom);
		return;
	}
	if (!ids().length) return;
	const row = document.getElementById("row-" + cursor);
	const r = (row ?? $("reader")).getBoundingClientRect();
	showMenu(messageMenuItems(), r.left + 16, row ? r.bottom : r.top + 8);
}

document.addEventListener("keydown", (e) => {
	if (ended) return;
	if (menuOpen()) return; // the menu's own keys
	const ctrl = e.ctrlKey || e.metaKey;
	const key = e.key.length === 1 ? e.key.toLowerCase() : e.key;
	const writing = $<HTMLDialogElement>("dlg-write").open;
	if (writing) {
		if (ctrl && e.key === "Enter") {
			e.preventDefault();
			void send();
		} else if (ctrl && !e.shiftKey && key === "s") {
			e.preventDefault();
			void keepDraft();
		} else if (e.key === "Escape") {
			e.preventDefault();
			void closeWrite();
		}
		return;
	}
	if (document.querySelector("dialog[open]")) return; // a dialog's own keys (Escape closes it)
	const act = (f: () => void) => {
		e.preventDefault();
		f();
	};
	// the window's keys before any focus check (ui.go handleKey)
	if (ctrl && !e.altKey && !e.shiftKey && key === "u") return act(() => void viewSource());
	if (ctrl && !e.altKey && !e.shiftKey && key === "p") return act(printMessage);
	if (ctrl && !e.altKey && !e.shiftKey && key === "f") return act(openSearch);
	if (e.key === "F10" && !ctrl && !e.altKey && !e.shiftKey) return act(() => void openAppMenu());
	if ((e.key === "F10" && e.shiftKey) || e.key === "ContextMenu") return act(contextMenuFromKeys);
	if (typing(e.target)) return;
	if (ctrl || e.altKey) {
		if (ctrl && key === ",") return act(() => void openSettings());
		if (ctrl && e.shiftKey && key === "r") return act(() => void prepare("replyAll"));
		if (ctrl && !e.shiftKey && key === "z" && (pending.length || tagUndo)) return act(() => void undoLast());
		if (ctrl && !e.shiftKey && key === "a" && !activeTab()) return act(selectAll);
		return;
	}
	if (e.key === "Delete" || e.key === "#") return act(deleteSel);
	const onTab = !!activeTab();
	const list = document.activeElement === $("list") || $("list").contains(document.activeElement);
	switch (e.key) {
		case "ArrowDown":
			if (list) return act(() => moveSel(1, e.shiftKey));
			return;
		case "ArrowUp":
			if (list) return act(() => moveSel(-1, e.shiftKey));
			return;
		case "Home":
			if (list) return act(() => clickRow(0, false, e.shiftKey));
			return;
		case "End":
			if (list) return act(() => clickRow(rows.length - 1, false, e.shiftKey));
			return;
		case "Enter":
			if (list) return act(openInTab);
			return;
	}
	const keys: Record<string, () => void> = {
		n: () => {
			if (!onTab) moveSel(1);
		},
		p: () => {
			if (!onTab) moveSel(-1);
		},
		d: deleteSel,
		t: showTagMenu,
		e: openInTab,
		r: () => void prepare(e.shiftKey ? "replyAll" : "reply"),
		a: archive,
		f: () => void prepare("forward"),
		c: () => void openWrite({}, "", "Write"),
		m: () => setRead(true),
		s: toggleStar,
		j: junk,
	};
	const action = keys[key];
	if (action) act(action);
});

// --- wiring ------------------------------------------------------------------------

for (const closer of document.querySelectorAll<HTMLElement>("dialog [data-close]")) {
	closer.addEventListener("click", () => closer.closest("dialog")?.close());
}
$("act-menu").addEventListener("click", () => void openAppMenu());
$("act-write").addEventListener("click", () => void openWrite({}, "", "Write"));
$("act-fetch").addEventListener("click", () => void fetchMail());
$("act-search").addEventListener("click", openSearch);
$("search-form").addEventListener("submit", (e) => {
	e.preventDefault();
	$<HTMLDialogElement>("dlg-search").close();
	setSearch(input("search").value, input("search-all").checked, input("search-server").checked);
});
$("search-clear").addEventListener("click", () => {
	$<HTMLDialogElement>("dlg-search").close();
	setSearch("", false, input("search-server").checked);
});
$("undo-button").addEventListener("click", () => void undoLast());
$("folders").addEventListener("contextmenu", (e) => {
	if (e.target === $("folders")) e.preventDefault();
});
["message", "security", "source", "markdown"].forEach((n, i) => $("r-tab-" + n).addEventListener("click", () => showPane(i)));
$("r-unlock").addEventListener("click", async () => {
	const m = shown;
	if (!m) return;
	const ok = security?.keysLocked ? await done("secretvault", (c) => c.UnlockKeys({ format: security!.keysLocked! })) : !!(await run("secretvault", (c) => c.UnlockSecrets({})));
	if (ok && shown?.ID === m.ID) await loadSecurity(m, shownGen);
});
$("r-unlock-keys").addEventListener("click", async () => {
	const m = shown;
	const format = security?.keysLocked;
	if (!m || !format) return;
	const v = await run("Your keys", (c) => c.KeysView(format));
	if (!v) return;
	await unlockKeys(format, v.place.store);
	if (shown?.ID === m.ID) await loadSecurity(m, shownGen);
});
$("r-retry-button").addEventListener("click", () => {
	const m = primary();
	if (m) void showMessage(m);
});
$("r-att-open").addEventListener("click", () => void openAttachment(attSel));
$("r-att-save").addEventListener("click", () => saveAttachment(attSel));
$("r-att-all").addEventListener("click", saveAllAttachments);
$("r-open-html").addEventListener("click", openHTML);
$("r-show-images").addEventListener("click", () => {
	remoteShown = true;
	drawMarkdown();
});
$("r-always").addEventListener("click", async () => {
	const sender = security?.sender ?? "";
	if (!sender.includes("@")) return;
	if (!(await done("Remote images", (m) => m.AllowRemoteImages({ address: sender, allow: true })))) return;
	if (security) security.allowed = true;
	mark("Images from " + sender + " will load without asking");
	remoteShown = true;
	drawMarkdown();
});
$("i-yes").addEventListener("click", () => void answerInvite("ACCEPTED"));
$("i-maybe").addEventListener("click", () => void answerInvite("TENTATIVE"));
$("i-no").addEventListener("click", () => void answerInvite("DECLINED"));
$("i-decline-counter").addEventListener("click", () => void answerInvite("DECLINECOUNTER"));
$("i-calendar").addEventListener("click", () => void openInCalendar());
$("i-more").addEventListener("click", () => {
	view.inviteCompact = !view.inviteCompact;
	saveView();
	drawInvite();
});
$("w-files").addEventListener("change", async () => {
	const field = input("w-files");
	for (const file of field.files ?? []) {
		const data = new Uint8Array(await file.arrayBuffer());
		if (!attached.some((f) => f.name === file.name && f.data.length === data.length)) attached.push({ name: file.name, mime: file.type, data });
	}
	field.value = "";
	drawAttached();
});
$("write-form").addEventListener("submit", (e) => {
	e.preventDefault();
	void send();
});
$("w-draft").addEventListener("click", () => void keepDraft());
$("w-close").addEventListener("click", () => void closeWrite());
$("w-about").addEventListener("click", () => void warn("Write", "Write a message in plain text and send it through comms-maild, from the account chosen in From.\n" +
	"Attach files with Attach; remove one with its × under the fields.\nThe message is saved to Drafts as you write."));
$("w-from").addEventListener("change", () => void checkKeys());
$("w-sign").addEventListener("change", () => (signTouched = true));
$<HTMLDialogElement>("dlg-write").addEventListener("cancel", (e) => {
	e.preventDefault();
	void closeWrite();
});
for (const id of ["w-to", "w-cc", "w-bcc"]) $(id).addEventListener("input", (e) => void suggest(e.target as HTMLInputElement));
for (const t of $("set-tabs").querySelectorAll<HTMLElement>("[role=tab]")) t.addEventListener("click", () => void showSettingsTab(t.dataset.pane!));
for (const id of ["theme-light", "theme-dark"]) {
	input(id).addEventListener("change", () => {
		view.theme = input("theme-dark").checked ? "dark" : "light";
		saveView();
		applyView();
	});
}
$("a-google").addEventListener("click", () => signIn("google"));
$("a-microsoft").addEventListener("click", () => signIn("microsoft"));
$("a-address").addEventListener("change", () => void guessHosts());
$("a-protocol").addEventListener("change", () => void guessHosts());
$("a-find").addEventListener("click", () => void findSettings());
$("a-test").addEventListener("click", async () => {
	const e = accountEdit();
	$("a-note").textContent = "Testing…";
	// the server and TLS mode as Save keeps them: the daemon makes the account from e as EditAccount does
	const res = await run("Test", (m) => m.TestAccount({ address: e.address, user: e.user, password: e.password, account: e }));
	if (!res) return;
	if (res.ok) {
		$("a-note").textContent = `It answers: ${(res.protocol ?? "").toUpperCase()} ${res.host ?? ""} (${res.tlsMode ?? ""})`;
		return;
	}
	// as the window says it (mailcore.ProbeFailure): the servers tried, each in order
	const tried = res.tried ?? [];
	$("a-note").textContent = "Test failed: " + (res.error ?? "") +
		(tried.length > 1 ? `\nTried ${tried.length} servers, none answered:` + tried.map((t) => `\n· ${t.protocol.toUpperCase()} ${t.host} (${t.tlsMode}): ${t.error ?? "answered"}`).join("") : "");
});
$("account-form").addEventListener("submit", (e) => {
	e.preventDefault();
	const edit = accountEdit();
	void withVault(async () => {
		const acct = await run("Save", (m) => m.EditAccount(edit));
		input("a-password").value = "";
		if (!acct) return;
		$<HTMLDialogElement>("dlg-account").close();
		let kept = "";
		if (!editing && edit.password) {
			// where the password went, as the window's Account saved says
			const st = await run("Passwords", (m) => m.SecretsStatus());
			if (st) kept = passwordKeptNote(st) + " ";
		}
		mark(`Saved ${acct.name || acct.address}: ${kept}Fetch gets its mail`);
		await reloadAll();
		if ($<HTMLDialogElement>("dlg-settings").open) await drawAccountsTab();
	});
});
$("s-cancel").addEventListener("click", cancelSignIn);
$<HTMLDialogElement>("dlg-signin").addEventListener("cancel", cancelSignIn);
$("import-add-folder").addEventListener("click", () => void addImportPath("Choose a mail folder"));
$("import-add-file").addEventListener("click", () => void addImportPath("Choose a mailbox file"));
$("import-form").addEventListener("submit", (e) => {
	e.preventDefault();
	void runImport();
});
$("list").addEventListener("focus", () => {
	if (cursor < 0 && rows.length) clickRow(0, false, false);
});
window.addEventListener("blur", () => closeMenus(false));

// --- the connection ----------------------------------------------------------------

function statusText(s: Status): { text: string; problem: boolean } {
	switch (s.phase) {
		case "connecting":
			return s.attempt > 1 ? { text: "can't reach comms-maild, retrying…", problem: true } : { text: "connecting…", problem: false };
		case "waiting": {
			const retry = `retrying in ${Math.ceil((s.retryIn ?? 0) / 1000)}s`;
			return s.attempt === 0 ? { text: "lost comms-maild, " + retry, problem: true } : { text: "can't reach comms-maild, " + retry, problem: true };
		}
		case "closed":
			return { text: "not connected to comms-maild", problem: true };
	}
	return { text: "", problem: false };
}

// checkDaemon asks the server whether it could start comms-maild (GET
// /daemon, goframework R115) and, when it is being started or could not
// be, says so in place of "can't reach".
async function checkDaemon(): Promise<void> {
	try {
		const answer = await fetch("/daemon", { cache: "no-store" });
		if (!answer.ok) return;
		const daemon = (await answer.json()) as { state: string; error?: string };
		if (up || ended) return;
		if (daemon.state === "starting") link = { text: "starting comms-maild…", problem: false };
		else if (daemon.state === "failed") link = { text: (daemon.error ?? "comms-maild could not be started") + " — trying again", problem: true };
		else return;
		drawStatus();
	} catch {
		// the server itself is away: the connection's own words stay
	}
}

// --- the session -------------------------------------------------------------------
//
// The page is let in by comms-mail-wui's session (it has no Sign out, the
// owner 2026-11-14): it ends when comms-mail-wui restarts (the cookie is
// unknown to it then) or when it expires (idle or lifetime). Each time the WebSocket
// is lost the page asks for itself again: a 401 or 403 (or a redirect, to a
// sign-in) means the session ended, and the page stops reconnecting and says
// how to open a new one; anything else means comms-maild or the connection
// is down, and the page reconnects as before. Sign-in is off by default
// (GET /sign-in says): no session, and nothing ends the page.

let ended = false;
let pageSignIn = false;
const stopConnecting = new AbortController();
let live: Connection | undefined;
let probing = false;

async function sessionGone(): Promise<boolean> {
	try {
		const answer = await fetch("/", { cache: "no-store", redirect: "manual" });
		return answer.status === 401 || answer.status === 403 || answer.type === "opaqueredirect";
	} catch {
		return false; // comms-mail-wui itself is away: not known to have ended
	}
}

async function checkSession(): Promise<void> {
	if (ended || probing || !pageSignIn) return;
	probing = true;
	try {
		if (await sessionGone()) sessionEnded();
	} finally {
		probing = false;
	}
}

function sessionEnded(): void {
	if (ended || !pageSignIn) return;
	ended = true;
	stopConnecting.abort();
	void live?.close().catch(() => {});
	mail = undefined;
	clearTimeout(refreshing);
	clearInterval(oauthTimer);
	clearInterval(autosaveTimer);
	clearTimeout(toastTimer);
	closeMenus(false);
	for (const dialog of document.querySelectorAll("dialog")) dialog.close();
	for (const part of document.querySelectorAll<HTMLElement>("body > header, body > main, body > footer, #toast, .skip")) part.hidden = true;
	$("st-link").textContent = "";
	$("session-ended").hidden = false;
	document.title = "Session ended · Mail";
}

// askSignIn asks comms-mail-wui whether sign-in is on, so that the page's
// end is noticed only then; a 401 is a session already over.
async function askSignIn(): Promise<void> {
	try {
		const answer = await fetch("/sign-in", { cache: "no-store", redirect: "manual", credentials: "same-origin" });
		if (answer.status === 401 || answer.type === "opaqueredirect") {
			pageSignIn = true;
			sessionEnded();
			return;
		}
		if (!answer.ok) return;
		const said = (await answer.json()) as { on: boolean; version?: string };
		pageSignIn = said.on === true;
		version = said.version ?? "";
		drawStatus();
	} catch {
		// comms-mail-wui itself is away: sign-in taken as off
	}
}
void askSignIn();

let refreshing = 0;
function onEvent(data: EventData, name: string): void {
	switch (name) {
		case "mail.pending":
			pending = data.pending ?? [];
			drawUndo();
			if (data.reason === "failed") toast(`${data.title}: ${data.body}`);
			else if (data.reason === "committed") mark(data.title ?? "");
			break;
		case "mail.progress":
			if (data.title) mark(data.title);
			return;
		case "mail.notify":
			mark([data.title, data.body].filter(Boolean).join(": ") || "New mail");
			break;
	}
	// a burst of changes refreshes once
	clearTimeout(refreshing);
	refreshing = window.setTimeout(() => {
		void reloadFolders().then(reloadList);
	}, 200);
}

function start(): void {
	loadView();
	applyView();
	drawTabs();
	clearReader();
	drawStatus();
	const url = `${location.protocol === "https:" ? "wss" : "ws"}://${location.host}/clients`;
	connect({
		url,
		name: "web",
		reconnect: true,
		signal: stopConnecting.signal,
		onConnected: (connection: Connection) => {
			live = connection;
			if (ended) return;
			mail ??= newMail(connection);
		},
		onStatus: (s) => {
			if (ended) return;
			link = statusText(s);
			up = s.phase === "connected";
			drawStatus();
			if (!up && s.phase !== "connecting") {
				void checkSession();
				void checkDaemon();
			}
		},
		// comms-maild keeps no events for a client away: at each connection
		// the page reads everything again
		onReload: (connection: Connection) => {
			if (ended) return Promise.resolve(undefined);
			mail ??= newMail(connection);
			return reloadAll().then(() => undefined);
		},
		events: mailEvents({
			"mail.changed": (d) => onEvent(d, "mail.changed"),
			"mail.fetched": (d) => onEvent(d, "mail.fetched"),
			"mail.synced": (d) => onEvent(d, "mail.synced"),
			"mail.notify": (d) => onEvent(d, "mail.notify"),
			"mail.progress": (d) => onEvent(d, "mail.progress"),
			"mail.pending": (d) => onEvent(d, "mail.pending"),
		}),
	}).then((connection) => {
		live = connection;
		if (ended) void connection.close().catch(() => {});
	}).catch((error) => {
		if (ended) return;
		link = {
			text: error instanceof RefusedError ? "comms-maild refused this page: is its token the one this server presents?" : words(error),
			problem: true,
		};
		drawStatus();
	});
	$("list").focus();
}

start();
