package store

import (
	"testing"
	"time"
)

// clockAt makes the store's clock read t (unix seconds).
func clockAt(s *Store, t int64) { s.SetClock(func() time.Time { return time.Unix(t, 0) }) }

func firstSeen(t *testing.T, s *Store, table, key string) int64 {
	t.Helper()
	var v int64
	if err := s.db.QueryRow(`SELECT first_seen FROM `+table+` WHERE key=?`, key).Scan(&v); err != nil {
		t.Fatalf("first_seen of %s %s: %v", table, key, err)
	}
	return v
}

func addedAt(t *testing.T, s *Store, table, key string) int64 {
	t.Helper()
	var v int64
	if err := s.db.QueryRow(`SELECT added_at FROM `+table+` WHERE key=?`, key).Scan(&v); err != nil {
		t.Fatalf("added_at of %s %s: %v", table, key, err)
	}
	return v
}

func TestFirstSeenIsStampedOnInsertOnly(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	clockAt(s, 1000)
	if err := s.UpsertChannels(src.ID, entries("a")); err != nil {
		t.Fatal(err)
	}
	movie := VODEntry{Kind: "movie", Key: "m1", Name: "Duna", URL: "http://h/movie/u/p/1.mp4"}
	ep := VODEntry{Kind: "series", Key: "e1", Name: "Dark S01E01", URL: "http://h/series/u/p/2.mkv", Series: "Dark", Season: 1, Episode: 1}
	if err := s.UpsertVOD(src.ID, []VODEntry{movie, ep}); err != nil {
		t.Fatal(err)
	}
	clockAt(s, 2000)
	ep2 := VODEntry{Kind: "series", Key: "e2", Name: "Dark S01E02", URL: "http://h/series/u/p/3.mkv", Series: "Dark", Season: 1, Episode: 2}
	if err := s.UpsertChannels(src.ID, entries("a", "b")); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertVOD(src.ID, []VODEntry{movie, ep, ep2}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		table, key string
		want       int64
	}{{"channels", "a", 1000}, {"channels", "b", 2000}, {"vod_titles", "m1", 1000}, {"vod_episodes", "e1", 1000}, {"vod_episodes", "e2", 2000}} {
		if got := firstSeen(t, s, c.table, c.key); got != c.want {
			t.Errorf("%s %s first_seen = %d, want %d (stamped when first stored only)", c.table, c.key, got, c.want)
		}
	}
	// A row from before the migration (no date) stays without one.
	if _, err := s.db.Exec(`UPDATE channels SET first_seen=0 WHERE key='a'`); err != nil {
		t.Fatal(err)
	}
	clockAt(s, 3000)
	if err := s.UpsertChannels(src.ID, entries("a", "b")); err != nil {
		t.Fatal(err)
	}
	if got := firstSeen(t, s, "channels", "a"); got != 0 {
		t.Errorf("an undated row got first_seen %d", got)
	}
}

