package chat

import (
	"testing"
	"context"
	"time"
)

func TestSweepClosesBannedSessions(t *testing.T){

	e := newEnv(t)
	alice, bob := e.connect("alice"), e.connect("bobby")
	drain(alice)
	drain(bob)

	if err := e.st.SetBanned("alice", true); err != nil {
		t.Fatal(err)
	}
	e.hub.Sweep()
	if !has(drain(alice), EvClose, "banned") {
		t.Error("alice was not told she was banned")
	}
	if !isClosed(alice) {
		t.Error("alice's session was not closed")
	}
	bobEvs := drain(bob)
	if !has(bobEvs, EvSystem, "alice left #lobby") {
		t.Errorf("bobby did not see alice leave: %+v", bobEvs)
	}
	if count(bobEvs, EvRooms) != 1{
		t.Error("bobby was not told to refresh the room list")
	}
}

func TestSweepClosesRemovedUsers(t *testing.T) {
	e := newEnv(t)
	alice := e.connect("alice")
	drain(alice)
	if err := e.st.DeleteUser("alice"); err != nil {
		t.Fatal(err)
	}
	e.hub.Sweep()
	if !has(drain(alice), EvClose, "removed") || !isClosed(alice) {
		t.Error("a removed user kept their session")
	}
}


func TestSweepMovesPeopleOutOfDeletedRooms(t *testing.T) {
	e := newEnv(t)
	alice := e.connect("alice")
	room, err := e.st.CreatePublicRoom(alice.User().ID, "temp")
	if err != nil{
		t.Fatal(err)
	}
	e.hub.enterRoom(alice, room)
	drain(alice)

	if err := e.st.DeleteRoom("temp"); err != nil {
		t.Fatal(err)
	}
	e.hub.Sweep()

	evs := drain(alice)
	if !has(evs, EvError, "was deleted") || count(evs, EvRoom) != 1 || alice.Room().Name != "lobby" {
		t.Errorf("events = %+v, room = %q", evs, alice.Room().Name)
	}
}

func TestSweepMovesRemovedMembersOutOfPrivateRooms(t *testing.T) {
	e := newEnv(t)
	owner := e.user("owner")
	room, err := e.st.CreatePrivateRoom(owner.ID, "secret", "123456")
	if err != nil {
		t.Fatal(err)
	}
	bob := e.connect("bobby")
	if _, err := e.st.JoinPrivate(bob.User().ID, "secret", "123456"); err != nil{
		t.Fatal(err)
	}
	e.hub.enterRoom(bob, room)
	drain(bob)
	e.hub.Sweep()
	if bob.Room().Name != "secret" {
		t.Fatalf("a member was moved out; room = %q", bob.Room().Name)
	}
	drain(bob)

	if err := e.st.RemoveMember(room.ID,bob.User().ID); err != nil {
		t.Fatal(err)
	}
	e.hub.Sweep()
	if !has(drain(bob), EvError, "no longer a member") || bob.Room().Name != "lobby" {
		t.Errorf("removed member is in %q", bob.Room().Name)
	}
}

func TestSweepLeavesHealthySessionsAlone(t *testing.T) {
	e := newEnv(t)
	alice := e.connect("alice")
	drain(alice)
	e.hub.Sweep()
	evs := drain(alice)
	if len(evs) != 1 || evs[0].Kind != EvRooms{
		t.Errorf("events = %+v, want only EvRooms", evs)
	}
}
func TestPurgeDeletesOldMessagesAndDMs(t *testing.T) {
	e := newEnv(t)
	alice := e.connect("alice")
	bobUser := e.user("bobby")
	e.hub.Handle(alice, "ancient history")
	if err := e.st.AddDM("alice", bobUser.ID, "ancient DM"); err != nil {
		t.Fatal(err)
	}

	e.clk.Advance(61 * 24 * time.Hour)
	e.hub.Purge()
	lobby, _ := e.st.RoomByName("lobby")
	if msgs, _ := e.st.RecentMessages(lobby.ID, 10); len(msgs) != 0 {
		t.Errorf("%d old messages left", len(msgs))
	}
	if dms, _ := e.st.TakePendingDMs(bobUser.ID, 10); len(dms) != 0 {
		t.Errorf("%d old direct messages left", len(dms))
	}
	if !e.logged("purged 1 messages and 1 direct messages"){
		t.Errorf("purge was not logged: %v", e.logs)
	}
}

func TestRunStopsWhenCancelled(t *testing.T) {

	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		e.hub.Run(ctx)
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(5*time.Second):
		t.Fatal("Run did not stop after the context was cancelled")
	}
}