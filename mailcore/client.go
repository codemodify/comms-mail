package mailcore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"iter"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	client "goframework.io/app-plugin/client"
	"goframework.io/app-spec/protocol"
	"goframework.io/app-spec/protocol/transport"
)

// Client is a Go front end's connection to comms-maild: Mail over
// goframework's application protocol (goframework.io/app-plugin/client),
// with the daemon's events, made again whenever comms-maild comes back.
// The desktop and terminal UIs use it; neither has any other way to reach a
// mail server. Its methods are safe from any goroutine; they fail while
// comms-maild is away.
//
// It links Unix sockets alone. A program reaching comms-maild's WebSocket
// (ws://) imports goframework.io/app-spec/protocol/transport/websocket
// too; without it, a ws:// address fails at once, naming the import.
type Client struct {
	// Socket is comms-maild's socket as given (its path), or its address
	// (a ws:// URL).
	Socket string

	connection *client.Connection
	api        Mail

	mu      sync.Mutex
	onEvent func(Event)
	onState func(bool)
	closed  atomic.Bool
	made    atomic.Int64 // connections made

	bodyMu sync.Mutex
	bodies map[MessageID]Message
}

// ClientOptions say how a front end reaches comms-maild.
type ClientOptions struct {
	// Address is comms-maild's: a socket's path, "unix://<path>", or, in a
	// program importing the websocket transport, a ws:// URL;
	// DefaultSocket's when "".
	Address string
	// Token is presented to comms-maild: none on its socket, which only the
	// user reaches; for a ws:// or wss:// address, the one in the token
	// file beside the default socket when "".
	Token string
	// Name and Version say what the front end is: "gui", "tui".
	Name, Version string
}

// Address is a socket's path as an address of the protocol; an address
// given with its scheme as it is.
func Address(socket string) string {
	if socket == "" {
		socket = DefaultSocket()
	}
	if strings.Contains(socket, "://") {
		return socket
	}
	return "unix://" + filepath.ToSlash(socket)
}

// Dial connects to comms-maild at socket (DefaultSocket's when "").
func Dial(socket string) (*Client, error) { return DialWait(socket, 2*time.Second) }

// DialWait connects to comms-maild at socket, waiting up to wait for it to
// appear: starting the daemon and a window in the same breath works.
func DialWait(socket string, wait time.Duration) (*Client, error) {
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	return Connect(ctx, ClientOptions{Address: socket})
}

// Connect connects to comms-maild as options say, waiting until ctx ends
// for the first connection; after it, the connection is made again
// whenever it ends, until Close.
func Connect(ctx context.Context, options ClientOptions) (*Client, error) {
	address := Address(options.Address)
	token := options.Token
	if token == "" && (strings.HasPrefix(address, "ws://") || strings.HasPrefix(address, "wss://")) {
		var err error
		if token, err = transport.TokenFile(RuntimeFile("", TokenName)); err != nil {
			return nil, err
		}
	}
	if options.Name == "" {
		options.Name = "front-end"
	}
	if options.Version == "" {
		options.Version = Version
	}
	given := options.Address
	if given == "" {
		given = DefaultSocket()
	}
	c := &Client{Socket: strings.TrimPrefix(given, "unix://")}
	parts := make([]client.Part, 0, len(EventNames))
	for _, name := range EventNames {
		parts = append(parts, client.OnEvent(name, func(_ context.Context, data EventData) {
			if name == EventPending && data.Reason == PendingCommitted {
				// moved or deleted: their texts kept here name the folder
				// they left
				c.dropCachedBodies(data.IDs...)
			}
			c.event(Event{Method: name, Reason: data.Reason, Folder: data.FolderID, AccountID: data.AccountID,
				Count: data.Count, Title: data.Title, Body: data.Body, VIP: data.VIP, Pending: data.Pending, IDs: data.IDs})
		}))
	}
	first := make(chan struct{})
	var once sync.Once
	var lastMu sync.Mutex
	var last error
	connection, err := client.New(client.Options{
		Address: address, Name: options.Name, Version: options.Version, Token: token, Reconnect: true,
		Status: func(status client.Status) {
			if status.Err != nil {
				lastMu.Lock()
				last = status.Err
				lastMu.Unlock()
			}
		},
		Connected: func(ctx context.Context, _ *client.Connection) {
			if c.made.Add(1) > 1 {
				c.state(true)
			}
			once.Do(func() { close(first) })
			<-ctx.Done()
			if !c.closed.Load() {
				c.state(false)
			}
		},
	}, parts...)
	if err != nil {
		return nil, err
	}
	c.connection = connection
	c.api = NewMail(connection)
	connection.Start()
	select {
	case <-first:
		return c, nil
	case <-connection.Done():
		err := connection.Err()
		connection.Close()
		return nil, fmt.Errorf("comms-mail: comms-maild at %s: %w", address, err)
	case <-ctx.Done():
		c.closed.Store(true)
		connection.Close()
		lastMu.Lock()
		why := last
		lastMu.Unlock()
		if why == nil {
			why = ctx.Err()
		}
		return nil, fmt.Errorf("comms-mail: dial %s: %w (is comms-maild running?)", address, why)
	}
}

// API is comms-maild's API itself, for a caller that wants a context of
// its own.
func (c *Client) API() Mail { return c.api }

// Connected reports whether the connection is up right now.
func (c *Client) Connected() bool { return !c.closed.Load() && c.connection.Connected() }

