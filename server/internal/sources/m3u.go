// Package sources turns go2rtc instances and M3U playlists into channel entries.
package sources

import (
	"bufio"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"

	"fernandoglatz/tvlive/internal/store"
)

var attrRe = regexp.MustCompile(`([A-Za-z][\w-]*)="([^"]*)"`)

// ErrNotPlaylist is returned when the body does not start like an M3U playlist.
var ErrNotPlaylist = errors.New("not an M3U playlist")

// KeepFunc builds the filter for a source's rules: includeGroups is a comma-separated
// list of exact group-title values (empty = all), excludeNames a regexp on the name.
func KeepFunc(includeGroups, excludeNames string) (func(store.ChannelEntry) bool, error) {
	groups := map[string]bool{}
	for _, g := range strings.Split(includeGroups, ",") {
		if g = strings.TrimSpace(g); g != "" {
			groups[g] = true
		}
	}
	var exclude *regexp.Regexp
	if strings.TrimSpace(excludeNames) != "" {
		re, err := regexp.Compile(excludeNames)
		if err != nil {
			return nil, err
		}
		exclude = re
	}
	return func(e store.ChannelEntry) bool {
		if len(groups) > 0 && !groups[e.Group] {
			return false
		}
		return exclude == nil || !exclude.MatchString(e.Name)
	}, nil
}

// ParseM3U reads a playlist line by line and returns the live entries that keep accepts.
// VOD entries (URL path with /movie/ or /series/) are left out.
func ParseM3U(r io.Reader, keep func(store.ChannelEntry) bool) ([]store.ChannelEntry, error) {
	live, _, err := ParsePlaylist(r, keep)
	return live, err
}

var episodeRe = regexp.MustCompile(`(?i)^(.*?)[\s._-]*\bS(\d{1,3})\s*E(\d{1,4})\b\s*[-:]?\s*(.*)$`)

// vodEntry turns a /movie/ or /series/ entry into a VODEntry.
func vodEntry(e store.ChannelEntry, url string) store.VODEntry {
	v := store.VODEntry{Kind: "movie", Name: e.Name, Group: e.Group, Logo: e.Logo, URL: url, Key: fileKey(url)}
	if strings.Contains(url, "/series/") {
		v.Kind = "series"
		v.Series = e.Name
		if m := episodeRe.FindStringSubmatch(e.Name); m != nil && strings.TrimSpace(m[1]) != "" {
			v.Series = strings.TrimSpace(m[1])
			v.Season, _ = strconv.Atoi(m[2])
			v.Episode, _ = strconv.Atoi(m[3])
			v.Title = strings.TrimSpace(m[4])
		}
	}
	return v
}

// fileKey is the file's id in a VOD URL: its last path segment without the extension.
func fileKey(url string) string {
	base := url[strings.LastIndex(url, "/")+1:]
	if i := strings.IndexAny(base, "?#"); i >= 0 {
		base = base[:i]
	}
	if i := strings.LastIndex(base, "."); i > 0 {
		base = base[:i]
	}
	if base == "" {
		return url
	}
	return base
}

// ParsePlaylist reads a playlist line by line: the live entries and the movies and
// series episodes (URL path with /movie/ or /series/) that keep accepts.
func ParsePlaylist(r io.Reader, keep func(store.ChannelEntry) bool) ([]store.ChannelEntry, []store.VODEntry, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)

	var out []store.ChannelEntry
	var vod []store.VODEntry
	var pending *store.ChannelEntry
	first := true
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if first {
			if line == "" {
				continue
			}
			first = false
			if !strings.HasPrefix(strings.TrimPrefix(line, "\ufeff"), "#EXTM3U") {
				return nil, nil, ErrNotPlaylist
			}
			continue
		}
		switch {
		case line == "":
		case strings.HasPrefix(line, "#EXTINF"):
			e := parseExtinf(line)
			pending = &e
		case strings.HasPrefix(line, "#"):
		default:
			if pending == nil {
				continue
			}
			e := *pending
			pending = nil
			if strings.Contains(line, "/movie/") || strings.Contains(line, "/series/") {
				if e.Name != "" && keep(e) {
					vod = append(vod, vodEntry(e, line))
				}
				continue
			}
			e.StreamRef = line
			if e.Key == "" {
				e.Key = store.StreamKey(line) // the provider changes hosts: the path stays
			}
			if e.Name == "" {
				e.Name = e.Key
			}
			if keep(e) {
				out = append(out, e)
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, nil, err
	}
	if first {
		return nil, nil, ErrNotPlaylist
	}
	return out, vod, nil
}

func parseExtinf(line string) store.ChannelEntry {
	e := store.ChannelEntry{Kind: "stream"}
	for _, m := range attrRe.FindAllStringSubmatch(line, -1) {
		switch m[1] {
		case "tvg-id":
			e.Key = strings.TrimSpace(m[2])
		case "tvg-name":
			e.Name = strings.TrimSpace(m[2])
		case "tvg-logo":
			e.Logo = strings.TrimSpace(m[2])
		case "group-title":
			e.Group = strings.TrimSpace(m[2])
		}
	}
	// The display name follows the first comma after the attributes.
	from := strings.LastIndex(line, `"`)
	if from < 0 {
		from = 0
	}
	if i := strings.Index(line[from:], ","); i >= 0 {
		if name := strings.TrimSpace(line[from+i+1:]); name != "" {
			e.Name = name
		}
	}
	return e
}
