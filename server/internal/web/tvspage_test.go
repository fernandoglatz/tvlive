package web

import (
	"net/http"
	"strings"
	"testing"
)

// The TVs page (2026-12-17): "Link a TV" and "Admin PIN" are two buttons that open their
// dialogs, not two cards; a TV's QR code (?code=) opens the link dialog at once.
func TestTVsPageLinkAndPinAreButtonsWithDialogs(t *testing.T) {
	e := newEnv(t)
	page := e.do(http.MethodGet, "/tvs", "", nil).Body.String()
	for _, want := range []string{
		`onclick="document.getElementById('link-dialog').showModal()"`,
		`onclick="document.getElementById('pin-dialog').showModal()"`,
		`<dialog class="device" id="link-dialog"`,
		`<dialog class="device" id="pin-dialog"`,
		`action="/tvs/approve"`,
		`action="/tvs/pin"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	if strings.Contains(page, `class="card link"`) || strings.Contains(page, `class="card pin"`) {
		t.Error("the cards are gone")
	}
	if strings.Contains(page, `id="link-dialog" data-open`) {
		t.Error("without a code the link dialog waits for its button")
	}
	page = e.do(http.MethodGet, "/tvs?code=123456", "", nil).Body.String()
	if !strings.Contains(page, `id="link-dialog" data-open`) || !strings.Contains(page, `value="123456"`) {
		t.Error("a TV's QR code opens the link dialog with the code in it")
	}
}

func TestTVsPagePinDialogSaysWhetherAPinIsSet(t *testing.T) {
	e := newEnv(t)
	page := e.do(http.MethodGet, "/tvs", "", nil).Body.String()
	if strings.Contains(page, `name="remove"`) {
		t.Error("no PIN: nothing to remove")
	}
	if rec := e.do(http.MethodPost, "/tvs/pin", "pin=1234", map[string]string{"Content-Type": "application/x-www-form-urlencoded"}); rec.Code != http.StatusSeeOther {
		t.Fatalf("save PIN = %d %s", rec.Code, rec.Body)
	}
	page = e.do(http.MethodGet, "/tvs", "", nil).Body.String()
	if !strings.Contains(page, `name="remove"`) || !strings.Contains(page, `class="icon pin-set"`) {
		t.Error("a PIN set: the dialog can remove it, the button says it is set")
	}
}