// AutoReconnect tells onState of the connection's ends (false) and of each
// connection made again after one (true), so a front end says so and
// reloads what it shows. The connection is made again whether or not it is
// called.
func (c *Client) AutoReconnect(onState func(up bool)) {
	c.mu.Lock()
	c.onState = onState
	c.mu.Unlock()
}

// OnEvent registers the handler for comms-maild's events. It is called from
// the connection's goroutine, so a UI's handler hops to its own.
func (c *Client) OnEvent(fn func(Event)) {
	c.mu.Lock()
	c.onEvent = fn
	c.mu.Unlock()
}

// Close ends the connection and stops making it again.
func (c *Client) Close() error {
	c.closed.Store(true)
	return c.connection.Close()
}

func (c *Client) event(ev Event) {
	c.mu.Lock()
	fn := c.onEvent
	c.mu.Unlock()
	if fn != nil {
		fn(ev)
	}
}

func (c *Client) state(up bool) {
	c.mu.Lock()
	fn := c.onState
	c.mu.Unlock()
	if fn != nil {
		fn(up)
	}
}

// How long a call may take. Sync, fetch and the first look at a server
// legitimately take minutes on a first run, so they are not held to the
// interactive budget.
const (
	callTimeout     = 30 * time.Second
	slowCallTimeout = 2 * time.Minute
	bodyCallTimeout = 5 * time.Minute
	longCallTimeout = 30 * time.Minute
)

// errNotConnected is a call while comms-maild is away.
var errNotConnected = errors.New("comms-mail: not connected to comms-maild")

// plain is an error as a person reads it: comms-maild's own words, without
// the API's name the protocol puts before them; not connected, said so.
func plain(err error) error {
	var remote *protocol.RemoteError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &remote):
		return errors.New(remote.Message)
	case errors.Is(err, client.ErrNotConnected):
		return errNotConnected
	}
	return err
}

// call runs one call within timeout; an error of a closed client says so.
func call[T any](c *Client, timeout time.Duration, do func(ctx context.Context, api Mail) (T, error)) (T, error) {
	var zero T
	if c.closed.Load() {
		return zero, errors.New("comms-mail: the client is closed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := do(ctx, c.api)
	return out, plain(err)
}

// do is call for a method with no answer.
func do(c *Client, timeout time.Duration, fn func(ctx context.Context, api Mail) error) error {
	_, err := call(c, timeout, func(ctx context.Context, api Mail) (struct{}, error) { return struct{}{}, fn(ctx, api) })
	return err
}

// collect reads a sequence of items whole, within the call's context.
func collectAll[T any](c *Client, timeout time.Duration, do func(ctx context.Context, api Mail) (iter.Seq2[T, error], error)) ([]T, error) {
	return call(c, timeout, func(ctx context.Context, api Mail) ([]T, error) {
		items, err := do(ctx, api)
		if err != nil {
			return nil, err
		}
		out := []T{}
		for item, err := range items {
			if err != nil {
				return out, err
			}
			out = append(out, item)
		}
		return out, nil
	})
}

// bytesOf is a buffer's bytes as a call returns them.
func bytesOf(c *Client, timeout time.Duration, do func(ctx context.Context, api Mail) (protocol.Buffer, error)) ([]byte, error) {
	return call(c, timeout, func(ctx context.Context, api Mail) ([]byte, error) {
		buffer, err := do(ctx, api)
		return buffer.Bytes(), err
	})
}

// ------------------------------------------------------------- the methods

func (c *Client) Ping() error {
	return do(c, callTimeout, func(ctx context.Context, api Mail) error { return api.Ping(ctx) })
}

func (c *Client) Status() (DaemonStatus, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (DaemonStatus, error) { return api.Status(ctx) })
}

func (c *Client) Accounts() ([]Account, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) ([]Account, error) { return api.Accounts(ctx) })
}

func (c *Client) PutAccount(cfg AccountConfig) (Account, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (Account, error) { return api.PutAccount(ctx, cfg) })
}

// AccountConfig is an account's settings, to edit them: everything but its
// passwords, which a save that leaves them empty keeps.
func (c *Client) AccountConfig(id string) (AccountConfig, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (AccountConfig, error) { return api.AccountConfig(ctx, id) })
}

// EditAccount keeps what an account form holds (a new account when its ID
// is empty), the same way in every front end.
func (c *Client) EditAccount(edit AccountEdit) (Account, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (Account, error) { return api.EditAccount(ctx, edit) })
}

// Prepare starts a reply (PrepareReply, PrepareReplyAll) or a forward
// (PrepareForward) of message id, as comms-maild starts them for every
// front end.
func (c *Client) Prepare(kind string, id MessageID) (Prepared, error) {
	return call(c, bodyCallTimeout, func(ctx context.Context, api Mail) (Prepared, error) {
		return api.Prepare(ctx, PrepareRequest{Kind: kind, ID: id})
	})
}

func (c *Client) DeleteAccount(id string) error {
	return do(c, callTimeout, func(ctx context.Context, api Mail) error { return api.DeleteAccount(ctx, id) })
}

func (c *Client) ListFolders(accountID string) ([]Folder, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) ([]Folder, error) { return api.Folders(ctx, accountID) })
}

