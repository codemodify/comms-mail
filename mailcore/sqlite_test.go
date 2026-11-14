package mailcore

// The tests run LocalStore, whose cache is SQLite: they link the driver
// the daemon links (see internal/sqlite).
import _ "github.com/codemodify/comms-mail/internal/sqlite"
