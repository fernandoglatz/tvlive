package config

import (
	"net/netip"
	"testing"
)

func TestConfigRequiresDBOnly(t *testing.T) {
	t.Setenv("TVLIVE_DB", "")
	if _, err := Load(); err == nil {
		t.Error("missing TVLIVE_DB should fail")
	}
	t.Setenv("TVLIVE_DB", "/tmp/x.db")
	t.Setenv("TVLIVE_LAN_BASE_URL", "")
	t.Setenv("TVLIVE_AUTH", "")
	c, err := Load()
	if err != nil || c.LanBaseURL != "" || c.Auth != AuthLocal || c.AuthHeader != "X-Forwarded-User" {
		t.Errorf("defaults = %+v %v", c, err)
	}
}

func TestConfigProxyAuthNeedsTrustedProxies(t *testing.T) {
	t.Setenv("TVLIVE_DB", "/tmp/x.db")
	t.Setenv("TVLIVE_AUTH", "proxy")
	t.Setenv("TVLIVE_TRUSTED_PROXIES", "")
	if _, err := Load(); err == nil {
		t.Error("proxy mode without trusted proxies should fail")
	}
	t.Setenv("TVLIVE_TRUSTED_PROXIES", "172.18.0.0/16, 10.0.0.5,::1")
	t.Setenv("TVLIVE_AUTH_HEADER", "X-Auth-Request-Email")
	c, err := Load()
	if err != nil || len(c.TrustedProxies) != 3 || c.AuthHeader != "X-Auth-Request-Email" {
		t.Fatalf("proxy = %+v %v", c, err)
	}
	for addr, want := range map[string]bool{"172.18.3.4": true, "10.0.0.5": true, "10.0.0.6": false, "::1": true,
		"::ffff:172.18.0.9": true, "192.168.1.2": false} {
		if got := c.Trusted(netip.MustParseAddr(addr)); got != want {
			t.Errorf("Trusted(%s) = %v", addr, got)
		}
	}
	t.Setenv("TVLIVE_TRUSTED_PROXIES", "not-an-ip")
	if _, err := Load(); err == nil {
		t.Error("a bad proxy address should fail")
	}
	t.Setenv("TVLIVE_AUTH", "magic")
	t.Setenv("TVLIVE_TRUSTED_PROXIES", "10.0.0.5")
	if _, err := Load(); err == nil {
		t.Error("an unknown auth mode should fail")
	}
}

func TestConfigDefaultsAndValues(t *testing.T) {
	t.Setenv("TVLIVE_DB", "/data/tvlive.db")
	t.Setenv("TVLIVE_LAN_BASE_URL", "https://tvlive-lan.example:8443")
	t.Setenv("TVLIVE_LISTEN", "")
	t.Setenv("GO2RTC_URL", "http://go2rtc:1984")
	t.Setenv("GO2RTC_USER", "u")
	t.Setenv("GO2RTC_PASS", "p")
	t.Setenv("TVLIVE_ADMIN_URL", "https://tvlive.example/")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != ":8080" || c.DBPath != "/data/tvlive.db" || c.LanBaseURL != "https://tvlive-lan.example:8443" ||
		c.Go2rtcURL != "http://go2rtc:1984" || c.Go2rtcUser != "u" || c.Go2rtcPass != "p" ||
		c.AdminURL != "https://tvlive.example/" {
		t.Errorf("config = %+v", c)
	}
}

func TestConfigProbeTiles(t *testing.T) {
	t.Setenv("TVLIVE_DB", "/data/tvlive.db")
	t.Setenv("TVLIVE_LAN_BASE_URL", "https://l")
	t.Setenv("TVLIVE_PROBE_TILES", " cam01_sd, ,cam02_sd ")
	c, err := Load()
	if err != nil || len(c.ProbeTiles) != 2 || c.ProbeTiles[0] != "cam01_sd" || c.ProbeTiles[1] != "cam02_sd" {
		t.Errorf("probe tiles = %q, %v", c.ProbeTiles, err)
	}
	t.Setenv("TVLIVE_PROBE_TILES", "")
	if c, _ := Load(); c.ProbeTiles != nil {
		t.Errorf("unset = %q", c.ProbeTiles)
	}
}

func TestConfigWatchDir(t *testing.T) {
	t.Setenv("TVLIVE_DB", "/tmp/x.db")
	t.Setenv("TVLIVE_WATCH_DIR", " /watch ")
	c, err := Load()
	if err != nil || c.WatchDir != "/watch" {
		t.Errorf("WatchDir = %q %v", c.WatchDir, err)
	}
}

