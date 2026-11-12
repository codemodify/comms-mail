package mailcore

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"slices"
	"time"
)

// A move or delete waits out its undo window in the daemon, not in the
// window that asked for it: every front end hides its messages, shows the
// same Undo, and any of them may take it back or let it go at once. The
// store hears of it only when the window closes, so undoing never has to
// chase a message the server has already renumbered. One waits at a time:
// a new one sends the one before it on at once, as a mail client's single
// Undo does. A daemon that stops sends what waits on before it goes; one
// that dies loses only the removal, never a message.

// UndoWindow is how long a removal waits when Removal.Hold does not say.
const UndoWindow = 6 * time.Second

// Removal is Remove's input: messages to move (to Dest) or delete (Dest
// empty) once the undo window closes.
type Removal struct {
	IDs  []MessageID `json:"ids"`
	Dest FolderID    `json:"dest,omitempty"`
	// What names the action ("Archive", "Delete"), the title of an error;
	// Done says it done ("Archived"), for the Undo bar and the status.
	What string `json:"what"`
	Done string `json:"done"`
	// HoldMS is how long it waits, in milliseconds: UndoWindow when 0, not
	// at all when negative (Remove then returns once it is done).
	HoldMS int `json:"holdMs,omitempty"`
}

// Pending is a removal waiting out its undo window.
type Pending struct {
	ID   string      `json:"id"`
	IDs  []MessageID `json:"ids"`
	Dest FolderID    `json:"dest,omitempty"`
	What string      `json:"what"`
	Done string      `json:"done"`
	// Until is when it goes through.
	Until time.Time `json:"until"`
}

// The reasons of EventPending.
const (
	PendingHeld      = "held"      // a removal waits (Pending names it)
	PendingUndone    = "undone"    // it was taken back
	PendingCommitted = "committed" // it went through
	PendingFailed    = "failed"    // it could not: Body says why
)

// pendingRemoval is a Pending with its timer.
type pendingRemoval struct {
	Pending
	timer *time.Timer
}

// holding are the removals waiting, by ID (one at a time, today).
type holding struct {
	waiting []*pendingRemoval
}

// pendingList is what waits, as front ends see it.
func (s *Server) pendingList() []Pending {
	out := []Pending{}
	for _, p := range s.held.waiting {
		out = append(out, p.Pending)
	}
	return out
}

// hiddenIDs are the messages a removal holds, which lists leave out.
func (s *Server) hiddenIDs() map[MessageID]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.held.waiting) == 0 {
		return nil
	}
	out := map[MessageID]bool{}
	for _, p := range s.held.waiting {
		for _, id := range p.IDs {
			out[id] = true
		}
	}
	return out
}

// withoutHeld is messages without those a removal holds.
func (s *Server) withoutHeld(messages []Message) []Message {
	hidden := s.hiddenIDs()
	if len(hidden) == 0 {
		return messages
	}
	return slices.DeleteFunc(messages, func(m Message) bool { return hidden[m.ID] })
}

func (s *Server) Remove(_ context.Context, removal Removal) (Pending, error) {
	if len(removal.IDs) == 0 {
		return Pending{}, failed("Remove", errors.New("mail: nothing to remove"))
	}
	if removal.What == "" {
		removal.What = "Delete"
		if removal.Dest != "" {
			removal.What = "Move"
		}
	}
	if removal.Done == "" {
		removal.Done = removal.What
	}
	// the one waiting before goes on now, beside this call: one Undo at a
	// time
	s.mu.Lock()
	earlier := s.held.waiting
	s.held.waiting = nil
	for _, p := range earlier {
		p.timer.Stop()
	}
	s.mu.Unlock()
	if len(earlier) > 0 {
		go func() {
			for _, p := range earlier {
				s.runRemoval(p)
			}
		}()
	}
	var id [8]byte
	rand.Read(id[:])
	p := &pendingRemoval{Pending: Pending{ID: hex.EncodeToString(id[:]), IDs: slices.Clone(removal.IDs),
		Dest: removal.Dest, What: removal.What, Done: removal.Done}}
	if removal.HoldMS < 0 {
		return p.Pending, s.runRemoval(p)
	}
	hold := UndoWindow
	if removal.HoldMS > 0 {
		hold = time.Duration(removal.HoldMS) * time.Millisecond
	}
	p.Until = time.Now().Add(hold).UTC()
	s.mu.Lock()
	s.held.waiting = append(s.held.waiting, p)
	list := s.pendingList()
	p.timer = time.AfterFunc(hold, func() { s.commitWaiting(p.ID) })
	s.mu.Unlock()
	s.broadcast(EventPending, EventData{Reason: PendingHeld, Title: p.Done, Count: len(p.IDs), Pending: list, IDs: p.IDs})
	return p.Pending, nil
}

func (s *Server) Undo(_ context.Context, pending string) (Pending, error) {
	s.mu.Lock()
	p := s.takeWaiting(pending)
	list := s.pendingList()
	s.mu.Unlock()
	if p == nil {
		return Pending{}, failed("Undo", errors.New("mail: nothing to undo (it has gone through)"))
	}
	s.broadcast(EventPending, EventData{Reason: PendingUndone, Title: p.Done, Count: len(p.IDs), Pending: list, IDs: p.IDs})
	return p.Pending, nil
}

func (s *Server) Commit(_ context.Context, pending string) error {
	return s.commitWaiting(pending)
}

func (s *Server) Pending(context.Context) ([]Pending, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pendingList(), nil
}

// takeWaiting takes the removal id ("" the newest) off the waiting list,
// its timer stopped; nil when none waits. s.mu is held.
func (s *Server) takeWaiting(id string) *pendingRemoval {
	for i := len(s.held.waiting) - 1; i >= 0; i-- {
		p := s.held.waiting[i]
		if id == "" || p.ID == id {
			s.held.waiting = slices.Delete(s.held.waiting, i, i+1)
			if p.timer != nil {
				p.timer.Stop()
			}
			return p
		}
	}
	return nil
}

// commitWaiting sends the removal id on now ("" every one waiting), and
// says how the last went.
func (s *Server) commitWaiting(id string) error {
	var err error
	for {
		s.mu.Lock()
		p := s.takeWaiting(id)
		s.mu.Unlock()
		if p == nil {
			return err
		}
		err = s.runRemoval(p)
		if id != "" {
			return err
		}
	}
}

// runRemoval moves or deletes p's messages, and tells every front end.
func (s *Server) runRemoval(p *pendingRemoval) error {
	var err error
	if p.Dest != "" {
		err = s.Store.Move(p.IDs, p.Dest)
	} else {
		err = s.Store.Delete(p.IDs)
	}
	s.mu.Lock()
	list := s.pendingList()
	s.mu.Unlock()
	if err != nil {
		failed("Remove", err)
		s.broadcast(EventPending, EventData{Reason: PendingFailed, Title: p.What, Body: err.Error(), Count: len(p.IDs), Pending: list, IDs: p.IDs})
		s.broadcast(EventChanged, EventData{Reason: "move"}) // the messages come back into their lists
		return err
	}
	s.broadcast(EventPending, EventData{Reason: PendingCommitted, Title: p.Done, Count: len(p.IDs), Pending: list, IDs: p.IDs})
	if p.Dest != "" {
		s.broadcast(EventChanged, EventData{FolderID: p.Dest, Reason: "move"})
	} else {
		s.broadcast(EventChanged, EventData{Reason: "delete"})
	}
	return nil
}
