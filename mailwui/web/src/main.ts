// comms-mail's web UI: the mail comms-maild owns, in a browser, the same
// the window and the terminal show. The page reaches comms-maild through
// the server that serves it (/clients, which presents comms-maild's token:
// the page holds none), reads what it shows with comms-maild's calls,
// follows its events, and passes on what is done. A message's HTML is never
// part of the page: it shows in a sandboxed frame the server makes
// (/mail/html), which loads nothing from the network; its remote images
// come only when asked, fetched by comms-maild.

import { connect, NotConnectedError, RefusedError, RemoteError, type Connection, type Status } from "app-client-typescript";
import { mailEvents, newMail } from "./mailapi.ts";
import type { Account, EventData, Folder, Identity, Mail, Message, Part, Pending, SecretsStatus } from "./mailapi.ts";

const $ = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T;

// The folder kinds, as mailcore numbers them.
const Kind = { Custom: 0, Inbox: 1, Drafts: 2, Sent: 3, Junk: 4, Trash: 5, Archive: 6 } as const;

// --- the model on screen -------------------------------------------------------

let mail: Mail | undefined;
let up = false;
let link = { text: "connecting…", problem: false };
let accounts: Account[] = [];
let folders = new Map<string, Folder[]>(); // account → its folders
let unread: Record<string, number> = {};
let folder: Folder | undefined;
let rows: Message[] = [];
let selected = -1; // in rows
let shown: Message | undefined; // the message read
let showHTML = true;
let remote = false; // the message's remote images asked for
let query = "";
let everywhere = false;
let pending: Pending[] = [];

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

async function all<T>(items: Promise<AsyncIterable<T>>): Promise<T[]> {
	const out: T[] = [];
	for await (const item of await items) out.push(item);
	return out;
}

// --- helpers -------------------------------------------------------------------

function el<K extends keyof HTMLElementTagNameMap>(tag: K, props: Partial<HTMLElementTagNameMap[K]> = {}, ...children: (Node | string)[]): HTMLElementTagNameMap[K] {
	const element = document.createElement(tag);
	Object.assign(element, props);
	element.append(...children);
	return element;
}

function displayName(address: string): string {
	const at = address.indexOf("<");
	const name = at > 0 ? address.slice(0, at).trim().replace(/^"|"$/g, "") : address.trim();
	return name || address;
}

function firstAddress(list: string): string {
	return (list.split(",")[0] ?? "").trim();
}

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

let toastTimer = 0;
function toast(text: string): void {
	const element = $("toast");
	element.textContent = text;
	element.classList.add("shown");
	clearTimeout(toastTimer);
	toastTimer = window.setTimeout(() => element.classList.remove("shown"), 4500);
}

function note(text: string): void {
	$("st-note").textContent = text;
}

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
			const button = el("button", { type: "button", textContent: label, className: i === 0 ? "primary" : "" });
			button.addEventListener("click", () => {
				dialog.close();
				resolve(i);
			});
			row.append(button);
		});
		dialog.addEventListener("cancel", () => resolve(-1), { once: true });
		dialog.showModal();
		(row.firstElementChild as HTMLElement | null)?.focus();
	});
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
			depth === 0 && kindRank[a.kind] !== kindRank[b.kind] ? kindRank[a.kind] - kindRank[b.kind] : a.name.localeCompare(b.name));
		for (const f of items) {
			out.push({ folder: f, depth });
			walk(f.id, depth + 1);
		}
	};
	walk("", 0);
	return out;
}

async function reloadFolders(): Promise<void> {
	const got = await run("Accounts", (m) => m.Accounts());
	if (!got) return;
	accounts = got;
	const next = new Map<string, Folder[]>();
	for (const a of accounts) next.set(a.id, (await run("Folders", (m) => m.Folders(a.id))) ?? []);
	folders = next;
	unread = (await run("Unread", (m) => m.UnreadAll()))?.counts ?? {};
	if (!folder || ![...folders.values()].some((list) => list.some((f) => f.id === folder!.id))) {
		folder = undefined;
		for (const list of folders.values()) {
			folder ??= list.find((f) => f.kind === Kind.Inbox) ?? list[0];
		}
	}
	drawFolders();
}

async function reloadList(): Promise<void> {
	if (!mail) return;
	let got: Message[] | undefined;
	try {
		if (query && everywhere) got = await all(mail.Search({ filter: { query } }));
		else if (folder) got = await all(mail.Messages({ folderId: folder.id, filter: query ? { query } : undefined }));
		else got = [];
	} catch (error) {
		toast("Messages: " + words(error));
		return;
	}
	got.sort((a, b) => Date.parse(b.Date) - Date.parse(a.Date));
	const keep = rows[selected]?.ID;
	rows = got;
	selected = rows.findIndex((m) => m.ID === keep);
	drawList();
}

async function reloadAll(): Promise<void> {
	await reloadFolders();
	await reloadList();
	pending = (await run("Undo", (m) => m.Pending())) ?? [];
	drawUndo();
	if (accounts.length === 0) note("No account yet: Accounts › Add an account.");
}

// --- drawing ---------------------------------------------------------------------

