package mailcore

import (
	"context"
	"iter"

	"goframework.io/app-spec/protocol"
)

// Mail is the contract between comms-maild, which owns the mail on this
// machine (the accounts, the cache, the servers, the secrets), and its
// front ends (the desktop, terminal and web UIs), which show it and pass on
// what the person does. comms-maild offers it over goframework's
// application protocol (goframework.io/app-spec): on its Unix socket for
// the user's own programs, and on a WebSocket on the loopback interface for
// comms-mail-wui, with the token in the token file beside the socket.
//
// Every change a front end makes is a call, and every front end hears of it
// through the same events (MailEvents), so two of them open at once agree.
//
// It lives in mailcore, beside the types it carries and the Server that
// implements it: a package of its own would import mailcore for the types
// and mailcore would import it for the Server.
//
// The stubs are generated, the Go one and the method table beside this
// file, the web UI's TypeScript into mailwui/web/src:
//
//	go generate ./mailcore
type Mail interface {
	// Ping answers when the daemon is there.
	Ping(ctx context.Context) error
	// Status is what a status bar shows: the backend, online or not,
	// what waits in the Outbox, the store's health.
	Status(ctx context.Context) (DaemonStatus, error)

	// Accounts are the accounts, without their secrets.
	Accounts(ctx context.Context) ([]Account, error)
	// PutAccount adds or changes an account; a password left empty keeps
	// the one saved.
	PutAccount(ctx context.Context, config AccountConfig) (Account, error)
	// AccountConfig is an account's settings, to edit them: everything but
	// its passwords.
	AccountConfig(ctx context.Context, account string) (AccountConfig, error)
	// EditAccount keeps what an account form holds: a new account when ID
	// is empty, else the account changed as EditedAccount says.
	EditAccount(ctx context.Context, edit AccountEdit) (Account, error)
	// DeleteAccount forgets an account and its cache.
	DeleteAccount(ctx context.Context, account string) error
	// TestAccount tries the settings given, without keeping them.
	TestAccount(ctx context.Context, request ProbeRequest) (ProbeResult, error)
	// ProbeHosts finds the servers that answer for an address.
	ProbeHosts(ctx context.Context, request ProbeRequest) (ProbeResult, error)
	// GuessHosts guesses an address's servers from its domain, without
	// asking the network.
	GuessHosts(ctx context.Context, address string) (GuessedHosts, error)
	// DiscoverHosts finds an address's servers: the providers known, the
	// provider's autoconfig, the domain's SRV records, then its MX and the
	// common names; never a server without TLS. For the person to confirm
	// or edit.
	DiscoverHosts(ctx context.Context, address string) (Discovery, error)
	// StartOAuth begins signing in with Google or Microsoft: the page to
	// open, or the code to type in.
	StartOAuth(ctx context.Context, request OAuthRequest) (OAuthStart, error)
	// PollOAuth says whether the sign-in is done; once it is, the account
	// is kept and returned.
	PollOAuth(ctx context.Context, session string) (OAuthPoll, error)
	// CancelOAuth gives up a sign-in.
	CancelOAuth(ctx context.Context, session string) error

	// Folders are an account's folders.
	Folders(ctx context.Context, account string) ([]Folder, error)
	// VirtualFolders are the Unified Inbox and the other folders across
	// accounts.
	VirtualFolders(ctx context.Context) ([]Folder, error)
	// Folder is one folder.
	Folder(ctx context.Context, folder FolderID) (Folder, error)
	// CreateFolder makes a folder, under Parent when given.
	CreateFolder(ctx context.Context, request FolderCreate) (Folder, error)
	// DeleteFolder removes a folder the user made.
	DeleteFolder(ctx context.Context, folder FolderID) error
	// RenameFolder renames a folder the user made.
	RenameFolder(ctx context.Context, request FolderRename) (Folder, error)
	// MoveFolder puts a folder the user made under another ("" the top).
	MoveFolder(ctx context.Context, request FolderMove) (Folder, error)
	// CompactFolder removes what is marked deleted, on the server.
	CompactFolder(ctx context.Context, folder FolderID) error
	// MarkFolderRead marks every message of a folder read.
	MarkFolderRead(ctx context.Context, folder FolderID) error
	// FocusFolder tells the daemon which folder is showing, so that its
	// changes arrive at once (IDLE), not at the next look.
	FocusFolder(ctx context.Context, folder FolderID) error
	// Unread is a folder's unread count; every folder's when "".
	Unread(ctx context.Context, folder FolderID) (int, error)
	// UnreadAll is every folder's unread count in one call.
	UnreadAll(ctx context.Context) (UnreadCounts, error)

	// Messages are a folder's messages as a list shows them (no bodies),
	// those Filter matches when it is given.
	Messages(ctx context.Context, request MessageList) (iter.Seq2[Message, error], error)
	// Search is the daemon's search of its cache.
	Search(ctx context.Context, request MessageSearch) (iter.Seq2[Message, error], error)
	// SearchServer asks the server which messages hold every word of
	// Query, in Folder or in every folder, bodies not downloaded included.
	SearchServer(ctx context.Context, request ServerSearch) (iter.Seq2[Message, error], error)
	// Message is one message with its text, for reading.
	Message(ctx context.Context, message MessageID) (Message, error)
	// Source is a message's raw source as text, for View Source.
	Source(ctx context.Context, message MessageID) (protocol.Buffer, error)
	// Raw is a message exactly as kept (an .eml's bytes).
	Raw(ctx context.Context, message MessageID) (protocol.Buffer, error)
	// Part is a part's description; PartBytes its bytes.
	Part(ctx context.Context, request PartRequest) (PartData, error)
	// PartBytes is a part's content, decoded.
	PartBytes(ctx context.Context, request PartRequest) (protocol.Buffer, error)
	// OpenPart writes a part to the cache and opens it with the desktop's
	// program; Opened says whether it could.
	OpenPart(ctx context.Context, request PartRequest) (PartData, error)
	// InlineImages are a message's images by Content-ID, for cid: links.
	InlineImages(ctx context.Context, message MessageID) (iter.Seq2[InlineImage, error], error)
	// FetchImages downloads remote images (public addresses only, bounded).
	FetchImages(ctx context.Context, urls []string) (iter.Seq2[RemoteImage, error], error)
	// RemoteImageSenders are the senders whose remote images load at once.
	RemoteImageSenders(ctx context.Context) ([]string, error)
	// AllowRemoteImages remembers or forgets such a sender.
	AllowRemoteImages(ctx context.Context, request ImageSender) error

	// SetFlags changes a message's read, starred and tags.
	SetFlags(ctx context.Context, request FlagChange) error
	// Move moves messages to a folder.
	Move(ctx context.Context, request MessageMove) error
	// Delete deletes messages (to the Trash, as the account says).
	Delete(ctx context.Context, messages []MessageID) error
	// Append puts a message into a folder.
	Append(ctx context.Context, request MessageAppend) (MessageID, error)
	// Update replaces a message (a draft).
	Update(ctx context.Context, request MessageUpdate) error
	// Fetch gets new mail for an account.
	Fetch(ctx context.Context, account string) (int, error)
	// Sync brings an account in step with its server ("" every account).
	Sync(ctx context.Context, account string) (SyncResult, error)
	// SetOnline works online (sending what waits) or offline.
	SetOnline(ctx context.Context, online bool) (int, error)
	// Outbox is what waits to be sent or done on the server.
	Outbox(ctx context.Context) ([]OutboxOp, error)
	// FlushOutbox tries what waits again.
	FlushOutbox(ctx context.Context) (int, error)
	// ApplyRules runs the filters on a folder (every Inbox when "").
	ApplyRules(ctx context.Context, folder FolderID) (int, error)

	// Remove moves or deletes messages once the undo window closes
	// (pending.go): every front end leaves them out of its lists meanwhile
	// and offers Undo. A removal waiting before it goes through now.
	Remove(ctx context.Context, removal Removal) (Pending, error)
	// Undo takes a waiting removal back ("" the newest); the store never
	// hears of it.
	Undo(ctx context.Context, pending string) (Pending, error)
	// Commit sends a waiting removal on now ("" every one) and says how it
	// went: for a front end closing.
	Commit(ctx context.Context, pending string) error
	// Pending are the removals waiting.
	Pending(ctx context.Context) ([]Pending, error)

	// Send sends a message, or keeps it in the Outbox (Queued says why).
	// The attachments' bytes come in the buffer, one after another, each
	// as long as its AttachedFile.Size: the daemon never opens a path a
	// front end names.
	Send(ctx context.Context, message Compose, attachments protocol.Buffer) (Sent, error)
	// SaveDraft keeps a draft; its ID changes when the server's copy is
	// replaced.
	SaveDraft(ctx context.Context, message Compose) (Sent, error)
	// Prepare starts a reply, a reply to all or a forward, as every front
	// end starts them: the recipients, Re: or Fwd:, the quote or the
	// forwarded text, the identity's signature, the threading headers.
	Prepare(ctx context.Context, request PrepareRequest) (Prepared, error)
	// SuggestContacts completes a recipient from the address book.
	SuggestContacts(ctx context.Context, request ContactQuery) ([]Contact, error)
	// Identities are an account's identities ("" every account's).
	Identities(ctx context.Context, account string) ([]Identity, error)
	// PutIdentity adds or changes an identity.
	PutIdentity(ctx context.Context, identity Identity) (Identity, error)
	// DeleteIdentity removes an identity.
	DeleteIdentity(ctx context.Context, identity string) error
	// SigningKeys says whether secretvault can sign as From.
	SigningKeys(ctx context.Context, from string) (SigningKeys, error)

	// Invite is the invitation a message carries, nil when none.
	Invite(ctx context.Context, message MessageID) (*Invite, error)
	// AnswerInvite answers an invitation, by mail to its organizer unless
	// told not to.
	AnswerInvite(ctx context.Context, answer InviteReply) (Invite, error)

	// MessageSecurity checks a signed or encrypted message, and decrypts
	// it when asked.
	MessageSecurity(ctx context.Context, request SecurityRequest) (MessageSecurity, error)
	// SenderCheck checks a message's sender.
	SenderCheck(ctx context.Context, message MessageID) (SenderCheck, error)
	// SecurityReport is a message's security report but for its signatures
	// and encryption.
	SecurityReport(ctx context.Context, message MessageID) (SecurityReport, error)
	// CheckDomain looks up what a domain publishes about its mail.
	CheckDomain(ctx context.Context, domain string) (DomainReport, error)

	// OwnKeys are your keys in secretvault, for each address.
	OwnKeys(ctx context.Context) (OwnKeys, error)
	// MakePGPKey has secretvault make an OpenPGP key for an address.
	MakePGPKey(ctx context.Context, address string) (OwnKeys, error)
	// ImportSMIME hands a .p12 file and its password to secretvault.
	ImportSMIME(ctx context.Context, request SMIMEImport) (OwnKeys, error)
	// KeysView is Settings › Security › Keys for a format.
	KeysView(ctx context.Context, format string) (KeysView, error)
	// UseKeys keeps a format's keys in another store.
	UseKeys(ctx context.Context, request KeysRequest) error
	// UnlockKeys opens where comms-mail keeps a format's keys, for this run.
	UnlockKeys(ctx context.Context, request KeysRequest) error
	// ImportKeys brings keys in; it says how many.
	ImportKeys(ctx context.Context, request KeysRequest) (int, error)
	// RemoveKey forgets a key.
	RemoveKey(ctx context.Context, request KeysRequest) error
	// KeyBackup is your key, locked with a passphrase, and its file name.
	KeyBackup(ctx context.Context, request KeysRequest) (KeyBackup, error)

	// SecretsStatus says where the secrets are kept and whether they can
	// be read now.
	SecretsStatus(ctx context.Context) (SecretsStatus, error)
	// UseSecrets moves every saved secret to another store.
	UseSecrets(ctx context.Context, request SecretsRequest) (SecretsStatus, error)
	// UnlockSecrets unlocks the store for this run of the daemon.
	UnlockSecrets(ctx context.Context, request SecretsRequest) (SecretsStatus, error)
	// ChangePassphrase locks the encrypted file with Next instead.
	ChangePassphrase(ctx context.Context, request SecretsRequest) (SecretsStatus, error)
	// ResetVault deletes every saved password and sign-in.
	ResetVault(ctx context.Context) (SecretsStatus, error)

	// Tags are the tags.
	Tags(ctx context.Context) ([]Tag, error)
	// PutTag adds or changes a tag.
	PutTag(ctx context.Context, tag Tag) (Tag, error)
	// DeleteTag removes a tag.
	DeleteTag(ctx context.Context, name string) error
	// Rules are the filters.
	Rules(ctx context.Context) ([]FilterRule, error)
	// PutRule adds or changes a filter.
	PutRule(ctx context.Context, rule FilterRule) (FilterRule, error)
	// DeleteRule removes a filter.
	DeleteRule(ctx context.Context, rule string) error
	// SmartFolders are the saved searches.
	SmartFolders(ctx context.Context) ([]SmartFolder, error)
	// PutSmartFolder adds or changes one.
	PutSmartFolder(ctx context.Context, folder SmartFolder) (SmartFolder, error)
	// DeleteSmartFolder removes one.
	DeleteSmartFolder(ctx context.Context, folder string) error
	// MuteThread mutes or unmutes a thread.
	MuteThread(ctx context.Context, request ThreadMute) error
	// MutedThreads are the muted threads.
	MutedThreads(ctx context.Context) ([]string, error)
	// VIPs are the people whose mail notifies.
	VIPs(ctx context.Context) ([]VIP, error)
	// PutVIP adds or changes one.
	PutVIP(ctx context.Context, vip VIP) (VIP, error)
	// DeleteVIP removes one.
	DeleteVIP(ctx context.Context, address string) error
	// NotifyPrefs are the notification settings every front end shares.
	NotifyPrefs(ctx context.Context) (NotifyPrefs, error)
	// PutNotifyPrefs changes them.
	PutNotifyPrefs(ctx context.Context, prefs NotifyPrefs) (NotifyPrefs, error)
	// SetSenderCategory files a sender under a category.
	SetSenderCategory(ctx context.Context, request SenderCategory) error
	// SenderCategories are the senders so filed.
	SenderCategories(ctx context.Context) ([]SenderCat, error)

	// ImportScan finds the mail programs of this user and what each has.
	ImportScan(ctx context.Context) ([]ImportSource, error)
	// ImportScanPath finds the mail in a file or folder.
	ImportScanPath(ctx context.Context, path string) (ImportSource, error)
	// ImportMail reads the chosen stores into the local account.
	ImportMail(ctx context.Context, stores []LocalMailStore) (ImportResult, error)
	// ImportContacts adds contacts; it says how many were new.
	ImportContacts(ctx context.Context, contacts []Contact) (int, error)
	// ImportFilters adds other programs' filters as rules.
	ImportFilters(ctx context.Context, sets []FilterSet) (FilterImport, error)
}

