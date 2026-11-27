package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"fernandoglatz/tvlive/internal/config"
	"fernandoglatz/tvlive/internal/store"
)

// local is a browser against a server with built-in accounts: it keeps the session cookie.
type local struct {
	*env
	cookie string
}

func newLocal(t *testing.T) *local {
	e := newEnv(t)
	e.srv.Cfg.Auth = config.AuthLocal
	e.srv.Cfg.TrustedProxies = nil
	e.h = NewRouter(e.srv)
	return &local{env: e}
}

func (l *local) req(method, path string, form url.Values, header map[string]string) *httptest.ResponseRecorder {
	l.t.Helper()
	var body string
	if form != nil {
		body = form.Encode()
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if l.cookie != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookie, Value: l.cookie})
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	l.h.ServeHTTP(rec, req)
	for _, c := range rec.Result().Cookies() {
		if c.Name == SessionCookie {
			l.cookie = c.Value
			if c.MaxAge < 0 {
				l.cookie = ""
			}
		}
	}
	return rec
}

func (l *local) get(path string) *httptest.ResponseRecorder {
	return l.req(http.MethodGet, path, nil, nil)
}
func (l *local) post(path string, form url.Values) *httptest.ResponseRecorder {
	return l.req(http.MethodPost, path, form, nil)
}

func (l *local) setup(email, pw string) {
	l.t.Helper()
	if rec := l.post("/setup", url.Values{"email": {email}, "password": {pw}, "password2": {pw}}); rec.Code != http.StatusOK || l.cookie == "" {
		l.t.Fatalf("setup = %d %s", rec.Code, rec.Body)
	}
}

func location(rec *httptest.ResponseRecorder) string { return rec.Header().Get("Location") }

func TestLocalFreshInstallGoesToSetupAndShowsRecoveryCodes(t *testing.T) {
	l := newLocal(t)
	if rec := l.get("/tvs"); rec.Code != http.StatusSeeOther || location(rec) != "/setup" {
		t.Fatalf("fresh install = %d %s", rec.Code, location(rec))
	}
	if rec := l.get("/login"); location(rec) != "/setup" {
		t.Errorf("login before setup = %s", location(rec))
	}
	bad := l.post("/setup", url.Values{"email": {"ana@example.com"}, "password": {"password123"}, "password2": {"password124"}})
	if bad.Code != http.StatusBadRequest || !strings.Contains(bad.Body.String(), "two passwords are different") {
		t.Errorf("mismatch = %d", bad.Code)
	}
	rec := l.post("/setup", url.Values{"email": {"Ana@Example.com"}, "password": {"password123"}, "password2": {"password123"}})
	if rec.Code != http.StatusOK || strings.Count(rec.Body.String(), "-") < 8 || !strings.Contains(rec.Body.String(), "ana@example.com") || l.cookie == "" {
		t.Fatalf("setup = %d", rec.Code)
	}
	if rec := l.get("/tvs"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `action="/logout"`) || !strings.Contains(rec.Body.String(), `href="/users"`) {
		t.Errorf("signed in after setup = %d", rec.Code)
	}
	other := &local{env: l.env}
	if rec := other.post("/setup", url.Values{"email": {"eve@example.com"}, "password": {"password123"}, "password2": {"password123"}}); location(rec) != "/login" {
		t.Errorf("a second setup = %d %s", rec.Code, location(rec))
	}
	if n, _ := l.s.CountUsers(); n != 1 {
		t.Errorf("users = %d", n)
	}
}

