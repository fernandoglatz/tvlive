package web

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"

	"fernandoglatz/tvlive/internal/auth"
	"fernandoglatz/tvlive/internal/config"
)

// Context keys set by signIn.
const (
	ctxUser  = "user"      // the signed-in e-mail
	ctxLocal = "localAuth" // built-in accounts (show Users, sign out)
)

// SessionCookie holds the login token in local mode.
const SessionCookie = "tvlive_session"

// signIn lets a request into the admin pages and records who it is.
//   - proxy mode: the e-mail comes in Cfg.AuthHeader, believed only from the trusted
//     proxy addresses (anyone else could send the header).
//   - local mode: a session cookie; a fresh install first goes to /setup.
func (s *Server) signIn(c *gin.Context) {
	if s.Cfg.Auth == config.AuthProxy {
		if !s.Cfg.Trusted(remoteAddr(c.Request)) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "sign in through the proxy"})
			return
		}
		u := strings.ToLower(strings.TrimSpace(c.GetHeader(s.Cfg.AuthHeader)))
		if u == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "the proxy sent no user"})
			return
		}
		c.Set(ctxUser, u)
		c.Next()
		return
	}
	c.Set(ctxLocal, true)
	need, err := s.Accounts.NeedsSetup()
	if err != nil {
		c.AbortWithStatus(http.StatusInternalServerError)
		return
	}
	if need {
		redirect(c, "/setup")
		c.Abort()
		return
	}
	token, _ := c.Cookie(SessionCookie)
	u, err := s.Accounts.Session(token)
	if err != nil {
		redirect(c, "/login?next="+url.QueryEscape(c.Request.URL.RequestURI()))
		c.Abort()
		return
	}
	c.Set(ctxUser, u.Email)
	// A temporary password (reset-password command) is changed before anything else.
	if u.MustChange && c.Request.URL.Path != "/users" && c.Request.URL.Path != "/users/password" &&
		c.Request.URL.Path != "/logout" && !strings.HasPrefix(c.Request.URL.Path, "/lang/") {
		redirect(c, "/users?change=1")
		c.Abort()
		return
	}
	c.Next()
}

// localOnly hides the built-in account pages in proxy mode.
func (s *Server) localOnly(c *gin.Context) {
	if s.Cfg.Auth != config.AuthLocal {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	c.Set(ctxLocal, true)
	c.Next()
}

// remoteAddr is the address of the direct peer (never X-Forwarded-For).
func remoteAddr(r *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	a, _ := netip.ParseAddr(host)
	return a
}

// isHTTPS: TLS here, or at the proxy in front.
func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func (s *Server) setSession(c *gin.Context, token string) {
	http.SetCookie(c.Writer, &http.Cookie{Name: SessionCookie, Value: token, Path: "/", MaxAge: int(auth.SessionTTL.Seconds()),
		HttpOnly: true, Secure: isHTTPS(c.Request), SameSite: http.SameSiteLaxMode})
}

func clearSession(c *gin.Context) {
	http.SetCookie(c.Writer, &http.Cookie{Name: SessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: isHTTPS(c.Request), SameSite: http.SameSiteLaxMode})
}

// safeNext keeps a post-login destination on this site ("/tvs?code=1"), else "/".
func safeNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") {
		return "/"
	}
	return next
}

// errKey is the message shown for an account error.
func errKey(err error) string {
	switch {
	case errors.Is(err, auth.ErrBadLogin):
		return "auth.err.login"
	case errors.Is(err, auth.ErrBadEmail):
		return "auth.err.email"
	case errors.Is(err, auth.ErrWeakPassword):
		return "auth.err.weak"
	case errors.Is(err, auth.ErrBadRecovery):
		return "auth.err.recovery"
	case errors.Is(err, auth.ErrTooMany):
		return "auth.err.tooMany"
	case errors.Is(err, auth.ErrExists):
		return "auth.err.exists"
	case errors.Is(err, errMismatch):
		return "auth.err.mismatch"
	default:
		return "auth.err.other"
	}
}

var errMismatch = errors.New("passwords differ")

func confirmed(c *gin.Context, field string) (string, error) {
	pw := c.PostForm(field)
	if pw != c.PostForm(field+"2") {
		return "", errMismatch
	}
	return pw, nil
}

func (s *Server) bare(c *gin.Context, status int, name, page string, data gin.H) {
	data["Bare"] = true
	renderStatus(c, status, name, page, data)
}

// setupPage: the first account of a fresh install.
func (s *Server) setupPage(c *gin.Context) {
	if need, _ := s.Accounts.NeedsSetup(); !need {
		redirect(c, "/login")
		return
	}
	s.bare(c, http.StatusOK, "setup.html", "setup", gin.H{})
}