// APIVersion is Mail's version.
const APIVersion = "1.1.0"

//go:generate go run goframework.io/app-plugin/stub -version APIVersion Mail
//go:generate go run goframework.io/app-plugin/stub -version APIVersion -typescript ../mailwui/web/src/mailapi.ts -client app-client-typescript -events Mail=MailEvents Mail

// Events comms-maild publishes to every front end, each an EventData.
const (
	// EventChanged: something in Folder (or anywhere, when empty)
	// changed; Reason says what ("flags", "move", "account"...).
	EventChanged = "mail.changed"
	// EventFetched: Count new messages for AccountID.
	EventFetched = "mail.fetched"
	// EventSynced: a sync of AccountID is done.
	EventSynced = "mail.synced"
	// EventNotify: a notice to show (Title, Body), VIP mail or not.
	EventNotify = "mail.notify"
	// EventProgress: a long operation's progress (Title says it).
	EventProgress = "mail.progress"
	// EventPending: a removal waits, was undone, went through or failed
	// (Reason: PendingHeld...; Title what it did, Body why it failed);
	// Pending are those waiting now.
	EventPending = "mail.pending"
)

// EventNames are every event comms-maild publishes.
var EventNames = []string{EventChanged, EventFetched, EventSynced, EventNotify, EventProgress, EventPending}

