-- mail.db at schema 1 (2026-10): the small collections as JSON, the
-- messages, each folder's sync state.
CREATE TABLE IF NOT EXISTS kv (
	key   TEXT PRIMARY KEY,
	value BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS messages (
	id     TEXT PRIMARY KEY,
	folder TEXT NOT NULL,
	data   BLOB NOT NULL,
	body   TEXT NOT NULL DEFAULT '',
	html   TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS messages_folder ON messages(folder);
CREATE TABLE IF NOT EXISTS folder_meta (
	folder TEXT PRIMARY KEY,
	data   BLOB NOT NULL
);
