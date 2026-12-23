package trailers

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The channel's real search answer for "Jogos Vorazes Amanhecer na Colheita" (2026-12-21,
// titles in Portuguese).
var reapingSearch = []Video{
	{ID: "QeKUzKn5O1I", Title: "Jogos Vorazes - Amanhecer na Colheita | Trailer Oficial Legendado", Duration: 145},
	{ID: "LEha328TNz8", Title: "Jogos Vorazes - Amanhecer na Colheita | Trailer 2 Oficial Legendado", Duration: 145},
	{ID: "JxTJYPApzYc", Title: "Jogos Vorazes - Amanhecer na Colheita | Trailer Oficial Dublado", Duration: 145},
	{ID: "nnPC8ANGlGs", Title: "Jogos Vorazes - Amanhecer na Colheita | Trailer Oficial Legendado", Duration: 131},
	{ID: "I7i-ou55ljk", Title: "Jogos Vorazes - Amanhecer na Colheita | Teaser Trailer Especial | Feliz Aniversário, Haymitch", Duration: 166},
	{ID: "b4yrPntIWjQ", Title: "Jogos Vorazes - Amanhecer na Colheita | Teaser Trailer Especial | Antes e Depois", Duration: 28},
	{ID: "lgz4RMmbsnc", Title: "Jogos Vorazes: Amanhecer na Colheita | Teaser | 20 de novembro de 2026 nos cinemas", Duration: 55},
	{ID: "McvMVqdK_hQ", Title: "Jogos Vorazes - A Cantiga dos Pássaros e das Serpentes | Trailer Dublado", Duration: 151},
	{ID: "t8lVAOBcg48", Title: "Jogos Vorazes - A Cantiga dos Pássaros e das Serpentes | Trailer 2 Dublado", Duration: 160},
}

func TestPickChannelTrailersDubbedFirstThenNewestSubtitled(t *testing.T) {
	got := PickChannelTrailers(reapingSearch, "Jogos Vorazes: Amanhecer na Colheita")
	want := []string{"JxTJYPApzYc", "LEha328TNz8", "QeKUzKn5O1I"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("picked %v, want %v (dubbed trailer, then trailer 2 subtitled, then the first subtitled)", got, want)
	}
}

func TestPickChannelTrailersOnlyTheSameTitle(t *testing.T) {
	// A sequel, a prequel and other films of the saga are not the title.
	if got := PickChannelTrailers(reapingSearch, "Jogos Vorazes"); len(got) != 0 {
		t.Errorf("Jogos Vorazes (2012) got %v: other films' trailers", got)
	}
	got := PickChannelTrailers(reapingSearch, "Jogos Vorazes: A Cantiga dos Pássaros e das Serpentes")
	if !reflect.DeepEqual(got, []string{"t8lVAOBcg48", "McvMVqdK_hQ"}) {
		t.Errorf("Cantiga got %v", got)
	}
}

func TestPickChannelTrailersNumbersAndSequelDigits(t *testing.T) {
	videos := []Video{
		{ID: "2JSy9OgwP7I", Title: "Duna: Parte 2 | Trailer Legendado", Duration: 145},
		{ID: "CBooJPJpFHE", Title: "Duna: Parte 3 | Trailer Oficial Dublado", Duration: 168},
		{ID: "qnR0s1QVknI", Title: "Avatar 3 - Fogo e Cinzas | Trailer Oficial Dublado", Duration: 151},
		{ID: "YyhPMphxMdw", Title: "Avatar 3 - Fogo e Cinzas | Trailer 2 Oficial Dublado", Duration: 153},
		{ID: "xRCIxsy-QAw", Title: "Avatar | Trailer Dublado", Duration: 94},
	}
	// TMDB pt-BR says "Duna: Parte Dois": number words are digits.
	if got := PickChannelTrailers(videos, "Duna: Parte Dois"); !reflect.DeepEqual(got, []string{"2JSy9OgwP7I"}) {
		t.Errorf("Duna: Parte Dois got %v", got)
	}
	// The channel adds the sequel's number TMDB leaves out ("Avatar 3 - Fogo e Cinzas").
	if got := PickChannelTrailers(videos, "Avatar: Fogo e Cinzas"); !reflect.DeepEqual(got, []string{"YyhPMphxMdw", "qnR0s1QVknI"}) {
		t.Errorf("Avatar: Fogo e Cinzas got %v", got)
	}
	if got := PickChannelTrailers(videos, "Avatar"); !reflect.DeepEqual(got, []string{"xRCIxsy-QAw"}) {
		t.Errorf("Avatar got %v", got)
	}
	// A number at the end is the sequel itself, not the first film.
	sequel := []Video{{ID: "insideout02", Title: "Divertida Mente 2 | Trailer Oficial Dublado", Duration: 140}}
	if got := PickChannelTrailers(sequel, "Divertida Mente"); len(got) != 0 {
		t.Errorf("Divertida Mente got the sequel's %v", got)
	}
}

