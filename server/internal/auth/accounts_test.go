package auth

import (
	"errors"
	"testing"
	"time"
)

func newAccounts(t *testing.T) (*Accounts, *time.Time) {
	now := time.Unix(1_700_000_000, 0)
	return &Accounts{Store: newStore(t), Now: func() time.Time { return now }}, &now
}

func TestSetupOnlyOnceThenLoginAndLogout(t *testing.T) {
	a, _ := newAccounts(t)
	if need, _ := a.NeedsSetup(); !need {
		t.Fatal("a fresh install needs setup")
	}
	codes, err := a.Setup(" Ana@Example.com ", "correct horse")
	if err != nil || len(codes) != RecoveryCodes || len(codes[0]) != 11 || codes[0][5] != '-' {
		t.Fatalf("setup = %v %v", codes, err)
	}
	if _, err := a.Setup("eve@example.com", "password123"); !errors.Is(err, ErrSetupDone) {
		t.Errorf("second setup = %v", err)
	}
	if need, _ := a.NeedsSetup(); need {
		t.Error("setup done")
	}
	if _, err := a.Login("ana@example.com", "wrong password"); !errors.Is(err, ErrBadLogin) {
		t.Errorf("wrong password = %v", err)
	}
	if _, err := a.Login("nobody@example.com", "correct horse"); !errors.Is(err, ErrBadLogin) {
		t.Errorf("unknown e-mail = %v", err)
	}
	token, err := a.Login("ANA@example.com", "correct horse")
	if err != nil || token == "" {
		t.Fatalf("login = %q %v", token, err)
	}
	if u, err := a.Session(token); err != nil || u.Email != "ana@example.com" {
		t.Fatalf("session = %+v %v", u, err)
	}
	if _, err := a.Session(""); err == nil {
		t.Error("no cookie, no session")
	}
	a.Logout(token)
	if _, err := a.Session(token); err == nil {
		t.Error("logged out")
	}
}

func TestAccountsRejectBadInput(t *testing.T) {
	a, _ := newAccounts(t)
	if _, err := a.Setup("not an email", "password123"); !errors.Is(err, ErrBadEmail) {
		t.Errorf("bad e-mail = %v", err)
	}
	if _, err := a.Setup("Ana <ana@example.com>", "password123"); !errors.Is(err, ErrBadEmail) {
		t.Errorf("a display name is not an e-mail = %v", err)
	}
	if _, err := a.Setup("ana@example.com", "short"); !errors.Is(err, ErrWeakPassword) {
		t.Errorf("short password = %v", err)
	}
	a.Setup("ana@example.com", "password123")
	if _, err := a.AddUser("ana@example.com", "password456"); !errors.Is(err, ErrExists) {
		t.Errorf("taken e-mail = %v", err)
	}
	if codes, err := a.AddUser("bia@example.com", "password456"); err != nil || len(codes) != RecoveryCodes {
		t.Errorf("add user = %v %v", codes, err)
	}
}

func TestLoginLocksAfterTooManyFailures(t *testing.T) {
	a, now := newAccounts(t)
	a.Setup("ana@example.com", "password123")
	for i := 0; i < attemptLimit; i++ {
		a.Login("ana@example.com", "guess")
	}
	if _, err := a.Login("ana@example.com", "password123"); !errors.Is(err, ErrTooMany) {
		t.Fatalf("locked = %v", err)
	}
	*now = now.Add(attemptWindow + time.Second)
	if _, err := a.Login("ana@example.com", "password123"); err != nil {
		t.Errorf("after the window = %v", err)
	}
}

func TestRecoveryCodeSetsANewPasswordOnce(t *testing.T) {
	a, _ := newAccounts(t)
	codes, _ := a.Setup("ana@example.com", "password123")
	old, _ := a.Login("ana@example.com", "password123")
	if err := a.Recover("ana@example.com", "wrong-code", "new password"); !errors.Is(err, ErrBadRecovery) {
		t.Errorf("wrong code = %v", err)
	}
	if err := a.Recover("ana@example.com", codes[0], "short"); !errors.Is(err, ErrWeakPassword) {
		t.Errorf("short new password = %v", err)
	}
	typed := " " + codes[0][:5] + codes[0][6:] + " " // no dash, spaces around
	if err := a.Recover("ana@example.com", typed, "new password"); err != nil {
		t.Fatalf("recover = %v", err)
	}
	if err := a.Recover("ana@example.com", codes[0], "another one"); !errors.Is(err, ErrBadRecovery) {
		t.Errorf("a spent code = %v", err)
	}
	if _, err := a.Session(old); err == nil {
		t.Error("recovering ends the old sessions")
	}
	if _, err := a.Login("ana@example.com", "new password"); err != nil {
		t.Errorf("login with the new password = %v", err)
	}
}

func TestResetPasswordIsTemporaryAndChangePasswordChecksTheCurrentOne(t *testing.T) {
	a, _ := newAccounts(t)
	a.Setup("ana@example.com", "password123")
	temp, err := a.ResetPassword("ANA@example.com")
	if err != nil || len(temp) != 12 {
		t.Fatalf("reset = %q %v", temp, err)
	}
	if _, err := a.ResetPassword("nobody@example.com"); err == nil {
		t.Error("unknown account")
	}
	token, err := a.Login("ana@example.com", temp)
	if err != nil {
		t.Fatal(err)
	}
	if u, _ := a.Session(token); !u.MustChange {
		t.Error("a temporary password must be changed")
	}
	if err := a.ChangePassword("ana@example.com", "wrong", "password456"); !errors.Is(err, ErrBadLogin) {
		t.Errorf("wrong current password = %v", err)
	}
	if err := a.ChangePassword("ana@example.com", temp, "password456"); err != nil {
		t.Fatal(err)
	}
	token, _ = a.Login("ana@example.com", "password456")
	if u, _ := a.Session(token); u.MustChange {
		t.Error("changed")
	}
}