// MailEvents are Mail's side's events, for the generated TypeScript.
var MailEvents = protocol.Events{
	EventChanged:  EventData{},
	EventFetched:  EventData{},
	EventSynced:   EventData{},
	EventNotify:   EventData{},
	EventProgress: EventData{},
	EventPending:  EventData{},
}

// EventData is every event's payload.
type EventData struct {
	FolderID  FolderID `json:"folderId,omitempty"`
	Reason    string   `json:"reason,omitempty"`
	AccountID string   `json:"accountId,omitempty"`
	Count     int      `json:"count,omitempty"`
	Title     string   `json:"title,omitempty"`
	Body      string   `json:"body,omitempty"`
	VIP       bool     `json:"vip,omitempty"`
	// Pending are the removals waiting, with EventPending; IDs the
	// messages the event is about.
	Pending []Pending   `json:"pending,omitempty"`
	IDs     []MessageID `json:"ids,omitempty"`
}

// Event is an event as a Go front end gets it: its name in Method.
type Event struct {
	Method    string
	Reason    string
	Folder    FolderID
	AccountID string
	Count     int
	Title     string
	Body      string
	VIP       bool
	Pending   []Pending
	IDs       []MessageID
}

// TokenName is the token file's name beside comms-maild's socket: the
// token the user's programs present on its WebSocket, which every user of
// the machine reaches (goframework.io/app-spec's transport.TokenFile: made
// when missing, only the user may read it). The socket's clients need none.
const TokenName = "comms-maild.token"

