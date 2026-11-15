package mailcore

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"goframework.io/app-spec/kit/clienthost"
	"goframework.io/app-spec/protocol"
)

// Server is comms-maild's side of Mail: one Store, any number of front
// ends, reached through goframework's application protocol (Listen). Every
// method answers from the Store; every change is published to every front
// end as an event, so two windows open at once agree.
type Server struct {
	Store  Store
	Socket string

	mu      sync.Mutex
	clients *clienthost.Clients // nil until Listen
	held    holding             // the removals waiting out their undo window (pending.go)
	oauth   *oauthHub
}

var _ Mail = (*Server)(nil)

// NewServer owns store and advertises socket in Status.
func NewServer(store Store, socket string) *Server {
	if store == nil {
		store = NewMemoryStore(time.Time{})
	}
	if socket == "" {
		socket = DefaultSocket()
	}
	return &Server{Store: store, Socket: socket, oauth: newOAuthHub()}
}

// clientCount is how many front ends are connected.
func (s *Server) clientCount() int {
	s.mu.Lock()
	clients := s.clients
	s.mu.Unlock()
	if clients == nil {
		return 0
	}
	return len(clients.Clients())
}

// broadcast tells every front end of an event. A front end that stops
// reading has its events dropped (clienthost's queue), never the others'.
func (s *Server) broadcast(event string, data EventData) {
	s.mu.Lock()
	clients := s.clients
	s.mu.Unlock()
	if clients != nil {
		_ = clients.Publish(event, data)
	}
}

// failed logs a call's failure (the method, never its input) and returns
// the error as it is.
func failed(method string, err error) error {
	if err != nil {
		Logf("rpc %s: %v", method, err)
	}
	return err
}

// rows is a list of messages as a sequence.
func rows[T any](items []T) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		for _, item := range items {
			if !yield(item, nil) {
				return
			}
		}
	}
}

// local is the store when it is the real one (accounts, keys, secrets),
// false for the demo's MemoryStore.
func (s *Server) local() (*LocalStore, bool) {
	ls, ok := s.Store.(*LocalStore)
	return ls, ok
}

// ---------------------------------------------------------------- status

func (s *Server) Ping(context.Context) error { return nil }

func (s *Server) Status(context.Context) (DaemonStatus, error) {
	st := DaemonStatus{
		Backend:  s.Store.Backend(),
		Socket:   s.Socket,
		Online:   true,
		Accounts: len(s.Store.Accounts()),
	}
	if ex := asExtra(s.Store); ex != nil {
		st.Online = ex.Online()
		st.Outbox = len(ex.ListOutbox())
	}
	if err := s.Store.Health(); err != nil {
		st.Online = false
		st.Health = err.Error()
	}
	return st, nil
}

// ---------------------------------------------------------------- accounts

func (s *Server) Accounts(context.Context) ([]Account, error) { return s.Store.Accounts(), nil }

func (s *Server) PutAccount(_ context.Context, config AccountConfig) (Account, error) {
	acct, err := s.Store.PutAccount(config)
	if err != nil {
		return Account{}, failed("PutAccount", err)
	}
	s.broadcast(EventChanged, EventData{Reason: "account"})
	return acct, nil
}

func (s *Server) AccountConfig(_ context.Context, account string) (AccountConfig, error) {
	out, err := accountSettings(s.Store, account)
	return out, failed("AccountConfig", err)
}

func (s *Server) DeleteAccount(_ context.Context, account string) error {
	if err := s.Store.DeleteAccount(account); err != nil {
		return failed("DeleteAccount", err)
	}
	s.broadcast(EventChanged, EventData{Reason: "account"})
	return nil
}

func (s *Server) TestAccount(_ context.Context, request ProbeRequest) (ProbeResult, error) {
	if e := request.Account; e != nil {
		cfg, err := s.editedConfig(*e)
		if err != nil {
			return ProbeResult{}, failed("TestAccount", err)
		}
		request.Protocol, request.Host, request.TLSMode = cfg.Protocol, cfg.Incoming().Host, string(cfg.IncomingTLS())
		if request.User == "" {
			request.User = cfg.Incoming().User
		}
	}
	return ProbeAccount(request), nil
}

func (s *Server) ProbeHosts(_ context.Context, request ProbeRequest) (ProbeResult, error) {
	return ProbeAccount(request), nil
}

func (s *Server) GuessHosts(_ context.Context, address string) (GuessedHosts, error) {
	return GuessMailHosts(address), nil
}

func (s *Server) DiscoverHosts(ctx context.Context, address string) (Discovery, error) {
	return DiscoverAccount(ctx, address), nil
}

func (s *Server) StartOAuth(_ context.Context, request OAuthRequest) (OAuthStart, error) {
	out, err := s.oauth.start(request)
	return out, failed("StartOAuth", err)
}

