package main

// The demo runs the daemon in its own process: it links the SQLite driver
// the daemon's imports read other programs' databases with (see
// internal/sqlite).
import _ "github.com/codemodify/comms-mail/internal/sqlite"
