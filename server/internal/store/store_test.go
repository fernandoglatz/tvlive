package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func openTemp(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "tvlive.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func mustSource(t *testing.T, s *Store, kind string) Source {
	t.Helper()
	src, err := s.CreateSource(Source{Kind: kind, Name: kind + " source", URL: "http://example.test/" + kind, RefreshHours: 6})
	if err != nil {
		t.Fatalf("CreateSource: %v", err)
	}
	return src
}

func entries(keys ...string) []ChannelEntry {
	out := make([]ChannelEntry, 0, len(keys))
	for _, k := range keys {
		out = append(out, ChannelEntry{Key: k, Name: "name " + k, Kind: "stream", StreamRef: "http://stream.test/" + k})
	}
	return out
}

func channelsByKey(t *testing.T, s *Store) map[string]Channel {
	t.Helper()
	chs, err := s.ListChannels(false)
	if err != nil {
		t.Fatalf("ListChannels: %v", err)
	}
	m := map[string]Channel{}
	for _, c := range chs {
		m[c.Key] = c
	}
	return m
}

func TestOpenMigratesTwice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tvlive.db")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("first Open: %v", err)
	}
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatalf("second Open: %v", err)
	}
	s.Close()
}

func TestUpsertChannelsAppendsHiddenForM3U(t *testing.T) {
	s := openTemp(t)
	cams := mustSource(t, s, "go2rtc")
	if err := s.UpsertChannels(cams.ID, []ChannelEntry{{Key: "cam01_sd", Name: "cam01_sd", Kind: "camera", StreamRef: "cam01_sd"}}); err != nil {
		t.Fatal(err)
	}
	m3u := mustSource(t, s, "m3u")
	if err := s.UpsertChannels(m3u.ID, entries("a", "b")); err != nil {
		t.Fatal(err)
	}
	got := channelsByKey(t, s)
	for _, k := range []string{"a", "b"} {
		if !got[k].Hidden {
			t.Errorf("m3u channel %s should arrive hidden", k)
		}
	}
	if got["a"].Position != 2 || got["b"].Position != 3 {
		t.Errorf("positions after existing max: a=%d b=%d", got["a"].Position, got["b"].Position)
	}
}

func TestUpsertChannelsCamerasVisible(t *testing.T) {
	s := openTemp(t)
	cams := mustSource(t, s, "go2rtc")
	if err := s.UpsertChannels(cams.ID, []ChannelEntry{{Key: "cam01_sd", Name: "cam01_sd", Kind: "camera", StreamRef: "cam01_sd"}}); err != nil {
		t.Fatal(err)
	}
	if c := channelsByKey(t, s)["cam01_sd"]; c.Hidden || c.Kind != "camera" || c.StreamRef != "cam01_sd" {
		t.Errorf("camera channel = %+v", c)
	}
}