func (c *Client) GetFolder(id FolderID) (Folder, bool, error) {
	if id == "" {
		return Folder{}, false, nil // no folder chosen (no account yet): nothing to ask
	}
	f, err := call(c, callTimeout, func(ctx context.Context, api Mail) (Folder, error) { return api.Folder(ctx, id) })
	if err != nil {
		return Folder{}, false, err
	}
	return f, f.ID != "", nil
}

func (c *Client) CreateFolder(accountID, name string, parent FolderID) (Folder, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (Folder, error) {
		return api.CreateFolder(ctx, FolderCreate{AccountID: accountID, Name: name, Parent: parent})
	})
}

func (c *Client) ListMessages(folder FolderID, filter Filter) ([]Message, error) {
	request := MessageList{FolderID: folder}
	if !filterEmpty(filter) {
		request.Filter = &filter
	}
	return collectAll(c, slowCallTimeout, func(ctx context.Context, api Mail) (iter.Seq2[Message, error], error) {
		return api.Messages(ctx, request)
	})
}

// GetSource is message id's source as text, for View Source.
func (c *Client) GetSource(id MessageID) (string, error) {
	raw, err := bytesOf(c, bodyCallTimeout, func(ctx context.Context, api Mail) (protocol.Buffer, error) { return api.Source(ctx, id) })
	return string(raw), err
}

// SenderCheck checks message id's sender: the server's verdict on its
// domain, and look-alikes of the people you write to.
func (c *Client) SenderCheck(id MessageID) (SenderCheck, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (SenderCheck, error) { return api.SenderCheck(ctx, id) })
}

// SecurityReport is message id's security report: the server's checks of
// its sender and whose they are, what forwarders saw, its domain
// signatures — all but its signatures and encryption (MessageSecurity).
func (c *Client) SecurityReport(id MessageID) (SecurityReport, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (SecurityReport, error) { return api.SecurityReport(ctx, id) })
}

// CheckDomain looks up what domain publishes about its mail: MX, SPF,
// DMARC, MTA-STS, TLS-RPT, BIMI, DANE, and whether DNSSEC vouched for it.
func (c *Client) CheckDomain(domain string) (DomainReport, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (DomainReport, error) { return api.CheckDomain(ctx, domain) })
}

// OwnKeys are your keys in secretvault, for each address you send from.
func (c *Client) OwnKeys() (OwnKeys, error) {
	return call(c, bodyCallTimeout, func(ctx context.Context, api Mail) (OwnKeys, error) { return api.OwnKeys(ctx) })
}

// MakePGPKey has secretvault make an OpenPGP key for address.
func (c *Client) MakePGPKey(address string) (OwnKeys, error) {
	return call(c, bodyCallTimeout, func(ctx context.Context, api Mail) (OwnKeys, error) { return api.MakePGPKey(ctx, address) })
}

// ImportSMIME hands a .p12 file and its password to secretvault. The
// password is wiped once sent.
func (c *Client) ImportSMIME(pkcs12, password []byte) (OwnKeys, error) {
	defer clear(password)
	return call(c, bodyCallTimeout, func(ctx context.Context, api Mail) (OwnKeys, error) {
		return api.ImportSMIME(ctx, SMIMEImport{PKCS12: pkcs12, Password: password})
	})
}

// KeysView is Settings › Security › Keys for format (FormatOpenPGP,
// FormatSMIME).
func (c *Client) KeysView(format string) (KeysView, error) {
	return call(c, bodyCallTimeout, func(ctx context.Context, api Mail) (KeysView, error) { return api.KeysView(ctx, format) })
}

// UseKeys keeps format's keys in store — Secret Vault, where secretvault
// does the work (vault: its vault for them, "" its default), or a place of
// comms-mail's, where it does (passphrase for the encrypted file, wiped
// once sent).
func (c *Client) UseKeys(format, store, vault string, passphrase []byte) error {
	defer clear(passphrase)
	return do(c, bodyCallTimeout, func(ctx context.Context, api Mail) error {
		return api.UseKeys(ctx, KeysRequest{Format: format, Store: store, Vault: vault, Passphrase: passphrase})
	})
}

// UnlockKeys opens where comms-mail keeps format's keys, for this run.
func (c *Client) UnlockKeys(format string, passphrase []byte) error {
	defer clear(passphrase)
	return do(c, bodyCallTimeout, func(ctx context.Context, api Mail) error {
		return api.UnlockKeys(ctx, KeysRequest{Format: format, Passphrase: passphrase})
	})
}

// ImportKeys brings in keys of format from data; passphrase opens a
// protected key or a .p12 (ErrPassphraseNeeded's text when one is needed).
func (c *Client) ImportKeys(format string, data, passphrase []byte) (int, error) {
	defer clear(passphrase)
	return call(c, bodyCallTimeout, func(ctx context.Context, api Mail) (int, error) {
		return api.ImportKeys(ctx, KeysRequest{Format: format, Data: data, Passphrase: passphrase})
	})
}

// RemoveKey forgets a key of format: yours (own) or someone else's.
func (c *Client) RemoveKey(format, id string, own bool) error {
	return do(c, bodyCallTimeout, func(ctx context.Context, api Mail) error {
		return api.RemoveKey(ctx, KeysRequest{Format: format, ID: id, Own: own})
	})
}

