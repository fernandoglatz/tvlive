// Package web exposes the TV API, the forwardAuth check and the admin pages.
package web

import (
	"context"
	"embed"
	"fernandoglatz/tvlive/internal/alert"
	"fernandoglatz/tvlive/internal/logs"
	"fernandoglatz/tvlive/internal/mp4probe"
	"html/template"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"fernandoglatz/tvlive/internal/auth"
	"fernandoglatz/tvlive/internal/channels"
	"fernandoglatz/tvlive/internal/config"
	"fernandoglatz/tvlive/internal/epg"
	"fernandoglatz/tvlive/internal/i18n"
	"fernandoglatz/tvlive/internal/images"
	"fernandoglatz/tvlive/internal/presence"
	"fernandoglatz/tvlive/internal/store"
	"fernandoglatz/tvlive/internal/trailers"
	"fernandoglatz/tvlive/internal/version"
	"fernandoglatz/tvlive/internal/vodinfo"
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
	// Trailers keeps YouTube trailers as MP4s for the TVs whose browsers cannot embed
	// YouTube's player (nil: none).
	Trailers *trailers.Cache
	// ChannelTrailers finds a YouTube channel's trailers of a movie, put before TMDB's
	// (nil: TMDB's only).
	ChannelTrailers ChannelTrailerFinder
	// Images keeps TMDB's pictures for the TVs that cannot fetch them (nil: none).
	Images *images.Cache
	// VODInfo looks up movie and series details on the content guide (nil: none).
	VODInfo VODInfoLookup
	// Subtitles finds movie and episode subtitles (SubDL; nil: no key, no subtitles).
	Subtitles SubtitleFinder
	// Intros finds where intros, recaps and credits are (TheIntroDB; nil: subtitles only).
	Intros IntroLookup

	vodSearch vodSearchIndex // the catalog's titles, folded for searching
	filmIdx   filmIndex      // the movies grouped by film (copies), see films.go
	twinIdx   twinIndex      // series in a dubbed and an [L] version, see films.go
	preview   previewFetch   // the one trailer fetched for the home's background (trailer.go)
	pairs     pairLimit      // caps the open pairing endpoints
	// VODProbe reads a file's MP4 index (nil: mp4probe.Probe).
	VODProbe  func(ctx context.Context, url string) (mp4probe.Info, error)
	vodShares vodShares     // the go2rtc streams of shared titles: from which step, since when
	trending  trendingCache // Em alta: TMDB's lists and titles, kept a few hours
	unlocks   unlocks       // titles a TV opened with the admin PIN (unlock.go)
	frames    frameCache    // cameras' stills for the home's cards (art.go)
	subs      subtitleCache
}

// VODInfoLookup finds a title's details (details.Finder: TMDB, then the content guide); url
// is a movie's address ("" for a series), for the IPTV panel's TMDB id. It may also tell
// whether TMDB is on (TMDBOn() bool) and list a season's episodes (SeasonLookup).
type VODInfoLookup interface {
	Lookup(ctx context.Context, kind, name, poster, url string) (vodinfo.Details, bool, error)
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
	tv.POST("/copy", s.tvCopy)
	tv.GET("/epg", s.tvEPG)
	tv.GET("/epg/now", s.tvEPGNow)
	tv.GET("/vod/art", s.tvVODArt)
	tv.GET("/frame/:file", s.tvFrame)
	tv.POST("/tune", s.tvTune)
	tv.GET("/watching", s.tvWatching)
	tv.GET("/others", s.tvOthers)
	tv.GET("/recent", s.tvRecent)
	tv.GET("/news", s.tvNews)
	tv.GET("/app/manifest", s.tvAppManifest)
	tv.GET("/app/:version/body.html", s.tvAppBody)
	tv.GET("/app/:version/src/*path", s.tvAppFile)
	tv.GET("/vod/catalog", s.tvVODCatalog)
	tv.GET("/vod/series/:id", s.tvVODSeries)
	tv.GET("/vod/play", s.tvVODPlay)
	tv.GET("/vod/details", s.tvVODDetails)
	tv.GET("/vod/season", s.tvVODSeason)
	tv.GET("/vod/search", s.tvVODSearch)
	tv.GET("/vod/copies", s.tvVODCopies)
	tv.POST("/vod/copy", s.tvVODCopy)
	tv.GET("/vod/favorites", s.tvVODFavorites)
	tv.GET("/person", s.tvPerson)
	tv.GET("/actors", s.tvActors)
	tv.GET("/actors/search", s.tvActorSearch)
	tv.GET("/collection", s.tvCollection)
	tv.GET("/trending", s.tvTrending)
	tv.GET("/tmdb/details", s.tvTMDBDetails)
	tv.GET("/tmdb/search", s.tvTMDBSearch)
	tv.GET("/rtsp", s.rtspTunnel) // the Android app's native player: RTSP to go2rtc over a WebSocket
	tv.POST("/unlock", s.tvUnlock)
	tv.GET("/trailer/:file", s.tvTrailer)
	tv.GET("/trailer-ready/:key", s.tvTrailerReady)
	tv.GET("/img/:size/:file", s.tvImage)
	tv.POST("/vod/favorite", s.tvVODFavorite)
	tv.GET("/vod/subtitles", s.tvVODSubtitles)
	tv.GET("/vod/subtitle", s.tvVODSubtitle)
	tv.GET("/vod/skips", s.tvVODSkips)
	tv.GET("/info/counts", s.tvInfoCounts)
	tv.POST("/vod/start", s.tvVODStart)
	tv.POST("/vod/seek", s.tvVODSeek)
	tv.POST("/vod/progress", s.tvVODProgress)
	tv.GET("/vod/stream/:kind/:id", s.tvVODStream)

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
	admin.GET("/tvs/:id/channels", s.tvPickerChannels)
	admin.POST("/tvs/:id/revoke", s.tvRevoke)
	admin.POST("/tvs/:id/rename", s.tvRename)
	admin.POST("/tvs/:id/delete", s.tvDelete)
	admin.POST("/tvs/:id/tune", s.tvRemoteTune)
	admin.GET("/tvs/:id/history", s.tvHistory)
	admin.GET("/tvs/:id/blocks", s.tvBlocksPage)
	admin.POST("/tvs/:id/blocks", s.tvBlocksSave)
	admin.POST("/tvs/pin", s.tvPinSave)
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

// tvList is the channel list as the TVs number it: listed order, or by name when
// TVLIVE_SORT_BY_NAME is on. Every page that shows numbers uses it, so they agree.
func (s *Server) tvList(chs []store.Channel, base, token string, names map[int64]string) []channels.TVChannel {
	if s.Cfg.SortByName {
		return channels.BuildTVListByName(chs, base, token, names)
	}
	return channels.BuildTVList(chs, base, token, names)
}