func TestSetProviderDatesMatchesByStreamID(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	other := mustSource(t, s, "m3u")
	chs := []ChannelEntry{{Key: "x", Name: "X", Kind: "stream", StreamRef: "http://h/u/p/433151"},
		{Key: "y", Name: "Y", Kind: "stream", StreamRef: "http://h/live/y.m3u8"}}
	if err := s.UpsertChannels(src.ID, chs); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertVOD(src.ID, []VODEntry{
		{Kind: "movie", Key: "m1", Name: "Duna", URL: "http://h/movie/u/p/449740.mp4"},
		{Kind: "series", Key: "e1", Name: "Dark S01E01", URL: "http://h/series/u/p/9001.mkv", Series: "Dark", Season: 1, Episode: 1},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertVOD(other.ID, []VODEntry{{Kind: "movie", Key: "m2", Name: "Other", URL: "http://o/movie/u/p/449740.mp4"}}); err != nil {
		t.Fatal(err)
	}
	err := s.SetProviderDates(src.ID, ProviderDates{
		Live: map[string]int64{"433151": 111}, Movies: map[string]int64{"449740": 222}, Episodes: map[string]int64{"9001": 333},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		table, key string
		want       int64
	}{{"channels", "x", 111}, {"channels", "y", 0}, {"vod_titles", "m1", 222}, {"vod_episodes", "e1", 333}, {"vod_titles", "m2", 0}} {
		if got := addedAt(t, s, c.table, c.key); got != c.want {
			t.Errorf("%s %s added_at = %d, want %d", c.table, c.key, got, c.want)
		}
	}
	// Ids the provider did not give keep their date.
	if err := s.SetProviderDates(src.ID, ProviderDates{Movies: map[string]int64{}}); err != nil {
		t.Fatal(err)
	}
	if got := addedAt(t, s, "vod_titles", "m1"); got != 222 {
		t.Errorf("a date not given again was lost: %d", got)
	}
}

func TestStreamID(t *testing.T) {
	for in, want := range map[string]string{
		"http://h/movie/u/p/449740.mp4": "449740",
		"http://h/u/p/433151":           "433151",
		"http://h/movie/u/p/abc.mp4":    "",
		"http://h/u/p/433151?x=1":       "433151",
		"":                              "",
	} {
		if got := StreamID(in); got != want {
			t.Errorf("StreamID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNewsDaysDefaultsAndClamps(t *testing.T) {
	s := openTemp(t)
	for v, want := range map[string]int{"": 14, "0": 1, "500": 90, "abc": 14, "7": 7} {
		if err := s.SetSetting("news_days", v); err != nil {
			t.Fatal(err)
		}
		if got := s.NewsDays(); got != want {
			t.Errorf("news_days %q → %d, want %d", v, got, want)
		}
	}
}

func setDates(t *testing.T, s *Store, table, key string, added, seen int64) {
	t.Helper()
	if _, err := s.db.Exec(`UPDATE `+table+` SET added_at=?, first_seen=? WHERE key=?`, added, seen, key); err != nil {
		t.Fatal(err)
	}
}

func TestNewChannelsAndMoviesNewestFirst(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	if err := s.UpsertChannels(src.ID, entries("old", "seen", "provider", "gone")); err != nil {
		t.Fatal(err)
	}
	setDates(t, s, "channels", "old", 0, 0)         // from before: never new
	setDates(t, s, "channels", "seen", 0, 5000)     // first seen lately
	setDates(t, s, "channels", "provider", 6000, 1) // the provider's date wins
	setDates(t, s, "channels", "gone", 0, 7000)
	if _, err := s.db.Exec(`UPDATE channels SET missing=1 WHERE key='gone'`); err != nil {
		t.Fatal(err)
	}
	got, err := s.NewChannels(4000)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]int64{}
	for _, c := range channelsByKey(t, s) {
		ids[c.Key] = c.ID
	}
	if len(got) != 2 || got[0] != (NewChannel{ID: ids["provider"], Added: 6000}) || got[1] != (NewChannel{ID: ids["seen"], Added: 5000}) {
		t.Errorf("new channels = %+v", got)
	}

	if err := s.UpsertVOD(src.ID, []VODEntry{
		{Kind: "movie", Key: "m1", Name: "Duna", Logo: "http://l/1", URL: "http://h/movie/u/p/1.mp4"},
		{Kind: "movie", Key: "m2", Name: "Velha", URL: "http://h/movie/u/p/2.mp4"},
		{Kind: "movie", Key: "m3", Name: "Nova", URL: "http://h/movie/u/p/3.mp4"},
	}); err != nil {
		t.Fatal(err)
	}
	setDates(t, s, "vod_titles", "m1", 4500, 9000)
	setDates(t, s, "vod_titles", "m2", 100, 9000) // the provider says old
	setDates(t, s, "vod_titles", "m3", 0, 8000)
	movies, err := s.NewMovies(4000)
	if err != nil {
		t.Fatal(err)
	}
	if len(movies) != 2 || movies[0].Name != "Nova" || movies[0].Added != 8000 || movies[1].Name != "Duna" ||
		movies[1].Logo != "http://l/1" || movies[1].Added != 4500 {
		t.Errorf("new movies = %+v", movies)
	}
}

func TestNewSeriesTellsNewFromNewEpisodes(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	ep := func(series, key string, season, n int) VODEntry {
		return VODEntry{Kind: "series", Key: key, Name: series + " " + key, URL: "http://h/series/u/p/" + key + ".mkv",
			Series: series, Season: season, Episode: n}
	}
	if err := s.UpsertVOD(src.ID, []VODEntry{
		ep("Nova", "n1", 1, 1), ep("Nova", "n2", 1, 2),
		ep("Dark", "d1", 1, 1), ep("Dark", "d2", 2, 4), ep("Dark", "d3", 2, 5),
		ep("Lost", "l1", 1, 1), ep("Lost", "l2", 1, 2),
		ep("Antiga", "a1", 1, 1),
	}); err != nil {
		t.Fatal(err)
	}
	for key, d := range map[string][2]int64{
		"n1": {0, 5000}, "n2": {0, 5000}, // all arrived lately: a new series
		"d1": {0, 0}, "d2": {6000, 6000}, "d3": {7000, 7000}, // an old episode without date and two new ones
		"l1": {100, 9000}, "l2": {8000, 9000}, // the provider dates them: one old, one new
		"a1": {0, 0},
	} {
		setDates(t, s, "vod_episodes", key, d[0], d[1])
	}
	got, err := s.NewSeries(4000)
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		name                    string
		added                   int64
		newEps, season, episode int
	}
	var rows []row
	for _, g := range got {
		rows = append(rows, row{g.Name, g.Added, g.NewEpisodes, g.Season, g.Episode})
	}
	want := []row{{"Lost", 8000, 1, 1, 2}, {"Dark", 7000, 2, 2, 5}, {"Nova", 5000, 0, 0, 0}}
	if len(rows) != len(want) {
		t.Fatalf("new series = %+v, want %+v", rows, want)
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Errorf("new series[%d] = %+v, want %+v", i, rows[i], want[i])
		}
	}
}

func TestVODSeasonIsKeptPerSeriesAndSeason(t *testing.T) {
	s := openTemp(t)
	src := mustSource(t, s, "m3u")
	if err := s.UpsertVOD(src.ID, []VODEntry{{Kind: "series", Key: "e1", Name: "Dark S01E01", URL: "http://h/1.mkv", Series: "Dark", Season: 1, Episode: 1}}); err != nil {
		t.Fatal(err)
	}
	series, _, _ := s.VODCatalog("series")
	id := series[0].ID
	if _, _, ok, err := s.VODSeason(id, 1); err != nil || ok {
		t.Fatalf("nothing kept yet: ok=%v err=%v", ok, err)
	}
	at := time.Unix(1_800_000_000, 0)
	if err := s.SetVODSeason(id, 1, `[{"episode":1}]`, at); err != nil {
		t.Fatal(err)
	}
	if err := s.SetVODSeason(id, 2, `[]`, at); err != nil {
		t.Fatal(err)
	}
	data, fetched, ok, err := s.VODSeason(id, 1)
	if err != nil || !ok || data != `[{"episode":1}]` || !fetched.Equal(at) {
		t.Errorf("season 1 = %q %v %v %v", data, fetched, ok, err)
	}
	if data, _, ok, _ := s.VODSeason(id, 2); !ok || data != `[]` {
		t.Errorf("an empty season is kept too: %q %v", data, ok)
	}
	if err := s.SetVODSeason(id, 1, `[{"episode":2}]`, at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if data, _, _, _ := s.VODSeason(id, 1); data != `[{"episode":2}]` {
		t.Errorf("replaced: %q", data)
	}
}
