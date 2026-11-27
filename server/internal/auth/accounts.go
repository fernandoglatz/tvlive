package auth

import (
	"crypto/rand"
	"errors"
	"net/mail"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"fernandoglatz/tvlive/internal/store"
)

// Account errors the admin pages explain to the visitor.
var (
	ErrBadLogin     = errors.New("wrong e-mail or password")
	ErrBadEmail     = errors.New("not an e-mail address")
	ErrWeakPassword = errors.New("password too short")
	ErrBadRecovery  = errors.New("wrong e-mail or recovery code")
	ErrTooMany      = errors.New("too many attempts, try again later")
	ErrSetupDone    = errors.New("an account already exists")
	ErrExists       = store.ErrExists
)

// Account limits.
const (
	MinPassword   = 8
	RecoveryCodes = 8
	SessionTTL    = 30 * 24 * time.Hour
	attemptLimit  = 10               // failed logins or recoveries per e-mail ...
	attemptWindow = 15 * time.Minute // ... in this window
)

// Accounts is the built-in login (TVLIVE_AUTH=local): bcrypt passwords, session tokens
// in a cookie (only their hashes stored) and one-time recovery codes.
type Accounts struct {
	Store *store.Store
	Now   func() time.Time

	mu       sync.Mutex
	failures map[string][]time.Time
}

// NormalizeEmail lower-cases and checks an e-mail address.
func NormalizeEmail(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || !strings.Contains(s, "@") {
		return "", ErrBadEmail
	}
	return s, nil
}

var (
	dummyOnce sync.Once
	dummy     []byte
)

// dummyHash is a real bcrypt hash to compare against for unknown e-mails.
func dummyHash() []byte {
	dummyOnce.Do(func() { dummy, _ = bcrypt.GenerateFromPassword([]byte(randomCode(16)), bcrypt.DefaultCost) })
	return dummy
}

func hashPassword(pw string) (string, error) {
	if len([]rune(pw)) < MinPassword {
		return "", ErrWeakPassword
	}
	h, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	return string(h), err
}

// NeedsSetup reports whether no account exists yet (first run).
func (a *Accounts) NeedsSetup() (bool, error) {
	n, err := a.Store.CountUsers()
	return n == 0, err
}

// Setup creates the first account; it fails once any account exists. It returns the
// account's recovery codes, to be shown once.
func (a *Accounts) Setup(email, password string) ([]string, error) {
	return a.create(email, password, true)
}

// AddUser creates another account (done by a signed-in person) with its recovery codes.
func (a *Accounts) AddUser(email, password string) ([]string, error) {
	return a.create(email, password, false)
}

func (a *Accounts) create(email, password string, first bool) ([]string, error) {
	email, err := NormalizeEmail(email)
	if err != nil {
		return nil, err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return nil, err
	}
	u := store.User{Email: email, PasswordHash: hash, CreatedAt: a.Now()}
	if first {
		if err := a.Store.CreateFirstUser(u); errors.Is(err, store.ErrExists) {
			return nil, ErrSetupDone
		} else if err != nil {
			return nil, err
		}
	} else if err := a.Store.CreateUser(u); err != nil {
		return nil, err
	}
	return a.NewRecoveryCodes(email)
}

// Login checks a password and starts a session; it returns the cookie token.
func (a *Accounts) Login(email, password string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if !a.allow(email) {
		return "", ErrTooMany
	}
	u, err := a.Store.GetUser(email)
	if err != nil {
		// Same cost as a real check, so timing does not tell which e-mails exist.
		_ = bcrypt.CompareHashAndPassword(dummyHash(), []byte(password))
		a.fail(email)
		if errors.Is(err, store.ErrNotFound) {
			return "", ErrBadLogin
		}
		return "", err
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		a.fail(email)
		return "", ErrBadLogin
	}
	a.clear(email)
	plain, hash := NewToken()
	if err := a.Store.CreateSession(hash, email, a.Now().Add(SessionTTL)); err != nil {
		return "", err
	}
	return plain, nil
}

// Session is the account signed in with a cookie token.
func (a *Accounts) Session(token string) (store.User, error) {
	if token == "" {
		return store.User{}, store.ErrNotFound
	}
	return a.Store.SessionUser(HashToken(token), a.Now())
}

// Logout ends a session.
func (a *Accounts) Logout(token string) error {
	if token == "" {
		return nil
	}
	return a.Store.DeleteSession(HashToken(token))
}

// ChangePassword sets a new password after checking the current one; other sessions end.
func (a *Accounts) ChangePassword(email, current, next string) error {
	u, err := a.Store.GetUser(email)
	if err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(current)) != nil {
		return ErrBadLogin
	}
	hash, err := hashPassword(next)
	if err != nil {
		return err
	}
	return a.Store.SetPassword(email, hash, false)
}

// Recover sets a new password with a one-time recovery code (spent on success).
func (a *Accounts) Recover(email, code, next string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if !a.allow(email) {
		return ErrTooMany
	}
	hash, err := hashPassword(next)
	if err != nil {
		return err
	}
	if err := a.Store.UseRecoveryCode(email, HashToken(normalizeCode(code))); err != nil {
		a.fail(email)
		if errors.Is(err, store.ErrNotFound) {
			return ErrBadRecovery
		}
		return err
	}
	a.clear(email)
	return a.Store.SetPassword(email, hash, false)
}

// ResetPassword gives an account a random temporary password, to be changed at the
// next sign-in (the server's reset-password command).
func (a *Accounts) ResetPassword(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	temp := randomCode(12)
	hash, err := bcrypt.GenerateFromPassword([]byte(temp), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	if err := a.Store.SetPassword(email, string(hash), true); err != nil {
		return "", err
	}
	return temp, nil
}

// NewRecoveryCodes replaces an account's recovery codes and returns the new ones.
func (a *Accounts) NewRecoveryCodes(email string) ([]string, error) {
	codes := make([]string, RecoveryCodes)
	hashes := make([]string, RecoveryCodes)
	for i := range codes {
		c := randomCode(10)
		codes[i] = c[:5] + "-" + c[5:]
		hashes[i] = HashToken(c)
	}
	if err := a.Store.ReplaceRecoveryCodes(email, hashes); err != nil {
		return nil, err
	}
	return codes, nil
}

// Code letters: no 0/o, 1/l/i, so a written-down code reads back unambiguously.
const codeAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"

func randomCode(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	for i := range b {
		b[i] = codeAlphabet[int(b[i])%len(codeAlphabet)]
	}
	return string(b)
}

// normalizeCode accepts a code as typed: any case, with or without the dash or spaces.
func normalizeCode(s string) string {
	s = strings.ToLower(s)
	return strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' {
			return -1
		}
		return r
	}, s)
}

func (a *Accounts) recent(key string) []time.Time {
	cut := a.Now().Add(-attemptWindow)
	kept := a.failures[key][:0]
	for _, t := range a.failures[key] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(a.failures, key)
		return nil
	}
	a.failures[key] = kept
	return kept
}

func (a *Accounts) allow(key string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.failures == nil {
		a.failures = map[string][]time.Time{}
	}
	return len(a.recent(key)) < attemptLimit
}

func (a *Accounts) fail(key string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.failures == nil {
		a.failures = map[string][]time.Time{}
	}
	a.failures[key] = append(a.recent(key), a.Now())
}

func (a *Accounts) clear(key string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.failures, key)
}