function drawFolders(): void {
	const tree = $("folders");
	tree.replaceChildren();
	for (const a of accounts) {
		const head = el("li", { className: "account" }, el("div", { className: "row", textContent: a.name || a.address }));
		head.setAttribute("role", "none");
		tree.append(head);
		for (const { folder: f, depth } of ordered(folders.get(a.id) ?? [])) {
			const row = el("div", { className: "row" }, el("span", { textContent: "  ".repeat(depth) + f.name }));
			if (unread[f.id]) row.append(el("span", { className: "count", textContent: String(unread[f.id]) }));
			const item = el("li", {}, row);
			item.setAttribute("role", "treeitem");
			item.setAttribute("aria-level", String(depth + 1));
			item.setAttribute("aria-selected", String(f.id === folder?.id));
			item.setAttribute("aria-label", f.name + (unread[f.id] ? `, ${unread[f.id]} unread` : ""));
			item.dataset.folder = f.id;
			if (!f.noSelect) item.addEventListener("click", () => void openFolder(f));
			tree.append(item);
		}
	}
}

function drawList(): void {
	const list = $("list");
	list.replaceChildren();
	const sent = folder && (folder.kind === Kind.Sent || folder.kind === Kind.Drafts);
	rows.forEach((m, i) => {
		const marks = (m.Starred ? "★" : "") + (m.HasAttach ? "📎" : "");
		const who = sent ? "To " + displayName(firstAddress(m.To)) : displayName(m.From);
		const item = el("li", { className: m.Read ? "" : "unread" },
			el("span", { className: "who" }, marks ? el("span", { className: "marks", textContent: marks }) : "", who),
			el("span", { className: "date", textContent: when(m.Date) }),
			el("span", { className: "subject", textContent: m.Subject || "(no subject)" }));
		item.id = "row-" + i;
		item.setAttribute("role", "option");
		item.setAttribute("aria-selected", String(i === selected));
		item.setAttribute("aria-label", `${m.Read ? "" : "unread, "}${m.Starred ? "starred, " : ""}${who}, ${m.Subject || "no subject"}, ${when(m.Date)}`);
		item.addEventListener("click", () => select(i, true));
		list.append(item);
	});
	if (selected >= 0) list.setAttribute("aria-activedescendant", "row-" + selected);
	else list.removeAttribute("aria-activedescendant");
	$("list-empty").hidden = rows.length > 0;
	const title = query ? `${everywhere ? "Every folder" : folder?.name ?? ""}: “${query}” · ${rows.length}` : `${folder?.name ?? "No folder"} · ${rows.length}`;
	$("list-title").textContent = title;
}

function drawUndo(): void {
	const last = pending[pending.length - 1];
	$("undo").hidden = !last;
	if (last) $("undo-text").textContent = last.ids && last.ids.length > 1 ? `${last.done} · ${last.ids.length} messages` : last.done;
}

function drawStatus(): void {
	const element = $("st-link");
	element.textContent = up ? "connected to comms-maild" : link.text;
	element.className = !up && link.problem ? "problem" : "";
}

// --- reading -----------------------------------------------------------------------

async function openFolder(f: Folder): Promise<void> {
	folder = f;
	query = "";
	everywhere = false;
	($("search") as HTMLInputElement).value = "";
	selected = -1;
	drawFolders();
	await reloadList();
	void run("Focus", (m) => m.FocusFolder(f.id));
	if (rows.length > 0) select(0, false);
}

function select(i: number, read: boolean): void {
	if (i < 0 || i >= rows.length) return;
	selected = i;
	for (const item of $("list").children) item.setAttribute("aria-selected", String(item.id === "row-" + i));
	$("list").setAttribute("aria-activedescendant", "row-" + i);
	document.getElementById("row-" + i)?.scrollIntoView({ block: "nearest" });
	if (read) void readMessage(rows[i]);
}

async function readMessage(row: Message): Promise<void> {
	if (folder?.kind === Kind.Drafts && !everywhere) {
		const draft = await run("Draft", (m) => m.Message(row.ID));
		if (draft) openWrite(draft, "", "Draft", row.ID);
		return;
	}
	const m = await run("Read", (c) => c.Message(row.ID));
	if (!m) return;
	shown = m;
	showHTML = !!m.html;
	remote = false;
	drawReader();
	if (!m.Read) {
		await run("Read", (c) => c.SetFlags({ id: m.ID, patch: { read: true } }));
	}
}

function attachmentsOf(m: Message): Part[] {
	return (m.parts ?? []).filter((p) => p.filename || (!p.mimeType.startsWith("text/") && !p.mimeType.startsWith("multipart/") && !p.inline));
}

