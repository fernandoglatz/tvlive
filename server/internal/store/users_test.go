package store

import (
	"errors"
	"testing"
	"time"
)

func TestUsersCreateListDelete(t *testing.T) {
	s := openTemp(t)
	at := time.Unix(1_700_000_000, 0)
	if n, _ := s.CountUsers(); n != 0 {
		t.Fatalf("users = %d", n)
	}
	if err := s.CreateFirstUser(User{Email: "ana@example.com", PasswordHash: "h1", CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateFirstUser(User{Email: "eve@example.com", PasswordHash: "h"}); !errors.Is(err, ErrExists) {
		t.Errorf("a second first user = %v", err)
	}
	if err := s.CreateUser(User{Email: "bia@example.com", PasswordHash: "h2", CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateUser(User{Email: "bia@example.com", PasswordHash: "x"}); !errors.Is(err, ErrExists) {
		t.Errorf("taken e-mail = %v", err)
	}
	users, _ := s.ListUsers()
	if len(users) != 2 || users[0].Email != "ana@example.com" || !users[0].CreatedAt.Equal(at) {
		t.Errorf("users = %+v", users)
	}
	if err := s.DeleteUser("bia@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetUser("bia@example.com"); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted user = %v", err)
	}
	if err := s.DeleteUser("nobody@example.com"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown user = %v", err)
	}
}

func TestSessionsExpireAndEndWithANewPassword(t *testing.T) {
	s := openTemp(t)
	now := time.Unix(1_700_000_000, 0)
	s.CreateUser(User{Email: "ana@example.com", PasswordHash: "h", CreatedAt: now})
	if err := s.CreateSession("t1", "ana@example.com", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	s.CreateSession("t2", "ana@example.com", now.Add(time.Hour))
	if u, err := s.SessionUser("t1", now); err != nil || u.Email != "ana@example.com" {
		t.Fatalf("session = %+v %v", u, err)
	}
	if _, err := s.SessionUser("t1", now.Add(2*time.Hour)); !errors.Is(err, ErrNotFound) {
		t.Errorf("expired session = %v", err)
	}
	if _, err := s.SessionUser("t1", now); !errors.Is(err, ErrNotFound) {
		t.Errorf("an expired session is removed: %v", err)
	}
	if err := s.SetPassword("ana@example.com", "h2", true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionUser("t2", now); !errors.Is(err, ErrNotFound) {
		t.Errorf("a new password ends the other sessions: %v", err)
	}
	if u, _ := s.GetUser("ana@example.com"); u.PasswordHash != "h2" || !u.MustChange {
		t.Errorf("user = %+v", u)
	}
	if err := s.SetPassword("nobody@example.com", "h", false); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown user = %v", err)
	}
	s.CreateSession("t3", "ana@example.com", now.Add(time.Hour))
	s.DeleteSession("t3")
	if _, err := s.SessionUser("t3", now); !errors.Is(err, ErrNotFound) {
		t.Errorf("logged out session = %v", err)
	}
	s.CreateSession("t4", "ana@example.com", now.Add(time.Hour))
	s.DeleteUser("ana@example.com")
	if _, err := s.SessionUser("t4", now); !errors.Is(err, ErrNotFound) {
		t.Errorf("a deleted user's session = %v", err)
	}
}

func TestRecoveryCodesAreSpentOnce(t *testing.T) {
	s := openTemp(t)
	s.CreateUser(User{Email: "ana@example.com", PasswordHash: "h", CreatedAt: time.Now()})
	s.ReplaceRecoveryCodes("ana@example.com", []string{"c1", "c2"})
	if err := s.UseRecoveryCode("ana@example.com", "c1"); err != nil {
		t.Fatal(err)
	}
	if err := s.UseRecoveryCode("ana@example.com", "c1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a spent code = %v", err)
	}
	if err := s.UseRecoveryCode("bia@example.com", "c2"); !errors.Is(err, ErrNotFound) {
		t.Errorf("another account's code = %v", err)
	}
	if n, _ := s.RecoveryCodesLeft("ana@example.com"); n != 1 {
		t.Errorf("left = %d", n)
	}
	s.ReplaceRecoveryCodes("ana@example.com", []string{"c3"})
	if err := s.UseRecoveryCode("ana@example.com", "c2"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an old code after a new set = %v", err)
	}
}