func TestPickChannelTrailersLeavesOutWhatIsNotATrailer(t *testing.T) {
	videos := []Video{
		{ID: "aaaaaaaaaaa", Title: "Filme X | Spot de TV Dublado", Duration: 30},
		{ID: "bbbbbbbbbbb", Title: "Filme X | Cena Exclusiva", Duration: 90},
		{ID: "ccccccccccc", Title: "Filme X | Entrevista com o elenco", Duration: 600},
		{ID: "ddddddddddd", Title: "Filme X Trailer Dublado", Duration: 120},                      // not the channel's "name | what" form
		{ID: "eeeeeeeeeee", Title: "Filme X | Trailer Dublado | Versão estendida", Duration: 900}, // too long for a trailer
		{ID: "fffffffffff", Title: "Filme X | Teaser Dublado", Duration: 0},                       // length unknown: kept
		{ID: "not a key!!", Title: "Filme X | Trailer Dublado", Duration: 120},
	}
	if got := PickChannelTrailers(videos, "Filme X"); !reflect.DeepEqual(got, []string{"fffffffffff"}) {
		t.Errorf("got %v, want only the teaser", got)
	}
	if got := PickChannelTrailers(nil, "Filme X"); len(got) != 0 {
		t.Errorf("no videos: %v", got)
	}
	if got := PickChannelTrailers(videos, "  ?! "); len(got) != 0 {
		t.Errorf("a name without words matches nothing: %v", got)
	}
}

