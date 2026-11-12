package mailcore

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	appclient "goframework.io/app-plugin/client"
	"goframework.io/app-spec/protocol"
	"goframework.io/app-spec/protocol/transport"

	_ "goframework.io/app-spec/protocol/transport/websocket" // ws://
)

// TestOnlyTheUserComesIn: the socket admits the user's programs; the
// WebSocket, which every user of the machine reaches, only those presenting
// the token file's token, and a browser only from the web UI's origins.
func TestOnlyTheUserComesIn(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	socket := filepath.Join(t.TempDir(), "comms-maild.sock")
	l, err := Listen(ctx, socket, NewDemoStore(), ListenOptions{
		WebSocket: "ws://127.0.0.1:0/clients",
		Origins:   []string{"http://127.0.0.1:47785"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	addresses := l.Addresses()
	if len(addresses) != 2 {
		t.Fatalf("listening at %v", addresses)
	}
	ws := "ws://" + strings.TrimPrefix(addresses[1], "tcp://") + "/clients"
	token, err := transport.TokenFile(RuntimeFile(socket, TokenName))
	if err != nil {
		t.Fatal(err)
	}

	dial := func(address, token string) error {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		connection, err := appclient.Connect(ctx, appclient.Options{Address: address, Name: "test", Token: token})
		if err != nil {
			return err
		}
		defer connection.Close()
		_, err = NewMail(connection).Accounts(ctx)
		return err
	}
	for _, c := range []struct {
		what, address, token string
		in                   bool
	}{
		{"the socket", Address(socket), "", true},
		{"the WebSocket, no token", ws, "", false},
		{"the WebSocket, a wrong token", ws, "wrong-token-wrong-token-wrong-token", false},
		{"the WebSocket, the file's token", ws, token, true},
	} {
		if err := dial(c.address, c.token); (err == nil) != c.in {
			t.Errorf("%s: %v, want admitted %v", c.what, err, c.in)
		}
	}

	// A page of another site, with the right token even, is refused
	// before the upgrade.
	request, _ := http.NewRequest("GET", "http://"+strings.TrimPrefix(addresses[1], "tcp://")+"/clients", nil)
	request.Header.Set("Connection", "Upgrade")
	request.Header.Set("Upgrade", "websocket")
	request.Header.Set("Sec-WebSocket-Version", "13")
	request.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Origin", "http://evil.example")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Errorf("another site's page: %s, want 403", response.Status)
	}
}

// TestASecondDaemonIsRefused: the lock keeps a second comms-maild off a
// socket one serves, and DaemonRunning says so.
func TestASecondDaemonIsRefused(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	socket := filepath.Join(t.TempDir(), "comms-maild.sock")
	if running, err := DaemonRunning(socket); err != nil || running {
		t.Fatalf("before: running %v, %v", running, err)
	}
	l, err := Listen(ctx, socket, NewMemoryStore(DemoNow), ListenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if running, err := DaemonRunning(socket); err != nil || !running {
		t.Fatalf("while one serves: running %v, %v", running, err)
	}
	if _, err := Listen(ctx, socket, NewMemoryStore(DemoNow), ListenOptions{}); err == nil || !strings.Contains(err.Error(), ErrDaemonRunning.Error()) {
		t.Fatalf("a second daemon: %v", err)
	}
}

// TestAttachmentsTravelInTheBuffer: Send's attachments are cut from its
// buffer by their sizes, and a buffer that does not add up is refused.
func TestAttachmentsTravelInTheBuffer(t *testing.T) {
	socket, stop, err := StartDemo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	cli, err := DialWait(socket, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	accounts, _ := cli.Accounts()
	if len(accounts) == 0 {
		t.Fatal("the demo has no account")
	}
	big := make([]byte, 20<<20) // over the protocol's 16 MiB JSON message: a buffer's bytes are not JSON
	for i := range big {
		big[i] = byte('a' + i%26)
	}
	files := []AttachedFile{{Name: "notes.txt", Data: []byte("hello")}, {Name: "big.bin", Data: big}}
	id, err := cli.SendFiles(accounts[0].ID, "", Message{To: "bob@example.org", Subject: "two files", Body: "see attached\n"}, "", files)
	if err != nil {
		t.Fatal(err)
	}
	m, ok, err := cli.GetMessage(id)
	if err != nil || !ok {
		t.Fatalf("the sent message: %v %v", ok, err)
	}
	if len(m.Attachments) != 2 || m.Attachments[0] != "notes.txt" || m.Attachments[1] != "big.bin" {
		t.Fatalf("attachments %v", m.Attachments)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	short := Compose{AccountID: accounts[0].ID, Message: Message{To: "bob@example.org"},
		Attachments: []AttachedFile{{Name: "a", Size: 10}}}
	if _, err := cli.API().Send(ctx, short, protocol.BufferOf([]byte("12345"))); err == nil {
		t.Error("an attachment longer than the buffer was sent")
	}
	long := Compose{AccountID: accounts[0].ID, Message: Message{To: "bob@example.org"},
		Attachments: []AttachedFile{{Name: "a", Size: 2}}}
	if _, err := cli.API().Send(ctx, long, protocol.BufferOf([]byte("12345"))); err == nil {
		t.Error("bytes belonging to no attachment were sent")
	}
}

// TestEventsReachEveryFrontEnd: a change one front end makes is told to the
// others.
func TestEventsReachEveryFrontEnd(t *testing.T) {
	socket, stop, err := StartDemo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	one, err := DialWait(socket, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer one.Close()
	other, err := DialWait(socket, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	heard := make(chan Event, 64)
	other.OnEvent(func(ev Event) { heard <- ev })
	// R129: the other is counted among the clients taking events just
	// after its connection is made: the change is made again until it
	// hears of one
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := one.PutTag(Tag{Name: "travel", Color: "#336699"}); err != nil {
			t.Fatal(err)
		}
		select {
		case ev := <-heard:
			if ev.Method != EventChanged || ev.Reason != "tags" {
				t.Fatalf("heard %+v", ev)
			}
			return
		case <-time.After(200 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatal("the other front end heard nothing")
		}
	}
}
