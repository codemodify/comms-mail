// Package sqlite links the SQLite driver (modernc.org/sqlite, pure Go, so
// comms-maild stays cgo-free) that mailcore opens through goframework's
// data-sql: the store's cache, mail.db (sqlstore.go), and the other
// programs' databases an import reads (Thunderbird's address books, Apple
// Mail's envelope index, KMail's Akonadi on SQLite).
//
// Only the programs that own the store import it: comms-maild and
// comms-mail-demo. mailcore itself names no driver, so the front ends
// (comms-mail, comms-mail-tui, comms-mail-wui), which reach the store only
// through the daemon's API, link no SQLite (the owner's decision D3,
// 2026-11-13). TestFrontEndsLinkNoSQLite in mailcore keeps it so.
package sqlite

import _ "modernc.org/sqlite" // registers the "sqlite" driver with database/sql
