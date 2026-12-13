// Package subtitles finds movie and episode subtitles on SubDL (api.subdl.com, a free
// API key) and reads them (SRT or WebVTT) into cues the TVs draw over the picture.
package subtitles

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// Defaults: SubDL's API and the host its downloads are served from.
const (
	DefaultBase   = "https://api.subdl.com/api/v1"
	DefaultDLBase = "https://dl.subdl.com"
	maxZip        = 8 << 20 // a subtitle zip is tens of KB; more is not a subtitle
	maxText       = 4 << 20
)

// Client asks SubDL. Key is the account's API key.
type Client struct {
	HTTP   *http.Client
	Base   string // DefaultBase when empty
	DLBase string // DefaultDLBase when empty
	Key    string
}

// Query is what is searched: a movie (Season 0) or a series' episode.
type Query struct {
	Title           string
	Year            int
	Season, Episode int
	// TMDBID: the movie's (an episode: its series') TMDB id, when known. SubDL knows titles
	// by their English names: the id finds a title whose Portuguese name it does not know.
	TMDBID int64
}

// Option is one subtitle found: its language ("pt" | "en"), release name and the
// download path on DLBase.
type Option struct {
	Lang    string `json:"lang"`
	Release string `json:"release"`
	URL     string `json:"url"`
}

// subdlLangs: the languages asked for, in order of preference, and what each is here.
// SubDL is asked one language at a time: asked several, it answers mostly English.
var subdlLangs = []struct{ code, lang string }{{"BR_PT", "pt"}, {"PT", "pt"}, {"EN", "en"}}

// subdlAnswer is SubDL's search answer: the title it matched and its subtitles.
type subdlAnswer struct {
	Status  bool   `json:"status"`
	Error   string `json:"error"`
	Results []struct {
		Name string `json:"name"`
		Year int    `json:"year"`
		Type string `json:"type"`
		SdID int64  `json:"sd_id"`
	} `json:"results"`
	Subtitles []struct {
		ReleaseName string `json:"release_name"`
		Name        string `json:"name"`
		Language    string `json:"language"`
		URL         string `json:"url"`
	} `json:"subtitles"`
}

// Search lists the subtitles SubDL has for q: Brazilian Portuguese first, then
// Portugal's, then English, each in SubDL's order. SubDL matches the name to one title
// whatever the year: a title of another year (more than one off) or kind is not this
// one, and answers nothing, as does a title SubDL does not know.
func (c *Client) Search(ctx context.Context, q Query) ([]Option, error) {
	if q.TMDBID > 0 {
		byID, err := c.search1(ctx, q, true)
		if err != nil || len(byID) > 0 {
			return byID, err
		}
	}
	if strings.TrimSpace(q.Title) == "" {
		return nil, errors.New("subtitles: no title")
	}
	return c.search1(ctx, q, false)
}

// search1 runs one search: by TMDB id (byID) or by name and year.
func (c *Client) search1(ctx context.Context, q Query, byID bool) ([]Option, error) {
	kind := "movie"
	v := url.Values{"api_key": {c.Key}, "subs_per_page": {"30"}}
	if byID {
		v.Set("tmdb_id", strconv.FormatInt(q.TMDBID, 10))
	} else {
		v.Set("film_name", q.Title)
		if q.Year > 0 {
			v.Set("year", strconv.Itoa(q.Year))
		}
	}
	if q.Season > 0 {
		kind = "tv"
		v.Set("season_number", strconv.Itoa(q.Season))
		if q.Episode > 0 {
			v.Set("episode_number", strconv.Itoa(q.Episode))
		}
	}
	v.Set("type", kind)
	var out []Option
	for i, l := range subdlLangs {
		v.Set("languages", l.code)
		body, err := c.search(ctx, v)
		if err != nil {
			return nil, err
		}
		if !body.Status {
			if i == 0 {
				return nil, nil // SubDL does not know it
			}
			continue
		}
		if i == 0 {
			if len(body.Results) == 0 {
				return nil, nil
			}
			r := body.Results[0]
			if (r.Type != "" && r.Type != kind) || (q.Year > 0 && r.Year > 0 && (r.Year-q.Year > 1 || q.Year-r.Year > 1)) {
				return nil, nil // another title
			}
			if r.SdID > 0 { // the next languages: that very title
				v.Del("film_name")
				v.Del("year")
				v.Del("tmdb_id")
				v.Set("sd_id", strconv.FormatInt(r.SdID, 10))
			}
		}
		for _, sub := range body.Subtitles {
			if strings.EqualFold(sub.Language, l.code) && sub.URL != "" {
				rel := sub.ReleaseName
				if rel == "" {
					rel = sub.Name
				}
				out = append(out, Option{Lang: l.lang, Release: rel, URL: sub.URL})
			}
		}
	}
	return out, nil
}

