package mailcore

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"goframework.io/app-plugin/client/ensure"
	"goframework.io/app-plugin/client/ensure/userservice"
)

// Starting comms-maild. The window needs the daemon; rather than tell the
// user to start it by hand, it starts it, through goframework's
// app-plugin/client/ensure (R115): the user's service first when the socket
// is the default (the user service `comms-maild install` put in place
// through goframework's system-service-all/manage), else the comms-maild
// beside the window's own program or on PATH, detached, its output appended to
// comms-maild.out beside its own log, waited for until its socket answers,
// one start for windows starting together. `comms-maild install` also
// starts it at every login, so mail syncs and notifies with no window open
// (cmd/comms-maild/install.go).

// ErrDaemonRunning is the error of a second comms-maild on the same socket.
var ErrDaemonRunning = errors.New("a comms-maild is already running")

// DaemonName is comms-maild's program.
const DaemonName = "comms-maild"

// ensureDaemon is ensure.Daemon; tests stand in for it.
var ensureDaemon = ensure.Daemon

// EnsureDaemon connects to the daemon on sock, starting it first when
// nothing answers there; starting, when given, is told that it is being
// started (not when it answered at once). Its error is a sentence for the
// window: "comms-maild not found next to this program or on PATH", or
// comms-maild's exit and last words with its log.
func EnsureDaemon(sock string, starting func()) (*Client, error) {
	return EnsureDaemonFor(context.Background(), sock, "", starting)
}

// EnsureDaemonFor is EnsureDaemon for the front end named name ("gui",
// "tui", "wui"), within ctx.
func EnsureDaemonFor(ctx context.Context, sock, name string, starting func()) (*Client, error) {
	dial := func(wait time.Duration) (*Client, error) {
		ctx, cancel := context.WithTimeout(ctx, wait)
		defer cancel()
		return Connect(ctx, ClientOptions{Address: sock, Name: name})
	}
	if cli, err := dial(300 * time.Millisecond); err == nil {
		return cli, nil
	}
	options := ensure.Options{
		Name:    DaemonName,
		Address: sock,
		Env:     []string{EnvSock + "=" + sock},
		Output:  filepath.Join(DataDir(), "comms-maild.out"), // comms-maild.log, beside it, is the daemon's own
		Lock:    sock + ".start.lock",
		Timeout: 15 * time.Second,
	}
	if sock == DefaultSocket() {
		options.Service = userservice.Starter(DaemonName) // the user service `comms-maild install` makes
	}
	if starting != nil {
		options.Starting = func(ensure.How) { starting() }
	}
	if _, err := ensureDaemon(ctx, options); err != nil {
		return nil, err
	}
	return dial(10 * time.Second)
}
