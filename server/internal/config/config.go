// Package config reads the service settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"
)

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
	// Go2rtcInput (TVLIVE_GO2RTC_INPUT, optional): an ffmpeg input template defined in
	// go2rtc's config (its `ffmpeg:` section) for channels played through go2rtc, e.g. one
	// with shorter probing so channels start faster.
	Go2rtcInput string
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
}

// Load reads the configuration and validates the required values.
func Load() (Config, error) {
	c := Config{
		Listen:      os.Getenv("TVLIVE_LISTEN"),
		DBPath:      os.Getenv("TVLIVE_DB"),
		Go2rtcURL:   os.Getenv("GO2RTC_URL"),
		Go2rtcUser:  os.Getenv("GO2RTC_USER"),
		Go2rtcPass:  os.Getenv("GO2RTC_PASS"),
		Go2rtcInput: strings.TrimSpace(os.Getenv("TVLIVE_GO2RTC_INPUT")),
		LanBaseURL:  os.Getenv("TVLIVE_LAN_BASE_URL"),
		AdminURL:    os.Getenv("TVLIVE_ADMIN_URL"),
		Auth:        strings.ToLower(strings.TrimSpace(os.Getenv("TVLIVE_AUTH"))),
		AuthHeader:  strings.TrimSpace(os.Getenv("TVLIVE_AUTH_HEADER")),
		WatchDir:    strings.TrimSpace(os.Getenv("TVLIVE_WATCH_DIR")),
		AlertURL:    strings.TrimSpace(os.Getenv("TVLIVE_ALERT_URL")),
		AlertToken:  strings.TrimSpace(os.Getenv("TVLIVE_ALERT_TOKEN")),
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
