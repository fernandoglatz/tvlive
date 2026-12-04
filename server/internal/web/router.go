// Package web exposes the TV API, the forwardAuth check and the admin pages.
package web

import (
	"context"
	"embed"
	"fernandoglatz/tvlive/internal/alert"
	"fernandoglatz/tvlive/internal/logs"
	"html/template"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"fernandoglatz/tvlive/internal/auth"
	"fernandoglatz/tvlive/internal/config"
	"fernandoglatz/tvlive/internal/epg"
	"fernandoglatz/tvlive/internal/i18n"
	"fernandoglatz/tvlive/internal/presence"
	"fernandoglatz/tvlive/internal/store"
	"fernandoglatz/tvlive/internal/version"
)

//go:embed static
var staticFS embed.FS

//go:embed templates/*.html
var templateFS embed.FS

// Refreshing reloads one source into the channel list.
type Refreshing interface {
	RefreshSource(ctx context.Context, id int64) error
	// Test fetches what a source would bring, storing nothing.
	Test(ctx context.Context, src store.Source) ([]store.ChannelEntry, error)
}

// Server holds what the handlers need.
type Server struct {
	Store    *store.Store
	Pairings *auth.Pairings
	// Accounts is the built-in sign-in (Cfg.Auth == local).
	Accounts  *auth.Accounts
	Authz     *auth.StreamAuthorizer
	Refresher Refreshing
	Cfg       config.Config
	// EPG serves the program guide (nil: no guide).
	EPG *epg.Service
	// Now is the clock for the guide and the TVs' history (default time.Now).
	Now func() time.Time
	// ChangesWait is how long /api/tv/changes holds a request open (default 10 s,
	// below the TV client's timeout).
	ChangesWait time.Duration
	// Presence: which TVs are online and what they play (created when nil).
	Presence *presence.Board
	// TakeOverWait caps how long taking a channel place waits for the other TV (6 s).
	TakeOverWait time.Duration
	// Alerts hears playlist channels failing on the TVs and TVs playing them, to tell
	// when IPTV stops working (nil: no alerts).
	Alerts *alert.Monitor
	// Logs keeps the latest server and TV log lines for the Logs page (created when nil).
	Logs *logs.Book
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

// NewRouter wires every route. Everything can be served on one address; a proxy in
// front may still split the admin and the TV API across hosts.
func NewRouter(s *Server) *gin.Engine {
	if s.Presence == nil {
		s.Presence = &presence.Board{Now: s.Now}
	}
	if s.Logs == nil {
		s.Logs = logs.New(2000, os.Stderr)
	}
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())
	tmpl := template.Must(template.New("").Funcs(template.FuncMap{
		"version":    func() string { return version.Version },
		"t":          i18n.T,
		"ago":        func(lang string, t time.Time) string { return i18n.Ago(lang, t, time.Now()) },
		"deviceRows": deviceRows,
	}).ParseFS(templateFS, "templates/*.html"))
	r.SetHTMLTemplate(tmpl)

	r.GET("/healthz", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	r.GET("/favicon.svg", staticFile("static/favicon.svg", "image/svg+xml"))
	r.GET("/favicon.ico", staticFile("static/favicon.png", "image/png")) // browsers take PNG data here
	r.GET("/favicon.png", staticFile("static/favicon.png", "image/png"))
	r.GET("/watch/manifest.webmanifest", serveWatchManifest) // public: fetched without the session

	tv := r.Group("/api/tv")
	tv.POST("/pair", s.pairStart)
	tv.GET("/pair/:code", s.pairPoll)
	tv.GET("/channels", s.tvChannels)
	tv.GET("/changes", s.tvChanges)
	tv.GET("/info", s.tvInfo)
	tv.POST("/log", s.tvLog)
	tv.POST("/device", s.tvDevice)
	tv.POST("/favorite", s.tvFavorite)
	tv.GET("/epg", s.tvEPG)
	tv.POST("/tune", s.tvTune)
	tv.GET("/watching", s.tvWatching)
	tv.GET("/others", s.tvOthers)
	tv.GET("/recent", s.tvRecent)

	r.GET("/auth/stream", func(c *gin.Context) { c.Status(s.Authz.Check(c.GetHeader("X-Forwarded-Uri"))) })
	r.GET("/api/ws", s.cameraStream)

	// Built-in accounts (local mode): sign-in pages, open to everyone.
	acct := r.Group("/", sameOrigin, s.localOnly)
	acct.GET("/setup", s.setupPage)
	acct.POST("/setup", s.setupSubmit)
	acct.GET("/login", s.loginPage)
	acct.POST("/login", s.loginSubmit)
	acct.POST("/logout", s.logout)
	acct.GET("/forgot", s.forgotPage)
	acct.POST("/forgot", s.forgotSubmit)

	admin := r.Group("/", sameOrigin, s.signIn, s.claimTVs)
	admin.GET("/", s.channelsPage)
	admin.GET("/lang/:code", s.setLanguage)
	admin.POST("/channels/:id", s.channelUpdate)
	admin.POST("/channels/:id/move", s.channelMove)
	admin.POST("/channels/:id/favorite", s.channelFavorite)
	admin.GET("/channels/:id/guide", s.channelGuide)
	admin.POST("/bulk-channels", s.channelsBulk)
	admin.POST("/channels/selected", s.channelsSelected)
	admin.GET("/sources", s.sourcesPage)
	admin.POST("/epg", s.epgSave)
	admin.POST("/epg/refresh", s.epgRefresh)
	admin.POST("/sources", s.sourceCreate)
	admin.POST("/sources/save", s.sourcesSave)
	admin.POST("/sources/test", s.sourceTest)
	admin.POST("/epg/test", s.epgTest)
	admin.POST("/sources/:id", s.sourceUpdate)
	admin.POST("/sources/:id/refresh", s.sourceRefresh)
	admin.POST("/sources/:id/delete", s.sourceDelete)
	admin.GET("/tvs", s.tvsPage)
	admin.GET("/tvs/status", s.tvsStatus)
	admin.POST("/tvs/approve", s.tvApprove)
	admin.GET("/tvs/channels", s.tvsChannels)
	admin.POST("/tvs/:id/revoke", s.tvRevoke)
	admin.POST("/tvs/:id/rename", s.tvRename)
	admin.POST("/tvs/:id/delete", s.tvDelete)
	admin.POST("/tvs/:id/tune", s.tvRemoteTune)
	admin.GET("/tvs/:id/history", s.tvHistory)
	admin.GET("/watch", func(c *gin.Context) { c.Redirect(http.StatusMovedPermanently, "/watch/") })
	admin.GET("/watch/", s.watchPage)
	admin.GET("/watch/icon.png", s.watchIcon)
	admin.GET("/watch/src/*path", s.watchFile)
	admin.POST("/watch/link", s.watchLink)
	admin.GET("/logs", s.logsPage)
	admin.GET("/logs/data", s.logsData)
	users := admin.Group("/users", s.localOnly)
	users.GET("", s.usersPage)
	users.POST("", s.userAdd)
	users.POST("/delete", s.userDelete)
	users.POST("/password", s.userPassword)
	users.POST("/codes", s.userCodes)
	return r
}

// sameOrigin rejects state-changing requests whose Origin is another site
// (the admin is behind OAuth, so its cookie would otherwise ride along).
func sameOrigin(c *gin.Context) {
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
		if origin := c.GetHeader("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || u.Host != c.Request.Host {
				c.AbortWithStatus(http.StatusForbidden)
				return
			}
		}
	}
	c.Next()
}