function drawReader(): void {
	const m = shown;
	$("r-none").hidden = !!m;
	$("r-some").hidden = !m;
	if (!m) return;
	$("r-subject").textContent = m.Subject || "(no subject)";
	const headers = $("r-headers");
	headers.replaceChildren();
	for (const [name, value] of [["From", m.From], ["To", m.To], ["Cc", m.Cc], ["Date", new Date(m.Date).toLocaleString()]]) {
		if (value) headers.append(el("dt", { textContent: name }), el("dd", { textContent: value }));
	}
	const warning = $("r-warning");
	warning.hidden = m.auth !== "fail";
	warning.textContent = m.auth === "fail" ? "Careful: the sender's domain does not vouch for this message" + (m.authWhy ? ` (${m.authWhy})` : "") + "." : "";
	const list = $("r-attachments");
	list.replaceChildren();
	const parts = attachmentsOf(m);
	for (const p of parts) {
		const a = el("a", { href: `/mail/part?id=${encodeURIComponent(m.ID)}&part=${encodeURIComponent(p.id)}`, textContent: `${p.filename || p.mimeType} ${size(p.size)}`.trim() });
		a.setAttribute("download", p.filename || "attachment");
		list.append(el("li", {}, a));
	}
	if (parts.length === 0) for (const name of m.Attachments ?? []) list.append(el("li", {}, el("span", { textContent: name })));
	list.hidden = list.childElementCount === 0;
	$<HTMLButtonElement>("r-star").setAttribute("aria-pressed", String(m.Starred));
	$("r-views").hidden = !m.html;
	$("r-show-html").setAttribute("aria-pressed", String(showHTML));
	$("r-show-text").setAttribute("aria-pressed", String(!showHTML));
	const frame = $<HTMLIFrameElement>("r-frame");
	const text = $("r-text");
	if (showHTML && m.html) {
		frame.hidden = false;
		text.hidden = true;
		frame.src = `/mail/html?id=${encodeURIComponent(m.ID)}${remote ? "&remote=1" : ""}`;
		$("r-remote").hidden = remote || !/<img\b[^>]*src\s*=\s*["']?https?:/i.test(m.html);
	} else {
		frame.hidden = true;
		frame.removeAttribute("src");
		text.hidden = false;
		text.textContent = m.Body || (m.encrypted ? "This message is encrypted: open it in the window, where secretvault asks first." : "(no text)");
		$("r-remote").hidden = true;
	}
}

// current is the message acted on: the one read, else the one selected.
function current(): Message | undefined {
	return shown ?? rows[selected];
}

// --- acting ------------------------------------------------------------------------

async function remove(dest: string, what: string, done: string): Promise<void> {
	const m = current();
	if (!m) return;
	const at = rows.findIndex((r) => r.ID === m.ID);
	const p = await run(what, (c) => c.Remove({ ids: [m.ID], dest, what, done }));
	if (!p) return;
	pending = [p];
	drawUndo();
	shown = undefined;
	await reloadList();
	drawReader();
	if (rows.length > 0) select(Math.min(Math.max(at, 0), rows.length - 1), false);
	$("list").focus();
}

function special(accountId: string, kind: number): Folder | undefined {
	return (folders.get(accountId) ?? []).find((f) => f.kind === kind && !f.parent);
}

async function moveToKind(kind: number, what: string, done: string): Promise<void> {
	const m = current();
	if (!m) return;
	const dest = special(m.AccountID, kind);
	if (!dest) {
		toast(`This account has no ${what === "Junk" ? "Junk" : "Archive"} folder`);
		return;
	}
	await remove(dest.id, what, done);
}

function chooseMove(): void {
	const m = current();
	if (!m) return;
	const list = $("move-list");
	list.replaceChildren();
	for (const { folder: f, depth } of ordered(folders.get(m.AccountID) ?? [])) {
		if (f.id === m.Folder || f.noSelect) continue;
		const item = el("li", { tabIndex: 0, textContent: "  ".repeat(depth) + f.name });
		item.setAttribute("role", "option");
		const pick = () => {
			$<HTMLDialogElement>("dlg-move").close();
			void remove(f.id, "Move", "Moved to " + f.name);
		};
		item.addEventListener("click", pick);
		item.addEventListener("keydown", (e) => {
			if (e.key === "Enter") pick();
		});
		list.append(item);
	}
	$<HTMLDialogElement>("dlg-move").showModal();
	(list.firstElementChild as HTMLElement | null)?.focus();
}

async function undo(): Promise<void> {
	const last = pending[pending.length - 1];
	if (!last) {
		note("Nothing to undo");
		return;
	}
	if (!(await run("Undo", (m) => m.Undo(last.id)))) return;
	pending = [];
	drawUndo();
	await reloadList();
	const i = rows.findIndex((r) => last.ids?.includes(r.ID));
	if (i >= 0) select(i, false);
	note("Undone: " + last.done);
}

async function toggle(flag: "read" | "starred"): Promise<void> {
	const m = current();
	if (!m) return;
	const value = flag === "read" ? !m.Read : !m.Starred;
	if ((await run("Flags", (c) => c.SetFlags({ id: m.ID, patch: { [flag]: value } }))) === undefined && !mail) return;
	if (flag === "read") m.Read = value;
	else m.Starred = value;
	if (shown) drawReader();
	await reloadList();
}

async function fetchMail(): Promise<void> {
	note("Getting messages…");
	const res = await run("Get messages", (m) => m.Sync(""));
	if (!res) return;
	note(res.error ? "Get messages: " + res.error : res.new ? `${res.new} new` : "No new messages");
	await reloadAll();
}

// --- writing -----------------------------------------------------------------------

let identities: Identity[] = [];
let attached: { name: string; mime: string; data: Uint8Array }[] = [];
let draftID = "";
let forwardOf = "";
let base: Message | undefined;
let written = "";

function writtenNow(): string {
	return ["w-to", "w-cc", "w-bcc", "w-subject", "w-body"].map((id) => ($(id) as HTMLInputElement).value).join("\u0000") + attached.length;
}

async function openWrite(m: Partial<Message>, forward: string, title: string, draft = ""): Promise<void> {
	identities = (await run("Identities", (c) => c.Identities(""))) ?? [];
	const from = $<HTMLSelectElement>("w-from");
	from.replaceChildren(...identities.map((id) => el("option", { value: id.id, textContent: `${id.name} <${id.address}>` })));
	let pick = identities.findIndex((id) => id.id === m.identityId);
	if (pick < 0 && folder) pick = identities.findIndex((id) => id.accountId === folder!.accountId);
	from.selectedIndex = Math.max(pick, 0);
	($("w-to") as HTMLInputElement).value = m.To ?? "";
	($("w-cc") as HTMLInputElement).value = m.Cc ?? "";
	($("w-bcc") as HTMLInputElement).value = m.Bcc ?? "";
	($("w-subject") as HTMLInputElement).value = m.Subject ?? "";
	let body = m.Body ?? "";
	const id = identities[from.selectedIndex];
	if (!m.Body && !draft && id?.signature) body = "\n\n-- \n" + id.signature + "\n";
	($("w-body") as HTMLTextAreaElement).value = body;
	attached = [];
	drawAttached();
	draftID = draft;
	forwardOf = forward;
	base = m as Message;
	$("write-title").textContent = title;
	written = writtenNow();
	$<HTMLDialogElement>("dlg-write").showModal();
	(m.To ? $("w-body") : $("w-to")).focus();
}

function drawAttached(): void {
	const list = $("w-attached");
	list.replaceChildren(...attached.map((f, i) => {
		const off = el("button", { type: "button", textContent: "×", title: "Take it off" });
		off.setAttribute("aria-label", "Take off " + f.name);
		off.addEventListener("click", () => {
			attached.splice(i, 1);
			drawAttached();
		});
		return el("li", {}, el("span", { textContent: `${f.name} ${size(f.data.length)}` }), off);
	}));
	list.hidden = attached.length === 0;
}

function composed(): { accountId: string; identityId: string; message: Message } {
	const id = identities[$<HTMLSelectElement>("w-from").selectedIndex];
	const accountId = id?.accountId ?? folder?.accountId ?? accounts[0]?.id ?? "";
	const message = {
		ID: "", Folder: "", AccountID: accountId, From: id ? `${id.name} <${id.address}>` : "",
		To: ($("w-to") as HTMLInputElement).value.trim(), Cc: ($("w-cc") as HTMLInputElement).value.trim(),
		Bcc: ($("w-bcc") as HTMLInputElement).value.trim(), Subject: ($("w-subject") as HTMLInputElement).value.trim(),
		Date: new Date().toISOString(), Size: 0, Read: true, Starred: false, HasAttach: attached.length > 0, Tags: null,
		Body: ($("w-body") as HTMLTextAreaElement).value, Attachments: null, identityId: id?.id,
		inReplyTo: base?.inReplyTo, references: base?.references, signatureInBody: true,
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
	note("Sending…");
	const sent = await run("Send", (m) => m.Send({
		accountId, identityId, message, id: draftID || undefined, forwardOf: forwardOf || undefined,
		attachments: attached.map((f) => ({ name: f.name, mime: f.mime, size: f.data.length })),
	}, buffer));
	if (!sent) return;
	note(sent.queued ? "Not sent now, kept in the Outbox: " + sent.queued : "Sent");
	written = writtenNow();
	$<HTMLDialogElement>("dlg-write").close();
	await reloadAll();
}

async function keepDraft(): Promise<boolean> {
	const { accountId, message } = composed();
	const kept = await run("Draft", (m) => m.SaveDraft({ accountId, message, id: draftID || undefined }));
	if (!kept) return false;
	draftID = kept.id;
	written = writtenNow();
	note(attached.length ? "Kept in Drafts (attachments are kept only when it is sent)" : "Kept in Drafts");
	return true;
}

async function closeWrite(): Promise<void> {
	if (writtenNow() !== written) {
		const choice = await confirmChoice("Close Write", "Keep what is written as a draft?", ["Keep as a draft", "Discard", "Go on writing"]);
		if (choice === 2 || choice === -1) return;
		if (choice === 0 && !(await keepDraft())) return;
	}
	$<HTMLDialogElement>("dlg-write").close();
}

async function prepare(kind: "reply" | "replyAll" | "forward"): Promise<void> {
	const m = current();
	if (!m) return;
	const p = await run("Write", (c) => c.Prepare({ kind, id: m.ID }));
	if (!p) return;
	const title = kind === "forward" ? "Forward" : kind === "replyAll" ? "Reply to all" : "Reply";
	await openWrite(p.message, p.forwardOf ?? "", title);
}

async function suggest(input: HTMLInputElement): Promise<void> {
	const typed = input.value;
	const token = typed.slice(typed.lastIndexOf(",") + 1).trim();
	if (token.length < 2) return;
	const found = (await run("Address book", (m) => m.SuggestContacts({ query: token, limit: 8 }))) ?? [];
	const head = typed.lastIndexOf(",") >= 0 ? typed.slice(0, typed.lastIndexOf(",") + 1) + " " : "";
	$("w-contacts").replaceChildren(...found.map((c) => el("option", { value: head + (c.name ? `${c.name} <${c.address}>` : c.address) })));
}

// --- accounts ----------------------------------------------------------------------

function drawAccounts(): void {
	const list = $("accounts-list");
	list.replaceChildren(...accounts.map((a) => {
		const edit = el("button", { type: "button", textContent: "Edit…" });
		edit.addEventListener("click", () => void editAccount(a));
		const removeButton = el("button", { type: "button", textContent: "Remove…" });
		removeButton.addEventListener("click", async () => {
			const choice = await confirmChoice("Remove " + (a.name || a.address), "comms-mail forgets this account and the mail it keeps of it. The mail on the server stays.", ["Remove", "Keep it"]);
			if (choice !== 0) return;
			await run("Remove", (m) => m.DeleteAccount(a.id));
			await reloadAll();
			drawAccounts();
		});
		return el("li", {}, el("span", { className: "what" }, a.name || a.address, el("small", { textContent: `${a.address} · ${(a.protocol || "imap").toUpperCase()}` })), edit, removeButton);
	}));
	if (accounts.length === 0) list.append(el("li", {}, el("span", { className: "what", textContent: "No account yet." })));
}

let editing = "";
// what Find settings found: its TLS modes go with the hosts left as found
let found = { incoming: "", incomingTls: "", smtp: "", smtpTls: "" };

async function editAccount(a?: Account): Promise<void> {
	editing = a?.id ?? "";
	const cfg = a ? await run("Account", (m) => m.AccountConfig(a.id)) : undefined;
	if (a && !cfg) return;
	const pop = cfg?.protocol === "pop3";
	const incoming = pop ? cfg?.pop : cfg?.imap;
	($("a-name") as HTMLInputElement).value = cfg?.name ?? "";
	($("a-address") as HTMLInputElement).value = cfg?.address ?? "";
	($("a-protocol") as HTMLSelectElement).value = pop ? "pop3" : "imap";
	($("a-incoming") as HTMLInputElement).value = incoming?.host ?? "";
	($("a-smtp") as HTMLInputElement).value = cfg?.smtp.host ?? "";
	($("a-user") as HTMLInputElement).value = incoming?.user ?? "";
	const pass = $<HTMLInputElement>("a-password");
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
	const incoming = ($("a-incoming") as HTMLInputElement).value.trim();
	const smtp = ($("a-smtp") as HTMLInputElement).value.trim();
	return {
		id: editing || undefined,
		name: ($("a-name") as HTMLInputElement).value.trim(),
		address: ($("a-address") as HTMLInputElement).value.trim(),
		protocol: ($("a-protocol") as HTMLSelectElement).value,
		incoming: ($("a-incoming") as HTMLInputElement).value.trim(),
		smtp: ($("a-smtp") as HTMLInputElement).value.trim(),
		user: ($("a-user") as HTMLInputElement).value.trim() || undefined,
		password: ($("a-password") as HTMLInputElement).value || undefined,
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
	const address = ($("a-address") as HTMLInputElement).value.trim();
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
	($("a-protocol") as HTMLSelectElement).value = inc.protocol === "pop3" ? "pop3" : "imap";
	($("a-incoming") as HTMLInputElement).value = inc.host;
	($("a-smtp") as HTMLInputElement).value = out.host;
	if (inc.user) ($("a-user") as HTMLInputElement).value = inc.user;
	found = { incoming: inc.host, incomingTls: inc.tlsMode, smtp: out.host, smtpTls: out.tlsMode };
	const provider = d.provider === "google" ? "Google" : d.provider === "microsoft" ? "Microsoft" : "";
	$("a-note").textContent = `Found (${sourceLabels[d.source ?? ""] ?? d.source}): ${inc.protocol.toUpperCase()} ${inc.host} (${tlsLabel(inc.tlsMode)}), sending ${out.host} (${tlsLabel(out.tlsMode)}).` +
		(d.oauth && provider ? ` Sign in with ${provider} works for this address.` : "") +
		(notes ? " " + notes : "") + " Check them, edit them if needed, then Test or Save.";
}

async function guessHosts(): Promise<void> {
	const address = ($("a-address") as HTMLInputElement).value.trim();
	if (editing || !address.includes("@")) return;
	const g = await run("Hosts", (m) => m.GuessHosts(address));
	if (!g) return;
	const pop = ($("a-protocol") as HTMLSelectElement).value === "pop3";
	($("a-incoming") as HTMLInputElement).value = (pop ? g.pop : g.imap) ?? "";
	($("a-smtp") as HTMLInputElement).value = g.smtp ?? "";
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

function askSecrets(st: SecretsStatus, mode: "choose" | "unlock", then: () => Promise<void>): void {
	const stores = $("secret-stores");
	stores.replaceChildren();
	const choices: [string, string, string][] = [];
	if (mode === "choose") {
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
	const pass = $<HTMLInputElement>("secret-pass"), again = $<HTMLInputElement>("secret-again");
	pass.value = again.value = "";
	const chosen = () => (form.querySelector<HTMLInputElement>("input[name=store]:checked")?.value ?? "");
	const draw = () => {
		const needs = mode === "unlock" || chosen() === "encrypted";
		passRow.hidden = !needs;
		againRow.hidden = mode === "unlock" || !needs;
	};
	stores.onchange = draw;
	draw();
	$("secret-title").textContent = mode === "unlock" ? "Unlock your passwords" : "Where passwords are kept";
	$("secret-lead").textContent = mode === "unlock"
		? "Your passwords and sign-ins are in an encrypted file: its passphrase opens it for this run of comms-maild."
		: "Passwords and sign-ins are kept by comms-maild. Where, from now on:";
	form.onsubmit = async (e) => {
		e.preventDefault();
		if (mode === "choose" && chosen() === "encrypted" && pass.value !== again.value) {
			toast("The passphrases are not the same");
			return;
		}
		const ok = mode === "unlock"
			? await run("Unlock", (m) => m.UnlockSecrets({ passphrase: pass.value }))
			: await run("Passwords", (m) => m.UseSecrets({ store: chosen(), passphrase: pass.value || undefined }));
		pass.value = again.value = "";
		if (!ok) return;
		$<HTMLDialogElement>("dlg-secret").close();
		await then();
	};
	$<HTMLDialogElement>("dlg-secret").showModal();
	(mode === "unlock" ? pass : (stores.querySelector("input") as HTMLElement | null) ?? pass).focus();
}

let oauthSession = "";
let oauthTimer = 0;

function signIn(provider: "google" | "microsoft"): void {
	const name = provider === "google" ? "Google" : "Microsoft";
	$("signin-title").textContent = "Sign in with " + name;
	$("s-note").textContent = "comms-maild opens the sign-in; the page it gives opens in a new tab.";
	$("s-link").hidden = true;
	$("s-start").hidden = false;
	($("s-address") as HTMLInputElement).value = "";
	const form = $<HTMLFormElement>("signin-form");
	form.onsubmit = async (e) => {
		e.preventDefault();
		const address = ($("s-address") as HTMLInputElement).value.trim();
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
				note("Signed in: " + (poll.account?.address ?? address));
				await reloadAll();
				drawAccounts();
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

// --- keys ------------------------------------------------------------------------

const helpText = `The list
  j  k  ↓  ↑         the next and the previous message
  Enter  o  e         read it
  /  Ctrl+F           search this folder (Escape clears)
  \\                   search every folder
  $                   get messages
  m                   write a message
  r  R  f             reply, reply to all, forward
  d  Delete  #        delete
  a                   archive
  !                   junk
  s                   move to a folder
  u  Ctrl+Z           undo the last delete or move (for a few seconds;
                      the window and the terminal offer the same Undo)
  N                   read or unread
  F                   star
  A                   accounts
  Ctrl+U              the message's source
  ?                   this list

Folder…, beside the folders: Mark Folder Read, New Folder…, New Subfolder…,
Rename Folder…, Delete Folder…, Compact Folder. The message's Mute thread,
Add sender to VIP and Source are in its tool bar.

Write
  Ctrl+Enter          send
  Ctrl+P              keep it as a draft
  Escape              close (asking first, when something is written)

A message's HTML shows in a frame of its own: it runs nothing and loads
nothing from the network. Its remote images come only when you ask, fetched
by comms-maild, never by this browser.`;

// --- the window's menus (the owner signed the window off, 2026-11-17) ---------------
// What the window does from its folder menu and message menu, in its words,
// through the same comms-maild calls: Folder… beside the folders, and the
// reader's Mute thread, Add sender to VIP and Source.

function askName(title: string, label: string, value: string, ok: string, then: (name: string) => Promise<boolean>): void {
	$("name-title").textContent = title;
	$("name-label").textContent = label;
	$("name-ok").textContent = ok;
	const input = $<HTMLInputElement>("name-input");
	input.value = value;
	$<HTMLFormElement>("name-form").onsubmit = async (e) => {
		e.preventDefault();
		const name = input.value.trim();
		if (!name) return;
		if (await then(name)) $<HTMLDialogElement>("dlg-name").close();
	};
	$<HTMLDialogElement>("dlg-name").showModal();
	input.select();
}

function newFolder(parent?: Folder): void {
	const accountId = parent?.accountId ?? folder?.accountId ?? accounts[0]?.id;
	if (!accountId) {
		note("No account yet: Accounts › Add an account.");
		return;
	}
	askName(parent ? `New Folder in “${parent.name}”` : "New Folder", "Folder name", "", "Create", async (name) => {
		const made = await run("New Folder", (m) => m.CreateFolder({ accountId, name, parent: parent?.id }));
		if (!made) return false;
		note("Created " + name);
		await reloadAll();
		return true;
	});
}

function folderActions(): void {
	const f = folder;
	const list = $("folder-actions");
	const items: [string, () => void][] = [["New Folder…", () => newFolder()]];
	if (f && !f.virtual) {
		if (!f.noSelect) {
			items.push(["Mark Folder Read", async () => {
				note("Marking read…");
				if ((await run("Mark Folder Read", (m) => m.MarkFolderRead(f.id))) === undefined && !up) return;
				note("Folder marked read");
				await reloadAll();
			}]);
		}
		items.push(["New Subfolder…", () => newFolder(f)]);
		if (f.kind === Kind.Custom) {
			items.push(["Rename Folder…", () => askName("Rename Folder", `New name for “${f.name}”`, f.name, "Rename", async (name) => {
				if (name !== f.name && !(await run("Rename Folder", (m) => m.RenameFolder({ folderId: f.id, name })))) return false;
				note(`Renamed ${f.name} to ${name}`);
				await reloadAll();
				return true;
			})]);
			items.push(["Delete Folder…", async () => {
				const choice = await confirmChoice("Delete folder?", `Delete “${f.name}” and its messages from the server? This cannot be undone.`, ["Delete", "Keep it"]);
				if (choice !== 0) return;
				await run("Delete Folder", (m) => m.DeleteFolder(f.id));
				note("Deleted " + f.name);
				folder = undefined;
				await reloadAll();
			}]);
		}
		if (!f.noSelect) {
			items.push(["Compact Folder", async () => {
				note(`Compacting ${f.name}…`);
				await run("Compact Folder", (m) => m.CompactFolder(f.id));
				note("Compacted " + f.name);
				await reloadAll();
			}]);
		}
	}
	$("folder-title").textContent = f ? "Folder: " + f.name : "Folder";
	list.replaceChildren(...items.map(([label, act]) => {
		const li = el("li", { tabIndex: 0, textContent: label });
		const go = () => {
			$<HTMLDialogElement>("dlg-folder").close();
			act();
		};
		li.addEventListener("click", go);
		li.addEventListener("keydown", (e) => {
			if (e.key === "Enter" || e.key === " ") {
				e.preventDefault();
				go();
			}
		});
		return li;
	}));
	$<HTMLDialogElement>("dlg-folder").showModal();
	(list.querySelector("li") as HTMLElement | null)?.focus();
}

async function muteThread(): Promise<void> {
	const m = current();
	if (!m) return note("No message");
	if (!m.threadId) return note("No thread");
	if ((await run("Mute Thread", (api) => api.MuteThread({ threadId: m.threadId as string, muted: true }))) === undefined && !up) return;
	note("Muted thread");
	await reloadList();
}

async function addVIP(): Promise<void> {
	const m = current();
	if (!m) return note("No message");
	const v = await run("Add sender to VIP", (api) => api.PutVIP({ address: firstAddress(m.From), name: displayName(m.From) }));
	if (v) note("VIP: " + v.address);
}

async function showSource(): Promise<void> {
	const m = current();
	if (!m) return;
	const raw = await run("Source", (api) => api.Source(m.ID));
	if (!raw) return;
	$("source-text").textContent = new TextDecoder().decode(raw);
	$<HTMLDialogElement>("dlg-source").showModal();
	$("source-text").focus();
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

function typing(target: EventTarget | null): boolean {
	const element = target as HTMLElement | null;
	return !!element && (element.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(element.tagName));
}

document.addEventListener("keydown", (e) => {
	if (ended) return;
	const writing = $<HTMLDialogElement>("dlg-write").open;
	if (writing) {
		if ((e.ctrlKey || e.metaKey) && e.key === "Enter") {
			e.preventDefault();
			void send();
		} else if (e.ctrlKey && e.key.toLowerCase() === "p") {
			e.preventDefault();
			void keepDraft();
		} else if (e.key === "Escape") {
			e.preventDefault();
			void closeWrite();
		}
		return;
	}
	// the window's keys a browser leaves to a page: Ctrl+F searches, Ctrl+U
	// the source, Ctrl+Z undoes
	if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && !document.querySelector("dialog[open]")) {
		const key = e.key.toLowerCase();
		if (key === "f") {
			e.preventDefault();
			($("search-all") as HTMLInputElement).checked = false;
			$("search").focus();
			return;
		}
		if (key === "u" && current()) {
			e.preventDefault();
			void showSource();
			return;
		}
		if (key === "z" && !typing(e.target) && pending.length) {
			e.preventDefault();
			void undo();
			return;
		}
	}
	if (document.querySelector("dialog[open]") || typing(e.target) || e.ctrlKey || e.metaKey || e.altKey) {
		if (e.key === "Escape" && e.target === $("search")) {
			($("search") as HTMLInputElement).value = "";
			query = "";
			void reloadList();
			$("list").focus();
		}
		return;
	}
	const keys: Record<string, () => void> = {
		j: () => select(selected + 1, !!shown),
		ArrowDown: () => select(selected + 1, !!shown),
		k: () => select(selected - 1, !!shown),
		ArrowUp: () => select(selected - 1, !!shown),
		Enter: () => select(selected, true),
		o: () => select(selected, true),
		e: () => select(selected, true),
		"/": () => {
			($("search-all") as HTMLInputElement).checked = false;
			$("search").focus();
		},
		"\\": () => {
			($("search-all") as HTMLInputElement).checked = true;
			$("search").focus();
		},
		$: () => void fetchMail(),
		m: () => void openWrite({}, "", "Write"),
		r: () => void prepare("reply"),
		R: () => void prepare("replyAll"),
		f: () => void prepare("forward"),
		d: () => void remove("", "Delete", "Deleted"),
		Delete: () => void remove("", "Delete", "Deleted"),
		"#": () => void remove("", "Delete", "Deleted"),
		a: () => void moveToKind(Kind.Archive, "Archive", "Archived"),
		"!": () => void moveToKind(Kind.Junk, "Junk", "Moved to Junk"),
		s: chooseMove,
		u: () => void undo(),
		N: () => void toggle("read"),
		F: () => void toggle("starred"),
		A: () => $("act-accounts").click(),
		"?": () => $("act-help").click(),
		Escape: () => {
			if (query) {
				($("search") as HTMLInputElement).value = "";
				query = "";
				void reloadList();
			} else if (shown) {
				shown = undefined;
				drawReader();
				$("list").focus();
			}
		},
	};
	const action = keys[e.key];
	if (action) {
		e.preventDefault();
		action();
	}
});

// --- wiring ------------------------------------------------------------------------

for (const closer of document.querySelectorAll<HTMLElement>("dialog [data-close]")) {
	closer.addEventListener("click", () => closer.closest("dialog")?.close());
}
$("act-write").addEventListener("click", () => void openWrite({}, "", "Write"));
$("act-fetch").addEventListener("click", () => void fetchMail());
$("act-accounts").addEventListener("click", () => {
	drawAccounts();
	$<HTMLDialogElement>("dlg-accounts").showModal();
});
$("act-help").addEventListener("click", () => {
	$("help-text").textContent = helpText;
	$<HTMLDialogElement>("dlg-help").showModal();
});
$("search-form").addEventListener("submit", (e) => {
	e.preventDefault();
	query = ($("search") as HTMLInputElement).value.trim();
	everywhere = ($("search-all") as HTMLInputElement).checked;
	selected = -1;
	void reloadList().then(() => $("list").focus());
});
$("undo-button").addEventListener("click", () => void undo());
$("act-folder").addEventListener("click", folderActions);
$("r-mute").addEventListener("click", () => void muteThread());
$("r-vip").addEventListener("click", () => void addVIP());
$("r-source").addEventListener("click", () => void showSource());
$("acc-store").addEventListener("click", async () => {
	const st = await run("Passwords", (m) => m.SecretsStatus());
	if (!st) return;
	if (!st.supported) return note("This comms-maild keeps no passwords (the demo)");
	askSecrets(st, "choose", async () => note("Passwords: " + passwordKeptNote(st).replace("Its password is", "kept")));
});
$("r-reply").addEventListener("click", () => void prepare("reply"));
$("r-replyall").addEventListener("click", () => void prepare("replyAll"));
$("r-forward").addEventListener("click", () => void prepare("forward"));
$("r-archive").addEventListener("click", () => void moveToKind(Kind.Archive, "Archive", "Archived"));
$("r-junk").addEventListener("click", () => void moveToKind(Kind.Junk, "Junk", "Moved to Junk"));
$("r-move").addEventListener("click", chooseMove);
$("r-delete").addEventListener("click", () => void remove("", "Delete", "Deleted"));
$("r-star").addEventListener("click", () => void toggle("starred"));
$("r-unread").addEventListener("click", () => void toggle("read"));
$("r-show-html").addEventListener("click", () => {
	showHTML = true;
	drawReader();
});
$("r-show-text").addEventListener("click", () => {
	showHTML = false;
	drawReader();
});
$("r-load-remote").addEventListener("click", () => {
	remote = true;
	drawReader();
});
$("w-files").addEventListener("change", async () => {
	const input = $<HTMLInputElement>("w-files");
	for (const file of input.files ?? []) {
		const data = new Uint8Array(await file.arrayBuffer());
		if (!attached.some((f) => f.name === file.name && f.data.length === data.length)) attached.push({ name: file.name, mime: file.type, data });
	}
	input.value = "";
	drawAttached();
});
$("write-form").addEventListener("submit", (e) => {
	e.preventDefault();
	void send();
});
$("w-draft").addEventListener("click", () => void keepDraft());
$("w-close").addEventListener("click", () => void closeWrite());
$<HTMLDialogElement>("dlg-write").addEventListener("cancel", (e) => {
	e.preventDefault();
	void closeWrite();
});
for (const id of ["w-to", "w-cc", "w-bcc"]) $(id).addEventListener("input", (e) => void suggest(e.target as HTMLInputElement));
$("acc-add").addEventListener("click", () => void editAccount());
$("acc-google").addEventListener("click", () => signIn("google"));
$("acc-microsoft").addEventListener("click", () => signIn("microsoft"));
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
		($("a-password") as HTMLInputElement).value = "";
		if (!acct) return;
		$<HTMLDialogElement>("dlg-account").close();
		let kept = "";
		if (!editing && edit.password) {
			// where the password went, as the window's Account saved says
			const st = await run("Passwords", (m) => m.SecretsStatus());
			if (st) kept = passwordKeptNote(st) + " ";
		}
		note(`Saved ${acct.name || acct.address}: ${kept}Get messages fetches its mail`);
		await reloadAll();
		drawAccounts();
	});
});
$("s-cancel").addEventListener("click", cancelSignIn);
$<HTMLDialogElement>("dlg-signin").addEventListener("cancel", cancelSignIn);
$("list").addEventListener("focus", () => {
	if (selected < 0 && rows.length) select(0, false);
});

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
	clearTimeout(toastTimer);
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
		pageSignIn = ((await answer.json()) as { on: boolean }).on === true;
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
			else if (data.reason === "committed") note(data.title ?? "");
			break;
		case "mail.progress":
			if (data.title) note(data.title);
			return;
		case "mail.notify":
			note([data.title, data.body].filter(Boolean).join(": ") || "New mail");
			break;
	}
	// a burst of changes refreshes once
	clearTimeout(refreshing);
	refreshing = window.setTimeout(() => {
		void reloadFolders().then(reloadList);
	}, 200);
}

function start(): void {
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
