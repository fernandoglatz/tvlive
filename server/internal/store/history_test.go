package store

import (
	"errors"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 1, 20, 0, 0, 0, time.UTC)

func mustTV(t *testing.T, s *Store, name string) TV {
	t.Helper()
	tv, err := s.CreateTV(name, "hash-"+name)
	if err != nil {
		t.Fatalf("CreateTV: %v", err)
	}
	return tv
}

func mustPlay(t *testing.T, s *Store, tvID, channelID int64, name string, at time.Time) {
	t.Helper()
	if err := s.RecordPlay(tvID, channelID, name, at); err != nil {
		t.Fatalf("RecordPlay(%d, %d): %v", tvID, channelID, err)
	}
}

// alive: the TV's polls confirm what it plays every 10 s from `from` up to `to`.
func alive(t *testing.T, s *Store, tvID int64, from, to time.Time) {
	t.Helper()
	for at := from.Add(10 * time.Second); !at.After(to); at = at.Add(10 * time.Second) {
		if err := s.TouchPlay(tvID, at); err != nil {
			t.Fatalf("TouchPlay: %v", err)
		}
	}
}

func mustHistory(t *testing.T, s *Store, tvID int64, since time.Time) []HistoryEntry {
	t.Helper()
	h, err := s.History(tvID, since, 100)
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	return h
}

func TestHistoryRecordsEachChannelUntilTheNextOne(t *testing.T) {
	s := openTemp(t)
	tv := mustTV(t, s, "Sala")
	mustPlay(t, s, tv.ID, 1, "Globo", t0)
	alive(t, s, tv.ID, t0, t0.Add(30*time.Minute))
	mustPlay(t, s, tv.ID, 2, "SBT", t0.Add(30*time.Minute))
	alive(t, s, tv.ID, t0.Add(30*time.Minute), t0.Add(45*time.Minute))
	mustPlay(t, s, tv.ID, 0, "", t0.Add(45*time.Minute)) // turned off

	h := mustHistory(t, s, tv.ID, time.Time{})
	if len(h) != 2 {
		t.Fatalf("history = %+v", h)
	}
	// Newest first.
	if h[0].ChannelID != 2 || h[0].Channel != "SBT" || !h[0].Start.Equal(t0.Add(30*time.Minute)) ||
		!h[0].End.Equal(t0.Add(45*time.Minute)) || h[0].Open {
		t.Errorf("latest = %+v", h[0])
	}
	if h[1].ChannelID != 1 || h[1].Duration() != 30*time.Minute {
		t.Errorf("first = %+v", h[1])
	}
}

