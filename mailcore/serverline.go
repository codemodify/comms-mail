package mailcore

import (
	"bufio"
	"errors"
)

// maxServerLine bounds one line an IMAP or POP3 server sends, its literals
// apart (they carry their own bound): a server that never ends a line
// cannot make comms-maild hold all it sends. 16 MiB is far beyond any line
// a server has reason to send (a SEARCH answer naming a million messages
// is under 8 MiB).
const maxServerLine = 16 << 20

// errServerLine is a line longer than maxServerLine.
var errServerLine = errors.New("the server sent a line over 16 MiB long")

// readServerLine reads one line, its end included, of at most max bytes.
func readServerLine(r *bufio.Reader, max int) (string, error) {
	var line []byte
	for {
		piece, err := r.ReadSlice('\n')
		if len(line)+len(piece) > max {
			return "", errServerLine
		}
		line = append(line, piece...)
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return string(line), err
	}
}