// search asks SubDL once; a refusal (a bad key, the daily limit) is an error, an
// unknown title an answer with status false.
func (c *Client) search(ctx context.Context, v url.Values) (subdlAnswer, error) {
	base := c.Base
	if base == "" {
		base = DefaultBase
	}
	var body subdlAnswer
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/subtitles?"+v.Encode(), nil)
	if err != nil {
		return body, redact(err, c.Key)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return body, fmt.Errorf("subtitles: search: %w", redact(err, c.Key))
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxText)).Decode(&body); err != nil {
		return body, fmt.Errorf("subtitles: search: HTTP %d, unreadable answer", resp.StatusCode)
	}
	if !body.Status {
		e := strings.ToLower(body.Error)
		if strings.Contains(e, "can't find") || strings.Contains(e, "not found") {
			return body, nil
		}
		return body, fmt.Errorf("subtitles: search: HTTP %d: %s", resp.StatusCode, body.Error)
	}
	return body, nil
}

// Download fetches a subtitle zip (a path on DLBase) and answers its subtitle file as
// UTF-8 text (Windows-1252 files converted).
func (c *Client) Download(ctx context.Context, link string) (string, error) {
	if !strings.HasPrefix(link, "/") || strings.HasPrefix(link, "//") {
		return "", fmt.Errorf("subtitles: not a SubDL path: %q", link)
	}
	base := c.DLBase
	if base == "" {
		base = DefaultDLBase
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+link, nil)
	if err != nil {
		return "", redact(err, c.Key)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil { // its link carries the key (as SubDL gives it)
		return "", fmt.Errorf("subtitles: download: %w", redact(err, c.Key))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("subtitles: download: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxZip+1))
	if err != nil {
		return "", fmt.Errorf("subtitles: download: %w", err)
	}
	if len(data) > maxZip {
		return "", errors.New("subtitles: download: too big")
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", errors.New("subtitles: download: not a zip (RAR uploads are skipped)")
	}
	for _, f := range zr.File {
		base := path.Base(f.Name)
		ext := strings.ToLower(path.Ext(base))
		if strings.HasPrefix(f.Name, "__MACOSX/") || strings.HasPrefix(base, "._") || (ext != ".srt" && ext != ".vtt") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(rc, maxText))
		rc.Close()
		if err != nil {
			continue
		}
		return toUTF8(raw), nil
	}
	return "", errors.New("subtitles: download: no .srt in the zip")
}

// toUTF8: the text as is when it is UTF-8 (BOM dropped), else read as Windows-1252,
// what most Portuguese subtitles are written in.
func toUTF8(raw []byte) string {
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	if utf8.Valid(raw) {
		return string(raw)
	}
	s, err := charmap.Windows1252.NewDecoder().Bytes(raw)
	if err != nil {
		return string(raw)
	}
	return string(s)
}

// redact keeps the API key out of errors (a failed request's URL carries it).
func redact(err error, key string) error {
	if key == "" {
		return err
	}
	msg := strings.ReplaceAll(err.Error(), url.QueryEscape(key), "***")
	return errors.New(strings.ReplaceAll(msg, key, "***"))
}

// Cue is one subtitle line: from Start to End (seconds), its text (lines by \n).
type Cue struct {
	Start float64 `json:"s"`
	End   float64 `json:"e"`
	Text  string  `json:"t"`
}

var (
	timing  = regexp.MustCompile(`^\s*(\d+:)?(\d{1,2}):(\d{2})[,.](\d{1,3})\s*-->\s*(\d+:)?(\d{1,2}):(\d{2})[,.](\d{1,3})`)
	markup  = regexp.MustCompile(`<[^>]*>|\{\\[^}]*\}`)
	newline = strings.NewReplacer("\r\n", "\n", "\r", "\n")
)

// ParseCues reads SRT or WebVTT text: tags (<i>, {\an8}) dropped, cues without text or
// ending before they start skipped.
func ParseCues(text string) []Cue {
	lines := strings.Split(newline.Replace(strings.TrimPrefix(text, "\uFEFF")), "\n")
	var cues []Cue
	for i := 0; i < len(lines); i++ {
		m := timing.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		start := seconds(m[1], m[2], m[3], m[4])
		end := seconds(m[5], m[6], m[7], m[8])
		var body []string
		for i++; i < len(lines) && strings.TrimSpace(lines[i]) != ""; i++ {
			if t := strings.TrimSpace(markup.ReplaceAllString(lines[i], "")); t != "" {
				body = append(body, t)
			}
		}
		if len(body) == 0 || end <= start {
			continue
		}
		cues = append(cues, Cue{Start: start, End: end, Text: strings.Join(body, "\n")})
	}
	return cues
}

func seconds(h, m, s, ms string) float64 {
	hh, _ := strconv.Atoi(strings.TrimSuffix(h, ":"))
	mm, _ := strconv.Atoi(m)
	ss, _ := strconv.Atoi(s)
	frac, _ := strconv.Atoi((ms + "00")[:3])
	return float64(hh*3600+mm*60+ss) + float64(frac)/1000
}

var (
	yearInName = regexp.MustCompile(`\s*\((19|20)\d{2}\)`)
	tagInName  = regexp.MustCompile(`\s*\[[^\]]*\]`)
	anyYear    = regexp.MustCompile(`\b(19|20)\d{2}\b`)
)

// TitleYear makes a catalog name searchable: "Duna [4K] (2021)" → "Duna", 2021. The
// year comes from the name, else from the guide's release date (0: unknown).
func TitleYear(name, released string) (string, int) {
	year := 0
	if m := yearInName.FindString(name); m != "" {
		year, _ = strconv.Atoi(anyYear.FindString(m))
	} else if m := anyYear.FindString(released); m != "" {
		year, _ = strconv.Atoi(m)
	}
	title := tagInName.ReplaceAllString(yearInName.ReplaceAllString(name, ""), "")
	return strings.TrimSpace(title), year
}

var (
	splitRe    = regexp.MustCompile(`(?i)\b(\d\s*cds?|cd\s*\d)\b`)
	extendedRe = regexp.MustCompile(`(?i)\b(extended|ee|special[ ._-]?extended|director'?s[ ._-]?cut|dc|uncut)\b`)
	// A recording made in a cinema (its own timing: it never matches a WEB or Blu-ray file).
	cinemaRe = regexp.MustCompile(`(?i)(^|[ ._\-\[(])(telesync|hd-?ts|ts|hd-?cam|cam(rip)?|telecine|hd-?tc|dvd-?scr|screener|scr)([ ._\-\])]|$)`)
	hoursRe  = regexp.MustCompile(`^(?:(\d+)\s*h)?\s*(?:(\d+)\s*min)?$`)
	clockRe  = regexp.MustCompile(`^(\d+):(\d{2}):(\d{2})$`)
)

// Rank orders a title's subtitles for the file it plays: split ones ("2 CD", "CD1": they
// cover part of the movie, often at another speed) last, and recordings made in a cinema
// (TELESYNC, TS, CAM, screener: their own timing) after them; when the file's length (seconds)
// and the title's runtime (minutes) are known, the extended cuts first when the file is
// 10% longer than the runtime, last when it is not (a subtitle of another cut drifts).
// Otherwise SubDL's order. opts is left as it was.
func Rank(opts []Option, fileSeconds, runtimeMinutes float64) []Option {
	known := fileSeconds > 0 && runtimeMinutes > 0
	long := known && fileSeconds/60 > runtimeMinutes*1.1
	score := func(o Option) int {
		n := 0
		if cinemaRe.MatchString(o.Release) {
			n += 4 // a cinema recording: last of all (Mickey 17's PT was TELESYNC, 2026-12-10)
		}
		if splitRe.MatchString(o.Release) {
			n += 2
		}
		if known && extendedRe.MatchString(o.Release) != long {
			n++
		}
		return n
	}
	out := append([]Option(nil), opts...)
	sort.SliceStable(out, func(i, j int) bool { return score(out[i]) < score(out[j]) })
	return out
}

// RuntimeMinutes reads a title's running time as the details give it ("2h 59min",
// "53 min", "01:47:35"); 0 when it cannot.
func RuntimeMinutes(s string) float64 {
	s = strings.TrimSpace(s)
	if m := clockRe.FindStringSubmatch(s); m != nil {
		h, _ := strconv.Atoi(m[1])
		mm, _ := strconv.Atoi(m[2])
		ss, _ := strconv.Atoi(m[3])
		return float64(h*60+mm) + float64(ss)/60
	}
	if m := hoursRe.FindStringSubmatch(s); m != nil && s != "" {
		h, _ := strconv.Atoi(m[1])
		mm, _ := strconv.Atoi(m[2])
		return float64(h*60 + mm)
	}
	return 0
}