// The default addresses: comms-maild's WebSocket for the web UI, and where
// comms-mail-wui serves its page.
const (
	DefaultWebSocket = "ws://127.0.0.1:47784/clients"
	DefaultWUI       = "127.0.0.1:47785"
)

// FolderCreate is CreateFolder's input.
type FolderCreate struct {
	AccountID string   `json:"accountId"`
	Name      string   `json:"name"`
	Parent    FolderID `json:"parent,omitempty"`
}

// FolderRename is RenameFolder's input.
type FolderRename struct {
	FolderID FolderID `json:"folderId"`
	Name     string   `json:"name"`
}

// FolderMove is MoveFolder's input.
type FolderMove struct {
	FolderID FolderID `json:"folderId"`
	Parent   FolderID `json:"parent,omitempty"`
}

// UnreadCounts are UnreadAll's answer.
type UnreadCounts struct {
	Counts map[FolderID]int `json:"counts"`
	Total  int              `json:"total"`
}

// MessageList is Messages' input.
type MessageList struct {
	FolderID FolderID `json:"folderId"`
	Filter   *Filter  `json:"filter,omitempty"`
}

// MessageSearch is Search's input.
type MessageSearch struct {
	AccountID string   `json:"accountId,omitempty"`
	FolderID  FolderID `json:"folderId,omitempty"`
	Filter    Filter   `json:"filter"`
}