func TestLocalSignInOutAndTheNextPage(t *testing.T) {
	l := newLocal(t)
	l.setup("ana@example.com", "password123")
	l.post("/logout", url.Values{})
	if l.cookie != "" {
		t.Fatal("sign out clears the cookie")
	}
	rec := l.get("/tvs?code=123456")
	if rec.Code != http.StatusSeeOther || location(rec) != "/login?next="+url.QueryEscape("/tvs?code=123456") {
		t.Fatalf("signed out = %s", location(rec))
	}
	if rec := l.post("/login", url.Values{"email": {"ana@example.com"}, "password": {"nope-nope"}, "next": {"/tvs"}}); rec.Code != http.StatusUnauthorized ||
		!strings.Contains(rec.Body.String(), "Wrong e-mail or password") {
		t.Errorf("wrong password = %d", rec.Code)
	}
	rec = l.post("/login", url.Values{"email": {"ana@example.com"}, "password": {"password123"}, "next": {"/tvs?code=123456"}})
	if rec.Code != http.StatusSeeOther || location(rec) != "/tvs?code=123456" || l.cookie == "" {
		t.Fatalf("login = %d %s", rec.Code, location(rec))
	}
	if rec := l.get("/login?next=/sources"); location(rec) != "/sources" {
		t.Errorf("already signed in = %s", location(rec))
	}
	for _, evil := range []string{"//evil.example", "https://evil.example", "/\\evil.example"} {
		l.post("/logout", url.Values{})
		if rec := l.post("/login", url.Values{"email": {"ana@example.com"}, "password": {"password123"}, "next": {evil}}); location(rec) != "/" {
			t.Errorf("next %q = %s", evil, location(rec))
		}
	}
}

func TestLocalModeIgnoresTheProxyHeader(t *testing.T) {
	l := newLocal(t)
	l.setup("ana@example.com", "password123")
	l.cookie = ""
	rec := l.req(http.MethodGet, "/tvs", nil, map[string]string{"X-Forwarded-User": "ana@example.com"})
	if rec.Code != http.StatusSeeOther {
		t.Errorf("a forged header must not sign in: %d", rec.Code)
	}
}

func TestLocalForgotPasswordWithARecoveryCode(t *testing.T) {
	l := newLocal(t)
	codes, err := l.srv.Accounts.Setup("ana@example.com", "password123")
	if err != nil {
		t.Fatal(err)
	}
	if rec := l.post("/forgot", url.Values{"email": {"ana@example.com"}, "code": {"wrong-codes"}, "password": {"new password"}, "password2": {"new password"}}); rec.Code != http.StatusBadRequest ||
		!strings.Contains(rec.Body.String(), "recovery code") {
		t.Errorf("wrong code = %d", rec.Code)
	}
	rec := l.post("/forgot", url.Values{"email": {"ana@example.com"}, "code": {strings.ToUpper(codes[3])}, "password": {"new password"}, "password2": {"new password"}})
	if rec.Code != http.StatusSeeOther || location(rec) != "/login?recovered=1" {
		t.Fatalf("recover = %d %s", rec.Code, location(rec))
	}
	if !strings.Contains(l.get("/login?recovered=1").Body.String(), "Password changed") {
		t.Error("the sign-in page says it worked")
	}
	if rec := l.post("/login", url.Values{"email": {"ana@example.com"}, "password": {"new password"}}); rec.Code != http.StatusSeeOther {
		t.Errorf("login with the new password = %d", rec.Code)
	}
}

