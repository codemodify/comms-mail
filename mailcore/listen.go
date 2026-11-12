package mailcore

import (
	"context"
	"crypto/subtle"
	"errors"
	"path/filepath"

	"goframework.io/app-spec/kit/clienthost"
	"goframework.io/app-spec/protocol"
	"goframework.io/app-spec/protocol/transport"
	logspec "goframework.io/logging-spec"
)

// comms-maild's front door: one Server, many front ends, over goframework's
// application protocol (app-spec's kit/clienthost), which offers them Mail
// and publishes the daemon's events to all of them.
//
// Who comes in: through the socket, the user's own programs (the socket is
// 0600 in a folder only the user may enter, and each connection's peer is
// checked to be the user: socklock.go, peer.go); over the WebSocket, which
// every user of the machine reaches, those presenting the token in the
// token file beside the socket (only the user may read it: comms-mail-wui
// presents it); a browser only from ListenOptions.Origins.

// ListenOptions are where else the front ends come in.
type ListenOptions struct {
	// WebSocket is the WebSocket comms-mail-wui passes its pages'
	// connections on to: "ws://127.0.0.1:47784/clients"; none when "".
	WebSocket string
	// Origins are the web UI's pages' origins, which may open the
	// WebSocket (networking-http-server's OriginsOf of where the web UI is
	// reached).
	Origins []string
	// Log takes what goes wrong with the front ends; nil discards it.
	Log logspec.Logger
}

// Listener is the front ends' socket (and WebSocket), bound and locked;
// Serve runs the daemon's background work until it ends.
type Listener struct {
	server  *Server
	clients *clienthost.Clients
	lock    *socketLock
	socket  string
}

// RuntimeFile is the path of a file of the daemon's beside socket
// (DefaultSocket's when ""): its token, the web UI's key.
func RuntimeFile(socket, name string) string {
	if socket == "" {
		socket = DefaultSocket()
	}
	return filepath.Join(filepath.Dir(socket), name)
}

// ListenAndServe binds socket and serves store until ctx is cancelled:
// Listen, then Serve.
func ListenAndServe(ctx context.Context, socket string, store Store) error {
	l, err := Listen(ctx, socket, store, ListenOptions{})
	if err != nil {
		return err
	}
	return l.Serve(ctx)
}

// Listen binds the Unix socket, and the WebSocket when options give one:
// a second daemon on the same socket is refused (ErrDaemonRunning). A
// daemon binds them before it says it is ready, so a front end started
// after it finds them there.
func Listen(ctx context.Context, socket string, store Store, options ListenOptions) (*Listener, error) {
	if socket == "" {
		socket = DefaultSocket()
	}
	folder, err := prepareSocketDir(ctx, socket)
	if err != nil {
		return nil, err
	}
	defer folder.Close() // the lock outlives it: it holds its own file
	lock, err := lockSocket(ctx, folder, socket)
	if err != nil {
		return nil, err
	}
	listen := []string{"unix://" + filepath.ToSlash(socket)}
	var token string
	if options.WebSocket != "" {
		listen = append(listen, options.WebSocket)
		if token, err = transport.TokenFile(RuntimeFile(socket, TokenName)); err != nil {
			lock.release()
			return nil, err
		}
	}
	server := NewServer(store, socket)
	clients := clienthost.NewClients(clienthost.ClientsConfig{
		Listen:  listen,
		Origins: options.Origins,
		// comms-mail-wui, on this machine, says where each browser is
		Proxies: clienthost.Proxies{Trusted: []string{clienthost.Loopback}},
		Admit:   admit(token),
	}, protocol.Implement[Mail](server, APIVersion))
	server.mu.Lock()
	server.clients = clients
	server.mu.Unlock()
	if err := clients.Start(ctx, protocol.Info{Name: DaemonName, Version: Version}, options.Log); err != nil {
		lock.release()
		return nil, err
	}
	return &Listener{server: server, clients: clients, lock: lock, socket: socket}, nil
}

// admit lets in, through the socket, the programs the system says run as
// this user (or root); anywhere else, those presenting token.
func admit(token string) func(clienthost.Credentials) (string, error) {
	return func(credentials clienthost.Credentials) (string, error) {
		if credentials.Network == "unix" {
			if credentials.Peer.UID == "" {
				return "", errors.New("who is at the other end of the socket is not known")
			}
			if !peerIsUser(credentials.Peer) {
				return "", errors.New("another user")
			}
			return "owner", nil
		}
		if token == "" || credentials.Token == "" {
			return "", errors.New("no token")
		}
		if subtle.ConstantTimeCompare([]byte(token), []byte(credentials.Token)) != 1 {
			return "", errors.New("a wrong token")
		}
		return "owner", nil
	}
}

// Server is the Server the listener offers.
func (l *Listener) Server() *Server { return l.server }

// Addresses are where the front ends come in: the socket, then the
// WebSocket (with its port, when one was chosen for it).
func (l *Listener) Addresses() []string {
	var out []string
	for _, address := range l.clients.Addresses() {
		out = append(out, address.String())
	}
	return out
}

// Close lets go of a socket that was never served.
func (l *Listener) Close() {
	l.clients.Stop(context.Background())
	l.lock.release()
}

// Serve runs the store's background work (IDLE, the periodic look), which
// tells the front ends what changed, until ctx is cancelled; the sockets
// are let go when it returns.
func (l *Listener) Serve(ctx context.Context) error {
	defer l.lock.release()
	srv := l.server
	if ls, ok := srv.Store.(*LocalStore); ok {
		ls.SetOnChange(func(ev StoreEvent) {
			if ev.Reason == "progress" {
				srv.broadcast(EventProgress, EventData{Title: ev.Title, Count: ev.Count})
				return
			}
			srv.broadcast(EventChanged, EventData{
				FolderID: ev.FolderID, AccountID: ev.AccountID,
				Count: ev.Count, Reason: ev.Reason,
			})
			if ev.Count > 0 {
				srv.broadcast(EventFetched, EventData{AccountID: ev.AccountID, Count: ev.Count})
				srv.maybeNotify(ev.AccountID, ev.Count)
			}
		})
		ls.StartPush(ctx)
		defer ls.StopPush()
		defer ls.SetOnChange(nil)
	}
	<-ctx.Done()
	// What waits out its undo window goes through before the daemon goes:
	// the person let it be.
	srv.commitWaiting("")
	// The front ends connected are dropped too: left attached to a daemon
	// that is stopping, each would wait out its call's timeout instead of
	// noticing at once and dialling again.
	l.clients.Stop(context.Background())
	return nil
}