// ServerSearch is SearchServer's input.
type ServerSearch struct {
	FolderID FolderID `json:"folderId,omitempty"`
	Query    string   `json:"query"`
}

// PartRequest names a part of a message.
type PartRequest struct {
	ID     MessageID `json:"id"`
	PartID string    `json:"partId,omitempty"`
}

// ImageSender is AllowRemoteImages' input.
type ImageSender struct {
	Address string `json:"address"`
	Allow   bool   `json:"allow"`
}

// FlagChange is SetFlags' input. Answered and Forwarded are the daemon's
// to set (a reply sent, a forward sent); a front end's are ignored.
type FlagChange struct {
	ID    MessageID `json:"id"`
	Patch FlagPatch `json:"patch"`
}

// MessageMove is Move's input.
type MessageMove struct {
	IDs  []MessageID `json:"ids"`
	Dest FolderID    `json:"dest"`
}

// MessageAppend is Append's input.
type MessageAppend struct {
	FolderID FolderID `json:"folderId"`
	Message  Message  `json:"message"`
}

// MessageUpdate is Update's input.
type MessageUpdate struct {
	ID      MessageID `json:"id"`
	Message Message   `json:"message"`
}

// Compose is Send's and SaveDraft's input.
type Compose struct {
	AccountID  string    `json:"accountId"`
	IdentityID string    `json:"identityId,omitempty"`
	Message    Message   `json:"message"`
	ID         MessageID `json:"id,omitempty"` // the draft it replaces
	// Attachments name the files whose bytes Send's buffer carries, in
	// order, each Size bytes long; their Data is not sent here.
	Attachments []AttachedFile `json:"attachments,omitempty"`
	// ForwardOf is the message this one forwards: once sent, it is marked
	// forwarded ($Forwarded), here and on the server.
	ForwardOf MessageID `json:"forwardOf,omitempty"`
}

