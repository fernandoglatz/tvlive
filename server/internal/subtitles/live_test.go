package subtitles

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"
)

// TestLiveSubDL asks the real SubDL (run with TVLIVE_SUBDL_LIVE_KEY=<key>; skipped
// without it): a known film in Portuguese, read whole, and a name SubDL matches to
// another year's film, refused.
func TestLiveSubDL(t *testing.T) {
	key := os.Getenv("TVLIVE_SUBDL_LIVE_KEY")
	if key == "" {
		t.Skip("set TVLIVE_SUBDL_LIVE_KEY to ask the real SubDL")
	}
	c := &Client{HTTP: &http.Client{Timeout: 30 * time.Second}, Key: key}
	ctx := context.Background()
	got, err := c.Search(ctx, Query{Title: "Dune", Year: 2021})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 || got[0].Lang != "pt" {
		t.Fatalf("Dune (2021): %d options, first %+v; want Portuguese first", len(got), got)
	}
	text, err := c.Download(ctx, got[0].URL)
	if err != nil {
		t.Fatal(err)
	}
	cues := ParseCues(text)
	t.Logf("Dune (2021): %d options; %q: %d cues, e.g. %q", len(got), got[0].Release, len(cues), cues[len(cues)/2].Text)
	if len(cues) < 300 {
		t.Errorf("%d cues: a film has many hundreds", len(cues))
	}
	wrong, err := c.Search(ctx, Query{Title: "Duna", Year: 2021})
	if err != nil || len(wrong) != 0 {
		t.Errorf("Duna (2021) matches Dune (1984) on SubDL: %d options, %v; want none", len(wrong), err)
	}
}