func (s *Server) setupSubmit(c *gin.Context) {
	email := c.PostForm("email")
	pw, err := confirmed(c, "password")
	var codes []string
	if err == nil {
		codes, err = s.Accounts.Setup(email, pw)
	}
	if errors.Is(err, auth.ErrSetupDone) {
		redirect(c, "/login")
		return
	}
	if err != nil {
		s.bare(c, http.StatusBadRequest, "setup.html", "setup", gin.H{"Err": errKey(err), "Email": email})
		return
	}
	if token, err := s.Accounts.Login(email, pw); err == nil {
		s.setSession(c, token)
	}
	s.bare(c, http.StatusOK, "codes.html", "codes", gin.H{"Codes": codes, "For": strings.ToLower(strings.TrimSpace(email)), "Next": "/"})
}

func (s *Server) loginPage(c *gin.Context) {
	if need, _ := s.Accounts.NeedsSetup(); need {
		redirect(c, "/setup")
		return
	}
	next := safeNext(c.Query("next"))
	if token, _ := c.Cookie(SessionCookie); token != "" {
		if _, err := s.Accounts.Session(token); err == nil {
			redirect(c, next)
			return
		}
	}
	s.bare(c, http.StatusOK, "login.html", "login", gin.H{"Next": next, "Recovered": c.Query("recovered") == "1"})
}

func (s *Server) loginSubmit(c *gin.Context) {
	next := safeNext(c.PostForm("next"))
	email := c.PostForm("email")
	token, err := s.Accounts.Login(email, c.PostForm("password"))
	if err != nil {
		s.bare(c, http.StatusUnauthorized, "login.html", "login", gin.H{"Next": next, "Email": email, "Err": errKey(err)})
		return
	}
	s.setSession(c, token)
	redirect(c, next)
}

func (s *Server) logout(c *gin.Context) {
	token, _ := c.Cookie(SessionCookie)
	_ = s.Accounts.Logout(token)
	clearSession(c)
	redirect(c, "/login")
}

func (s *Server) forgotPage(c *gin.Context) {
	s.bare(c, http.StatusOK, "forgot.html", "forgot", gin.H{})
}

func (s *Server) forgotSubmit(c *gin.Context) {
	email := c.PostForm("email")
	pw, err := confirmed(c, "password")
	if err == nil {
		err = s.Accounts.Recover(email, c.PostForm("code"), pw)
	}
	if err != nil {
		s.bare(c, http.StatusBadRequest, "forgot.html", "forgot", gin.H{"Err": errKey(err), "Email": email})
		return
	}
	redirect(c, "/login?recovered=1")
}

// usersPage: your password and recovery codes, and the people who can sign in.
func (s *Server) usersPage(c *gin.Context) {
	s.renderUsers(c, http.StatusOK, gin.H{})
}

func (s *Server) renderUsers(c *gin.Context, status int, data gin.H) {
	users, err := s.Store.ListUsers()
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	me := userOf(c)
	left, _ := s.Store.RecoveryCodesLeft(me)
	data["Users"] = users
	data["CodesLeft"] = left
	if _, ok := data["Notice"]; !ok {
		switch {
		case c.Query("change") == "1":
			data["Notice"] = "users.mustChange"
		case c.Query("changed") == "1":
			data["Notice"] = "users.changed"
		}
	}
	renderStatus(c, status, "users.html", "users", data)
}

func (s *Server) userAdd(c *gin.Context) {
	email := c.PostForm("email")
	pw, err := confirmed(c, "password")
	var codes []string
	if err == nil {
		codes, err = s.Accounts.AddUser(email, pw)
	}
	if err != nil {
		s.renderUsers(c, http.StatusBadRequest, gin.H{"AddErr": errKey(err), "AddEmail": email})
		return
	}
	renderStatus(c, http.StatusOK, "codes.html", "codes", gin.H{"Codes": codes, "For": strings.ToLower(strings.TrimSpace(email)), "Next": "/users"})
}

func (s *Server) userDelete(c *gin.Context) {
	email := strings.ToLower(strings.TrimSpace(c.PostForm("email")))
	if email == userOf(c) {
		s.renderUsers(c, http.StatusBadRequest, gin.H{"Notice": "users.notSelf"})
		return
	}
	if err := s.Store.DeleteUser(email); err != nil {
		c.String(http.StatusNotFound, "no such user")
		return
	}
	redirect(c, "/users")
}

func (s *Server) userPassword(c *gin.Context) {
	me := userOf(c)
	next, err := confirmed(c, "new")
	if err == nil {
		err = s.Accounts.ChangePassword(me, c.PostForm("current"), next)
	}
	if err != nil {
		s.renderUsers(c, http.StatusBadRequest, gin.H{"PwErr": errKey(err)})
		return
	}
	// A new password ends every session, this one too: sign in again with it.
	if token, err := s.Accounts.Login(me, next); err == nil {
		s.setSession(c, token)
	}
	redirect(c, "/users?changed=1")
}

func (s *Server) userCodes(c *gin.Context) {
	me := userOf(c)
	codes, err := s.Accounts.NewRecoveryCodes(me)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	renderStatus(c, http.StatusOK, "codes.html", "codes", gin.H{"Codes": codes, "For": me, "Next": "/users"})
}
