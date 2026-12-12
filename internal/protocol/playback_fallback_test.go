package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPlaybackFallbackAPIExtractsStringEncodedV5Model(t *testing.T) {
	const episodeID = "7100000000000201"
	modelBody := map[string]any{
		"video_id":     "video",
		"video_list":   []any{},
		"fallback_api": "https://play-test.fqnovel.com/fallback?token=signed",
	}
	encoded, err := json.Marshal(modelBody)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{
		"code": 0,
		"data": map[string]any{
			"1004": map[string]any{
				episodeID: map[string]any{"video_model": string(encoded)},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := PlaybackFallbackAPI(raw, episodeID), "https://play-test.fqnovel.com/fallback?token=signed"; got != want {
		t.Fatalf("fallback API = %q, want %q", got, want)
	}
}

func TestPlaybackFallbackAPIReadsDynamicGroup(t *testing.T) {
	const episodeID = "7100000000000201"
	modelBody, err := json.Marshal(map[string]any{
		"video_id":     "dynamic-video",
		"fallback_api": "https://play-test.fqnovel.com/dynamic-fallback?token=dynamic",
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{
		"code": 0,
		"data": map[string]any{"1": map[string]any{
			episodeID: map[string]any{"video_model": string(modelBody)},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := PlaybackFallbackAPI(raw, episodeID), "https://play-test.fqnovel.com/dynamic-fallback?token=dynamic"; got != want {
		t.Fatalf("dynamic fallback API = %q, want %q", got, want)
	}
}

func TestPlaybackFallbackAPISearchesLaterGroupsForEpisode(t *testing.T) {
	const episodeID = "7100000000000201"
	const wantedURL = "https://play-test.fqnovel.com/later-group?token=target"
	makeRow := func(fallback string) map[string]any {
		return map[string]any{"video_model": map[string]any{"fallback_api": fallback}}
	}
	raw, err := json.Marshal(map[string]any{
		"code": 0,
		"data": map[string]any{
			"1004":             map[string]any{"some-other-episode": makeRow("https://play-test.fqnovel.com/other-1004")},
			"1":                map[string]any{"some-other-episode": makeRow("https://play-test.fqnovel.com/other-1")},
			"video_model_data": map[string]any{episodeID: makeRow(wantedURL)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := PlaybackFallbackAPI(raw, episodeID); got != wantedURL {
		t.Fatalf("fallback API = %q, want %q", got, wantedURL)
	}
}

func TestPlaybackFallbackURLPreservesSignedQueryAndReplacesCodec(t *testing.T) {
	const raw = "https://play-test.fqnovel.com/fallback?token=signed%2Fvalue&codec_type=3&keep=a%2Bb&force_codec=old"
	got, err := PlaybackFallbackURL(raw, "codec_type=1&force_codec=h264")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"token=signed%2Fvalue",
		"keep=a%2Bb",
		"codec_type=1",
		"force_codec=h264",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("URL %q does not contain %q", got, want)
		}
	}
	if strings.Contains(got, "codec_type=3") || strings.Contains(got, "force_codec=old") {
		t.Fatalf("old codec filters were retained: %q", got)
	}
}

func TestPlaybackFallbackURLRejectsNonOfficialHostsAndInvalidQueries(t *testing.T) {
	for _, tc := range []struct{ raw, query string }{
		{"http://play-test.fqnovel.com/fallback", "codec_type=1"},
		{"https://fqnovel.com.evil.invalid/fallback", "codec_type=1"},
		{"https://user@play-test.fqnovel.com/fallback", "codec_type=1"},
		{"https://play-test.fqnovel.com/fallback", "host=evil"},
	} {
		if _, err := PlaybackFallbackURL(tc.raw, tc.query); err == nil {
			t.Errorf("PlaybackFallbackURL(%q, %q) unexpectedly succeeded", tc.raw, tc.query)
		}
	}
}

func TestPlaybackFallbackURLWithEmptyVariantPreservesOriginalQuery(t *testing.T) {
	const raw = "https://play-test.fqnovel.com/fallback?token=signed&codec_type=3"
	got, err := PlaybackFallbackURL(raw, "")
	if err != nil {
		t.Fatal(err)
	}
	if got != raw {
		t.Fatalf("raw fallback URL changed: got %q want %q", got, raw)
	}
}

func TestParsePlaybackFallbackReadsVideoInfoData(t *testing.T) {
	const episodeID = "episode"
	raw, err := json.Marshal(map[string]any{
		"code": 0,
		"video_info": map[string]any{
			"data": map[string]any{
				"video_id":       "fallback-video",
				"media_type":     "video",
				"video_duration": 42,
				"video_list": []any{
					map[string]any{
						"main_url": "https://media.invalid/h264.mp4",
						"video_meta": map[string]any{
							"definition": "720p",
							"codec_type": "h264",
							"vwidth":     1280,
							"vheight":    720,
							"bitrate":    900000,
						},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParsePlaybackFallback(raw, episodeID)
	if err != nil {
		t.Fatal(err)
	}
	if got.VideoID != "fallback-video" || len(got.Streams) != 1 || got.Streams[0].Codec != "h264" {
		t.Fatalf("playback = %+v", got)
	}
}
