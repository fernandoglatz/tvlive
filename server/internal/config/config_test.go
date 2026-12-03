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
