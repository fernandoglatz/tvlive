package store

import (
	"database/sql"
	"errors"
	"time"
)

// ErrExists is returned when creating a row whose key is taken.
var ErrExists = errors.New("already exists")

// User is a built-in account (TVLIVE_AUTH=local), keyed by e-mail like proxy accounts.
type User struct {
	Email        string
	PasswordHash string
	MustChange   bool // signed in with a temporary password: change it first
	CreatedAt    time.Time
}

// CountUsers is how many built-in accounts exist.
func (s *Store) CountUsers() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

// CreateUser adds an account; ErrExists when the e-mail is taken.
func (s *Store) CreateUser(u User) error {
	res, err := s.db.Exec(`INSERT INTO users (email, password_hash, must_change, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(email) DO NOTHING`, u.Email, u.PasswordHash, u.MustChange, u.CreatedAt.Unix())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrExists
	}
	return nil
}

// CreateFirstUser adds an account only while there is none (first-run setup), in one
// statement so two visitors cannot both become the first; ErrExists otherwise.
func (s *Store) CreateFirstUser(u User) error {
	res, err := s.db.Exec(`INSERT INTO users (email, password_hash, must_change, created_at)
		SELECT ?, ?, ?, ? WHERE NOT EXISTS (SELECT 1 FROM users)`, u.Email, u.PasswordHash, u.MustChange, u.CreatedAt.Unix())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrExists
	}
	return nil
}

// GetUser looks an account up by e-mail.
func (s *Store) GetUser(email string) (User, error) {
	var u User
	var created int64
	err := s.db.QueryRow(`SELECT email, password_hash, must_change, created_at FROM users WHERE email=?`, email).
		Scan(&u.Email, &u.PasswordHash, &u.MustChange, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return u, ErrNotFound
	}
	u.CreatedAt = time.Unix(created, 0)
	return u, err
}

// ListUsers returns every account by e-mail.
func (s *Store) ListUsers() ([]User, error) {
	rows, err := s.db.Query(`SELECT email, password_hash, must_change, created_at FROM users ORDER BY email`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		var u User
		var created int64
		if err := rows.Scan(&u.Email, &u.PasswordHash, &u.MustChange, &created); err != nil {
			return nil, err
		}
		u.CreatedAt = time.Unix(created, 0)
		out = append(out, u)
	}
	return out, rows.Err()
}

// DeleteUser removes an account with its sessions and recovery codes. TVs and
// favorites keep the e-mail, so re-adding the person restores them.
func (s *Store) DeleteUser(email string) error {
	return affected(s.db.Exec(`DELETE FROM users WHERE email=?`, email))
}

// SetPassword replaces an account's password and ends its sessions.
func (s *Store) SetPassword(email, hash string, mustChange bool) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := affected(tx.Exec(`UPDATE users SET password_hash=?, must_change=? WHERE email=?`, hash, mustChange, email)); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM sessions WHERE email=?`, email); err != nil {
		return err
	}
	return tx.Commit()
}

// CreateSession stores a login (by the hash of its cookie token).
func (s *Store) CreateSession(tokenHash, email string, expires time.Time) error {
	_, err := s.db.Exec(`INSERT INTO sessions (token_hash, email, expires_at) VALUES (?, ?, ?)`, tokenHash, email, expires.Unix())
	return err
}

// SessionUser is the account of a live session; expired sessions are removed.
func (s *Store) SessionUser(tokenHash string, now time.Time) (User, error) {
	var email string
	var expires int64
	err := s.db.QueryRow(`SELECT email, expires_at FROM sessions WHERE token_hash=?`, tokenHash).Scan(&email, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	if expires <= now.Unix() {
		_, _ = s.db.Exec(`DELETE FROM sessions WHERE token_hash=?`, tokenHash)
		return User{}, ErrNotFound
	}
	return s.GetUser(email)
}

// DeleteSession ends one login.
func (s *Store) DeleteSession(tokenHash string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token_hash=?`, tokenHash)
	return err
}

// ReplaceRecoveryCodes stores a new set of one-time codes (hashes), dropping the old.
func (s *Store) ReplaceRecoveryCodes(email string, hashes []string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM recovery_codes WHERE email=?`, email); err != nil {
		return err
	}
	for _, h := range hashes {
		if _, err := tx.Exec(`INSERT INTO recovery_codes (email, code_hash) VALUES (?, ?)`, email, h); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// UseRecoveryCode spends one code; ErrNotFound when it is not one of the account's.
func (s *Store) UseRecoveryCode(email, hash string) error {
	return affected(s.db.Exec(`DELETE FROM recovery_codes WHERE email=? AND code_hash=?`, email, hash))
}

// RecoveryCodesLeft is how many unused codes an account has.
func (s *Store) RecoveryCodesLeft(email string) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM recovery_codes WHERE email=?`, email).Scan(&n)
	return n, err
}