func (s *Server) PollOAuth(_ context.Context, session string) (OAuthPoll, error) {
	poll, err := s.oauth.poll(session)
	if err != nil {
		return poll, failed("PollOAuth", err)
	}
	if poll.Done && poll.Error == "" {
		if cfg, ok := s.oauth.takeConfig(session); ok {
			acct, err := s.Store.PutAccount(cfg)
			if err != nil {
				return OAuthPoll{}, failed("PollOAuth", err)
			}
			poll.Account = acct
			s.broadcast(EventChanged, EventData{Reason: "account"})
		}
	}
	return poll, nil
}

func (s *Server) CancelOAuth(_ context.Context, session string) error {
	s.oauth.cancel(session)
	return nil
}

// ---------------------------------------------------------------- folders

func (s *Server) Folders(_ context.Context, account string) ([]Folder, error) {
	return s.Store.ListFolders(account), nil
}

func (s *Server) VirtualFolders(context.Context) ([]Folder, error) {
	out := s.Store.VirtualFolders()
	if out == nil {
		out = []Folder{}
	}
	return out, nil
}

func (s *Server) Folder(_ context.Context, folder FolderID) (Folder, error) {
	f, ok := s.Store.GetFolder(folder)
	if !ok {
		return Folder{}, failed("Folder", fmt.Errorf("mail: no folder %s", folder))
	}
	return f, nil
}

func (s *Server) CreateFolder(_ context.Context, request FolderCreate) (Folder, error) {
	f, err := s.Store.CreateFolder(request.AccountID, request.Name, request.Parent)
	if err != nil {
		return Folder{}, failed("CreateFolder", err)
	}
	s.broadcast(EventChanged, EventData{FolderID: f.ID, Reason: "create-folder"})
	return f, nil
}

func (s *Server) DeleteFolder(_ context.Context, folder FolderID) error {
	if err := s.Store.DeleteFolder(folder); err != nil {
		return failed("DeleteFolder", err)
	}
	s.broadcast(EventChanged, EventData{FolderID: folder, Reason: "folder"})
	return nil
}

func (s *Server) RenameFolder(_ context.Context, request FolderRename) (Folder, error) {
	f, err := s.Store.RenameFolder(request.FolderID, request.Name)
	if err != nil {
		return Folder{}, failed("RenameFolder", err)
	}
	s.broadcast(EventChanged, EventData{FolderID: request.FolderID, Reason: "folder"})
	return f, nil
}

func (s *Server) MoveFolder(_ context.Context, request FolderMove) (Folder, error) {
	f, err := s.Store.MoveFolder(request.FolderID, request.Parent)
	if err != nil {
		return Folder{}, failed("MoveFolder", err)
	}
	s.broadcast(EventChanged, EventData{FolderID: request.FolderID, Reason: "folder"})
	return f, nil
}

func (s *Server) CompactFolder(_ context.Context, folder FolderID) error {
	if ls, ok := s.local(); ok {
		if err := ls.CompactFolder(folder); err != nil {
			return failed("CompactFolder", err)
		}
	}
	s.broadcast(EventChanged, EventData{FolderID: folder, Reason: "folder"})
	return nil
}

func (s *Server) MarkFolderRead(_ context.Context, folder FolderID) error {
	if err := s.Store.MarkFolderRead(folder); err != nil {
		return failed("MarkFolderRead", err)
	}
	s.broadcast(EventChanged, EventData{FolderID: folder, Reason: "flags"})
	return nil
}

func (s *Server) FocusFolder(_ context.Context, folder FolderID) error {
	if ls, ok := s.local(); ok {
		ls.Focus(folder)
	}
	return nil
}

func (s *Server) Unread(_ context.Context, folder FolderID) (int, error) {
	if folder == "" {
		return s.Store.UnreadTotal(), nil
	}
	return s.Store.Unread(folder), nil
}

func (s *Server) UnreadAll(context.Context) (UnreadCounts, error) {
	counts := map[FolderID]int{}
	for _, a := range s.Store.Accounts() {
		for _, f := range s.Store.ListFolders(a.ID) {
			counts[f.ID] = s.Store.Unread(f.ID)
		}
	}
	for _, f := range s.Store.VirtualFolders() {
		counts[f.ID] = s.Store.Unread(f.ID)
	}
	return UnreadCounts{Counts: counts, Total: s.Store.UnreadTotal()}, nil
}

// ---------------------------------------------------------------- reading

func (s *Server) Messages(_ context.Context, request MessageList) (iter.Seq2[Message, error], error) {
	var all []Message
	switch ls, ok := s.local(); {
	case request.Filter != nil && ok:
		all = ls.ListMatching(request.FolderID, *request.Filter)
	case request.Filter != nil:
		for _, m := range s.Store.ListMessages(request.FolderID) {
			if request.Filter.Match(m) {
				all = append(all, m)
			}
		}
	default:
		all = s.Store.ListMessages(request.FolderID)
	}
	return rows(listRows(s.withoutHeld(all))), nil
}