// KeyBackup is your key of format with id, locked with passphrase, and the
// file name to save it as.
func (c *Client) KeyBackup(format, id string, passphrase []byte) ([]byte, string, error) {
	defer clear(passphrase)
	r, err := call(c, bodyCallTimeout, func(ctx context.Context, api Mail) (KeyBackup, error) {
		return api.KeyBackup(ctx, KeysRequest{Format: format, ID: id, Passphrase: passphrase})
	})
	return r.Data, r.Name, err
}

// SigningKeys says whether secretvault can sign as from (and whether it is
// in use at all, or locked).
func (c *Client) SigningKeys(from string) (SigningKeys, error) {
	return call(c, bodyCallTimeout, func(ctx context.Context, api Mail) (SigningKeys, error) { return api.SigningKeys(ctx, from) })
}

// MessageSecurity has secretvault check message id and, with decrypt,
// decrypt it (it may ask the person first). The decrypted content is the
// caller's to hold, and is not cached here.
func (c *Client) MessageSecurity(id MessageID, decrypt bool) (MessageSecurity, error) {
	return call(c, bodyCallTimeout, func(ctx context.Context, api Mail) (MessageSecurity, error) {
		return api.MessageSecurity(ctx, SecurityRequest{ID: id, Decrypt: decrypt})
	})
}

func (c *Client) GetMessage(id MessageID) (Message, bool, error) {
	if m, ok := c.cachedBody(id); ok {
		return m, true, nil
	}
	m, err := call(c, bodyCallTimeout, func(ctx context.Context, api Mail) (Message, error) { return api.Message(ctx, id) })
	if err != nil {
		return Message{}, false, err
	}
	c.rememberBody(m)
	return m, m.ID != "", nil
}

// ImportScan finds the mail clients installed for this user and what each
// has: accounts (passwords blank) and on-disk mail.
func (c *Client) ImportScan() ([]ImportSource, error) {
	return call(c, slowCallTimeout, func(ctx context.Context, api Mail) ([]ImportSource, error) { return api.ImportScan(ctx) })
}

// ImportScanPath finds the mail in a file or folder the user chose.
func (c *Client) ImportScanPath(path string) (ImportSource, error) {
	return call(c, slowCallTimeout, func(ctx context.Context, api Mail) (ImportSource, error) { return api.ImportScanPath(ctx, path) })
}

// ImportFilters adds other clients' filters as rules.
func (c *Client) ImportFilters(sets []FilterSet) (FilterImport, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (FilterImport, error) { return api.ImportFilters(ctx, sets) })
}

// ImportContacts adds contacts to the address book; it returns how many
// were new.
func (c *Client) ImportContacts(cs []Contact) (int, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (int, error) { return api.ImportContacts(ctx, cs) })
}

// ImportMail reads the chosen on-disk stores into the local account.
func (c *Client) ImportMail(stores []LocalMailStore) (ImportResult, error) {
	return call(c, longCallTimeout, func(ctx context.Context, api Mail) (ImportResult, error) { return api.ImportMail(ctx, stores) })
}

// DeleteFolder removes a user-created folder.
func (c *Client) DeleteFolder(id FolderID) error {
	return do(c, callTimeout, func(ctx context.Context, api Mail) error { return api.DeleteFolder(ctx, id) })
}

// MoveFolder puts a user-created folder under parent ("" = top level).
func (c *Client) MoveFolder(id, parent FolderID) (Folder, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (Folder, error) {
		return api.MoveFolder(ctx, FolderMove{FolderID: id, Parent: parent})
	})
}

// SecretsStatus says where the secrets are kept and whether they can be
// read now.
func (c *Client) SecretsStatus() (SecretsStatus, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (SecretsStatus, error) { return api.SecretsStatus(ctx) })
}

// UseStore moves every saved secret to store (keyring, encrypted, plain)
// and keeps them there from now on; passphrase locks the encrypted file.
func (c *Client) UseStore(store, passphrase string) error {
	return c.UseStoreIn(store, passphrase, "")
}

// UseStoreIn is UseStore, naming secretvault's vault for the secretvault
// store ("" for its default vault).
func (c *Client) UseStoreIn(store, passphrase, vault string) error {
	_, err := call(c, callTimeout, func(ctx context.Context, api Mail) (SecretsStatus, error) {
		return api.UseSecrets(ctx, SecretsRequest{Store: store, Passphrase: passphrase, Vault: vault})
	})
	return err
}

// UnlockSecrets unlocks the store for this run of the daemon: the
// encrypted file with the passphrase, the desktop keyring with its prompt.
func (c *Client) UnlockSecrets(passphrase string) error {
	_, err := call(c, callTimeout, func(ctx context.Context, api Mail) (SecretsStatus, error) {
		return api.UnlockSecrets(ctx, SecretsRequest{Passphrase: passphrase})
	})
	return err
}

// ChangePassphrase locks the secrets with next instead of old.
func (c *Client) ChangePassphrase(old, next string) error {
	_, err := call(c, callTimeout, func(ctx context.Context, api Mail) (SecretsStatus, error) {
		return api.ChangePassphrase(ctx, SecretsRequest{Passphrase: old, Next: next})
	})
	return err
}

// ResetVault deletes every saved password and sign-in (a forgotten
// passphrase).
func (c *Client) ResetVault() error {
	_, err := call(c, callTimeout, func(ctx context.Context, api Mail) (SecretsStatus, error) { return api.ResetVault(ctx) })
	return err
}

