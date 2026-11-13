package mailcore

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"goframework.io/app-plugin/client/ensure"
)

func TestLogFileWritesAndRotates(t *testing.T) {
	dir := t.TempDir()
	p, err := OpenLog(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer CloseLog()
	old := maxLogBytes
	maxLogBytes = 300
	defer func() { maxLogBytes = old }()
	Logf("sync %s: %v", "home/inbox", "timeout\nforged line")
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), "sync home/inbox: timeout ⏎ forged line\n") || strings.Count(string(b), "\n") != 1 {
		t.Fatalf("log line %q", b)
	}
	for i := 0; i < 20; i++ {
		Logf("line %02d with some padding to fill the log up", i)
	}
	if _, err := os.Stat(p + ".1"); err != nil {
		t.Fatal("the log did not rotate")
	}
	b, _ = os.ReadFile(p)
	if len(b) > 300 || !strings.Contains(string(b), "line 19") {
		t.Fatalf("after rotation %d bytes: %q", len(b), b)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Fatalf("log mode %v", fi.Mode().Perm())
	}
	CloseLog()
	Logf("after close") // no-op, no panic
}

// A running daemon is used as it is; with none and nothing to start, the
// error says so, in the words the window shows.
func TestEnsureDaemon(t *testing.T) {
	sock, stop, err := StartDemo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	start := time.Now()
	cli, err := EnsureDaemon(sock, func() { t.Error("told of a start") })
	if err != nil {
		t.Fatal(err)
	}
	cli.Close()
	if time.Since(start) > 2*time.Second {
		t.Fatal("slow to use a running daemon")
	}

	t.Setenv("PATH", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	none := filepath.Join(t.TempDir(), "none.sock")
	if _, err := EnsureDaemon(none, nil); err == nil || err.Error() != "comms-maild not found next to this program or on PATH" {
		t.Fatalf("no daemon: %v", err)
	}
}

// What EnsureDaemon asks of goframework's ensure (R115): comms-maild on
// the socket given, its output beside its own log, the user's service only
// for the default socket; told when it starts it. ensure itself is
// replaced: nothing is started, no service manager reached.
func TestEnsureDaemonAsks(t *testing.T) {
	defer func() { ensureDaemon = ensure.Daemon }()
	var asked []ensure.Options
	ensureDaemon = func(_ context.Context, options ensure.Options) (ensure.Result, error) {
		asked = append(asked, options)
		if options.Starting != nil {
			options.Starting(ensure.Program)
		}
		return ensure.Result{}, &ensure.Error{Err: ensure.ErrEnded, Text: "comms-maild ended before it was ready (exit status 3)"}
	}
	custom := filepath.Join(t.TempDir(), "x.sock")
	told := 0
	if _, err := EnsureDaemon(custom, func() { told++ }); err == nil || err.Error() != "comms-maild ended before it was ready (exit status 3)" || told != 1 {
		t.Fatalf("%v %d", err, told)
	}
	o := asked[0]
	if o.Name != "comms-maild" || o.Address != custom || o.Service != nil || o.Lock != custom+".start.lock" ||
		len(o.Env) != 1 || o.Env[0] != EnvSock+"="+custom || o.Output != filepath.Join(DataDir(), "logs", "comms-maild.out") {
		t.Fatalf("%+v", o)
	}
	t.Setenv(EnvSock, filepath.Join(t.TempDir(), "d.sock"))
	EnsureDaemon(DefaultSocket(), nil)
	if asked[1].Service == nil || asked[1].Starting != nil {
		t.Fatalf("default socket: %+v", asked[1])
	}
}