func TestUpsertChannelsKeepsOrderAndFlags(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	if err := s.UpsertChannels(src.ID, entries("a", "b", "c")); err != nil {
		t.Fatal(err)
	}
	b := channelsByKey(t, s)["b"]
	if err := s.UpdateChannel(b.ID, "Custom B", false); err != nil {
		t.Fatal(err)
	}
	if err := s.MoveChannel(b.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertChannels(src.ID, entries("a", "b", "c")); err != nil {
		t.Fatal(err)
	}
	got := channelsByKey(t, s)["b"]
	if got.Position != 1 || got.Hidden || got.Name != "Custom B" || got.OriginalName != "name b" {
		t.Errorf("channel b after re-upsert = %+v", got)
	}
}

func TestUpsertChannelsMarksMissing(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	if err := s.UpsertChannels(src.ID, entries("a", "b")); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertChannels(src.ID, entries("a")); err != nil {
		t.Fatal(err)
	}
	got := channelsByKey(t, s)
	if !got["b"].Missing || got["a"].Missing {
		t.Errorf("missing flags: a=%v b=%v", got["a"].Missing, got["b"].Missing)
	}
	if err := s.UpsertChannels(src.ID, entries("a", "b")); err != nil {
		t.Fatal(err)
	}
	if channelsByKey(t, s)["b"].Missing {
		t.Error("b reappeared but is still missing")
	}
}

func TestListChannelsVisibleOnly(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "go2rtc")
	if err := s.UpsertChannels(src.ID, []ChannelEntry{
		{Key: "x", Name: "x", Kind: "camera", StreamRef: "x"},
		{Key: "y", Name: "y", Kind: "camera", StreamRef: "y"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateChannel(channelsByKey(t, s)["y"].ID, "", true); err != nil {
		t.Fatal(err)
	}
	vis, err := s.ListChannels(true)
	if err != nil {
		t.Fatal(err)
	}
	if len(vis) != 1 || vis[0].Key != "x" {
		t.Errorf("visible = %+v", vis)
	}
}

func TestMoveChannelRenumbers(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	if err := s.UpsertChannels(src.ID, entries("a", "b", "c", "d")); err != nil {
		t.Fatal(err)
	}
	if err := s.MoveChannel(channelsByKey(t, s)["d"].ID, 2); err != nil {
		t.Fatal(err)
	}
	chs, _ := s.ListChannels(false)
	order := ""
	for i, c := range chs {
		if c.Position != i+1 {
			t.Errorf("position %d for %s, want %d", c.Position, c.Key, i+1)
		}
		order += c.Key
	}
	if order != "adbc" {
		t.Errorf("order = %s, want adbc", order)
	}
	if err := s.MoveChannel(channelsByKey(t, s)["a"].ID, 99); err != nil {
		t.Fatal(err)
	}
	chs, _ = s.ListChannels(false)
	if chs[len(chs)-1].Key != "a" {
		t.Errorf("move beyond the end should clamp to last, got %s", chs[len(chs)-1].Key)
	}
}

func TestDeleteSourceRemovesItsChannels(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	if err := s.UpsertChannels(src.ID, entries("a")); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSource(src.ID); err != nil {
		t.Fatal(err)
	}
	if chs, _ := s.ListChannels(false); len(chs) != 0 {
		t.Errorf("channels left after DeleteSource: %d", len(chs))
	}
}

func TestTVLifecycle(t *testing.T) {
	s := openTemp(t)
	tv, err := s.CreateTV("Office", "hash-1")
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.FindTVByTokenHash("hash-1")
	if err != nil || got.ID != tv.ID || got.Revoked {
		t.Fatalf("FindTVByTokenHash = %+v, %v", got, err)
	}
	now := time.Unix(1_700_000_000, 0)
	if err := s.TouchTV(tv.ID, now); err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeTV(tv.ID); err != nil {
		t.Fatal(err)
	}
	tvs, _ := s.ListTVs()
	if len(tvs) != 1 || !tvs[0].Revoked || !tvs[0].LastSeen.Equal(now) {
		t.Errorf("ListTVs = %+v", tvs)
	}
	if _, err := s.FindTVByTokenHash("nope"); err != ErrNotFound {
		t.Errorf("unknown hash err = %v, want ErrNotFound", err)
	}
}

func TestPairingLifecycle(t *testing.T) {
	s := openTemp(t)
	now := time.Unix(1_700_000_000, 0)
	if err := s.CreatePairing(Pairing{Code: "123456", Label: "Samsung", ExpiresAt: now.Add(10 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreatePairing(Pairing{Code: "999999", Label: "old", ExpiresAt: now.Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	pending, err := s.ListPendingPairings(now)
	if err != nil || len(pending) != 1 || pending[0].Code != "123456" {
		t.Fatalf("pending = %+v, %v", pending, err)
	}
	tv, _ := s.CreateTV("Office", "hash-2")
	if err := s.ApprovePairing("123456", tv.ID, "plain-token"); err != nil {
		t.Fatal(err)
	}
	p, err := s.GetPairing("123456")
	if err != nil || p.TVID == nil || *p.TVID != tv.ID || p.Token != "plain-token" {
		t.Fatalf("GetPairing = %+v, %v", p, err)
	}
	if pending, _ := s.ListPendingPairings(now); len(pending) != 0 {
		t.Errorf("approved pairing still pending: %+v", pending)
	}
	if err := s.DeletePairing("123456"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetPairing("123456"); err != ErrNotFound {
		t.Errorf("deleted pairing err = %v", err)
	}
}

func TestSourceDedupeFlagPersists(t *testing.T) {
	s := openTemp(t)
	src, err := s.CreateSource(Source{Kind: "m3u", Name: "x", URL: "http://x", Dedupe: true})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetSource(src.ID)
	if !got.Dedupe {
		t.Fatal("dedupe not stored on create")
	}
	got.Dedupe = false
	s.UpdateSource(got)
	if again, _ := s.GetSource(src.ID); again.Dedupe {
		t.Error("dedupe not cleared on update")
	}
}

func TestSetChannelsHiddenBulk(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	if err := s.UpsertChannels(src.ID, entries("a", "b", "c", "d")); err != nil {
		t.Fatal(err)
	}
	all := channelsByKey(t, s)
	ids := []int64{all["a"].ID, all["c"].ID}
	n, err := s.SetChannelsHidden(ids, false)
	if err != nil || n != 2 {
		t.Fatalf("SetChannelsHidden = %d, %v", n, err)
	}
	got := channelsByKey(t, s)
	if got["a"].Hidden || got["c"].Hidden {
		t.Error("a and c should be visible")
	}
	if !got["b"].Hidden || !got["d"].Hidden {
		t.Error("b and d should stay hidden")
	}
	if n, _ := s.SetChannelsHidden(nil, true); n != 0 {
		t.Errorf("empty ids = %d", n)
	}
}

func TestWaitChangeReturnsImmediatelyWhenVersionDiffers(t *testing.T) {
	s := openTemp(t)
	v := s.Version()
	got := s.WaitChange(context.Background(), v+12345, time.Second)
	if got != v {
		t.Errorf("WaitChange = %d, want current %d without waiting", got, v)
	}
}

func TestWaitChangeTimesOutWithSameVersion(t *testing.T) {
	s := openTemp(t)
	v := s.Version()
	start := time.Now()
	if got := s.WaitChange(context.Background(), v, 50*time.Millisecond); got != v {
		t.Errorf("timeout returned %d, want %d", got, v)
	}
	if time.Since(start) < 40*time.Millisecond {
		t.Error("returned before the timeout")
	}
}

func TestWaitChangeWakesOnChannelChange(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	s.UpsertChannels(src.ID, entries("a"))
	v := s.Version()
	id := channelsByKey(t, s)["a"].ID
	go func() {
		time.Sleep(30 * time.Millisecond)
		s.UpdateChannel(id, "", false)
	}()
	start := time.Now()
	got := s.WaitChange(context.Background(), v, 5*time.Second)
	if got == v || time.Since(start) > 2*time.Second {
		t.Errorf("WaitChange = %d after %v, want a new version quickly", got, time.Since(start))
	}
}

func TestWaitChangeStopsWhenContextEnds(t *testing.T) {
	s := openTemp(t)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	start := time.Now()
	s.WaitChange(ctx, s.Version(), 5*time.Second)
	if time.Since(start) > time.Second {
		t.Error("did not stop when the request went away")
	}
}

func TestMutationsBumpVersion(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	steps := []struct {
		name string
		do   func()
	}{
		{"UpsertChannels", func() { s.UpsertChannels(src.ID, entries("a", "b")) }},
		{"UpdateChannel", func() { s.UpdateChannel(channelsByKey(t, s)["a"].ID, "x", false) }},
		{"MoveChannel", func() { s.MoveChannel(channelsByKey(t, s)["b"].ID, 1) }},
		{"SetChannelsHidden", func() { s.SetChannelsHidden([]int64{channelsByKey(t, s)["a"].ID}, true) }},
		{"SetChannelsGroup", func() { s.SetChannelsGroup([]int64{channelsByKey(t, s)["a"].ID}, "Fav") }},
		{"SetChannelsNoLink", func() { s.SetChannelsNoLink([]int64{channelsByKey(t, s)["a"].ID}, true) }},
		{"SetFavorite", func() { s.SetFavorite("ana@example.com", channelsByKey(t, s)["a"].ID, true) }},
		{"MoveChannels", func() { s.MoveChannels([]int64{channelsByKey(t, s)["a"].ID}, 2) }},
		{"UpdateSource", func() { got, _ := s.GetSource(src.ID); got.Name = "renamed"; s.UpdateSource(got) }},
		{"DeleteSource", func() { s.DeleteSource(src.ID) }},
	}
	for _, st := range steps {
		before := s.Version()
		st.do()
		if s.Version() == before {
			t.Errorf("%s did not bump the version", st.name)
		}
	}
}

func TestGroupOverrideSurvivesRefresh(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	withGroup := func(g string) []ChannelEntry {
		es := entries("a", "b")
		for i := range es {
			es[i].Group = g
		}
		return es
	}
	if err := s.UpsertChannels(src.ID, withGroup("News")); err != nil {
		t.Fatal(err)
	}
	n, err := s.SetChannelsGroup([]int64{channelsByKey(t, s)["a"].ID}, "Fav")
	if err != nil || n != 1 {
		t.Fatalf("SetChannelsGroup = %d, %v", n, err)
	}
	if err := s.UpsertChannels(src.ID, withGroup("Noticias")); err != nil {
		t.Fatal(err)
	}
	got := channelsByKey(t, s)
	if a := got["a"]; a.Group != "Fav" || a.CustomGroup != "Fav" || a.OriginalGroup != "Noticias" {
		t.Errorf("a after refresh = group %q custom %q original %q", a.Group, a.CustomGroup, a.OriginalGroup)
	}
	if b := got["b"]; b.Group != "Noticias" || b.CustomGroup != "" {
		t.Errorf("b should follow its source, got group %q custom %q", b.Group, b.CustomGroup)
	}

	// An empty group drops the override and the source's group shows again.
	if _, err := s.SetChannelsGroup([]int64{got["a"].ID}, ""); err != nil {
		t.Fatal(err)
	}
	if a := channelsByKey(t, s)["a"]; a.Group != "Noticias" || a.CustomGroup != "" {
		t.Errorf("a after reset = group %q custom %q", a.Group, a.CustomGroup)
	}
	if n, _ := s.SetChannelsGroup(nil, "Fav"); n != 0 {
		t.Errorf("empty ids = %d", n)
	}
	if n, _ := s.SetChannelsGroup([]int64{9999}, "Fav"); n != 0 {
		t.Errorf("unknown id = %d", n)
	}
}

func order(t *testing.T, s *Store) string {
	t.Helper()
	chs, err := s.ListChannels(false)
	if err != nil {
		t.Fatal(err)
	}
	out := ""
	for i, c := range chs {
		if c.Position != i+1 {
			t.Errorf("position %d for %s, want %d", c.Position, c.Key, i+1)
		}
		out += c.Key
	}
	return out
}

func TestMoveChannelsMovesABlockInListOrder(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	if err := s.UpsertChannels(src.ID, entries("a", "b", "c", "d", "e")); err != nil {
		t.Fatal(err)
	}
	ids := func(keys ...string) []int64 {
		all := channelsByKey(t, s)
		var out []int64
		for _, k := range keys {
			out = append(out, all[k].ID)
		}
		return out
	}
	// Selection order does not matter: the block keeps the list's order.
	if err := s.MoveChannels(ids("d", "b"), 1); err != nil {
		t.Fatal(err)
	}
	if got := order(t, s); got != "bdace" {
		t.Errorf("order = %s, want bdace", got)
	}
	// The first moved channel lands on the requested number.
	if err := s.MoveChannels(ids("b", "e"), 3); err != nil {
		t.Fatal(err)
	}
	if got := order(t, s); got != "dabec" {
		t.Errorf("order = %s, want dabec", got)
	}
	// Beyond the end clamps; below 1 clamps to the top.
	if err := s.MoveChannels(ids("d", "a"), 99); err != nil {
		t.Fatal(err)
	}
	if got := order(t, s); got != "becda" {
		t.Errorf("order = %s, want becda", got)
	}
	if err := s.MoveChannels(ids("c"), -5); err != nil {
		t.Fatal(err)
	}
	if got := order(t, s); got != "cbeda" {
		t.Errorf("order = %s, want cbeda", got)
	}
}

func TestMoveChannelsUnknownIDs(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	if err := s.UpsertChannels(src.ID, entries("a", "b")); err != nil {
		t.Fatal(err)
	}
	if err := s.MoveChannels([]int64{9999}, 1); err != ErrNotFound {
		t.Errorf("unknown id = %v, want ErrNotFound", err)
	}
	if err := s.MoveChannels(nil, 1); err != ErrNotFound {
		t.Errorf("no ids = %v, want ErrNotFound", err)
	}
	if got := order(t, s); got != "ab" {
		t.Errorf("order changed to %s", got)
	}
}

func TestUpsertChannelsDuplicatesArriveHiddenAndTagged(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "go2rtc") // cameras normally arrive visible
	es := entries("a", "b")
	es[1].Duplicate = true
	if err := s.UpsertChannels(src.ID, es); err != nil {
		t.Fatal(err)
	}
	got := channelsByKey(t, s)
	if got["a"].Hidden || got["a"].Duplicate {
		t.Errorf("a = %+v, want visible, not a duplicate", got["a"])
	}
	if !got["b"].Hidden || !got["b"].Duplicate {
		t.Errorf("b = %+v, want hidden duplicate", got["b"])
	}

	// The user shows b; next refresh b is no longer a duplicate and a becomes one:
	// tags follow the source, visibility stays the user's choice.
	if _, err := s.SetChannelsHidden([]int64{got["b"].ID}, false); err != nil {
		t.Fatal(err)
	}
	es = entries("a", "b")
	es[0].Duplicate = true
	if err := s.UpsertChannels(src.ID, es); err != nil {
		t.Fatal(err)
	}
	got = channelsByKey(t, s)
	if got["a"].Hidden || !got["a"].Duplicate {
		t.Errorf("a = %+v, want still visible, now tagged", got["a"])
	}
	if got["b"].Hidden || got["b"].Duplicate {
		t.Errorf("b = %+v, want still visible, tag cleared", got["b"])
	}
}

func TestTVOwnerAndClaimingUnownedTVs(t *testing.T) {
	s := openTemp(t)
	a, _ := s.CreateTV("Sala", "h1")
	b, _ := s.CreateTV("Quarto", "h2")
	if err := s.SetTVOwner(a.ID, "ana@example.com"); err != nil {
		t.Fatal(err)
	}
	n, err := s.ClaimUnownedTVs("bob@example.com")
	if err != nil || n != 1 {
		t.Fatalf("claim = %d, %v", n, err)
	}
	tvs, _ := s.ListTVs()
	owners := map[int64]string{}
	for _, tv := range tvs {
		owners[tv.ID] = tv.Owner
	}
	if owners[a.ID] != "ana@example.com" || owners[b.ID] != "bob@example.com" {
		t.Errorf("owners = %v", owners)
	}
	if n, _ := s.ClaimUnownedTVs("carol@example.com"); n != 0 {
		t.Errorf("nothing left to claim, got %d", n)
	}
	if n, _ := s.ClaimUnownedTVs(""); n != 0 {
		t.Errorf("an empty owner claims nothing, got %d", n)
	}
	if err := s.SetTVOwner(9999, "x"); err != ErrNotFound {
		t.Errorf("unknown TV = %v", err)
	}
}

func TestFavoritesAreKeptPerAccount(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	if err := s.UpsertChannels(src.ID, entries("a", "b", "c")); err != nil {
		t.Fatal(err)
	}
	ch := channelsByKey(t, s)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.SetFavorite("ana@example.com", ch["a"].ID, true))
	must(s.SetFavorite("ana@example.com", ch["c"].ID, true))
	must(s.SetFavorite("ana@example.com", ch["c"].ID, true)) // twice is fine
	must(s.SetFavorite("bob@example.com", ch["b"].ID, true))
	fav, err := s.Favorites("ana@example.com")
	if err != nil || len(fav) != 2 || !fav[ch["a"].ID] || !fav[ch["c"].ID] {
		t.Errorf("ana = %v, %v", fav, err)
	}
	must(s.SetFavorite("ana@example.com", ch["a"].ID, false))
	if fav, _ := s.Favorites("ana@example.com"); len(fav) != 1 || !fav[ch["c"].ID] {
		t.Errorf("ana after unstar = %v", fav)
	}
	if fav, _ := s.Favorites("bob@example.com"); len(fav) != 1 || !fav[ch["b"].ID] {
		t.Errorf("bob = %v", fav)
	}
	if err := s.SetFavorite("ana@example.com", 9999, true); err != ErrNotFound {
		t.Errorf("unknown channel = %v", err)
	}
	// Deleting the source drops its channels' favorites.
	must(s.DeleteSource(src.ID))
	if fav, _ := s.Favorites("bob@example.com"); len(fav) != 0 {
		t.Errorf("favorites of deleted channels = %v", fav)
	}
}

func TestSettings(t *testing.T) {
	s := openTemp(t)
	if v, err := s.Setting("epg_url"); err != nil || v != "" {
		t.Errorf("unset = %q, %v", v, err)
	}
	if err := s.SetSetting("epg_url", "https://guide.test/a.xml"); err != nil {
		t.Fatal(err)
	}
	s.SetSetting("epg_url", "https://guide.test/b.xml")
	if v, _ := s.Setting("epg_url"); v != "https://guide.test/b.xml" {
		t.Errorf("setting = %q", v)
	}
}

func TestTVDeviceIsKeptWithTheTV(t *testing.T) {
	s := openTemp(t)
	tv, _ := s.CreateTV("Sala", "h-dev")
	got, _ := s.FindTVByTokenHash("h-dev")
	if got.Device != (Device{}) || !got.Device.ReportedAt.IsZero() {
		t.Errorf("a new TV reported nothing yet = %+v", got.Device)
	}
	at := time.Unix(1_800_000_000, 0)
	d := Device{App: "0.16.0", Model: "UN50DU8000GXZD", IP: "192.168.1.21", MAC: "00:11:22:33:44:55", Network: "wifi"}
	if err := s.SetTVDevice(tv.ID, d, at); err != nil {
		t.Fatal(err)
	}
	tvs, _ := s.ListTVs()
	want := d
	want.ReportedAt = at
	if tvs[0].Device != want {
		t.Errorf("device = %+v, want %+v", tvs[0].Device, want)
	}
	if err := s.SetTVDevice(999, d, at); err != ErrNotFound {
		t.Errorf("unknown TV = %v", err)
	}
}

func TestTVLastChannelKeepsThePlayedOne(t *testing.T) {
	s := openTemp(t)
	tv, _ := s.CreateTV("Sala", "h-last")
	if err := s.SetTVLastChannel(tv.ID, 7); err != nil {
		t.Fatal(err)
	}
	s.SetTVLastChannel(tv.ID, 0) // stopping keeps it
	got, _ := s.FindTVByTokenHash("h-last")
	if got.LastChannelID != 7 {
		t.Errorf("last channel = %d", got.LastChannelID)
	}
	if err := s.SetTVLastChannel(999, 7); err != ErrNotFound {
		t.Errorf("unknown TV = %v", err)
	}
}

func TestUpsertStoresCopyOf(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	es := entries("fhd", "hd")
	es[1].Duplicate, es[1].CopyOf = true, "fhd"
	if err := s.UpsertChannels(src.ID, es); err != nil {
		t.Fatal(err)
	}
	if got := channelsByKey(t, s); got["hd"].CopyOf != "fhd" || got["fhd"].CopyOf != "" {
		t.Fatalf("after insert: hd=%q fhd=%q", got["hd"].CopyOf, got["fhd"].CopyOf)
	}
	es[1].CopyOf = "other"
	s.UpsertChannels(src.ID, es)
	if got := channelsByKey(t, s); got["hd"].CopyOf != "other" {
		t.Fatalf("after update: %q", got["hd"].CopyOf)
	}
	s.UpsertChannels(src.ID, entries("fhd", "hd")) // dedupe turned off: no links
	if got := channelsByKey(t, s); got["hd"].CopyOf != "" {
		t.Fatalf("after a refresh without dedupe: %q", got["hd"].CopyOf)
	}
}

func TestCopiesArePerAccount(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	s.UpsertChannels(src.ID, entries("fhd", "hd"))
	ch := channelsByKey(t, s)
	main, hd := ch["fhd"].ID, ch["hd"].ID
	v := s.Version()
	if err := s.SetCopy("ana@example.com", main, hd); err != nil {
		t.Fatal(err)
	}
	if s.Version() == v {
		t.Error("saving a copy must bump the version (TVs reload)")
	}
	if got, _ := s.Copies("ana@example.com"); got[main] != hd || len(got) != 1 {
		t.Errorf("ana = %v", got)
	}
	if got, _ := s.Copies("bob@example.com"); len(got) != 0 {
		t.Errorf("bob = %v", got)
	}
	s.SetCopy("ana@example.com", main, hd) // again: still one row
	if err := s.SetCopy("ana@example.com", main, main); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Copies("ana@example.com"); len(got) != 0 {
		t.Errorf("picking the main copy should clear the choice: %v", got)
	}
	if err := s.SetCopy("ana@example.com", 9999, hd); err == nil {
		t.Error("unknown channel should fail")
	}
}

func TestListPlayableIsTheVisibleChannelsAndTheCopies(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u") // new m3u channels arrive hidden
	es := entries("fhd", "hd", "other", "gone")
	es[1].Duplicate, es[1].CopyOf = true, "fhd"
	es[3].Duplicate, es[3].CopyOf = true, "fhd"
	s.UpsertChannels(src.ID, es)
	s.UpsertChannels(src.ID, es[:3]) // "gone" left the playlist
	s.UpdateChannel(channelsByKey(t, s)["fhd"].ID, "", false)
	got, err := s.ListPlayable()
	if err != nil {
		t.Fatal(err)
	}
	keys := []string{}
	for _, c := range got {
		keys = append(keys, c.Key)
	}
	if len(keys) != 2 || keys[0] != "fhd" || keys[1] != "hd" {
		t.Errorf("playable = %v, want [fhd hd]", keys)
	}
}

func TestUpsertAdoptsRowsKeyedByAnOldHost(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	old := []ChannelEntry{
		{Key: "http://a.example/u/p/1", Name: "89 FM", Group: "RADIOS", Kind: "stream", StreamRef: "http://a.example/u/p/1"},
		{Key: "http://b.example/u/p/1", Name: "89 FM", Group: "RADIOS", Kind: "stream", StreamRef: "http://b.example/u/p/1"},
		{Key: "http://a.example/u/p/2", Name: "CBN", Group: "RADIOS", Kind: "stream", StreamRef: "http://a.example/u/p/2"},
	}
	s.UpsertChannels(src.ID, old[:1])
	s.UpsertChannels(src.ID, old[1:]) // the host changed once: a hidden duplicate
	rows := channelsByKey(t, s)
	shown := rows["http://a.example/u/p/1"]
	s.UpdateChannel(shown.ID, "Minha FM", false) // the admin showed and renamed the first one
	s.SetFavorite("ana", shown.ID, true)

	err := s.UpsertChannels(src.ID, []ChannelEntry{
		{Key: "/u/p/1", Name: "89 FM", Group: "RADIOS", Kind: "stream", StreamRef: "http://c.example/u/p/1"},
		{Key: "/u/p/2", Name: "CBN", Group: "RADIOS", Kind: "stream", StreamRef: "http://c.example/u/p/2"},
	})
	if err != nil {
		t.Fatal(err)
	}
	all, _ := s.ListChannels(false)
	if len(all) != 2 {
		t.Fatalf("channels = %+v, want one row per stream", all)
	}
	got := channelsByKey(t, s)["/u/p/1"]
	if got.ID != shown.ID || got.Hidden || got.Missing || got.Name != "Minha FM" || got.StreamRef != "http://c.example/u/p/1" {
		t.Errorf("adopted = %+v, want the shown row with the new stream", got)
	}
	if fav, _ := s.Favorites("ana"); !fav[shown.ID] {
		t.Error("the favorite stays")
	}
	if cbn := channelsByKey(t, s)["/u/p/2"]; cbn.Missing || cbn.ID == 0 {
		t.Errorf("cbn = %+v", cbn)
	}
}

func TestTVBlocksAreKeptPerTVAndReplacedWhole(t *testing.T) {
	s := openTemp(t)
	sala, _ := s.CreateTV("Sala", "h1")
	quarto, _ := s.CreateTV("Quarto", "h2")
	v := s.Version()
	b := Blocks{Groups: map[string]bool{"Adultos": true}, Channels: map[int64]bool{7: true},
		Movies: map[string]bool{"Filmes | Terror": true}, Series: map[string]bool{"Series | Adultos": true}}
	if err := s.SetTVBlocks(sala.ID, b); err != nil {
		t.Fatal(err)
	}
	if s.Version() == v {
		t.Error("the TV must reload its list")
	}
	got, err := s.TVBlocks(sala.ID)
	if err != nil || !got.Groups["Adultos"] || !got.Channels[7] || !got.Movies["Filmes | Terror"] || !got.Series["Series | Adultos"] {
		t.Errorf("blocks = %+v %v", got, err)
	}
	if other, _ := s.TVBlocks(quarto.ID); !other.Empty() {
		t.Errorf("another TV = %+v", other)
	}
	s.SetTVBlocks(sala.ID, Blocks{Channels: map[int64]bool{8: true}})
	if got, _ := s.TVBlocks(sala.ID); got.Groups["Adultos"] || !got.Channels[8] || len(got.Channels) != 1 {
		t.Errorf("replaced = %+v", got)
	}
	s.RevokeTV(sala.ID)
	if err := s.DeleteTV(sala.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.TVBlocks(sala.ID); !got.Empty() {
		t.Errorf("a removed TV's blocks go with it: %+v", got)
	}
}

func TestVODTitlesInCategories(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	s.UpsertVOD(src.ID, []VODEntry{movie("1", "A", "Filmes | Terror"), movie("2", "B", "Filmes | Drama"), movie("1", "A", "Filmes | Drama"),
		episode("10", "S", 1, 1, "Series | Adultos")})
	got, err := s.VODTitlesIn("movie", []string{"Filmes | Terror"})
	if err != nil || len(got) != 1 {
		t.Fatalf("terror = %v %v", got, err)
	}
	movies, _, _ := s.VODCatalog("movie")
	if !got[movies[0].ID] {
		t.Errorf("A is in Terror: %v", got)
	}
	if none, _ := s.VODTitlesIn("movie", nil); len(none) != 0 {
		t.Errorf("no categories = %v", none)
	}
	if series, _ := s.VODTitlesIn("series", []string{"Series | Adultos"}); len(series) != 1 {
		t.Errorf("series = %v", series)
	}
}

func TestNoLinkIsKeptAcrossRefreshesAndCanBeUndone(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	if err := s.UpsertChannels(src.ID, entries("a", "b")); err != nil {
		t.Fatal(err)
	}
	if n, err := s.SetChannelsNoLink([]int64{channelsByKey(t, s)["a"].ID}, true); err != nil || n != 1 {
		t.Fatalf("SetChannelsNoLink = %d, %v", n, err)
	}
	if err := s.UpsertChannels(src.ID, entries("a", "b")); err != nil { // a refresh
		t.Fatal(err)
	}
	got := channelsByKey(t, s)
	if !got["a"].NoLink || got["b"].NoLink {
		t.Errorf("after refresh: a.NoLink=%v b.NoLink=%v, want true false", got["a"].NoLink, got["b"].NoLink)
	}
	if _, err := s.SetChannelsNoLink([]int64{got["a"].ID}, false); err != nil {
		t.Fatal(err)
	}
	if channelsByKey(t, s)["a"].NoLink {
		t.Error("undone: links again")
	}
}

func TestSourceSmartGroupsFlagPersists(t *testing.T) {
	s := openTemp(t)
	src, err := s.CreateSource(Source{Kind: "m3u", Name: "x", URL: "http://x", SmartGroups: true})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetSource(src.ID)
	if !got.SmartGroups {
		t.Fatal("smart groups not stored on create")
	}
	before := s.Version()
	got.SmartGroups = false
	if err := s.UpdateSource(got); err != nil {
		t.Fatal(err)
	}
	if again, _ := s.GetSource(src.ID); again.SmartGroups {
		t.Error("smart groups not cleared on update")
	}
	if s.Version() == before {
		t.Error("the TVs reload their list when it changes")
	}
}
