package mailcore

import (
	"context"
	"slices"
	"testing"
	"time"
)

// pendingFixture is the demo store served, a client, and an Inbox message
// with the Archive folder to move it to.
func pendingFixture(t *testing.T) (store Store, cli *Client, stop func(), id MessageID, inbox, archive FolderID) {
	t.Helper()
	store = NewDemoStore()
	socket, stop, err := StartStore(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	cli, err = DialWait(socket, 2*time.Second)
	if err != nil {
		stop()
		t.Fatal(err)
	}
	t.Cleanup(func() { cli.Close() })
	accounts, _ := cli.Accounts()
	in, ok := SpecialFolderClient(cli, accounts[0].ID, FolderInbox)
	arch, ok2 := SpecialFolderClient(cli, accounts[0].ID, FolderArchive)
	if !ok || !ok2 {
		stop()
		t.Fatal("the demo has no Inbox or Archive")
	}
	rows, _ := cli.ListMessages(in.ID, Filter{})
	if len(rows) == 0 {
		stop()
		t.Fatal("an empty Inbox")
	}
	return store, cli, stop, rows[0].ID, in.ID, arch.ID
}

func listed(t *testing.T, cli *Client, folder FolderID, id MessageID) bool {
	t.Helper()
	rows, err := cli.ListMessages(folder, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	return slices.ContainsFunc(rows, func(m Message) bool { return m.ID == id })
}

func folderOf(t *testing.T, store Store, id MessageID) FolderID {
	t.Helper()
	m, ok := store.GetMessage(id)
	if !ok {
		return ""
	}
	return m.Folder
}

// TestARemovalWaitsAndCanBeUndone: a held move leaves every list at once,
// the store untouched; Undo puts it back, and the store never hears of it.
func TestARemovalWaitsAndCanBeUndone(t *testing.T) {
	store, cli, stop, id, inbox, archive := pendingFixture(t)
	defer stop()
	heard := make(chan Event, 16)
	cli.OnEvent(func(ev Event) {
		if ev.Method == EventPending {
			heard <- ev
		}
	})
	p, err := cli.Remove([]MessageID{id}, archive, "Archive", "Archived", 400*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if p.ID == "" || !slices.Equal(p.IDs, []MessageID{id}) || p.Done != "Archived" || p.Until.IsZero() {
		t.Fatalf("pending %+v", p)
	}
	if listed(t, cli, inbox, id) {
		t.Fatal("a held message is still listed")
	}
	if got := folderOf(t, store, id); got != inbox {
		t.Fatalf("the store moved it to %q inside the undo window", got)
	}
	if waiting, _ := cli.PendingRemovals(); len(waiting) != 1 || waiting[0].ID != p.ID {
		t.Fatalf("waiting %+v", waiting)
	}
	if ev := <-heard; ev.Reason != PendingHeld || len(ev.Pending) != 1 {
		t.Fatalf("heard %+v", ev)
	}
	if _, err := cli.Undo(p.ID); err != nil {
		t.Fatal(err)
	}
	if ev := <-heard; ev.Reason != PendingUndone || len(ev.Pending) != 0 {
		t.Fatalf("heard %+v", ev)
	}
	if !listed(t, cli, inbox, id) {
		t.Fatal("undone, the message is not back")
	}
	time.Sleep(800 * time.Millisecond)
	if got := folderOf(t, store, id); got != inbox {
		t.Fatalf("an undone move reached the store: %q", got)
	}
	if _, err := cli.Undo(p.ID); err == nil {
		t.Fatal("undone twice")
	}
}

// TestARemovalGoesThroughWhenItsWindowCloses, or at once when Commit asks,
// or when another removal comes.
func TestARemovalGoesThroughWhenItsWindowCloses(t *testing.T) {
	store, cli, stop, id, _, archive := pendingFixture(t)
	defer stop()
	if _, err := cli.Remove([]MessageID{id}, archive, "Archive", "Archived", 150*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for folderOf(t, store, id) != archive {
		if time.Now().After(deadline) {
			t.Fatal("the move never went through")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !listed(t, cli, archive, id) {
		t.Fatal("not listed in Archive")
	}

	// Commit sends it on at once
	if _, err := cli.Remove([]MessageID{id}, "", "Delete", "Deleted", time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := cli.Commit(""); err != nil {
		t.Fatal(err)
	}
	if listed(t, cli, archive, id) {
		t.Fatal("committed, the delete left it in Archive")
	}
	if waiting, _ := cli.PendingRemovals(); len(waiting) != 0 {
		t.Fatalf("still waiting: %+v", waiting)
	}
}

// TestANewRemovalSendsTheOneBeforeOn: one Undo at a time.
func TestANewRemovalSendsTheOneBeforeOn(t *testing.T) {
	store, cli, stop, id, inbox, archive := pendingFixture(t)
	defer stop()
	rows, _ := cli.ListMessages(inbox, Filter{})
	if len(rows) < 2 {
		t.Fatal("the demo Inbox has one message")
	}
	other := rows[1].ID
	if _, err := cli.Remove([]MessageID{id}, archive, "Archive", "Archived", time.Hour); err != nil {
		t.Fatal(err)
	}
	second, err := cli.Remove([]MessageID{other}, archive, "Archive", "Archived", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for folderOf(t, store, id) != archive {
		if time.Now().After(deadline) {
			t.Fatal("the first removal never went through")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if waiting, _ := cli.PendingRemovals(); len(waiting) != 1 || waiting[0].ID != second.ID {
		t.Fatalf("waiting %+v, want the second alone", waiting)
	}
}

// TestAStoppingDaemonSendsWhatWaitsOn: the person let it be; the daemon
// going does not take it back.
func TestAStoppingDaemonSendsWhatWaitsOn(t *testing.T) {
	store, cli, stop, id, _, archive := pendingFixture(t)
	if _, err := cli.Remove([]MessageID{id}, archive, "Archive", "Archived", time.Hour); err != nil {
		stop()
		t.Fatal(err)
	}
	stop()
	if got := folderOf(t, store, id); got != archive {
		t.Fatalf("after the daemon stopped: in %q, want Archive", got)
	}
}

// TestARemovalAtOnce: a negative hold removes before Remove returns.
func TestARemovalAtOnce(t *testing.T) {
	store, cli, stop, id, _, archive := pendingFixture(t)
	defer stop()
	if _, err := cli.Remove([]MessageID{id}, archive, "Archive", "Archived", -1); err != nil {
		t.Fatal(err)
	}
	if got := folderOf(t, store, id); got != archive {
		t.Fatalf("in %q, want Archive", got)
	}
}