func TestPickChannelTrailersFinalAndTeasersLast(t *testing.T) {
	videos := []Video{
		{ID: "teaserdub01", Title: "Filme Y | Teaser Trailer Dublado", Duration: 60},
		{ID: "trailer1dub", Title: "Filme Y | Trailer Dublado", Duration: 120},
		{ID: "finaldub001", Title: "Filme Y | Trailer Final Dublado", Duration: 150},
		{ID: "orig0000001", Title: "Filme Y | Trailer Oficial", Duration: 150},
	}
	want := []string{"finaldub001", "trailer1dub", "orig0000001"}
	if got := PickChannelTrailers(videos, "Filme Y"); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// fakeSearch answers a channel search, counting the searches.
type fakeSearch struct {
	calls   atomic.Int32
	videos  []Video
	err     error
	wait    time.Duration
	queries sync.Map
}

func (f *fakeSearch) Search(_ context.Context, channel, query string) ([]Video, error) {
	f.calls.Add(1)
	f.queries.Store(channel+" "+query, true)
	time.Sleep(f.wait)
	return f.videos, f.err
}

// memChannelStore keeps channel answers in memory.
type memChannelStore struct {
	mu   sync.Mutex
	keys map[string][]string
	at   map[string]time.Time
}

func (m *memChannelStore) ChannelTrailers(key string) ([]string, time.Time, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k, ok := m.keys[key]
	return k, m.at[key], ok, nil
}

func (m *memChannelStore) SetChannelTrailers(key string, keys []string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.keys == nil {
		m.keys, m.at = map[string][]string{}, map[string]time.Time{}
	}
	m.keys[key], m.at[key] = keys, at
	return nil
}

func TestChannelSearchesOnceAndKeepsTheAnswer(t *testing.T) {
	s := &fakeSearch{videos: reapingSearch}
	st := &memChannelStore{}
	c := &Channel{Handle: "@ingresso-com", Search: s, Store: st}
	ctx := context.Background()
	got := c.Trailers(ctx, "Jogos Vorazes: Amanhecer na Colheita", 2026, time.Second)
	if len(got) != 3 || got[0] != "JxTJYPApzYc" {
		t.Fatalf("got %v", got)
	}
	if _, ok := s.queries.Load("@ingresso-com Jogos Vorazes: Amanhecer na Colheita"); !ok {
		t.Error("the channel is searched for the name")
	}
	again := c.Trailers(ctx, "Jogos Vorazes: Amanhecer na Colheita", 2026, time.Second)
	if !reflect.DeepEqual(got, again) || s.calls.Load() != 1 {
		t.Errorf("second ask: %v, %d searches (want the kept answer, 1 search)", again, s.calls.Load())
	}
	// Kept in the store: another Channel (a restart) does not search again.
	c2 := &Channel{Handle: "@ingresso-com", Search: s, Store: st}
	if got2 := c2.Trailers(ctx, "Jogos Vorazes: Amanhecer na Colheita", 2026, time.Second); !reflect.DeepEqual(got, got2) || s.calls.Load() != 1 {
		t.Errorf("after a restart: %v, %d searches", got2, s.calls.Load())
	}
}

func TestChannelAsksAgainWhenTheAnswerIsOld(t *testing.T) {
	s := &fakeSearch{}
	now := time.Unix(1_800_000_000, 0)
	c := &Channel{Handle: "@ingresso-com", Search: s, Store: &memChannelStore{}, Now: func() time.Time { return now }}
	ctx := context.Background()
	if got := c.Trailers(ctx, "Filme Novo", 2026, time.Second); len(got) != 0 {
		t.Fatalf("nothing on the channel: %v", got)
	}
	c.Trailers(ctx, "Filme Novo", 2026, time.Second)
	if s.calls.Load() != 1 {
		t.Fatalf("a miss is kept too: %d searches", s.calls.Load())
	}
	now = now.Add(ChannelMissKeep + time.Minute) // its trailer may be out now
	s.videos = []Video{{ID: "novo0000001", Title: "Filme Novo | Trailer Dublado", Duration: 120}}
	if got := c.Trailers(ctx, "Filme Novo", 2026, time.Second); !reflect.DeepEqual(got, []string{"novo0000001"}) || s.calls.Load() != 2 {
		t.Errorf("after the miss expired: %v, %d searches", got, s.calls.Load())
	}
	now = now.Add(ChannelKeep - time.Hour)
	c.Trailers(ctx, "Filme Novo", 2026, time.Second)
	if s.calls.Load() != 2 {
		t.Errorf("a found answer is kept longer: %d searches", s.calls.Load())
	}
}

func TestChannelSkipsOldFilmsAndEmptyNames(t *testing.T) {
	s := &fakeSearch{videos: []Video{{ID: "remake00001", Title: "O Rei Leão | Trailer Dublado", Duration: 120}}}
	c := &Channel{Handle: "@ingresso-com", Search: s, Store: &memChannelStore{}}
	if got := c.Trailers(context.Background(), "O Rei Leão", 1994, time.Second); len(got) != 0 {
		t.Errorf("a 1994 film got %v (the channel's trailer would be the remake's)", got)
	}
	if got := c.Trailers(context.Background(), " - ", 2020, time.Second); len(got) != 0 {
		t.Errorf("no name: %v", got)
	}
	if s.calls.Load() != 0 {
		t.Errorf("%d searches, want none", s.calls.Load())
	}
	// Year unknown: searched.
	if got := c.Trailers(context.Background(), "O Rei Leão", 0, time.Second); !reflect.DeepEqual(got, []string{"remake00001"}) {
		t.Errorf("year unknown: %v", got)
	}
	var nilChannel *Channel
	if got := nilChannel.Trailers(context.Background(), "O Rei Leão", 2019, time.Second); got != nil {
		t.Errorf("no channel: %v", got)
	}
}

func TestChannelFailureIsNotKeptButNotRetriedAtOnce(t *testing.T) {
	s := &fakeSearch{err: errors.New("Sign in to confirm you're not a bot")}
	now := time.Unix(1_800_000_000, 0)
	st := &memChannelStore{}
	var logged []string
	var mu sync.Mutex
	c := &Channel{Handle: "@ingresso-com", Search: s, Store: st, Now: func() time.Time { return now },
		Log: func(msg string) { mu.Lock(); logged = append(logged, msg); mu.Unlock() }}
	ctx := context.Background()
	if got := c.Trailers(ctx, "Filme Z", 2025, time.Second); len(got) != 0 {
		t.Fatalf("failed search: %v", got)
	}
	c.Trailers(ctx, "Filme Z", 2025, time.Second)
	if s.calls.Load() != 1 {
		t.Errorf("retried at once: %d searches", s.calls.Load())
	}
	if len(st.keys) != 0 {
		t.Error("a failure is not kept as a miss")
	}
	mu.Lock()
	if len(logged) != 1 {
		t.Errorf("logged %v, want the failure once", logged)
	}
	mu.Unlock()
	now = now.Add(channelRetry + time.Second)
	s.err, s.videos = nil, []Video{{ID: "filmez00001", Title: "Filme Z | Trailer Legendado", Duration: 100}}
	if got := c.Trailers(ctx, "Filme Z", 2025, time.Second); !reflect.DeepEqual(got, []string{"filmez00001"}) {
		t.Errorf("after the pause: %v", got)
	}
}

func TestChannelSlowSearchAnswersLaterAsks(t *testing.T) {
	s := &fakeSearch{videos: []Video{{ID: "slow0000001", Title: "Filme Lento | Trailer Dublado", Duration: 100}}, wait: 150 * time.Millisecond}
	c := &Channel{Handle: "@ingresso-com", Search: s, Store: &memChannelStore{}}
	ctx := context.Background()
	if got := c.Trailers(ctx, "Filme Lento", 2025, 10*time.Millisecond); len(got) != 0 {
		t.Errorf("not waited for: %v", got)
	}
	time.Sleep(300 * time.Millisecond) // the search went on
	if got := c.Trailers(ctx, "Filme Lento", 2025, 10*time.Millisecond); !reflect.DeepEqual(got, []string{"slow0000001"}) || s.calls.Load() != 1 {
		t.Errorf("later: %v, %d searches", got, s.calls.Load())
	}
}

func TestMergeTrailersPutsTheChannelFirst(t *testing.T) {
	got := MergeTrailers([]string{"chan0000001", "tmdb0000001"}, []string{"tmdb0000001", "tmdb0000002"})
	if !reflect.DeepEqual(got, []string{"chan0000001", "tmdb0000001", "tmdb0000002"}) {
		t.Errorf("merged %v", got)
	}
	if got := MergeTrailers(nil, []string{"tmdb0000001"}); !reflect.DeepEqual(got, []string{"tmdb0000001"}) {
		t.Errorf("no channel trailers: %v", got)
	}
}
