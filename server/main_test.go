package main

import (
	"path/filepath"
	"testing"
	"time"

	"fernandoglatz/tvlive/internal/auth"
	"fernandoglatz/tvlive/internal/store"
)

func TestResetPasswordCommand(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a := &auth.Accounts{Store: st, Now: time.Now}
	a.Setup("ana@example.com", "password123")
	if code := command(a, []string{"reset-password", "ana@example.com"}); code != 0 {
		t.Errorf("reset = %d", code)
	}
	if u, _ := st.GetUser("ana@example.com"); !u.MustChange {
		t.Error("the temporary password must be changed")
	}
	if code := command(a, []string{"reset-password", "nobody@example.com"}); code != 1 {
		t.Errorf("unknown account = %d", code)
	}
	if code := command(a, []string{"bogus"}); code != 2 {
		t.Errorf("usage = %d", code)
	}
}