func TestLocalUsersAddRemoveAndPassword(t *testing.T) {
	l := newLocal(t)
	l.setup("ana@example.com", "password123")
	rec := l.post("/users", url.Values{"email": {"bia@example.com"}, "password": {"password456"}, "password2": {"password456"}})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "bia@example.com") {
		t.Fatalf("add = %d", rec.Code)
	}
	if rec := l.post("/users", url.Values{"email": {"bia@example.com"}, "password": {"password456"}, "password2": {"password456"}}); rec.Code != http.StatusBadRequest ||
		!strings.Contains(rec.Body.String(), "already an account") {
		t.Errorf("taken = %d", rec.Code)
	}
	page := l.get("/users").Body.String()
	if !strings.Contains(page, "bia@example.com") || !strings.Contains(page, "8 recovery codes left") {
		t.Error("users page lists people and the codes left")
	}
	if rec := l.post("/users/delete", url.Values{"email": {"ana@example.com"}}); rec.Code != http.StatusBadRequest {
		t.Errorf("removing yourself = %d", rec.Code)
	}
	if rec := l.post("/users/delete", url.Values{"email": {"bia@example.com"}}); rec.Code != http.StatusSeeOther {
		t.Errorf("remove = %d", rec.Code)
	}
	if _, err := l.s.GetUser("bia@example.com"); err != store.ErrNotFound {
		t.Errorf("removed = %v", err)
	}
	if rec := l.post("/users/password", url.Values{"current": {"wrong-one"}, "new": {"password789"}, "new2": {"password789"}}); rec.Code != http.StatusBadRequest {
		t.Errorf("wrong current password = %d", rec.Code)
	}
	rec = l.post("/users/password", url.Values{"current": {"password123"}, "new": {"password789"}, "new2": {"password789"}})
	if rec.Code != http.StatusSeeOther || location(rec) != "/users?changed=1" {
		t.Fatalf("change = %d %s", rec.Code, location(rec))
	}
	if rec := l.get("/users?changed=1"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Password changed") {
		t.Errorf("still signed in after changing the password = %d", rec.Code)
	}
	if rec := l.post("/users/codes", url.Values{}); rec.Code != http.StatusOK || strings.Count(rec.Body.String(), "<span>") < 8 {
		t.Errorf("new codes = %d", rec.Code)
	}
}

func TestLocalTemporaryPasswordMustBeChangedFirst(t *testing.T) {
	l := newLocal(t)
	l.setup("ana@example.com", "password123")
	temp, err := l.srv.Accounts.ResetPassword("ana@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if rec := l.get("/"); location(rec) == "/" || rec.Code != http.StatusSeeOther {
		t.Errorf("the reset ends the session: %d %s", rec.Code, location(rec))
	}
	l.post("/login", url.Values{"email": {"ana@example.com"}, "password": {temp}})
	if rec := l.get("/sources"); location(rec) != "/users?change=1" {
		t.Errorf("must change first = %d %s", rec.Code, location(rec))
	}
	if rec := l.get("/users?change=1"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "temporary password") {
		t.Errorf("users page explains = %d", rec.Code)
	}
	l.post("/users/password", url.Values{"current": {temp}, "new": {"password789"}, "new2": {"password789"}})
	if rec := l.get("/sources"); rec.Code != http.StatusOK {
		t.Errorf("after changing = %d", rec.Code)
	}
}

func TestLocalSignInFormsRejectOtherSites(t *testing.T) {
	l := newLocal(t)
	l.setup("ana@example.com", "password123")
	rec := l.req(http.MethodPost, "/login", url.Values{"email": {"ana@example.com"}, "password": {"password123"}},
		map[string]string{"Origin": "https://evil.example"})
	if rec.Code != http.StatusForbidden {
		t.Errorf("cross-site login = %d", rec.Code)
	}
}

func TestProxyModeTrustsOnlyTheProxyAndHidesAccountPages(t *testing.T) {
	e := newEnv(t)
	req := httptest.NewRequest(http.MethodGet, "/tvs", nil)
	req.RemoteAddr = "203.0.113.9:5555" // not the proxy
	req.Header.Set("X-Forwarded-User", "ana@example.com")
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("a header from elsewhere = %d", rec.Code)
	}
	if rec := e.do(http.MethodGet, "/tvs", "", map[string]string{"X-Forwarded-User": ""}); rec.Code != http.StatusUnauthorized {
		t.Errorf("the proxy sent no user = %d", rec.Code)
	}
	for _, path := range []string{"/login", "/setup", "/forgot", "/users"} {
		if rec := e.do(http.MethodGet, path, "", nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s in proxy mode = %d", path, rec.Code)
		}
	}
	page := e.do(http.MethodGet, "/tvs", "", nil).Body.String()
	if strings.Contains(page, `href="/users"`) || strings.Contains(page, `action="/logout"`) {
		t.Error("proxy mode has no Users tab or sign-out")
	}
}