// FocusFolder tells the daemon which folder the window shows, so changes to
// it arrive at once (IDLE), not at the next poll.
func (c *Client) FocusFolder(id FolderID) error {
	return do(c, callTimeout, func(ctx context.Context, api Mail) error { return api.FocusFolder(ctx, id) })
}

// CompactFolder removes what is marked deleted in a folder, on the server.
func (c *Client) CompactFolder(id FolderID) error {
	return do(c, callTimeout, func(ctx context.Context, api Mail) error { return api.CompactFolder(ctx, id) })
}

// RenameFolder gives a user-created folder a new name.
func (c *Client) RenameFolder(id FolderID, name string) (Folder, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (Folder, error) {
		return api.RenameFolder(ctx, FolderRename{FolderID: id, Name: name})
	})
}

// MarkFolderRead marks every message in a folder read.
func (c *Client) MarkFolderRead(id FolderID) error {
	return do(c, callTimeout, func(ctx context.Context, api Mail) error { return api.MarkFolderRead(ctx, id) })
}

// SuggestContacts completes a recipient from the address book.
func (c *Client) SuggestContacts(query string, limit int) ([]Contact, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) ([]Contact, error) {
		return api.SuggestContacts(ctx, ContactQuery{Query: query, Limit: limit})
	})
}

func (c *Client) Search(q SearchQuery) ([]Message, error) {
	return collectAll(c, slowCallTimeout, func(ctx context.Context, api Mail) (iter.Seq2[Message, error], error) {
		return api.Search(ctx, MessageSearch{AccountID: q.AccountID, FolderID: q.Folder, Filter: q.Filter})
	})
}

func (c *Client) SetFlags(id MessageID, patch FlagPatch) error {
	err := do(c, callTimeout, func(ctx context.Context, api Mail) error {
		return api.SetFlags(ctx, FlagChange{ID: id, Patch: FlagPatch{Read: patch.Read, Starred: patch.Starred, Tags: patch.Tags}})
	})
	if err == nil {
		c.patchCachedBody(id, patch)
	}
	return err
}

func (c *Client) Move(ids []MessageID, dest FolderID) error {
	err := do(c, callTimeout, func(ctx context.Context, api Mail) error { return api.Move(ctx, MessageMove{IDs: ids, Dest: dest}) })
	if err == nil {
		c.dropCachedBodies(ids...)
	}
	return err
}

func (c *Client) Delete(ids []MessageID) error {
	err := do(c, callTimeout, func(ctx context.Context, api Mail) error { return api.Delete(ctx, ids) })
	if err == nil {
		c.dropCachedBodies(ids...)
	}
	return err
}

func (c *Client) Append(folder FolderID, msg Message) (MessageID, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (MessageID, error) {
		return api.Append(ctx, MessageAppend{FolderID: folder, Message: msg})
	})
}

func (c *Client) Update(id MessageID, msg Message) error {
	err := do(c, callTimeout, func(ctx context.Context, api Mail) error { return api.Update(ctx, MessageUpdate{ID: id, Message: msg}) })
	c.dropCachedBodies(id)
	return err
}

func (c *Client) Fetch(accountID string) (int, error) {
	return call(c, longCallTimeout, func(ctx context.Context, api Mail) (int, error) { return api.Fetch(ctx, accountID) })
}

func (c *Client) Unread(folder FolderID) (int, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (int, error) { return api.Unread(ctx, folder) })
}

// UnreadAll returns every folder's unread count in one round trip.
func (c *Client) UnreadAll() (map[FolderID]int, int, error) {
	r, err := call(c, callTimeout, func(ctx context.Context, api Mail) (UnreadCounts, error) { return api.UnreadAll(ctx) })
	if r.Counts == nil {
		r.Counts = map[FolderID]int{}
	}
	return r.Counts, r.Total, err
}

func (c *Client) UnreadTotal() (int, error) { return c.Unread("") }

func (c *Client) Send(accountID string, msg Message, draftID MessageID) (MessageID, error) {
	return c.SendIdent(accountID, "", msg, draftID, nil)
}

// SendIdent submits a message. Attachments are read by the caller (the UI)
// and shipped as bytes: the daemon never opens a path on a client's behalf.
func (c *Client) SendIdent(accountID, identityID string, msg Message, draftID MessageID, attachPaths []string) (MessageID, error) {
	files, err := ReadAttachments(attachPaths)
	if err != nil {
		return "", err
	}
	return c.SendFiles(accountID, identityID, msg, draftID, files)
}

// SendFiles submits a message with the attachment bytes already in hand. A
// *QueuedError means it was not sent now but waits in the Outbox to be sent
// again: done, not failed.
func (c *Client) SendFiles(accountID, identityID string, msg Message, draftID MessageID, files []AttachedFile) (MessageID, error) {
	return c.SendForward(accountID, identityID, msg, draftID, files, "")
}

// SendForward is SendFiles for a message that forwards forwardOf, which is
// marked forwarded once it is sent.
func (c *Client) SendForward(accountID, identityID string, msg Message, draftID MessageID, files []AttachedFile, forwardOf MessageID) (MessageID, error) {
	compose, buffer := ComposeWith(Compose{
		AccountID: accountID, IdentityID: identityID, Message: msg, ID: draftID, ForwardOf: forwardOf,
	}, files)
	r, err := call(c, bodyCallTimeout, func(ctx context.Context, api Mail) (Sent, error) { return api.Send(ctx, compose, buffer) })
	if err == nil && r.Queued != "" {
		err = &QueuedError{Reason: r.Queued}
	}
	return r.ID, err
}

