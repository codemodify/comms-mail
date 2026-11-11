-- Schema 2: the search index. Each message's display text in trigrams,
-- contentless (the messages table has the text); "indexed" records which
-- text the index holds for a message (0: none).
ALTER TABLE messages ADD COLUMN indexed INTEGER NOT NULL DEFAULT 0;
CREATE VIRTUAL TABLE IF NOT EXISTS message_text USING fts5(
	text, content='', contentless_delete=1, tokenize='trigram'
);