func TestConfigAlertWebhook(t *testing.T) {
	t.Setenv("TVLIVE_DB", "/tmp/x.db")
	t.Setenv("TVLIVE_ALERT_URL", " https://n8n.example/webhook/tvlive ")
	t.Setenv("TVLIVE_ALERT_TOKEN", "s3cret")
	c, err := Load()
	if err != nil || c.AlertURL != "https://n8n.example/webhook/tvlive" || c.AlertToken != "s3cret" {
		t.Errorf("alert = %q %q %v", c.AlertURL, c.AlertToken, err)
	}
}

func TestConfigVODInfoURL(t *testing.T) {
	t.Setenv("TVLIVE_DB", "/tmp/x.db")
	for in, want := range map[string]string{"": "https://guiadeconteudo.blog", " https://guide.example/ ": "https://guide.example", "off": ""} {
		t.Setenv("TVLIVE_VOD_INFO_URL", in)
		c, err := Load()
		if err != nil || c.VODInfoURL != want {
			t.Errorf("%q = %q %v, want %q", in, c.VODInfoURL, err, want)
		}
	}
}

func TestConfigGo2rtcReencodeTemplates(t *testing.T) {
	t.Setenv("TVLIVE_DB", "/tmp/x.db")
	t.Setenv("TVLIVE_GO2RTC_REENCODE_INPUT", " tvlive_vaapi ")
	t.Setenv("TVLIVE_GO2RTC_REENCODE_VIDEO", "tvlive_h264")
	c, err := Load()
	if err != nil || c.Go2rtcReencodeInput != "tvlive_vaapi" || c.Go2rtcReencodeVideo != "tvlive_h264" {
		t.Errorf("reencode = %q %q %v", c.Go2rtcReencodeInput, c.Go2rtcReencodeVideo, err)
	}
}

func TestConfigSortByName(t *testing.T) {
	t.Setenv("TVLIVE_DB", "/tmp/x.db")
	for in, want := range map[string]bool{"": false, "0": false, "1": true, "true": true, " yes ": true, "off": false} {
		t.Setenv("TVLIVE_SORT_BY_NAME", in)
		if c, err := Load(); err != nil || c.SortByName != want {
			t.Errorf("%q = %v %v, want %v", in, c.SortByName, err, want)
		}
	}
}

func TestConfigGo2rtcVODInput(t *testing.T) {
	t.Setenv("TVLIVE_DB", "/tmp/x.db")
	t.Setenv("TVLIVE_GO2RTC_VOD_INPUT", " tvlive_vod ")
	if c, err := Load(); err != nil || c.Go2rtcVODInput != "tvlive_vod" {
		t.Errorf("vod input = %q %v", c.Go2rtcVODInput, err)
	}
}

func TestConfigSubDLKey(t *testing.T) {
	t.Setenv("TVLIVE_DB", "/tmp/x.db")
	t.Setenv("TVLIVE_SUBDL_KEY", "")
	if c, err := Load(); err != nil || c.SubDLKey != "" {
		t.Errorf("unset: %q %v (no subtitles)", c.SubDLKey, err)
	}
	t.Setenv("TVLIVE_SUBDL_KEY", " abc123 ")
	if c, err := Load(); err != nil || c.SubDLKey != "abc123" {
		t.Errorf("key = %q %v", c.SubDLKey, err)
	}
}

func TestConfigTMDBKey(t *testing.T) {
	t.Setenv("TVLIVE_DB", "/tmp/x.db")
	t.Setenv("TVLIVE_TMDB_KEY", "")
	if c, err := Load(); err != nil || c.TMDBKey != "" {
		t.Errorf("unset: %q %v (details from the guide only)", c.TMDBKey, err)
	}
	t.Setenv("TVLIVE_TMDB_KEY", " eyJtoken ")
	if c, err := Load(); err != nil || c.TMDBKey != "eyJtoken" {
		t.Errorf("key = %q %v", c.TMDBKey, err)
	}
}

func TestConfigImageDir(t *testing.T) {
	t.Setenv("TVLIVE_DB", "/data/tvlive.db")
	t.Setenv("TVLIVE_IMAGE_DIR", "")
	if c, err := Load(); err != nil || c.ImageDir != "/data/images" {
		t.Errorf("default = %q %v (beside the database)", c.ImageDir, err)
	}
	t.Setenv("TVLIVE_IMAGE_DIR", " /cache/img ")
	if c, err := Load(); err != nil || c.ImageDir != "/cache/img" {
		t.Errorf("value = %q %v", c.ImageDir, err)
	}
}