// ComposeWith is message with files attached as Mail.Send takes them: each
// file named in message.Attachments with its Size, their bytes one after
// another in the buffer.
func ComposeWith(message Compose, files []AttachedFile) (Compose, protocol.Buffer) {
	var data bytes.Buffer
	message.Attachments = make([]AttachedFile, 0, len(files))
	for _, f := range files {
		data.Write(f.Data)
		message.Attachments = append(message.Attachments, AttachedFile{Name: f.Name, MIME: f.MIME, Method: f.Method, Size: len(f.Data)})
	}
	return message, protocol.BufferOf(data.Bytes())
}

// ReadAttachments loads compose attachments in the UI process.
func ReadAttachments(paths []string) ([]AttachedFile, error) {
	var out []AttachedFile
	for _, path := range paths {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("attach %s: %w", path, err)
		}
		if len(b) > maxAttachmentBytes {
			return nil, fmt.Errorf("attach %s: %d bytes exceeds the %d byte limit", path, len(b), maxAttachmentBytes)
		}
		name := AttachFileName(filepath.Base(path))
		out = append(out, AttachedFile{Name: name, MIME: guessMIME(name), Data: b})
	}
	return out, nil
}

// maxAttachmentBytes caps one compose attachment (the attachments travel
// together in one buffer, outside JSON).
const maxAttachmentBytes = 32 << 20

func (c *Client) SaveDraft(accountID string, msg Message, draftID MessageID) (MessageID, error) {
	r, err := call(c, callTimeout, func(ctx context.Context, api Mail) (Sent, error) {
		return api.SaveDraft(ctx, Compose{AccountID: accountID, Message: msg, ID: draftID})
	})
	// The draft's old text must not come back from the body cache.
	c.dropCachedBodies(draftID, r.ID)
	return r.ID, err
}

func (c *Client) Identities(accountID string) ([]Identity, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) ([]Identity, error) { return api.Identities(ctx, accountID) })
}

func (c *Client) PutIdentity(id Identity) (Identity, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (Identity, error) { return api.PutIdentity(ctx, id) })
}

func (c *Client) DeleteIdentity(id string) error {
	return do(c, callTimeout, func(ctx context.Context, api Mail) error { return api.DeleteIdentity(ctx, id) })
}

func (c *Client) Tags() ([]Tag, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) ([]Tag, error) { return api.Tags(ctx) })
}

func (c *Client) PutTag(t Tag) (Tag, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (Tag, error) { return api.PutTag(ctx, t) })
}

func (c *Client) DeleteTag(name string) error {
	return do(c, callTimeout, func(ctx context.Context, api Mail) error { return api.DeleteTag(ctx, name) })
}

func (c *Client) VirtualFolders() ([]Folder, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) ([]Folder, error) { return api.VirtualFolders(ctx) })
}

func (c *Client) Rules() ([]FilterRule, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) ([]FilterRule, error) { return api.Rules(ctx) })
}

func (c *Client) PutRule(r FilterRule) (FilterRule, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (FilterRule, error) { return api.PutRule(ctx, r) })
}

func (c *Client) DeleteRule(id string) error {
	return do(c, callTimeout, func(ctx context.Context, api Mail) error { return api.DeleteRule(ctx, id) })
}

func (c *Client) ApplyRules(folder FolderID) (int, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (int, error) { return api.ApplyRules(ctx, folder) })
}

// Remove moves (to dest) or deletes (dest "") ids once the undo window
// closes: what, done name it for the Undo bar ("Archive", "Archived").
// hold is the window, the daemon's own (UndoWindow) when 0; negative
// removes them at once, and returns when that is done.
func (c *Client) Remove(ids []MessageID, dest FolderID, what, done string, hold time.Duration) (Pending, error) {
	holdMS := int(hold / time.Millisecond)
	if hold < 0 {
		holdMS = -1
	}
	timeout := callTimeout
	if holdMS < 0 {
		timeout = slowCallTimeout
	}
	p, err := call(c, timeout, func(ctx context.Context, api Mail) (Pending, error) {
		return api.Remove(ctx, Removal{IDs: ids, Dest: dest, What: what, Done: done, HoldMS: holdMS})
	})
	if err == nil {
		c.dropCachedBodies(ids...)
	}
	return p, err
}

// Undo takes the waiting removal id ("" the newest) back.
func (c *Client) Undo(id string) (Pending, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (Pending, error) { return api.Undo(ctx, id) })
}

// Commit sends the waiting removal id ("" every one) on now, and waits.
func (c *Client) Commit(id string) error {
	return do(c, slowCallTimeout, func(ctx context.Context, api Mail) error { return api.Commit(ctx, id) })
}

// PendingRemovals are the removals waiting out their undo window.
func (c *Client) PendingRemovals() ([]Pending, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) ([]Pending, error) { return api.Pending(ctx) })
}

// GetPart is a part of message id with its bytes.
func (c *Client) GetPart(id MessageID, partID string) (PartData, error) {
	request := PartRequest{ID: id, PartID: partID}
	p, err := call(c, bodyCallTimeout, func(ctx context.Context, api Mail) (PartData, error) { return api.Part(ctx, request) })
	if err != nil {
		return PartData{}, err
	}
	p.Data, err = bytesOf(c, bodyCallTimeout, func(ctx context.Context, api Mail) (protocol.Buffer, error) {
		return api.PartBytes(ctx, request)
	})
	return p, err
}