func (s *Server) Search(_ context.Context, request MessageSearch) (iter.Seq2[Message, error], error) {
	found := s.Store.Search(SearchQuery{AccountID: request.AccountID, Folder: request.FolderID, Filter: request.Filter})
	return rows(listRows(s.withoutHeld(found))), nil
}

func (s *Server) SearchServer(_ context.Context, request ServerSearch) (iter.Seq2[Message, error], error) {
	ls, ok := s.local()
	if !ok {
		return rows([]Message{}), nil
	}
	found, err := ls.SearchServer(request.FolderID, request.Query)
	if len(found) == 0 && err != nil {
		return nil, failed("SearchServer", err)
	}
	// What was found is worth showing even when a folder could not be
	// searched.
	return rows(listRows(s.withoutHeld(found))), nil
}

func (s *Server) Message(_ context.Context, message MessageID) (Message, error) {
	m, ok := s.Store.GetMessage(message)
	if !ok {
		return Message{}, failed("Message", fmt.Errorf("mail: no message %s", message))
	}
	return fullMessage(m), nil
}

func (s *Server) Source(_ context.Context, message MessageID) (protocol.Buffer, error) {
	raw, err := s.Store.GetRaw(message)
	if err != nil {
		return protocol.Buffer{}, failed("Source", err)
	}
	return protocol.BufferOf([]byte(rawAsText(raw))), nil
}

func (s *Server) Raw(_ context.Context, message MessageID) (protocol.Buffer, error) {
	raw, err := s.Store.GetRaw(message)
	if err != nil {
		return protocol.Buffer{}, failed("Raw", err)
	}
	return protocol.BufferOf(raw), nil
}

func (s *Server) Part(_ context.Context, request PartRequest) (PartData, error) {
	p, err := s.Store.GetPart(request.ID, request.PartID)
	if err != nil {
		return PartData{}, failed("Part", err)
	}
	p.Data = nil // PartBytes carries them, outside JSON
	return p, nil
}

func (s *Server) PartBytes(_ context.Context, request PartRequest) (protocol.Buffer, error) {
	p, err := s.Store.GetPart(request.ID, request.PartID)
	if err != nil {
		return protocol.Buffer{}, failed("PartBytes", err)
	}
	return protocol.BufferOf(p.Data), nil
}

func (s *Server) OpenPart(_ context.Context, request PartRequest) (PartData, error) {
	p, err := s.Store.OpenPart(request.ID, request.PartID)
	if err != nil {
		return PartData{}, failed("OpenPart", err)
	}
	p.Data = nil
	return p, nil
}

func (s *Server) InlineImages(_ context.Context, message MessageID) (iter.Seq2[InlineImage, error], error) {
	raw, err := s.Store.GetRaw(message)
	if err != nil {
		return nil, failed("InlineImages", err)
	}
	return rows(InlineImages(raw)), nil
}

