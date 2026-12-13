package details

import (
	"testing"

	"fernandoglatz/tvlive/internal/tmdb"
)

// TMDB's search for "Pesadelo na Cozinha" (pt-BR, 2026-12-10): Portugal's show first, its
// Brazilian name with "(Portugal)" and only its original name matching; Brazil's second.
func TestPickPrefersTheBrazilianNameAndProductionOverAnOriginalNameMatch(t *testing.T) {
	hits := []tmdb.Hit{
		{ID: 82099, Name: "Pesadelo na Cozinha (Portugal)", OriginalName: "Pesadelo na Cozinha", Year: 2017, Countries: []string{"PT"}},
		{ID: 69925, Name: "Pesadelo na Cozinha", OriginalName: "Pesadelo na Cozinha", Year: 2017, Countries: []string{"BR"}},
		{ID: 11294, Name: "Pesadelo na Cozinha com Gordon Ramsey", OriginalName: "Kitchen Nightmares", Year: 2007, Countries: []string{"US"}},
	}
	if got := pick(hits, "Pesadelo na Cozinha", 0); got != 69925 {
		t.Errorf("pick = %d, want Brazil's 69925", got)
	}
	// Same names: the Brazilian production.
	same := []tmdb.Hit{
		{ID: 1, Name: "Casamento às Cegas", OriginalName: "Love Is Blind", Year: 2020, Countries: []string{"US"}},
		{ID: 2, Name: "Casamento às Cegas", OriginalName: "Casamento às Cegas: Brasil", Year: 2021, Countries: []string{"BR"}},
	}
	if got := pick(same, "Casamento às Cegas", 0); got != 2 {
		t.Errorf("pick = %d, want the Brazilian 2", got)
	}
	// An original-name match still counts when it is the only one (Kitchen Nightmares).
	if got := pick(hits, "Kitchen Nightmares", 0); got != 11294 {
		t.Errorf("pick by original name = %d, want 11294", got)
	}
}
