package main

// The daemon owns the store: it links the SQLite driver mailcore opens
// mail.db through (see internal/sqlite).
import _ "github.com/codemodify/comms-mail/internal/sqlite"