// SearchServer asks the mail server which messages contain every word of
// query — in folder, or every folder when it is empty — including mail
// whose body is not downloaded.
func (c *Client) SearchServer(folder FolderID, query string) ([]Message, error) {
	return collectAll(c, slowCallTimeout, func(ctx context.Context, api Mail) (iter.Seq2[Message, error], error) {
		return api.SearchServer(ctx, ServerSearch{FolderID: folder, Query: query})
	})
}

// Raw returns message id exactly as stored (the bytes of its .eml).
func (c *Client) Raw(id MessageID) ([]byte, error) {
	return bytesOf(c, bodyCallTimeout, func(ctx context.Context, api Mail) (protocol.Buffer, error) { return api.Raw(ctx, id) })
}

// InlineImages returns message id's image parts by Content-ID, for the HTML
// view's cid: images.
func (c *Client) InlineImages(id MessageID) ([]InlineImage, error) {
	return collectAll(c, bodyCallTimeout, func(ctx context.Context, api Mail) (iter.Seq2[InlineImage, error], error) {
		return api.InlineImages(ctx, id)
	})
}

// FetchImages has the daemon download remote images (public addresses
// only, bounded in size and time).
func (c *Client) FetchImages(urls []string) ([]RemoteImage, error) {
	return collectAll(c, slowCallTimeout, func(ctx context.Context, api Mail) (iter.Seq2[RemoteImage, error], error) {
		return api.FetchImages(ctx, urls)
	})
}

// RemoteImageSenders lists the senders whose remote images load without
// asking.
func (c *Client) RemoteImageSenders() ([]string, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) ([]string, error) { return api.RemoteImageSenders(ctx) })
}

// AllowRemoteImages remembers (or forgets) a sender whose remote images
// load without asking.
func (c *Client) AllowRemoteImages(address string, allow bool) error {
	return do(c, callTimeout, func(ctx context.Context, api Mail) error {
		return api.AllowRemoteImages(ctx, ImageSender{Address: address, Allow: allow})
	})
}

// Invite returns the calendar invitation message id carries, or nil.
func (c *Client) Invite(id MessageID) (*Invite, error) {
	return call(c, bodyCallTimeout, func(ctx context.Context, api Mail) (*Invite, error) { return api.Invite(ctx, id) })
}

// ReplyInvite answers the invitation in message id — ACCEPTED, TENTATIVE
// or DECLINED — by mail to its organizer, and returns it updated.
func (c *Client) ReplyInvite(id MessageID, partstat string) (Invite, error) {
	return c.AnswerInvite(id, InviteAnswer{PartStat: partstat})
}

// AnswerInvite answers the invitation in message id with a comment, as an
// identity, or without telling the organizer; DECLINECOUNTER turns down a
// guest's proposed new time.
func (c *Client) AnswerInvite(id MessageID, ans InviteAnswer) (Invite, error) {
	return call(c, bodyCallTimeout, func(ctx context.Context, api Mail) (Invite, error) {
		return api.AnswerInvite(ctx, InviteReply{ID: id, PartStat: ans.PartStat, Comment: ans.Comment,
			NoSend: ans.NoSend, IdentityID: ans.IdentityID})
	})
}

// OpenPart has the daemon write a part to its cache and open it. When the
// daemon could not open it (started without a display), this process —
// the window's, same user and machine — opens the file it wrote.
func (c *Client) OpenPart(id MessageID, partID string) (PartData, error) {
	p, err := call(c, bodyCallTimeout, func(ctx context.Context, api Mail) (PartData, error) {
		return api.OpenPart(ctx, PartRequest{ID: id, PartID: partID})
	})
	if err == nil && p.Path != "" && !p.Opened {
		p.Opened = openCachedFile(p.Path)
	}
	return p, err
}

func (c *Client) Sync(accountID string) (SyncResult, error) {
	return call(c, longCallTimeout, func(ctx context.Context, api Mail) (SyncResult, error) { return api.Sync(ctx, accountID) })
}

func (c *Client) SetOnline(online bool) (int, error) {
	return call(c, longCallTimeout, func(ctx context.Context, api Mail) (int, error) { return api.SetOnline(ctx, online) })
}

func (c *Client) Outbox() ([]OutboxOp, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) ([]OutboxOp, error) { return api.Outbox(ctx) })
}

func (c *Client) FlushOutbox() (int, error) {
	return call(c, longCallTimeout, func(ctx context.Context, api Mail) (int, error) { return api.FlushOutbox(ctx) })
}

func (c *Client) SmartFolders() ([]SmartFolder, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) ([]SmartFolder, error) { return api.SmartFolders(ctx) })
}

func (c *Client) PutSmartFolder(sf SmartFolder) (SmartFolder, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (SmartFolder, error) { return api.PutSmartFolder(ctx, sf) })
}

func (c *Client) DeleteSmartFolder(id string) error {
	return do(c, callTimeout, func(ctx context.Context, api Mail) error { return api.DeleteSmartFolder(ctx, id) })
}

func (c *Client) MuteThread(threadID string, muted bool) error {
	return do(c, callTimeout, func(ctx context.Context, api Mail) error {
		return api.MuteThread(ctx, ThreadMute{ThreadID: threadID, Muted: muted})
	})
}

