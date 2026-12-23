// Package vodinfo looks up the details of movies and series (synopsis, genre, cast…)
// on a content guide site in the shape of guiadeconteudo.blog: its search page, then
// the details page of the matching title.
package vodinfo

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// DefaultBase is the guide the server asks by default.
const DefaultBase = "https://guiadeconteudo.blog"

// Collection names a film series (TMDB's collection id).
type Collection struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Person is an actor with the character played, a photo address ("" when none) and the
// actor's TMDB id (for their page; 0 when not from TMDB). The id comes first, so details
// kept before it ("people":[{"name"…) are told apart.
type Person struct {
	ID        int64  `json:"id,omitempty"`
	Name      string `json:"name"`
	Character string `json:"character,omitempty"`
	Photo     string `json:"photo,omitempty"`
}

// Details is what the guide says about a title ("" for what it does not say).
type Details struct {
	Synopsis string `json:"synopsis,omitempty"`
	Genre    string `json:"genre,omitempty"`
	Released string `json:"released,omitempty"`
	Duration string `json:"duration,omitempty"`
	Cast     string `json:"cast,omitempty"`
	Director string `json:"director,omitempty"`
	Image    string `json:"image,omitempty"`
	URL      string `json:"url,omitempty"` // the guide's page (TMDB's, when from TMDB)
	// From TMDB: the wide picture, the rating (0–10), the title's id there, and where the
	// synopsis came from ("tmdb-pt-BR", "tmdb-pt-PT", "guide", "tmdb-en").
	Backdrop string  `json:"backdrop,omitempty"`
	Rating   float64 `json:"rating,omitempty"`
	TMDBID   int64   `json:"tmdbId,omitempty"`
	Source   string  `json:"source,omitempty"`
	// People: the cast with characters and photos (TMDB: the first 8, always present in its
	// answers, maybe empty; null from the guide).
	People []Person `json:"people"`
	// A series from TMDB: "2017–2020" (first episode to last) and each season's year. Years is
	// always written (maybe ""), so a kept answer without it is known to be from before.
	Years       string      `json:"years"`
	SeasonYears map[int]int `json:"seasonYears,omitempty"`
	// Trailer: the YouTube id of its trailer, from TMDB; always written (maybe ""), so a kept
	// answer without it is known to be from before.
	Trailer string `json:"trailer"`
	// Trailers: the trailers best first (Trailer is the first), the rest for when one cannot
	// be fetched; always written from TMDB, so details kept without them are known.
	Trailers []string `json:"trailers"`
	// Collection: the film series a movie belongs to (null when none); always written from
	// TMDB, so details kept without it are known.
	Collection *Collection `json:"collection"`
	// Episodes: a series' episodes the guide lists with a running time ("S01E01" →
	// "00:37:00").
	Episodes map[string]string `json:"episodes,omitempty"`
	// Where: where it can be watched in Brazil, for a title found by its TMDB id (one the
	// playlist may lack); nil for the playlist's own titles, whose details are kept and
	// would go stale.
	Where *Where `json:"where,omitempty"`
}

// Where is where a title can be watched in Brazil (TMDB's data, from JustWatch): by
// subscription, free (also with ads), to rent, to buy; each list in TMDB's order, empty
// when none (all empty: on no service).
type Where struct {
	Link   string    `json:"link,omitempty"`
	Stream []Service `json:"stream"`
	Free   []Service `json:"free"`
	Rent   []Service `json:"rent"`
	Buy    []Service `json:"buy"`
}

// Service is a streaming service or store, with its logo's address ("" when none).
type Service struct {
	Name string `json:"name"`
	Logo string `json:"logo,omitempty"`
}

// Client asks the guide, one lookup at a time.
type Client struct {
	HTTP    *http.Client
	Base    string        // e.g. DefaultBase
	Timeout time.Duration // per lookup (default 10 s)
	mu      sync.Mutex
}

var (
	cardRe     = regexp.MustCompile(`(?s)<a[^>]*class="card-main-link"[^>]*href="(/(?:movie|serie)/[^"]+)"[^>]*aria-label="([^"]*)"[^>]*>(.*?)</a>`)
	imgRe      = regexp.MustCompile(`<img[^>]*src="([^"]+)"`)
	fieldRe    = regexp.MustCompile(`(?s)data-tmdb-text="(\w+)"[^>]*>(.*?)</(?:span|div)>`)
	ogImageRe  = regexp.MustCompile(`<meta[^>]*property="og:image"[^>]*content="([^"]*)"`)
	episodeRe  = regexp.MustCompile(`(?s)episodes-board__ep-title">\s*(S\d+E\d+)\s*</span>(.*?)</li>`)
	durationRe = regexp.MustCompile(`episodes-board__duration">(?:\s*<i[^>]*></i>)?\s*(\d{1,2}:\d{2}:\d{2})`)
	tagRe      = regexp.MustCompile(`<[^>]+>`)
	bracketsRe = regexp.MustCompile(`\[[^\]]*\]|\([^)]*\)`)
	spaceRe    = regexp.MustCompile(`\s+`)
	nonWordRe  = regexp.MustCompile(`[^\p{L}\p{N}]+`)
	// Edition tags a playlist adds to a title the guide may list plainly.
	editionRe = regexp.MustCompile(`(?i)\b(4k|uhd|2160p?|fhd|full\s*hd|1080[pi]?|hd|720p?|sd|hdr10\+?|hdr|dv|dolby\s*vision|h\.?265|hevc|dublado|legendado)\b`)
)

