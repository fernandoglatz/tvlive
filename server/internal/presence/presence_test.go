package presence

import (
	"context"
	"testing"
	"time"
)

func stream(id, source int64, name string) Playing {
	return Playing{ChannelID: id, SourceID: source, Kind: "stream", Name: name}
}

func TestConflictOnlyForAnotherChannelOfAFullPlaylist(t *testing.T) {
	now := time.Unix(1000, 0)
	b := &Board{Now: func() time.Time { return now }}
	b.Play(1, "Escritório", stream(10, 2, "Globo"))
	b.Play(3, "Quarto", Playing{ChannelID: 99, SourceID: 1, Kind: "camera", Name: "Jardim"})

	if got := b.Conflict(2, stream(10, 2, "Globo"), 1); got != nil {
		t.Errorf("joining the same channel = %+v", got)
	}
	got := b.Conflict(2, stream(11, 2, "SBT"), 1)
	if len(got) != 1 || got[0].TV != "Escritório" || got[0].ChannelID != 10 || got[0].Name != "Globo" {
		t.Fatalf("another channel = %+v", got)
	}
	if got := b.Conflict(2, stream(11, 2, "SBT"), 2); got != nil {
		t.Errorf("a second place is free = %+v", got)
	}
	if got := b.Conflict(2, stream(11, 2, "SBT"), 0); got != nil {
		t.Errorf("no limit = %+v", got)
	}
	if got := b.Conflict(2, stream(50, 7, "Other list"), 1); got != nil {
		t.Errorf("another playlist = %+v", got)
	}
	if got := b.Conflict(1, stream(11, 2, "SBT"), 1); got != nil {
		t.Errorf("a TV never conflicts with itself = %+v", got)
	}
	if got := b.Conflict(2, Playing{ChannelID: 99, Kind: "camera"}, 1); got != nil {
		t.Errorf("cameras never conflict = %+v", got)
	}
	now = now.Add(StaleAfter + time.Second)
	if got := b.Conflict(2, stream(11, 2, "SBT"), 1); got != nil {
		t.Errorf("an offline TV does not count = %+v", got)
	}
}

func TestWatchingAndNowPlaying(t *testing.T) {
	b := &Board{}
	b.Play(1, "Sala", stream(10, 2, "Globo"))
	b.Seen(2, "Quarto")
	b.Play(3, "Escritório", Playing{})
	w := b.Watching(2)
	if len(w) != 1 || w[0].TV != "Sala" || w[0].ChannelID != 10 {
		t.Errorf("watching = %+v", w)
	}
	if p := b.NowPlaying(1); p.ChannelID != 10 {
		t.Errorf("now playing = %+v", p)
	}
	if p := b.NowPlaying(9); p.ChannelID != 0 {
		t.Errorf("unknown TV = %+v", p)
	}
}

func TestTakeOverNotifiesAndWaitsForTheOtherTVToStop(t *testing.T) {
	b := &Board{}
	b.Play(1, "Escritório", stream(10, 2, "Globo"))
	wake := b.Wake(1)
	victims := b.Conflict(2, stream(11, 2, "SBT"), 1)
	done := make(chan struct{})
	go func() {
		b.TakeOver(context.Background(), "Sala", stream(11, 2, "SBT"), victims)
		close(done)
	}()
	select {
	case <-wake:
	case <-time.After(time.Second):
		t.Fatal("the other TV was not woken")
	}
	n := b.TakeNotice(1)
	if n == nil || n.By != "Sala" || n.Channel != "SBT" || n.ChannelID != 11 {
		t.Fatalf("notice = %+v", n)
	}
	if b.TakeNotice(1) != nil {
		t.Error("a notice is delivered once")
	}
	select {
	case <-done:
		t.Fatal("must wait until the other TV stops")
	case <-time.After(150 * time.Millisecond):
	}
	b.Play(1, "Escritório", Playing{})
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("did not notice the other TV stopped")
	}
}

func TestTakeOverGivesUpOnASilentTV(t *testing.T) {
	b := &Board{}
	b.Play(1, "Escritório", stream(10, 2, "Globo"))
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	b.TakeOver(ctx, "Sala", stream(11, 2, "SBT"), b.Conflict(2, stream(11, 2, "SBT"), 1))
	if time.Since(start) > time.Second {
		t.Error("waited past the deadline")
	}
	if b.TakeNotice(9) != nil {
		t.Error("unknown TV has no notice")
	}
}

func TestOnlineWhilePollingAndForAShortGraceAfter(t *testing.T) {
	now := time.Unix(1000, 0)
	b := &Board{Now: func() time.Time { return now }}
	b.Play(1, "Sala", stream(10, 2, "Globo"))
	b.PollStart(1, "Sala")
	now = now.Add(time.Minute)
	if !b.States()[1].Online || b.NowPlaying(1).ChannelID != 10 {
		t.Error("online while its long-poll is open, however long")
	}
	b.PollEnd(1)
	now = now.Add(Grace - time.Second)
	if !b.States()[1].Online {
		t.Error("between two polls it stays online")
	}
	now = now.Add(2 * time.Second)
	if st := b.States()[1]; st.Online || st.Playing.ChannelID != 0 {
		t.Errorf("vanished = %+v", st)
	}
	b.PollEnd(1) // never below zero
	b.PollStart(1, "")
	if !b.States()[1].Online {
		t.Error("polling again")
	}
}