// userOf is the signed-in account's e-mail (set by signIn; "" outside the admin).
func userOf(c *gin.Context) string {
	return c.GetString(ctxUser)
}

// claimTVs gives TVs paired before accounts existed to the first account that opens
// the admin (best effort).
func (s *Server) claimTVs(c *gin.Context) {
	if u := userOf(c); u != "" {
		_, _ = s.Store.ClaimUnownedTVs(u)
	}
	c.Next()
}

func idParam(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.String(http.StatusBadRequest, "bad id")
		return 0, false
	}
	return id, true
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func redirect(c *gin.Context, to string) { c.Redirect(http.StatusSeeOther, to) }

// render shows an admin page in the visitor's language; page names the tab.
// staticFile serves an embedded file, cached for a day.
func staticFile(name, contentType string) gin.HandlerFunc {
	data, err := staticFS.ReadFile(name)
	if err != nil {
		panic(err) // embedded at build time: missing only through a programming error
	}
	return func(c *gin.Context) {
		c.Header("Cache-Control", "public, max-age=86400")
		c.Data(http.StatusOK, contentType, data)
	}
}

func render(c *gin.Context, name, page string, data gin.H) {
	renderStatus(c, http.StatusOK, name, page, data)
}

func renderStatus(c *gin.Context, status int, name, page string, data gin.H) {
	data["Lang"] = i18n.FromRequest(c.Request)
	data["Page"] = page
	data["Me"] = userOf(c)
	data["LocalAuth"] = c.GetBool(ctxLocal)
	c.HTML(status, name, data)
}

// setLanguage remembers the language picked with the switch and goes back to the page
// it was picked on (same site only).
func (s *Server) setLanguage(c *gin.Context) {
	lang, ok := i18n.Supported(c.Param("code"))
	if !ok {
		c.String(http.StatusNotFound, "unknown language")
		return
	}
	http.SetCookie(c.Writer, &http.Cookie{Name: i18n.Cookie, Value: lang, Path: "/", MaxAge: 365 * 24 * 3600,
		HttpOnly: true, SameSite: http.SameSiteLaxMode})
	to := "/"
	if ref, err := url.Parse(c.GetHeader("Referer")); err == nil && ref.Host == c.Request.Host && strings.HasPrefix(ref.Path, "/") {
		to = ref.RequestURI()
	}
	redirect(c, to)
}
