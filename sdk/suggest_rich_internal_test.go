package sdk

import (
	"testing"
	"time"

	"github.com/beilunyang/openhongguo/sdk/model"
)

func TestMergeSuggestionSeriesKeepsCoverExpiryWithMergedCover(t *testing.T) {
	expires := time.Unix(1800003600, 0)
	const id = "7100000000000999"
	const cover = "https://img.example/cover.jpg?x-expires=1800003600"

	t.Run("fill missing cover", func(t *testing.T) {
		got := mergeSuggestionSeries(
			[]model.SeriesSummary{{ID: id, Title: "Merged Drama", EpisodeCount: 12}},
			[]model.SeriesSummary{{ID: id, Title: "Merged Drama", CoverURL: cover, CoverExpiresAt: expires}},
		)
		if len(got) != 1 || got[0].CoverURL != cover || !got[0].CoverExpiresAt.Equal(expires) {
			t.Fatalf("merged series did not keep cover expiry: %+v", got)
		}
	})

	t.Run("fill missing expiry for same cover", func(t *testing.T) {
		got := mergeSuggestionSeries(
			[]model.SeriesSummary{{ID: id, Title: "Merged Drama", CoverURL: cover, EpisodeCount: 12}},
			[]model.SeriesSummary{{ID: id, Title: "Merged Drama", CoverURL: cover, CoverExpiresAt: expires}},
		)
		if len(got) != 1 || !got[0].CoverExpiresAt.Equal(expires) {
			t.Fatalf("merged series did not fill cover expiry: %+v", got)
		}
	})
}