func TestHistoryTouchExtendsTheOpenSessionWhileTheTVKeepsPolling(t *testing.T) {
	s := openTemp(t)
	tv := mustTV(t, s, "Sala")
	mustPlay(t, s, tv.ID, 1, "Globo", t0)
	for i := 1; i <= 6; i++ {
		if err := s.TouchPlay(tv.ID, t0.Add(time.Duration(i)*10*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	h := mustHistory(t, s, tv.ID, time.Time{})
	if len(h) != 1 || !h[0].Open || h[0].Duration() != time.Minute {
		t.Fatalf("history = %+v", h)
	}
}

func TestHistoryAVanishedTVEndsAtItsLastContact(t *testing.T) {
	s := openTemp(t)
	tv := mustTV(t, s, "Sala")
	mustPlay(t, s, tv.ID, 1, "Globo", t0)
	alive(t, s, tv.ID, t0, t0.Add(time.Minute))
	// Unplugged; back the next day: a late touch does not stretch the old session.
	if err := s.TouchPlay(tv.ID, t0.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	mustPlay(t, s, tv.ID, 1, "Globo", t0.Add(24*time.Hour)) // same channel, a new session
	h := mustHistory(t, s, tv.ID, time.Time{})
	if len(h) != 2 || h[1].Duration() != time.Minute || h[1].Open || !h[0].Open {
		t.Fatalf("history = %+v", h)
	}
}

func TestHistoryTuningTheSameChannelAgainKeepsOneSession(t *testing.T) {
	s := openTemp(t)
	tv := mustTV(t, s, "Sala")
	mustPlay(t, s, tv.ID, 1, "Globo", t0)
	mustPlay(t, s, tv.ID, 1, "Globo", t0.Add(20*time.Second))
	h := mustHistory(t, s, tv.ID, time.Time{})
	if len(h) != 1 || !h[0].Start.Equal(t0) || h[0].Duration() != 20*time.Second {
		t.Fatalf("history = %+v", h)
	}
}

func TestHistoryLeavesOutQuickZapsButKeepsThePlayingOne(t *testing.T) {
	s := openTemp(t)
	tv := mustTV(t, s, "Sala")
	mustPlay(t, s, tv.ID, 1, "Globo", t0)
	alive(t, s, tv.ID, t0, t0.Add(time.Minute))
	mustPlay(t, s, tv.ID, 2, "SBT", t0.Add(time.Minute))
	mustPlay(t, s, tv.ID, 3, "Record", t0.Add(time.Minute+2*time.Second)) // zapped past
	mustPlay(t, s, tv.ID, 4, "Band", t0.Add(time.Minute+4*time.Second))   // on now, just tuned
	h := mustHistory(t, s, tv.ID, time.Time{})
	var ids []int64
	for _, e := range h {
		ids = append(ids, e.ChannelID)
	}
	if len(ids) != 2 || ids[0] != 4 || ids[1] != 1 {
		t.Fatalf("history channels = %v", ids)
	}
}

func TestHistorySinceAndLimitAndOtherTVs(t *testing.T) {
	s := openTemp(t)
	sala, quarto := mustTV(t, s, "Sala"), mustTV(t, s, "Quarto")
	for i := 0; i < 5; i++ {
		at := t0.Add(time.Duration(i) * time.Hour)
		mustPlay(t, s, sala.ID, int64(i+1), "ch", at)
		alive(t, s, sala.ID, at, at.Add(time.Hour))
	}
	mustPlay(t, s, quarto.ID, 9, "other", t0)
	if h := mustHistory(t, s, sala.ID, t0.Add(150*time.Minute)); len(h) != 3 {
		// The session that began at 2h and still ran at 2h30 counts.
		t.Errorf("since: %d entries, want 3", len(h))
	}
	h, err := s.History(sala.ID, time.Time{}, 2)
	if err != nil || len(h) != 2 || h[0].ChannelID != 5 {
		t.Errorf("limit: %+v %v", h, err)
	}
	if h := mustHistory(t, s, quarto.ID, time.Time{}); len(h) != 1 || h[0].ChannelID != 9 {
		t.Errorf("other TV: %+v", h)
	}
}

func TestWatchTotalsSumTimePerChannelInThePeriod(t *testing.T) {
	s := openTemp(t)
	tv := mustTV(t, s, "Sala")
	mustPlay(t, s, tv.ID, 1, "Globo", t0)
	alive(t, s, tv.ID, t0, t0.Add(10*time.Minute))
	mustPlay(t, s, tv.ID, 2, "SBT", t0.Add(10*time.Minute))
	alive(t, s, tv.ID, t0.Add(10*time.Minute), t0.Add(15*time.Minute))
	mustPlay(t, s, tv.ID, 1, "Globo", t0.Add(15*time.Minute))
	alive(t, s, tv.ID, t0.Add(15*time.Minute), t0.Add(35*time.Minute))
	mustPlay(t, s, tv.ID, 0, "", t0.Add(35*time.Minute))

	tot, err := s.WatchTotals(tv.ID, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(tot) != 2 || tot[0].ChannelID != 1 || tot[0].Total != 30*time.Minute || tot[0].Sessions != 2 ||
		tot[1].ChannelID != 2 || tot[1].Total != 5*time.Minute || tot[1].Channel != "SBT" {
		t.Fatalf("totals = %+v", tot)
	}
	// Only the part inside the period counts.
	tot, _ = s.WatchTotals(tv.ID, t0.Add(30*time.Minute))
	if len(tot) != 1 || tot[0].Total != 5*time.Minute {
		t.Fatalf("totals since = %+v", tot)
	}
}

func TestRecentChannelsNewestFirstEachOnce(t *testing.T) {
	s := openTemp(t)
	tv := mustTV(t, s, "Sala")
	mustPlay(t, s, tv.ID, 1, "a", t0)
	alive(t, s, tv.ID, t0, t0.Add(time.Minute))
	mustPlay(t, s, tv.ID, 2, "b", t0.Add(time.Minute))
	alive(t, s, tv.ID, t0.Add(time.Minute), t0.Add(2*time.Minute))
	mustPlay(t, s, tv.ID, 3, "c", t0.Add(2*time.Minute)) // zapped past
	mustPlay(t, s, tv.ID, 1, "a", t0.Add(2*time.Minute+time.Second))
	alive(t, s, tv.ID, t0.Add(2*time.Minute+time.Second), t0.Add(3*time.Minute))
	mustPlay(t, s, tv.ID, 4, "d", t0.Add(3*time.Minute)) // on now

	got, err := s.RecentChannels(tv.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{4, 1, 2}
	if len(got) != len(want) {
		t.Fatalf("recent = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("recent = %v, want %v", got, want)
		}
	}
	if got, _ := s.RecentChannels(tv.ID, 2); len(got) != 2 {
		t.Errorf("limit: %v", got)
	}
	if got, err := s.RecentChannels(9999, 10); err != nil || len(got) != 0 {
		t.Errorf("unknown TV: %v %v", got, err)
	}
}

func TestHistoryOlderThanTheKeepPeriodIsPruned(t *testing.T) {
	s := openTemp(t)
	tv := mustTV(t, s, "Sala")
	mustPlay(t, s, tv.ID, 1, "old", t0)
	alive(t, s, tv.ID, t0, t0.Add(time.Hour))
	mustPlay(t, s, tv.ID, 0, "", t0.Add(time.Hour))
	mustPlay(t, s, tv.ID, 2, "new", t0.Add(HistoryKeep+2*time.Hour))
	h := mustHistory(t, s, tv.ID, time.Time{})
	if len(h) != 1 || h[0].ChannelID != 2 {
		t.Fatalf("history = %+v", h)
	}
}

func TestHistoryGoesWithItsTV(t *testing.T) {
	s := openTemp(t)
	tv := mustTV(t, s, "Sala")
	mustPlay(t, s, tv.ID, 1, "Globo", t0)
	if _, err := s.db.Exec(`DELETE FROM tvs WHERE id=?`, tv.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM tv_history`).Scan(&n)
	if n != 0 {
		t.Errorf("%d rows left", n)
	}
}

func TestRenameTV(t *testing.T) {
	s := openTemp(t)
	tv := mustTV(t, s, "Sala")
	if err := s.RenameTV(tv.ID, "Sala de estar"); err != nil {
		t.Fatal(err)
	}
	tvs, _ := s.ListTVs()
	if tvs[0].Name != "Sala de estar" {
		t.Errorf("name = %q", tvs[0].Name)
	}
	if err := s.RenameTV(9999, "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown TV: %v", err)
	}
}

func TestTVKindDefaultsToTVAndCanBeBrowser(t *testing.T) {
	s := openTemp(t)
	tv := mustTV(t, s, "Sala")
	tvs, _ := s.ListTVs()
	if tvs[0].Kind != KindTV {
		t.Fatalf("new TV kind = %q", tvs[0].Kind)
	}
	if err := s.SetTVKind(tv.ID, KindBrowser); err != nil {
		t.Fatal(err)
	}
	tvs, _ = s.ListTVs()
	if tvs[0].Kind != KindBrowser {
		t.Errorf("kind = %q", tvs[0].Kind)
	}
	if err := s.SetTVKind(tv.ID, "phone"); err == nil {
		t.Error("an unknown kind is refused")
	}
	if err := s.SetTVKind(9999, KindBrowser); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown TV: %v", err)
	}
}

func TestDeleteTVOnlyWhenRevoked(t *testing.T) {
	s := openTemp(t)
	tv := mustTV(t, s, "Sala")
	mustPlay(t, s, tv.ID, 1, "Globo", t0)
	if err := s.DeleteTV(tv.ID); !errors.Is(err, ErrNotRevoked) {
		t.Fatalf("an active TV: %v", err)
	}
	s.RevokeTV(tv.ID)
	if err := s.DeleteTV(tv.ID); err != nil {
		t.Fatal(err)
	}
	if tvs, _ := s.ListTVs(); len(tvs) != 0 {
		t.Errorf("tvs = %+v", tvs)
	}
	if h := mustHistory(t, s, tv.ID, time.Time{}); len(h) != 0 {
		t.Errorf("its history stays: %+v", h)
	}
	if err := s.DeleteTV(tv.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
}
