// Package config reads the service settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// handleRe: a YouTube channel handle ("@ingresso-com").
var handleRe = regexp.MustCompile(`^@[A-Za-z0-9._-]{1,100}$`)

// Admin sign-in modes (TVLIVE_AUTH).
const (
	AuthLocal = "local" // built-in accounts: e-mail + password, recovery codes
	AuthProxy = "proxy" // an OAuth proxy in front signs people in and forwards the e-mail
)

// Config holds the runtime settings of the tvlive service.
type Config struct {
	Listen     string // TVLIVE_LISTEN, default ":8080"
	DBPath     string // TVLIVE_DB, required
	Go2rtcURL  string // GO2RTC_URL, base URL used to list streams
	Go2rtcUser string // GO2RTC_USER
	Go2rtcPass string // GO2RTC_PASS
	// Go2rtcRTSP (TVLIVE_GO2RTC_RTSP, "host:port"; default GO2RTC_URL's host on port 8554):
	// go2rtc's RTSP port, where /api/tv/rtsp takes the Android app's streams. Go2rtcRTSPUser
	// and Go2rtcRTSPPass (TVLIVE_GO2RTC_RTSP_USER/_PASS): its credentials, when it has any.
	Go2rtcRTSP                     string
	Go2rtcRTSPUser, Go2rtcRTSPPass string
	// Go2rtcInput (TVLIVE_GO2RTC_INPUT, optional): an ffmpeg input template defined in
	// go2rtc's config (its `ffmpeg:` section) for channels played through go2rtc, e.g. one
	// with shorter probing so channels start faster.
	Go2rtcInput string
	// Go2rtcReencodeInput and Go2rtcReencodeVideo (TVLIVE_GO2RTC_REENCODE_INPUT/_VIDEO,
	// optional, both or none): ffmpeg input and video templates of go2rtc's config for the
	// channels found with B-frames, which go2rtc's MSE output plays out of order: they are
	// decoded and encoded again (e.g. on the GPU with VAAPI). Unset: all channels copy.
	Go2rtcReencodeInput, Go2rtcReencodeVideo string
	// LanBaseURL (TVLIVE_LAN_BASE_URL, optional): the address TVs open camera streams on
	// (/api/ws); default: the address the TV reached this server on.
	LanBaseURL string
	// AdminURL (TVLIVE_ADMIN_URL, optional): the admin pages, shown on the TVs as QR codes;
	// default: the address the TV reached this server on.
	AdminURL string
	// Auth (TVLIVE_AUTH): AuthLocal (default) or AuthProxy.
	Auth string
	// AuthHeader (TVLIVE_AUTH_HEADER, proxy mode): the header with the signed-in e-mail;
	// default X-Forwarded-User.
	AuthHeader string
	// TrustedProxies (TVLIVE_TRUSTED_PROXIES, proxy mode, required): addresses or CIDR
	// ranges whose requests may carry AuthHeader; it is ignored from anyone else.
	TrustedProxies []netip.Prefix
	// ProbeTiles (TVLIVE_PROBE_TILES, comma separated go2rtc streams): when set, TVs run
	// the decoder probe with these streams on start and report how many play at once.
	ProbeTiles []string
	// WatchDir (TVLIVE_WATCH_DIR, optional): the TV app's folder (index.html, icon.png, src/),
	// served at /watch/ as the web player; without it there is no web player.
	WatchDir string
	// AlertURL (TVLIVE_ALERT_URL, optional): a webhook (e.g. n8n → Telegram) told when IPTV
	// stops working and when it works again; AlertToken (TVLIVE_ALERT_TOKEN) is sent with it
	// in the X-Tvlive-Token header.
	AlertURL   string
	AlertToken string
	// VODInfoURL (TVLIVE_VOD_INFO_URL): the content guide asked for movie and series
	// details, default https://guiadeconteudo.blog; "off": no details.
	VODInfoURL string
	// SortByName (TVLIVE_SORT_BY_NAME, default off): the TVs list channels by name inside
	// their groups (radios last, groups by name), numbered in that order. Needs TV apps
	// that keep their channel by id (numbers shift when channels are added).
	SortByName bool
	// Go2rtcVODInput (TVLIVE_GO2RTC_VOD_INPUT, optional): the prefix of go2rtc's
	// input templates, one every channels.VODStepSeconds (<prefix>_0 … <prefix>_2160:
	// -re -ss <n×10>, GPU decoding). Set (with TVLIVE_GO2RTC_REENCODE_VIDEO), H.264 movies and episodes play
	// through go2rtc, one stream shared by the TVs; unset, every file plays directly.
	Go2rtcVODInput string
	// SubDLKey (TVLIVE_SUBDL_KEY, optional): the SubDL API key (a free subdl.com
	// account) movie and episode subtitles are searched with; unset: no subtitles.
	SubDLKey string
	// TMDBKey (TVLIVE_TMDB_KEY, optional): a TMDB API key (v3) or read token (v4): movie
	// and series details from TMDB, the content guide as the fallback. Empty: the guide only.
	TMDBKey string
	// Trailers the TVs cannot play from YouTube's embedded player are fetched with yt-dlp
	// (TVLIVE_YTDLP: the program, default "yt-dlp"; "off": none) into TrailerDir
	// (TVLIVE_TRAILER_DIR, default "trailers" beside the database), at most TrailerMaxMB
	// (TVLIVE_TRAILER_MAX_MB, default 2048) kept.
	YTDLP        string
	TrailerDir   string
	TrailerMaxMB int
	// YTDLPProxy (TVLIVE_YTDLP_PROXY, e.g. "socks5h://warp:1080"; none by default): where
	// yt-dlp goes out, when YouTube refuses the home address as a bot.
	YTDLPProxy string
	// TrailerChannel (TVLIVE_TRAILER_CHANNEL, default "@ingresso-com"; "off": none): a
	// YouTube channel whose trailers of a movie go before TMDB's.
	TrailerChannel string
	// ImageDir (TVLIVE_IMAGE_DIR, default "images" beside the database) keeps TMDB's
	// pictures for the TVs (fetched once, a few tens of MB at most).
	ImageDir string
}