func (s *Server) FetchImages(ctx context.Context, urls []string) (iter.Seq2[RemoteImage, error], error) {
	if ex := asExtra(s.Store); ex != nil && !ex.Online() {
		return nil, failed("FetchImages", errors.New("mail: working offline — images are not fetched"))
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	return rows(FetchRemoteImages(ctx, urls)), nil
}

func (s *Server) RemoteImageSenders(context.Context) ([]string, error) {
	out := []string{}
	if ex := asExtra(s.Store); ex != nil {
		if senders := ex.RemoteImageSenders(); senders != nil {
			out = senders
		}
	}
	return out, nil
}

func (s *Server) AllowRemoteImages(_ context.Context, request ImageSender) error {
	ex := asExtra(s.Store)
	if ex == nil {
		return failed("AllowRemoteImages", errors.New("mail: not supported"))
	}
	return failed("AllowRemoteImages", ex.AllowRemoteImages(request.Address, request.Allow))
}

// ---------------------------------------------------------------- changing

func (s *Server) SetFlags(_ context.Context, request FlagChange) error {
	patch := request.Patch
	patch.Answered, patch.Forwarded = nil, nil // the daemon's own, when a reply or forward goes
	if err := s.Store.SetFlags(request.ID, patch); err != nil {
		return failed("SetFlags", err)
	}
	if f, ok := messageFolder(s.Store, request.ID); ok {
		s.broadcast(EventChanged, EventData{FolderID: f, Reason: "flags"})
	}
	return nil
}

func (s *Server) Move(_ context.Context, request MessageMove) error {
	if err := s.Store.Move(request.IDs, request.Dest); err != nil {
		return failed("Move", err)
	}
	s.broadcast(EventChanged, EventData{FolderID: request.Dest, Reason: "move"})
	return nil
}

func (s *Server) Delete(_ context.Context, messages []MessageID) error {
	if err := s.Store.Delete(messages); err != nil {
		return failed("Delete", err)
	}
	s.broadcast(EventChanged, EventData{Reason: "delete"})
	return nil
}

func (s *Server) Append(_ context.Context, request MessageAppend) (MessageID, error) {
	id, err := s.Store.Append(request.FolderID, request.Message)
	if err != nil {
		return "", failed("Append", err)
	}
	s.broadcast(EventChanged, EventData{FolderID: request.FolderID, Reason: "append"})
	return id, nil
}

func (s *Server) Update(_ context.Context, request MessageUpdate) error {
	if err := s.Store.Update(request.ID, request.Message); err != nil {
		return failed("Update", err)
	}
	s.broadcast(EventChanged, EventData{Reason: "update"})
	return nil
}

func (s *Server) Fetch(_ context.Context, account string) (int, error) {
	n, err := s.Store.Fetch(account)
	if err != nil {
		return 0, failed("Fetch", err)
	}
	s.broadcast(EventFetched, EventData{AccountID: account, Count: n})
	s.maybeNotify(account, n)
	return n, nil
}

func (s *Server) Sync(_ context.Context, account string) (SyncResult, error) {
	r, err := s.Store.Sync(account)
	if err != nil {
		return SyncResult{}, failed("Sync", err)
	}
	s.broadcast(EventSynced, EventData{AccountID: account, Count: r.New, Reason: "sync"})
	s.broadcast(EventFetched, EventData{AccountID: account, Count: r.New})
	s.maybeNotify(account, r.New)
	return r, nil
}

func (s *Server) SetOnline(_ context.Context, online bool) (int, error) {
	ex := asExtra(s.Store)
	if ex == nil {
		return 0, nil
	}
	ex.SetOnline(online)
	if !online {
		return 0, nil
	}
	n, err := ex.FlushOutbox()
	return n, failed("SetOnline", err)
}

func (s *Server) Outbox(context.Context) ([]OutboxOp, error) {
	if ex := asExtra(s.Store); ex != nil {
		if out := ex.ListOutbox(); out != nil {
			return out, nil
		}
	}
	return []OutboxOp{}, nil
}

func (s *Server) FlushOutbox(context.Context) (int, error) {
	ex := asExtra(s.Store)
	if ex == nil {
		return 0, nil
	}
	n, err := ex.FlushOutbox()
	return n, failed("FlushOutbox", err)
}

func (s *Server) ApplyRules(_ context.Context, folder FolderID) (int, error) {
	n, err := s.Store.ApplyRules(folder)
	if err != nil {
		return 0, failed("ApplyRules", err)
	}
	s.broadcast(EventChanged, EventData{FolderID: folder, Reason: "filters"})
	return n, nil
}

// ---------------------------------------------------------------- writing

func (s *Server) Send(_ context.Context, message Compose, attachments protocol.Buffer) (Sent, error) {
	data := attachments.Bytes()
	for i := range message.Attachments {
		size := message.Attachments[i].Size
		if size < 0 || size > len(data) {
			return Sent{}, failed("Send", fmt.Errorf("mail: attachment %d is %d bytes, %d left in the buffer", i+1, size, len(data)))
		}
		message.Attachments[i].Data, data = data[:size:size], data[size:]
	}
	if len(data) != 0 {
		return Sent{}, failed("Send", fmt.Errorf("mail: %d bytes in the buffer belong to no attachment", len(data)))
	}
	out, err := s.send(message)
	return out, failed("Send", err)
}

func (s *Server) SaveDraft(_ context.Context, message Compose) (Sent, error) {
	out, err := s.saveDraft(message)
	return out, failed("SaveDraft", err)
}

func (s *Server) SuggestContacts(_ context.Context, request ContactQuery) ([]Contact, error) {
	out := s.Store.SuggestContacts(request.Query, request.Limit)
	if out == nil {
		out = []Contact{}
	}
	return out, nil
}

func (s *Server) Identities(_ context.Context, account string) ([]Identity, error) {
	out := s.Store.Identities(account)
	if out == nil {
		out = []Identity{}
	}
	return out, nil
}

func (s *Server) PutIdentity(_ context.Context, identity Identity) (Identity, error) {
	out, err := s.Store.PutIdentity(identity)
	if err != nil {
		return Identity{}, failed("PutIdentity", err)
	}
	s.broadcast(EventChanged, EventData{Reason: "identity"})
	return out, nil
}

func (s *Server) DeleteIdentity(_ context.Context, identity string) error {
	return failed("DeleteIdentity", s.Store.DeleteIdentity(identity))
}

func (s *Server) SigningKeys(_ context.Context, from string) (SigningKeys, error) {
	if ls, ok := s.local(); ok {
		return ls.SigningKeys(from), nil
	}
	return SigningKeys{}, nil
}

func (s *Server) Invite(_ context.Context, message MessageID) (*Invite, error) {
	out, err := s.invite(message)
	return out, failed("Invite", err)
}

func (s *Server) AnswerInvite(_ context.Context, answer InviteReply) (Invite, error) {
	out, err := s.replyInvite(answer.ID, InviteAnswer{PartStat: answer.PartStat, Comment: answer.Comment,
		NoSend: answer.NoSend, IdentityID: answer.IdentityID})
	return out, failed("AnswerInvite", err)
}

// ---------------------------------------------------------------- security

func (s *Server) MessageSecurity(_ context.Context, request SecurityRequest) (MessageSecurity, error) {
	if ls, ok := s.local(); ok {
		out, err := ls.MessageSecurity(request.ID, request.Decrypt)
		return out, failed("MessageSecurity", err)
	}
	raw, err := s.Store.GetRaw(request.ID)
	if err != nil {
		return MessageSecurity{}, failed("MessageSecurity", err)
	}
	return MessageSecurityOf(raw), nil
}

func (s *Server) SenderCheck(_ context.Context, message MessageID) (SenderCheck, error) {
	if ls, ok := s.local(); ok {
		out, err := ls.SenderCheck(message)
		return out, failed("SenderCheck", err)
	}
	return SenderCheck{Auth: AuthNone}, nil // the demo: nobody to check against
}

func (s *Server) SecurityReport(_ context.Context, message MessageID) (SecurityReport, error) {
	if ls, ok := s.local(); ok {
		out, err := ls.SecurityReport(message)
		return out, failed("SecurityReport", err)
	}
	raw, err := s.Store.GetRaw(message)
	if err != nil {
		return SecurityReport{}, failed("SecurityReport", err)
	}
	return SecurityReportOf(raw), nil // the demo: no provider to tell by
}

func (s *Server) CheckDomain(_ context.Context, domain string) (DomainReport, error) {
	return CheckDomain(domain), nil
}

// keys is the store that keeps keys, and the format's check.
func (s *Server) keys(method, format string) (*LocalStore, error) {
	ls, ok := s.local()
	if !ok {
		return nil, failed(method, errors.New("mail: this store keeps no keys"))
	}
	if format != "" && !validFormat(format) {
		return nil, failed(method, fmt.Errorf("mail: no key format %q", format))
	}
	return ls, nil
}

func (s *Server) OwnKeys(context.Context) (OwnKeys, error) {
	if ls, ok := s.local(); ok {
		return ls.OwnKeys(), nil
	}
	return OwnKeys{}, nil
}

func (s *Server) MakePGPKey(_ context.Context, address string) (OwnKeys, error) {
	ls, err := s.keys("MakePGPKey", "")
	if err != nil {
		return OwnKeys{}, err
	}
	out, err := ls.MakePGPKey(address)
	return out, failed("MakePGPKey", err)
}

func (s *Server) ImportSMIME(_ context.Context, request SMIMEImport) (OwnKeys, error) {
	defer clear(request.Password)
	ls, err := s.keys("ImportSMIME", "")
	if err != nil {
		return OwnKeys{}, err
	}
	out, err := ls.ImportSMIME(request.PKCS12, request.Password)
	return out, failed("ImportSMIME", err)
}

func (s *Server) KeysView(_ context.Context, format string) (KeysView, error) {
	if _, ok := s.local(); !ok {
		return KeysView{Why: "the demo keeps no keys"}, nil
	}
	ls, err := s.keys("KeysView", format)
	if err != nil {
		return KeysView{}, err
	}
	return ls.KeysView(format), nil
}

func (s *Server) UseKeys(_ context.Context, request KeysRequest) error {
	defer clear(request.Passphrase)
	ls, err := s.keys("UseKeys", request.Format)
	if err != nil {
		return err
	}
	return failed("UseKeys", ls.UseKeys(request.Format, request.Store, string(request.Passphrase), request.Vault))
}

func (s *Server) UnlockKeys(_ context.Context, request KeysRequest) error {
	defer clear(request.Passphrase)
	ls, err := s.keys("UnlockKeys", request.Format)
	if err != nil {
		return err
	}
	return failed("UnlockKeys", ls.UnlockKeys(request.Format, string(request.Passphrase)))
}

func (s *Server) ImportKeys(_ context.Context, request KeysRequest) (int, error) {
	defer clear(request.Passphrase)
	ls, err := s.keys("ImportKeys", request.Format)
	if err != nil {
		return 0, err
	}
	n, err := ls.ImportKeys(request.Format, request.Data, request.Passphrase)
	return n, failed("ImportKeys", err)
}

func (s *Server) RemoveKey(_ context.Context, request KeysRequest) error {
	ls, err := s.keys("RemoveKey", request.Format)
	if err != nil {
		return err
	}
	return failed("RemoveKey", ls.RemoveKey(request.Format, request.ID, request.Own))
}

func (s *Server) KeyBackup(_ context.Context, request KeysRequest) (KeyBackup, error) {
	defer clear(request.Passphrase)
	ls, err := s.keys("KeyBackup", request.Format)
	if err != nil {
		return KeyBackup{}, err
	}
	var out KeyBackup
	out.Data, out.Name, err = ls.KeyBackup(request.Format, request.ID, request.Passphrase)
	return out, failed("KeyBackup", err)
}

// ---------------------------------------------------------------- secrets

func (s *Server) SecretsStatus(context.Context) (SecretsStatus, error) {
	if ls, ok := s.local(); ok {
		return ls.SecretsStatus(), nil
	}
	return SecretsStatus{}, nil
}

// secrets runs a change of where the secrets are kept, and says where they
// are now.
func (s *Server) secrets(method string, change func(ls *LocalStore) error) (SecretsStatus, error) {
	ls, ok := s.local()
	if !ok {
		return SecretsStatus{}, failed(method, errors.New("mail: this store keeps no secrets"))
	}
	if err := change(ls); err != nil {
		return SecretsStatus{}, failed(method, err)
	}
	return ls.SecretsStatus(), nil
}

func (s *Server) UseSecrets(_ context.Context, request SecretsRequest) (SecretsStatus, error) {
	return s.secrets("UseSecrets", func(ls *LocalStore) error {
		return ls.UseStoreIn(request.Store, request.Passphrase, request.Vault)
	})
}

func (s *Server) UnlockSecrets(_ context.Context, request SecretsRequest) (SecretsStatus, error) {
	return s.secrets("UnlockSecrets", func(ls *LocalStore) error { return ls.UnlockSecrets(request.Passphrase) })
}

func (s *Server) ChangePassphrase(_ context.Context, request SecretsRequest) (SecretsStatus, error) {
	return s.secrets("ChangePassphrase", func(ls *LocalStore) error {
		return ls.ChangePassphrase(request.Passphrase, request.Next)
	})
}

func (s *Server) ResetVault(context.Context) (SecretsStatus, error) {
	return s.secrets("ResetVault", func(ls *LocalStore) error { return ls.ResetVault() })
}

// ---------------------------------------------------------------- organising

func (s *Server) Tags(context.Context) ([]Tag, error) {
	out := s.Store.ListTags()
	if out == nil {
		out = []Tag{}
	}
	return out, nil
}

func (s *Server) PutTag(_ context.Context, tag Tag) (Tag, error) {
	out, err := s.Store.PutTag(tag)
	if err != nil {
		return Tag{}, failed("PutTag", err)
	}
	s.broadcast(EventChanged, EventData{Reason: "tags"})
	return out, nil
}

func (s *Server) DeleteTag(_ context.Context, name string) error {
	if err := s.Store.DeleteTag(name); err != nil {
		return failed("DeleteTag", err)
	}
	s.broadcast(EventChanged, EventData{Reason: "tags"})
	return nil
}

func (s *Server) Rules(context.Context) ([]FilterRule, error) {
	out := s.Store.ListRules()
	if out == nil {
		out = []FilterRule{}
	}
	return out, nil
}

func (s *Server) PutRule(_ context.Context, rule FilterRule) (FilterRule, error) {
	out, err := s.Store.PutRule(rule)
	return out, failed("PutRule", err)
}

func (s *Server) DeleteRule(_ context.Context, rule string) error {
	return failed("DeleteRule", s.Store.DeleteRule(rule))
}

func (s *Server) SmartFolders(context.Context) ([]SmartFolder, error) {
	if ex := asExtra(s.Store); ex != nil {
		if out := ex.ListSmartFolders(); out != nil {
			return out, nil
		}
	}
	return []SmartFolder{}, nil
}

func (s *Server) PutSmartFolder(_ context.Context, folder SmartFolder) (SmartFolder, error) {
	ex := asExtra(s.Store)
	if ex == nil {
		return SmartFolder{}, failed("PutSmartFolder", errors.New("mail: smart folders not supported"))
	}
	out, err := ex.PutSmartFolder(folder)
	if err != nil {
		return SmartFolder{}, failed("PutSmartFolder", err)
	}
	s.broadcast(EventChanged, EventData{Reason: "smart"})
	return out, nil
}

func (s *Server) DeleteSmartFolder(_ context.Context, folder string) error {
	if ex := asExtra(s.Store); ex != nil {
		return failed("DeleteSmartFolder", ex.DeleteSmartFolder(folder))
	}
	return nil
}

func (s *Server) MuteThread(_ context.Context, request ThreadMute) error {
	ex := asExtra(s.Store)
	if ex == nil {
		return failed("MuteThread", errors.New("mail: mute not supported"))
	}
	return failed("MuteThread", ex.MuteThread(request.ThreadID, request.Muted))
}

func (s *Server) MutedThreads(context.Context) ([]string, error) {
	if ex := asExtra(s.Store); ex != nil {
		if out := ex.MutedThreads(); out != nil {
			return out, nil
		}
	}
	return []string{}, nil
}

func (s *Server) VIPs(context.Context) ([]VIP, error) {
	if ex := asExtra(s.Store); ex != nil {
		if out := ex.ListVIPs(); out != nil {
			return out, nil
		}
	}
	return []VIP{}, nil
}

func (s *Server) PutVIP(_ context.Context, vip VIP) (VIP, error) {
	ex := asExtra(s.Store)
	if ex == nil {
		return VIP{}, failed("PutVIP", errors.New("mail: VIP not supported"))
	}
	out, err := ex.PutVIP(vip)
	if err != nil {
		return VIP{}, failed("PutVIP", err)
	}
	s.broadcast(EventChanged, EventData{Reason: "vip"})
	return out, nil
}

func (s *Server) DeleteVIP(_ context.Context, address string) error {
	if ex := asExtra(s.Store); ex != nil {
		return failed("DeleteVIP", ex.DeleteVIP(address))
	}
	return nil
}

func (s *Server) NotifyPrefs(context.Context) (NotifyPrefs, error) {
	if ex := asExtra(s.Store); ex != nil {
		return ex.NotifyPrefs(), nil
	}
	return NotifyPrefs{}, nil
}

func (s *Server) PutNotifyPrefs(_ context.Context, prefs NotifyPrefs) (NotifyPrefs, error) {
	if ex := asExtra(s.Store); ex != nil {
		return ex.PutNotifyPrefs(prefs), nil
	}
	return prefs, nil
}

func (s *Server) SetSenderCategory(_ context.Context, request SenderCategory) error {
	ex := asExtra(s.Store)
	if ex == nil {
		return failed("SetSenderCategory", errors.New("mail: categories not supported"))
	}
	return failed("SetSenderCategory", ex.SetSenderCategory(request.Address, request.Category))
}

func (s *Server) SenderCategories(context.Context) ([]SenderCat, error) {
	if ex := asExtra(s.Store); ex != nil {
		if out := ex.ListSenderCategories(); out != nil {
			return out, nil
		}
	}
	return []SenderCat{}, nil
}

// ---------------------------------------------------------------- importing

func (s *Server) ImportScan(context.Context) ([]ImportSource, error) { return ScanImportSources(), nil }

func (s *Server) ImportScanPath(_ context.Context, path string) (ImportSource, error) {
	out, err := ScanPath(path)
	return out, failed("ImportScanPath", err)
}

func (s *Server) ImportMail(_ context.Context, stores []LocalMailStore) (ImportResult, error) {
	r, err := s.Store.ImportLocalMail(stores)
	if err != nil {
		return ImportResult{}, failed("ImportMail", err)
	}
	s.broadcast(EventChanged, EventData{Reason: "import"})
	return r, nil
}

func (s *Server) ImportContacts(_ context.Context, contacts []Contact) (int, error) {
	ci, ok := s.Store.(interface{ ImportContacts([]Contact) int })
	if !ok {
		return 0, failed("ImportContacts", errors.New("mail: this store keeps no address book"))
	}
	return ci.ImportContacts(contacts), nil
}

func (s *Server) ImportFilters(_ context.Context, sets []FilterSet) (FilterImport, error) {
	ls, ok := s.local()
	if !ok {
		return FilterImport{}, failed("ImportFilters", errors.New("mail: this store takes no filters"))
	}
	return ls.ImportFilters(sets), nil
}

// ---------------------------------------------------------------- the work behind the calls

// cachedMessager is a Store that can answer from its cache alone. GetMessage
// on LocalStore downloads a body it does not have, which is what a preview
// wants and not what a flag change needs to learn which folder to announce.
type cachedMessager interface {
	CachedMessage(id MessageID) (Message, bool)
}

// messageFolder is the folder id is in, without network I/O where the store
// allows it.
func messageFolder(st Store, id MessageID) (FolderID, bool) {
	if c, ok := st.(cachedMessager); ok {
		m, ok := c.CachedMessage(id)
		return m.Folder, ok
	}
	m, ok := st.GetMessage(id)
	return m.Folder, ok
}

func (s *Server) maybeNotify(accountID string, n int) {
	if n <= 0 {
		return
	}
	ex := asExtra(s.Store)
	if ex == nil {
		return
	}
	p := ex.NotifyPrefs()
	if !p.Enabled {
		return
	}
	title, body := FormatNewMailNotice(s.Store, accountID, n, p.VIPOnly)
	vip := p.VIPOnly
	if p.Desktop && s.clientCount() == 0 {
		notifyDesktop(title, body)
	}
	s.broadcast(EventNotify, EventData{AccountID: accountID, Count: n, Title: title, Body: body, VIP: vip})
}

func (s *Server) send(p Compose) (Sent, error) {
	accountID := p.AccountID
	var ident Identity
	if p.IdentityID != "" {
		for _, id := range s.Store.Identities("") {
			if id.ID == p.IdentityID {
				ident = id
				if id.AccountID != "" {
					accountID = id.AccountID
				}
				break
			}
		}
	}
	if ident.ID == "" {
		ids := s.Store.Identities(accountID)
		for _, id := range ids {
			if id.Default || ident.ID == "" {
				ident = id
			}
		}
	}
	msg := p.Message
	if msg.From == "" && ident.Address != "" {
		msg.From = ident.DisplayFrom()
	}
	if ident.Signature != "" && !msg.SignatureInBody && !strings.Contains(msg.Body, ident.Signature) {
		msg.Body = strings.TrimRight(msg.Body, "\n") + "\n\n-- \n" + ident.Signature + "\n"
	}
	msg.IdentityID = ident.ID
	msg.Read = true
	// Attachments arrive as bytes from the UI. The daemon deliberately does
	// not read arbitrary paths on behalf of a client: that turned the socket
	// into a file-exfiltration primitive.
	var files []AttachedFile
	for _, f := range p.Attachments {
		name := AttachFileName(f.Name)
		if name == "attachment" && f.Name != "" {
			name = AttachFileName(filepath.Base(f.Name))
		}
		mimeType := f.MIME
		if mimeType == "" {
			mimeType = guessMIME(name)
		}
		files = append(files, AttachedFile{Name: name, MIME: mimeType, Data: f.Data})
		msg.HasAttach = true
		msg.Attachments = append(msg.Attachments, name)
	}
	if ls, ok := s.local(); ok && ls.hasConfiguredAccounts() {
		id, err := ls.SendViaSMTP(accountID, ident.ID, msg, files)
		var queued *QueuedError
		if err != nil && !errors.As(err, &queued) {
			return Sent{}, err
		}
		// Sent, or safely in the Outbox: either way the draft is done.
		if p.ID != "" {
			_ = s.Store.Delete([]MessageID{p.ID})
		}
		s.markAnswered(accountID, msg.InReplyTo)
		s.markForwarded(p.ForwardOf)
		s.broadcast(EventChanged, EventData{Reason: "send"})
		r := Sent{ID: id}
		if queued != nil {
			r.Queued = queued.Reason
		}
		return r, nil
	}
	sent, ok := specialFolder(s.Store, accountID, FolderSent)
	if !ok {
		return Sent{}, fmt.Errorf("mail: no Sent folder for %s", accountID)
	}
	id, err := s.Store.Append(sent.ID, msg)
	if err != nil {
		return Sent{}, err
	}
	if p.ID != "" {
		_ = s.Store.Delete([]MessageID{p.ID})
	}
	s.markAnswered(accountID, msg.InReplyTo)
	s.markForwarded(p.ForwardOf)
	s.broadcast(EventChanged, EventData{FolderID: sent.ID, Reason: "send"})
	return Sent{ID: id}, nil
}

// markAnswered sets \Answered on the message a reply answers — here and on
// the server, where other clients show it too.
func (s *Server) markAnswered(accountID, inReplyTo string) {
	id := strings.TrimSpace(inReplyTo)
	if id == "" {
		return
	}
	for _, m := range s.Store.Search(SearchQuery{AccountID: accountID}) {
		if strings.TrimSpace(m.RFCMessageID) == id && !m.Answered {
			_ = s.Store.SetFlags(m.ID, FlagPatch{Answered: BoolPtr(true)})
			return
		}
	}
}

// markForwarded marks the message a sent message forwarded, here and on
// the server.
func (s *Server) markForwarded(id MessageID) {
	if id == "" {
		return
	}
	if m, ok := s.Store.GetMessage(id); ok && !m.Forwarded {
		_ = s.Store.SetFlags(id, FlagPatch{Forwarded: BoolPtr(true)})
	}
}

func (s *Server) saveDraft(p Compose) (Sent, error) {
	drafts, ok := specialFolder(s.Store, p.AccountID, FolderDrafts)
	if !ok {
		return Sent{}, fmt.Errorf("mail: no Drafts folder for %s", p.AccountID)
	}
	msg := p.Message
	msg.Read = true
	if p.ID != "" {
		id := p.ID
		if ls, ok := s.local(); ok {
			// Replacing the server's copy gives the draft a new UID, and so
			// a new id, which the Write window must save to next time.
			next, err := ls.update(p.ID, msg)
			if err != nil {
				return Sent{}, err
			}
			id = next
		} else if err := s.Store.Update(p.ID, msg); err != nil {
			return Sent{}, err
		}
		s.broadcast(EventChanged, EventData{FolderID: drafts.ID, Reason: "draft"})
		return Sent{ID: id}, nil
	}
	id, err := s.Store.Append(drafts.ID, msg)
	if err != nil {
		return Sent{}, err
	}
	s.broadcast(EventChanged, EventData{FolderID: drafts.ID, Reason: "draft"})
	return Sent{ID: id}, nil
}

func specialFolder(store Store, accountID string, kind FolderKind) (Folder, bool) {
	for _, f := range store.ListFolders(accountID) {
		if f.Kind == kind && f.Parent == "" {
			return f, true
		}
	}
	return Folder{}, false
}