func TestSinceIsWhenTheChannelChanged(t *testing.T) {
	now := time.Unix(1000, 0)
	b := &Board{Now: func() time.Time { return now }}
	b.Play(1, "Sala", stream(10, 2, "Globo"))
	now = now.Add(time.Minute)
	b.Play(1, "Sala", stream(10, 2, "Globo"))
	if since := b.NowPlaying(1).Since; !since.Equal(time.Unix(1000, 0)) {
		t.Errorf("same channel keeps its start: %v", since)
	}
	b.Play(1, "Sala", stream(11, 2, "SBT"))
	if since := b.NowPlaying(1).Since; !since.Equal(time.Unix(1060, 0)) {
		t.Errorf("new channel = %v", since)
	}
	b.Play(1, "Sala", Playing{})
	if p := b.NowPlaying(1); !p.Since.IsZero() || p.ChannelID != 0 {
		t.Errorf("nothing = %+v", p)
	}
}

func TestFollowersAreTheTVsOnTheSameChannelThatMustMoveAlong(t *testing.T) {
	b := &Board{}
	globo, sbt := stream(10, 2, "Globo"), stream(11, 2, "SBT")
	b.Play(1, "Sala", globo)
	b.Play(2, "Quarto", globo)

	got := b.Followers(1, sbt, 1)
	if len(got) != 1 || got[0].TVID != 2 || got[0].ChannelID != 10 {
		t.Fatalf("followers = %+v", got)
	}
	if got := b.Followers(1, sbt, 2); got != nil {
		t.Errorf("a free place: the other TV stays = %+v", got)
	}
	if got := b.Followers(1, sbt, 0); got != nil {
		t.Errorf("no limit = %+v", got)
	}
	if got := b.Followers(1, stream(50, 7, "Other list"), 1); got != nil {
		t.Errorf("another playlist = %+v", got)
	}
	if got := b.Followers(1, globo, 1); got != nil {
		t.Errorf("the same channel = %+v", got)
	}
	if got := b.Followers(3, sbt, 1); got != nil {
		t.Errorf("a TV playing nothing has no followers = %+v", got)
	}

	// A third TV on another channel of the playlist uses a place: with two places
	// Quarto moves along; with one, moving it is not enough (a conflict, as before).
	b.Play(3, "Cozinha", stream(12, 2, "Record"))
	if got := b.Followers(1, sbt, 2); len(got) != 1 || got[0].TVID != 2 {
		t.Errorf("Record uses the second place: Quarto must move along = %+v", got)
	}
	if got := b.Followers(1, sbt, 1); got != nil {
		t.Errorf("Record blocks the only place = %+v", got)
	}
}

func TestFollowTellsTheTVsToFollowAndWaitsForThemToMove(t *testing.T) {
	b := &Board{}
	b.Play(1, "Sala", stream(10, 2, "Globo"))
	b.Play(2, "Quarto", stream(10, 2, "Globo"))
	wake := b.Wake(2)
	followers := b.Followers(1, stream(11, 2, "SBT"), 1)
	done := make(chan struct{})
	go func() {
		b.Follow(context.Background(), "Sala", stream(11, 2, "SBT"), followers)
		close(done)
	}()
	select {
	case <-wake:
	case <-time.After(time.Second):
		t.Fatal("the other TV was not woken")
	}
	n := b.TakeNotice(2)
	if n == nil || !n.Follow || n.By != "Sala" || n.Channel != "SBT" || n.ChannelID != 11 {
		t.Fatalf("notice = %+v", n)
	}
	select {
	case <-done:
		t.Fatal("must wait until the other TV moves")
	case <-time.After(150 * time.Millisecond):
	}
	b.Play(2, "Quarto", stream(11, 2, "SBT"))
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("did not notice the other TV moved")
	}
}

func TestSendWakesTheTVWithItsNoticeOnce(t *testing.T) {
	b := &Board{}
	b.Seen(1, "Sala")
	wake := b.Wake(1)
	b.Send(1, Notice{By: "ana@example.com", ChannelID: 10, Channel: "Globo", Remote: true})
	select {
	case <-wake:
	default:
		t.Fatal("the TV's long-poll was not woken")
	}
	n := b.TakeNotice(1)
	if n == nil || !n.Remote || n.ChannelID != 10 || n.By != "ana@example.com" {
		t.Fatalf("notice = %+v", n)
	}
	if n := b.TakeNotice(1); n != nil {
		t.Errorf("a notice is given once: %+v", n)
	}
	b.Send(99, Notice{ChannelID: 1}) // a TV never seen: kept for its next poll
	if n := b.TakeNotice(99); n == nil || n.ChannelID != 1 {
		t.Errorf("unseen TV notice = %+v", n)
	}
}

func TestForgetDropsATV(t *testing.T) {
	b := &Board{}
	b.Play(1, "Sala", stream(10, 2, "Globo"))
	b.Forget(1)
	if _, ok := b.States()[1]; ok {
		t.Error("a forgotten TV stays")
	}
	b.Forget(99) // unknown: nothing happens
}

func TestTwoCopiesOfAChannelAreTwoConnections(t *testing.T) {
	b := &Board{Now: time.Now}
	hd := stream(10, 2, "Globo")
	hd.StreamID = 15 // this account plays the channel's HD copy
	b.Play(1, "Escritório", hd)
	got := b.Conflict(2, stream(10, 2, "Globo"), 1) // the best copy: another stream
	if len(got) != 1 || got[0].TV != "Escritório" {
		t.Fatalf("another copy of the same channel = %+v", got)
	}
	if got := b.Conflict(2, hd, 1); got != nil {
		t.Errorf("the same copy shares the connection = %+v", got)
	}
}
