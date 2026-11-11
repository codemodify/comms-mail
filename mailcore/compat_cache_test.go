package mailcore

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// testdata/compat's mail-v2.db was written by comms-mail at 8261dd3
// (2026-11-11), the last code on database/sql with modernc.org/sqlite
// opened directly, as LocalStore saved it (schema 2, user_version alone);
// mail-v1.db holds the same rows in schema 1's tables (before 6d23963).
// What that code made, this code opens, baselined, then as recorded.

func TestCachesMadeBeforeOpen(t *testing.T) {
	for _, name := range []string{"mail-v2.db", "mail-v1.db"} {
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("testdata", "compat", name))
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, dbFileName), raw, 0o600); err != nil {
				t.Fatal(err)
			}
			for round := 0; round < 2; round++ { // baselined, then as recorded
				st := newTestLocalStore(t, dir)
				if err := st.Health(); err != nil && strings.Contains(err.Error(), "cache") {
					t.Fatalf("round %d: %v", round, err)
				}
				if _, err := os.Stat(filepath.Join(dir, dbFileName+".corrupt")); err == nil {
					t.Fatal("the old cache was set aside")
				}
				got := st.ListMessages("a/inbox")
				if len(got) != 3 || got[0].ID != "a/inbox:1" || got[2].ID != "a/inbox:3" || got[1].Subject != "m2" {
					t.Fatalf("round %d: %+v", round, got)
				}
				if !got[1].Read || !got[1].Starred || got[0].Read {
					t.Fatal("flags lost")
				}
				st.mu.Lock()
				body := st.Messages[2].Body
				meta := st.loadFolderMeta("a/inbox")
				hits, err := st.sqlc.textHits("invoice")
				var version int64
				var recorded int
				_ = st.sqlc.db.QueryRowContext(context.Background(), "PRAGMA user_version").Scan(&version)
				_ = st.sqlc.db.QueryRowContext(context.Background(), "SELECT count(*) FROM schema_migrations WHERE applied IS NOT NULL").Scan(&recorded)
				st.mu.Unlock()
				if body != "hello body about the invoice" {
					t.Fatalf("body %q", body)
				}
				if meta != (folderMeta{UIDValidity: 9, UIDNext: 4, HighestMod: 77, Remote: "INBOX"}) {
					t.Fatalf("folder meta %+v", meta)
				}
				if err != nil || len(hits) != 1 || !hits["a/inbox:3"] {
					t.Fatalf("search %v %v", hits, err)
				}
				if version != dbVersion || recorded != dbVersion {
					t.Fatalf("user_version %d, %d migrations recorded", version, recorded)
				}
			}
		})
	}
}

// A cache whose user_version is past this comms-maild's, made before
// data-sql's record, is refused (and set aside), as before.
func TestNewerCacheIsRefused(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "compat", "mail-v2.db"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, dbFileName)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := openSQLCache(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.db.ExecContext(context.Background(), "DROP TABLE schema_migrations"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.db.ExecContext(context.Background(), "PRAGMA user_version = 3"); err != nil {
		t.Fatal(err)
	}
	_ = c.db.Close()
	if _, err := openSQLCache(dir); err == nil {
		t.Fatal("a cache of schema 3 opened")
	}
}