// Sent is Send's and SaveDraft's answer.
type Sent struct {
	ID MessageID `json:"id"`
	// Queued says the message was not sent but waits in the Outbox, and why.
	Queued string `json:"queued,omitempty"`
}

// ContactQuery is SuggestContacts' input.
type ContactQuery struct {
	Query string `json:"query"`
	Limit int    `json:"limit,omitempty"`
}

// InviteReply is AnswerInvite's input: the invitation in message ID.
type InviteReply struct {
	ID         MessageID `json:"id"`
	PartStat   string    `json:"partstat"`
	Comment    string    `json:"comment,omitempty"`
	NoSend     bool      `json:"noSend,omitempty"`
	IdentityID string    `json:"identityId,omitempty"`
}

// SecurityRequest is MessageSecurity's input.
type SecurityRequest struct {
	ID      MessageID `json:"id"`
	Decrypt bool      `json:"decrypt,omitempty"`
}

// SMIMEImport is ImportSMIME's input.
type SMIMEImport struct {
	PKCS12   []byte `json:"pkcs12"`
	Password []byte `json:"password,omitempty"`
}

// KeysRequest is a keys call's input: the format, and what the call needs.
type KeysRequest struct {
	Format     string `json:"format"`
	Store      string `json:"store,omitempty"`
	Vault      string `json:"vault,omitempty"`
	Passphrase []byte `json:"passphrase,omitempty"`
	Data       []byte `json:"data,omitempty"`
	ID         string `json:"id,omitempty"`
	Own        bool   `json:"own,omitempty"`
}

// KeyBackup is KeyBackup's answer.
type KeyBackup struct {
	Data []byte `json:"data"`
	Name string `json:"name"`
}

// SecretsRequest is a secrets call's input.
type SecretsRequest struct {
	Store      string `json:"store,omitempty"` // UseSecrets: where to
	Vault      string `json:"vault,omitempty"` // UseSecrets: secretvault's vault ("" its default)
	Passphrase string `json:"passphrase,omitempty"`
	Next       string `json:"next,omitempty"` // ChangePassphrase: the new one
}

// ThreadMute is MuteThread's input.
type ThreadMute struct {
	ThreadID string `json:"threadId"`
	Muted    bool   `json:"muted"`
}

// SenderCategory is SetSenderCategory's input.
type SenderCategory struct {
	Address  string `json:"address"`
	Category string `json:"category"`
}
