package mailcore

import (
	"bufio"
	"errors"
	"io"
	"strings"
	"testing"
)

// TestAServerLineIsBounded: lines read whole, their ends kept, a last one
// without its end given with EOF; a line over the bound refused once the
// bound is passed, not read to its end (a server that never ends a line
// would have it read for ever).
func TestAServerLineIsBounded(t *testing.T) {
	r := bufio.NewReaderSize(strings.NewReader("* OK hello\r\n"+strings.Repeat("x", 9000)+"\r\ntail"), 16)
	if line, err := readServerLine(r, 100); line != "* OK hello\r\n" || err != nil {
		t.Fatalf("%q %v", line, err)
	}
	if _, err := readServerLine(r, 100); !errors.Is(err, errServerLine) {
		t.Fatalf("a 9000-byte line under a 100-byte bound: %v", err)
	}
	r = bufio.NewReader(strings.NewReader(strings.Repeat("y", 64) + "\n" + "tail"))
	if line, err := readServerLine(r, 65); len(line) != 65 || err != nil {
		t.Fatalf("a line at the bound: %d %v", len(line), err)
	}
	if line, err := readServerLine(r, 65); line != "tail" || err != io.EOF {
		t.Fatalf("the last line: %q %v", line, err)
	}
	endless := bufio.NewReader(io.LimitReader(repeat('z'), 1<<30))
	if _, err := readServerLine(endless, 1<<20); !errors.Is(err, errServerLine) {
		t.Fatalf("an endless line: %v", err)
	}
}

type repeat byte

func (thisRef repeat) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = byte(thisRef)
	}
	return len(p), nil
}
