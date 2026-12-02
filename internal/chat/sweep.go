package chat

import (
	"context"
	"errors"
	"time"

	"sshchat/internal/store"
)

const (
	SweepEvery = 10 * time.Second
	PurgeEvery = time.Hour
)

func (h *Hub) Run(ctx context.Context) {
	ticker := time.NewTicker(SweepEvery)
	defer ticker.Stop()
	var lastPurge time.Time
	for {
		h.Sweep()
		if now := h.Now(); now.Sub(lastPurge) >= PurgeEvery {
			h.Purge()
			lastPurge = now
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (h *Hub) Sweep() {
	for _, s := range h.snapshot(){
		cur := s.User()
		u, err := h.st.UserByID(cur.ID)
		switch {
		case errors.Is(err, store.ErrNotFound):
			h.closeSession(s, "Your account was removed.")
		case err != nil:
			h.Logf("sweep: user %d: %v", cur.ID, err)
		case u.Banned:
			h.closeSession(s, "Your account was banned.")
		default:
			h.checkRoom(s)
		}
	}
	h.toAll(Event{Kind: EvRooms, At: h.Now()})
}

func (h *Hub) Purge() {
	msgs, err := h.st.PurgeMessages()
	if err != nil {
		h.Logf("purge messages: %v", err)
	}
	dms, err := h.st.PurgeDMs()
	if err != nil {
		h.Logf("purge direct messages: %v", err)
	}
	if msgs+dms>0{
		h.Logf("purged %d messages and %d direct messages", msgs, dms)
	}
}

func (h *Hub) closeSession(s *Session, reason string) {
	h.tell(s,Event{Kind: EvClose,Body: reason,At: h.Now()})
	h.Disconnect(s)
}

func (h *Hub) checkRoom(s *Session) {
	room := s.Room()
	fresh, err := h.st.RoomByID(room.ID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		h.fail(s, "This room was deleted. Moving you to #lobby.")
		h.goLobby(s)
		return
	case err != nil:
		h.Logf("sweep: room %d: %v", room.ID, err)
		return
	}
	if !fresh.Private { return }
	member, err := h.st.IsMember(fresh.ID, s.User().ID)
	if err == nil && !member {
		h.fail(s, "You are no longer a member of #"+fresh.Name+". Moving you to #lobby.")
		h.goLobby(s)
	}
}