// loose is a title without brackets and edition tags, folded: the same movie in 4K or
// with "[L]" compares equal to the plain one.
func loose(s string) string {
	return normalize(editionRe.ReplaceAllString(bracketsRe.ReplaceAllString(s, " "), " "))
}

// looseMatch tells whether a guide label (maybe cut short with "...") names the title.
func looseMatch(label, name string) bool {
	want := loose(name)
	if want == "" {
		return false
	}
	if cut, ok := strings.CutSuffix(strings.TrimSpace(label), "..."); ok {
		got := loose(cut)
		return len(got) >= 12 && strings.HasPrefix(want, got)
	}
	return loose(label) == want
}

// normalize folds a title for comparing: lower case, no accents, words only.
func normalize(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	folded, _, err := transform.String(t, strings.ToLower(s))
	if err != nil {
		folded = strings.ToLower(s)
	}
	return strings.TrimSpace(nonWordRe.ReplaceAllString(folded, " "))
}

// samePoster compares two image addresses, the scheme aside.
func samePoster(a, b string) bool {
	strip := func(u string) string {
		u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
		return strings.TrimRight(u, "/")
	}
	return a != "" && b != "" && strip(a) == strip(b)
}

// clean is a field's text: tags out, entities decoded, spaces collapsed.
func clean(s string) string {
	return strings.TrimSpace(spaceRe.ReplaceAllString(html.UnescapeString(tagRe.ReplaceAllString(s, " ")), " "))
}

// Lookup finds a title on the guide: kind "movie" or "series", its playlist name and
// poster. ok false (and no error) when the guide has no such title; an error when the
// guide could not be asked (down, slow, unexpected answer).
func (c *Client) Lookup(ctx context.Context, kind, name, poster string) (Details, bool, error) {
	query := strings.TrimSpace(spaceRe.ReplaceAllString(bracketsRe.ReplaceAllString(name, " "), " "))
	if query == "" {
		query = strings.TrimSpace(name)
	}
	if query == "" {
		return Details{}, false, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	page, err := c.get(ctx, "/search?"+url.Values{"search": {query}}.Encode())
	if err != nil {
		return Details{}, false, err
	}
	prefix := "/movie/"
	if kind == "series" {
		prefix = "/serie/"
	}
	// The same title by name, else by poster, else by name without edition tags (or a
	// label the guide cut short).
	want := normalize(name)
	href, byPoster, byLoose := "", "", ""
	for _, m := range cardRe.FindAllStringSubmatch(page, -1) {
		if !strings.HasPrefix(m[1], prefix) {
			continue
		}
		label := html.UnescapeString(m[2])
		if normalize(label) == want {
			href = m[1]
			break
		}
		if img := imgRe.FindStringSubmatch(m[3]); img != nil && byPoster == "" && samePoster(html.UnescapeString(img[1]), poster) {
			byPoster = m[1]
		}
		if byLoose == "" && looseMatch(label, name) {
			byLoose = m[1]
		}
	}
	if href == "" {
		href = byPoster
	}
	if href == "" {
		href = byLoose
	}
	if href == "" {
		return Details{}, false, nil
	}
	page, err = c.get(ctx, html.UnescapeString(href))
	if err != nil {
		return Details{}, false, err
	}
	d := Details{URL: strings.TrimRight(c.Base, "/") + html.UnescapeString(href)}
	for _, m := range fieldRe.FindAllStringSubmatch(page, -1) {
		v := clean(m[2])
		switch m[1] {
		case "description":
			d.Synopsis = v
		case "genre":
			d.Genre = v
		case "releasedate":
			d.Released = v
		case "duration":
			d.Duration = v
		case "actors":
			d.Cast = v
		case "director":
			d.Director = v
		}
	}
	if m := ogImageRe.FindStringSubmatch(page); m != nil {
		d.Image = html.UnescapeString(m[1])
	}
	for _, m := range episodeRe.FindAllStringSubmatch(page, -1) {
		if dur := durationRe.FindStringSubmatch(m[2]); dur != nil {
			if d.Episodes == nil {
				d.Episodes = map[string]string{}
			}
			d.Episodes[strings.ToUpper(m[1])] = dur[1]
		}
	}
	return d, true, nil
}

// get fetches a page of the guide (path with its query), at most 4 MiB.
func (c *Client) get(ctx context.Context, path string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.Base, "/")+path, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "tvlive (home media server)")
	req.Header.Set("Accept", "text/html")
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("guide: HTTP %d for %s", resp.StatusCode, path)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	if len(body) == 0 {
		return "", errors.New("guide: empty page")
	}
	return string(body), nil
}
