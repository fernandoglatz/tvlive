package channels

import (
	"strconv"
	"testing"

	"fernandoglatz/tvlive/internal/store"
)

func BenchmarkQualitiesByChannel8000(b *testing.B) {
	var all []store.Channel
	for i := 0; i < 8000; i++ {
		all = append(all, linkRow(int64(i+1), 1, "k"+strconv.Itoa(i), "Canal "+strconv.Itoa(i%4000)+" [FHD]", "G"))
	}
	b.ResetTimer()
	for b.Loop() {
		QualitiesByChannel(all)
	}
}

func BenchmarkQualitiesOf8000(b *testing.B) {
	var all []store.Channel
	for i := 0; i < 8000; i++ {
		all = append(all, linkRow(int64(i+1), 1, "k"+strconv.Itoa(i), "Canal "+strconv.Itoa(i%4000)+" [FHD]", "G"))
	}
	b.ResetTimer()
	for b.Loop() {
		QualitiesOf(all, 17)
	}
}

// A playlist as it is: 8000 channels, 200 of them in two groups.
func BenchmarkQualitiesByChannelTypical(b *testing.B) {
	var all []store.Channel
	for i := 0; i < 8000; i++ {
		name := "Canal " + strconv.Itoa(i) + " [FHD]"
		if i >= 7800 {
			name = "Canal " + strconv.Itoa(i-200) + " [4K]"
		}
		all = append(all, linkRow(int64(i+1), 1, "k"+strconv.Itoa(i), name, "G"))
	}
	b.ResetTimer()
	for b.Loop() {
		QualitiesByChannel(all)
	}
}