func TestConfigTrailers(t *testing.T) {
	t.Setenv("TVLIVE_DB", "/data/tvlive.db")
	t.Setenv("TVLIVE_TRAILER_DIR", "")
	t.Setenv("TVLIVE_YTDLP", "")
	t.Setenv("TVLIVE_TRAILER_MAX_MB", "")
	c, err := Load()
	if err != nil || c.TrailerDir != "/data/trailers" || c.YTDLP != "yt-dlp" || c.TrailerMaxMB != 2048 {
		t.Errorf("defaults = %q %q %d %v (beside the database, yt-dlp on the path, 2 GB)", c.TrailerDir, c.YTDLP, c.TrailerMaxMB, err)
	}
	t.Setenv("TVLIVE_TRAILER_DIR", "/cache/t")
	t.Setenv("TVLIVE_YTDLP", "off")
	t.Setenv("TVLIVE_TRAILER_MAX_MB", "500")
	if c, err := Load(); err != nil || c.TrailerDir != "/cache/t" || c.YTDLP != "" || c.TrailerMaxMB != 500 {
		t.Errorf("values = %q %q %d %v (off: no trailers fetched)", c.TrailerDir, c.YTDLP, c.TrailerMaxMB, err)
	}
	t.Setenv("TVLIVE_TRAILER_MAX_MB", "lots")
	if _, err := Load(); err == nil {
		t.Error("a size that is not a number must be refused")
	}
}

func TestConfigYTDLPProxyAndTrailerChannel(t *testing.T) {
	t.Setenv("TVLIVE_DB", "/data/tvlive.db")
	t.Setenv("TVLIVE_YTDLP_PROXY", "")
	t.Setenv("TVLIVE_TRAILER_CHANNEL", "")
	c, err := Load()
	if err != nil || c.YTDLPProxy != "" || c.TrailerChannel != "@ingresso-com" {
		t.Errorf("defaults = %q %q %v (no proxy, ingresso.com's channel)", c.YTDLPProxy, c.TrailerChannel, err)
	}
	t.Setenv("TVLIVE_YTDLP_PROXY", " socks5h://warp:1080 ")
	t.Setenv("TVLIVE_TRAILER_CHANNEL", " @outro.canal ")
	if c, err := Load(); err != nil || c.YTDLPProxy != "socks5h://warp:1080" || c.TrailerChannel != "@outro.canal" {
		t.Errorf("values = %q %q %v", c.YTDLPProxy, c.TrailerChannel, err)
	}
	t.Setenv("TVLIVE_TRAILER_CHANNEL", "off")
	if c, err := Load(); err != nil || c.TrailerChannel != "" {
		t.Errorf("off = %q %v (TMDB's trailers only)", c.TrailerChannel, err)
	}
	t.Setenv("TVLIVE_TRAILER_CHANNEL", "ingresso com")
	if _, err := Load(); err == nil {
		t.Error("a channel that is not a handle must be refused")
	}
	t.Setenv("TVLIVE_TRAILER_CHANNEL", "")
	for _, bad := range []string{"warp:1080", "ftp://warp:1080", "socks5h://"} {
		t.Setenv("TVLIVE_YTDLP_PROXY", bad)
		if _, err := Load(); err == nil {
			t.Errorf("proxy %q must be refused", bad)
		}
	}
}

func TestConfigGo2rtcRTSP(t *testing.T) {
	t.Setenv("TVLIVE_DB", "/tmp/x.db")
	t.Setenv("TVLIVE_GO2RTC_RTSP_USER", "")
	t.Setenv("TVLIVE_GO2RTC_RTSP_PASS", "")
	for _, c := range []struct{ api, rtsp, want string }{
		{"http://go2rtc:1984", "", "go2rtc:8554"},           // go2rtc's RTSP port on the API's host
		{"http://user@10.0.0.5:1984/base", "", "10.0.0.5:8554"},
		{"http://go2rtc:1984", "rtsp-host:9554", "rtsp-host:9554"},
		{"", "", ""}, // no go2rtc: no tunnel
	} {
		t.Setenv("GO2RTC_URL", c.api)
		t.Setenv("TVLIVE_GO2RTC_RTSP", c.rtsp)
		got, err := Load()
		if err != nil || got.Go2rtcRTSP != c.want {
			t.Errorf("GO2RTC_URL=%q TVLIVE_GO2RTC_RTSP=%q: %q %v, want %q", c.api, c.rtsp, got.Go2rtcRTSP, err, c.want)
		}
	}
	t.Setenv("TVLIVE_GO2RTC_RTSP", "no-port")
	if _, err := Load(); err == nil {
		t.Error("an address without a port must be refused")
	}
	t.Setenv("TVLIVE_GO2RTC_RTSP", "")
	t.Setenv("TVLIVE_GO2RTC_RTSP_USER", "u")
	t.Setenv("TVLIVE_GO2RTC_RTSP_PASS", "p")
	if got, _ := Load(); got.Go2rtcRTSPUser != "u" || got.Go2rtcRTSPPass != "p" {
		t.Errorf("credentials = %q %q", got.Go2rtcRTSPUser, got.Go2rtcRTSPPass)
	}
}