// Load reads the configuration and validates the required values.
func Load() (Config, error) {
	c := Config{
		Listen:              os.Getenv("TVLIVE_LISTEN"),
		DBPath:              os.Getenv("TVLIVE_DB"),
		Go2rtcURL:           os.Getenv("GO2RTC_URL"),
		Go2rtcUser:          os.Getenv("GO2RTC_USER"),
		Go2rtcPass:          os.Getenv("GO2RTC_PASS"),
		Go2rtcInput:         strings.TrimSpace(os.Getenv("TVLIVE_GO2RTC_INPUT")),
		Go2rtcReencodeInput: strings.TrimSpace(os.Getenv("TVLIVE_GO2RTC_REENCODE_INPUT")),
		Go2rtcReencodeVideo: strings.TrimSpace(os.Getenv("TVLIVE_GO2RTC_REENCODE_VIDEO")),
		LanBaseURL:          os.Getenv("TVLIVE_LAN_BASE_URL"),
		AdminURL:            os.Getenv("TVLIVE_ADMIN_URL"),
		Auth:                strings.ToLower(strings.TrimSpace(os.Getenv("TVLIVE_AUTH"))),
		AuthHeader:          strings.TrimSpace(os.Getenv("TVLIVE_AUTH_HEADER")),
		WatchDir:            strings.TrimSpace(os.Getenv("TVLIVE_WATCH_DIR")),
		AlertURL:            strings.TrimSpace(os.Getenv("TVLIVE_ALERT_URL")),
		AlertToken:          strings.TrimSpace(os.Getenv("TVLIVE_ALERT_TOKEN")),
		VODInfoURL:          vodInfoURL(os.Getenv("TVLIVE_VOD_INFO_URL")),
		SortByName:          truthy(os.Getenv("TVLIVE_SORT_BY_NAME")),
		Go2rtcVODInput:      strings.TrimSpace(os.Getenv("TVLIVE_GO2RTC_VOD_INPUT")),
		SubDLKey:            strings.TrimSpace(os.Getenv("TVLIVE_SUBDL_KEY")),
		TMDBKey:             strings.TrimSpace(os.Getenv("TVLIVE_TMDB_KEY")),
	}
	for _, s := range strings.Split(os.Getenv("TVLIVE_PROBE_TILES"), ",") {
		if s = strings.TrimSpace(s); s != "" {
			c.ProbeTiles = append(c.ProbeTiles, s)
		}
	}
	if c.Listen == "" {
		c.Listen = ":8080"
	}
	if c.DBPath == "" {
		return c, errors.New("TVLIVE_DB is required")
	}
	c.YTDLP = strings.TrimSpace(os.Getenv("TVLIVE_YTDLP"))
	switch strings.ToLower(c.YTDLP) {
	case "":
		c.YTDLP = "yt-dlp"
	case "off":
		c.YTDLP = ""
	}
	c.TrailerDir = strings.TrimSpace(os.Getenv("TVLIVE_TRAILER_DIR"))
	if c.TrailerDir == "" {
		c.TrailerDir = filepath.Join(filepath.Dir(c.DBPath), "trailers")
	}
	c.ImageDir = strings.TrimSpace(os.Getenv("TVLIVE_IMAGE_DIR"))
	if c.ImageDir == "" {
		c.ImageDir = filepath.Join(filepath.Dir(c.DBPath), "images")
	}
	c.TrailerMaxMB = 2048
	if v := strings.TrimSpace(os.Getenv("TVLIVE_TRAILER_MAX_MB")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return c, fmt.Errorf("TVLIVE_TRAILER_MAX_MB: want a number of megabytes, got %q", v)
		}
		c.TrailerMaxMB = n
	}
	c.Go2rtcRTSP = strings.TrimSpace(os.Getenv("TVLIVE_GO2RTC_RTSP"))
	if c.Go2rtcRTSP == "" && c.Go2rtcURL != "" {
		if u, err := url.Parse(c.Go2rtcURL); err == nil && u.Hostname() != "" {
			c.Go2rtcRTSP = net.JoinHostPort(u.Hostname(), "8554")
		}
	}
	if c.Go2rtcRTSP != "" {
		if _, port, err := net.SplitHostPort(c.Go2rtcRTSP); err != nil || port == "" {
			return c, fmt.Errorf("TVLIVE_GO2RTC_RTSP: want host:port, got %q", c.Go2rtcRTSP)
		}
	}
	c.Go2rtcRTSPUser = os.Getenv("TVLIVE_GO2RTC_RTSP_USER")
	c.Go2rtcRTSPPass = os.Getenv("TVLIVE_GO2RTC_RTSP_PASS")
	c.YTDLPProxy = strings.TrimSpace(os.Getenv("TVLIVE_YTDLP_PROXY"))
	if c.YTDLPProxy != "" {
		u, err := url.Parse(c.YTDLPProxy)
		if err != nil || u.Host == "" || (u.Scheme != "socks5" && u.Scheme != "socks5h" && u.Scheme != "http" && u.Scheme != "https") {
			return c, fmt.Errorf("TVLIVE_YTDLP_PROXY: want socks5h://host:port or http://host:port, got %q", c.YTDLPProxy)
		}
	}
	switch c.TrailerChannel = strings.TrimSpace(os.Getenv("TVLIVE_TRAILER_CHANNEL")); c.TrailerChannel {
	case "":
		c.TrailerChannel = "@ingresso-com"
	case "off":
		c.TrailerChannel = ""
	default:
		if !handleRe.MatchString(c.TrailerChannel) {
			return c, fmt.Errorf("TVLIVE_TRAILER_CHANNEL: want a channel handle (@name) or off, got %q", c.TrailerChannel)
		}
	}
	if c.Auth == "" {
		c.Auth = AuthLocal
	}
	if c.AuthHeader == "" {
		c.AuthHeader = "X-Forwarded-User"
	}
	for _, p := range strings.FieldsFunc(os.Getenv("TVLIVE_TRUSTED_PROXIES"), func(r rune) bool { return r == ',' || r == ' ' }) {
		prefix, err := parsePrefix(p)
		if err != nil {
			return c, fmt.Errorf("TVLIVE_TRUSTED_PROXIES: %w", err)
		}
		c.TrustedProxies = append(c.TrustedProxies, prefix)
	}
	switch c.Auth {
	case AuthLocal:
	case AuthProxy:
		if len(c.TrustedProxies) == 0 {
			return c, errors.New("TVLIVE_AUTH=proxy needs TVLIVE_TRUSTED_PROXIES (the proxy's addresses)")
		}
	default:
		return c, fmt.Errorf("TVLIVE_AUTH must be %q or %q", AuthLocal, AuthProxy)
	}
	return c, nil
}

// parsePrefix reads "10.0.0.0/8" or a single address ("172.18.0.2").
func parsePrefix(s string) (netip.Prefix, error) {
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		return p.Masked(), err
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	return netip.PrefixFrom(a, a.BitLen()), nil
}

// Trusted reports whether a request from addr may carry the proxy's user header.
func (c Config) Trusted(addr netip.Addr) bool {
	addr = addr.Unmap()
	for _, p := range c.TrustedProxies {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// vodInfoURL reads TVLIVE_VOD_INFO_URL: the guide's address, the default when unset,
// "" when "off".
func vodInfoURL(v string) string {
	v = strings.TrimRight(strings.TrimSpace(v), "/")
	switch strings.ToLower(v) {
	case "":
		return "https://guiadeconteudo.blog"
	case "off":
		return ""
	}
	return v
}

// truthy reads an on/off setting: 1, true, yes, on.
func truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}
