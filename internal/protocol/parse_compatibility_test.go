package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func playbackEnvelopeForCodecs(t *testing.T, codecs ...string) []byte {
	t.Helper()
	rows := make([]map[string]any, 0, len(codecs))
	for i, codec := range codecs {
		rows = append(rows, map[string]any{
			"main_url": "https://media.invalid/" + codec + ".mp4",
			"video_meta": map[string]any{
				"definition": []string{"1080p", "720p", "540p"}[min(i, 2)],
				"codec_type": codec,
				"vwidth":     []int{1920, 1280, 960}[min(i, 2)],
				"vheight":    []int{1080, 720, 540}[min(i, 2)],
				"bitrate":    1000000 - int64(i)*100000,
			},
		})
	}
	model, err := json.Marshal(map[string]any{
		"status": 10, "video_id": "video", "media_type": "video", "video_list": rows,
	})
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{
		"code": 0, "data": map[string]any{"video_model": string(model)},
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestParsePlaybackFiltersByteVC2WhenCompatibleRenditionExists(t *testing.T) {
	raw := playbackEnvelopeForCodecs(t, "bytevc2", "hevc", "h264")
	got, err := ParsePlayback(raw, "episode")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Streams) != 2 {
		t.Fatalf("streams = %+v", got.Streams)
	}
	for _, stream := range got.Streams {
		if isByteVC2Codec(stream.Codec) {
			t.Fatalf("unsupported ByteVC2 rendition was retained: %+v", stream)
		}
	}
}

func TestParsePlaybackRejectsByteVC2OnlyModel(t *testing.T) {
	_, err := ParsePlayback(playbackEnvelopeForCodecs(t, "bytevc2", "bvc2"), "episode")
	if err == nil || !strings.Contains(err.Error(), "only ByteVC2/VVC") {
		t.Fatalf("err = %v", err)
	}
}

func TestParsePlaybackKeepsByteVC1AndHEVC(t *testing.T) {
	got, err := ParsePlayback(playbackEnvelopeForCodecs(t, "bytevc1", "hevc"), "episode")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Streams) != 2 {
		t.Fatalf("streams = %+v", got.Streams)
	}
}