func (c *Client) MutedThreads() ([]string, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) ([]string, error) { return api.MutedThreads(ctx) })
}

func (c *Client) VIPs() ([]VIP, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) ([]VIP, error) { return api.VIPs(ctx) })
}

func (c *Client) PutVIP(v VIP) (VIP, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (VIP, error) { return api.PutVIP(ctx, v) })
}

func (c *Client) DeleteVIP(address string) error {
	return do(c, callTimeout, func(ctx context.Context, api Mail) error { return api.DeleteVIP(ctx, address) })
}

func (c *Client) NotifyPrefs() (NotifyPrefs, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (NotifyPrefs, error) { return api.NotifyPrefs(ctx) })
}

func (c *Client) PutNotifyPrefs(p NotifyPrefs) (NotifyPrefs, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (NotifyPrefs, error) { return api.PutNotifyPrefs(ctx, p) })
}

func (c *Client) SetSenderCategory(address, category string) error {
	return do(c, callTimeout, func(ctx context.Context, api Mail) error {
		return api.SetSenderCategory(ctx, SenderCategory{Address: address, Category: category})
	})
}

func (c *Client) SenderCategories() ([]SenderCat, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) ([]SenderCat, error) { return api.SenderCategories(ctx) })
}

func (c *Client) StartOAuth(provider, address, name, clientID, clientSecret, flow string) (OAuthStart, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (OAuthStart, error) {
		return api.StartOAuth(ctx, OAuthRequest{Provider: provider, Address: address, Name: name,
			ClientID: clientID, ClientSecret: clientSecret, Flow: flow})
	})
}

func (c *Client) PollOAuth(sessionID string) (OAuthPoll, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (OAuthPoll, error) { return api.PollOAuth(ctx, sessionID) })
}

func (c *Client) CancelOAuth(sessionID string) error {
	return do(c, callTimeout, func(ctx context.Context, api Mail) error { return api.CancelOAuth(ctx, sessionID) })
}

func (c *Client) GuessHosts(address string) (GuessedHosts, error) {
	return call(c, callTimeout, func(ctx context.Context, api Mail) (GuessedHosts, error) { return api.GuessHosts(ctx, address) })
}

// DiscoverHosts finds address's servers (DiscoverAccount, in comms-maild).
func (c *Client) DiscoverHosts(address string) (Discovery, error) {
	return call(c, slowCallTimeout, func(ctx context.Context, api Mail) (Discovery, error) { return api.DiscoverHosts(ctx, address) })
}

func (c *Client) TestAccount(req ProbeRequest) (ProbeResult, error) {
	return call(c, slowCallTimeout, func(ctx context.Context, api Mail) (ProbeResult, error) { return api.TestAccount(ctx, req) })
}

func (c *Client) ProbeHosts(req ProbeRequest) (ProbeResult, error) {
	return call(c, slowCallTimeout, func(ctx context.Context, api Mail) (ProbeResult, error) { return api.ProbeHosts(ctx, req) })
}

func filterEmpty(f Filter) bool {
	return f.Query == "" && !f.Unread && !f.Starred && !f.Attachment && f.Tag == "" &&
		!f.Sender && !f.Recipients && !f.SubjectOnly && !f.Body
}

// CachedMessage is the message with its text as this client last fetched
// it, without asking the daemon; false when it has not fetched it.
func (c *Client) CachedMessage(id MessageID) (Message, bool) { return c.cachedBody(id) }

func (c *Client) cachedBody(id MessageID) (Message, bool) {
	c.bodyMu.Lock()
	defer c.bodyMu.Unlock()
	m, ok := c.bodies[id]
	if !ok || !messageHasBody(m) {
		return Message{}, false
	}
	return m.Clone(), true
}

func (c *Client) rememberBody(m Message) {
	if m.ID == "" || !messageHasBody(m) {
		return
	}
	c.bodyMu.Lock()
	defer c.bodyMu.Unlock()
	if c.bodies == nil {
		c.bodies = map[MessageID]Message{}
	}
	c.bodies[m.ID] = m.Clone()
}

func (c *Client) patchCachedBody(id MessageID, patch FlagPatch) {
	c.bodyMu.Lock()
	defer c.bodyMu.Unlock()
	m, ok := c.bodies[id]
	if !ok {
		return
	}
	if patch.Read != nil {
		m.Read = *patch.Read
	}
	if patch.Answered != nil {
		m.Answered = *patch.Answered
	}
	if patch.Forwarded != nil {
		m.Forwarded = *patch.Forwarded
	}
	if patch.Starred != nil {
		m.Starred = *patch.Starred
	}
	if patch.Tags != nil {
		m.Tags = append([]string(nil), (*patch.Tags)...)
	}
	c.bodies[id] = m
}

func (c *Client) dropCachedBodies(ids ...MessageID) {
	c.bodyMu.Lock()
	defer c.bodyMu.Unlock()
	for _, id := range ids {
		delete(c.bodies, id)
	}
}

// SpecialFolderClient asks the daemon for an account's top-level folder of
// the given kind.
func SpecialFolderClient(cli *Client, accountID string, kind FolderKind) (Folder, bool) {
	folders, err := cli.ListFolders(accountID)
	if err != nil {
		return Folder{}, false
	}
	for _, f := range folders {
		if f.Kind == kind && f.Parent == "" {
			return f, true
		}
	}
	return Folder{}, false
}
