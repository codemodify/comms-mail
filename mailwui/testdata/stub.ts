// The page's generated stub (web/src/mailapi.ts) against a real comms-maild
// serving the demo store, through goframework's TypeScript client, in Node:
// run by TestThePagesStubAgainstCommsMaild with MAIL_URL, MAIL_TOKEN and
// MAIL_CLIENT (app-client-typescript's index.ts) set. Prints "ok" and exits
// 0 when every call the page makes answered as the Go client's does:
// streamed lists, buffers both ways, the undo held by the daemon, its
// events.

const { connect, RemoteError } = await import(process.env.MAIL_CLIENT!);
const { newMail, mailEvents } = await import(new URL("../web/src/mailapi.ts", import.meta.url).href);

function check(ok: unknown, what: string): void {
	if (!ok) {
		console.error("FAIL:", what);
		process.exit(1);
	}
}

async function all<T>(items: Promise<AsyncIterable<T>>): Promise<T[]> {
	const out: T[] = [];
	for await (const item of await items) out.push(item);
	return out;
}

const heard: string[] = [];
const connection = await connect({
	url: process.env.MAIL_URL!,
	name: "page-test",
	token: process.env.MAIL_TOKEN!,
	events: mailEvents({ "mail.pending": (ev: { reason?: string }) => { heard.push(ev.reason ?? ""); } }),
	report: (problem: string) => console.error("report:", problem),
});
const mail = newMail(connection);

const status = await mail.Status();
check(status.backend === "memory", "Status " + JSON.stringify(status));
const accounts = (await mail.Accounts()) ?? [];
check(accounts.length >= 1, "Accounts " + JSON.stringify(accounts));
const folders = (await mail.Folders(accounts[0].id)) ?? [];
const inbox = folders.find((f: { kind: number }) => f.kind === 1);
const archive = folders.find((f: { kind: number }) => f.kind === 6);
check(inbox && archive, "Folders " + JSON.stringify(folders));
const rows = await all(mail.Messages({ folderId: inbox.id }));
check(rows.length > 10 && rows.every((m: { Body: string }) => !m.Body), "Messages: " + rows.length + " rows, bodies left out");
const found = await all(mail.Messages({ folderId: inbox.id, filter: { query: "Welcome" } }));
check(found.length >= 1 && found.length < rows.length, "Messages filtered: " + found.length);
const everywhere = await all(mail.Search({ filter: { query: "lunch" } }));
check(everywhere.length >= 1, "Search " + everywhere.length);
const welcome = await mail.Message(found[0].ID);
check(welcome.Body.includes("goframework.io"), "Message");
const source = await mail.Source(welcome.ID);
check(source instanceof Uint8Array, "Source as a buffer");

const reply = await mail.Prepare({ kind: "reply", id: welcome.ID });
check(reply.message.Subject.startsWith("Re: ") && reply.message.Body.includes("> "), "Prepare " + JSON.stringify(reply.message.Subject));

const held = await mail.Remove({ ids: [rows[1].ID], dest: archive.id, what: "Archive", done: "Archived", holdMs: 60000 });
check(held.id && held.done === "Archived", "Remove " + JSON.stringify(held));
const waiting = (await mail.Pending()) ?? [];
check(waiting.length === 1 && waiting[0].id === held.id, "Pending " + JSON.stringify(waiting));
const listed = await all(mail.Messages({ folderId: inbox.id }));
check(!listed.some((m: { ID: string }) => m.ID === rows[1].ID), "a held message left out of the list");
await mail.Undo(held.id);
check(((await mail.Pending()) ?? []).length === 0, "Undo");
try {
	await mail.Undo(held.id);
	check(false, "undone twice");
} catch (error) {
	check(error instanceof RemoteError, "Undo's refusal " + error);
}

const attachment = new TextEncoder().encode("1. lunch\n2. the splitter\n");
const sent = await mail.Send({
	accountId: accounts[0].id,
	message: { To: "bob@example.org", Subject: "From the page", Body: "Agenda attached.\n", Date: new Date().toISOString() },
	attachments: [{ name: "agenda.txt", mime: "text/plain", size: attachment.length }],
}, attachment);
check(sent.id, "Send " + JSON.stringify(sent));
const kept = await mail.Message(sent.id);
check((kept.Attachments ?? []).includes("agenda.txt"), "the sent message's attachment " + JSON.stringify(kept.Attachments));
try {
	await mail.Send({ accountId: accounts[0].id, message: { To: "bob@example.org" }, attachments: [{ name: "a", size: 10 }] }, new Uint8Array(3));
	check(false, "a buffer that does not add up was sent");
} catch (error) {
	check(error instanceof RemoteError, "Send's refusal " + error);
}
const draft = await mail.SaveDraft({ accountId: accounts[0].id, message: { To: "bob@example.org", Subject: "Later", Body: "…" } });
check(draft.id, "SaveDraft " + JSON.stringify(draft));

for (let i = 0; i < 100 && !(heard.includes("held") && heard.includes("undone")); i++) await new Promise((done) => setTimeout(done, 20));
check(heard.includes("held") && heard.includes("undone"), "the mail.pending events, heard " + JSON.stringify(heard));
connection.close();
console.log("ok");
