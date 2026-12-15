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

func TestParsePlaybackAcceptsWrappedModelsAndURLCandidates(t *testing.T) {
	metaBytes, err := json.Marshal(map[string]any{
		"definition": "720p", "codec_type": "h264", "vwidth": "1280", "vheight": "720", "bitrate": "2400000",
	})
	if err != nil {
		t.Fatal(err)
	}
	rowsBytes, err := json.Marshal([]any{map[string]any{
		"main_url":        []string{"https://media.invalid/main.mp4", "https://media.invalid/main-cdn.mp4"},
		"backup_url_list": []string{"https://media.invalid/backup-a.mp4", "https://media.invalid/backup-b.mp4"},
		"video_meta":      string(metaBytes),
	}})
	if err != nil {
		t.Fatal(err)
	}
	modelBytes, err := json.Marshal(map[string]any{"video_id": "video", "video_list": string(rowsBytes)})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{
		"code": 0, "data": map[string]any{"video_model": string(modelBytes)},
	})
	if err != nil {
		t.Fatal(err)
	}

	got, err := ParsePlayback(raw, "episode")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Streams) != 1 {
		t.Fatalf("streams = %+v", got.Streams)
	}
	stream := got.Streams[0]
	if stream.URL != "https://media.invalid/main.mp4" {
		t.Fatalf("primary URL = %q", stream.URL)
	}
	if stream.Definition != "720p" || stream.Codec != "h264" || stream.Width != 1280 || stream.Height != 720 || stream.Bitrate != 2400000 {
		t.Fatalf("metadata = %+v", stream)
	}
	if stream.BackupURL != "https://media.invalid/main-cdn.mp4" {
		t.Fatalf("backup URL = %q", stream.BackupURL)
	}
}

func TestParsePlaybackAcceptsJSONEncodedGroupedEpisode(t *testing.T) {
	modelBytes, err := json.Marshal(map[string]any{
		"video_id": "video",
		"video_list": []any{map[string]any{
			"main_url":   "https://media.invalid/episode.mp4",
			"video_meta": map[string]any{"definition": "540p", "codec_type": "h264"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	rowBytes, err := json.Marshal(map[string]any{"video_model": string(modelBytes)})
	if err != nil {
		t.Fatal(err)
	}
	groupBytes, err := json.Marshal(map[string]any{"episode-42": string(rowBytes)})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"code": 0, "data": map[string]any{"video_model_data": string(groupBytes)}})
	if err != nil {
		t.Fatal(err)
	}

	got, err := ParsePlayback(raw, "episode-42")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Streams) != 1 || got.Streams[0].URL != "https://media.invalid/episode.mp4" {
		t.Fatalf("playback = %+v", got)
	}
}

func TestParsePlaybackUsesBackupURLListWhenMainURLIsSingle(t *testing.T) {
	modelBytes, err := json.Marshal(map[string]any{
		"video_list": []any{map[string]any{
			"main_url":        "https://media.invalid/primary.mp4",
			"backup_url_list": []string{"https://media.invalid/backup-a.mp4", "https://media.invalid/backup-b.mp4"},
			"video_meta":      map[string]any{"definition": "720p", "codec_type": "h264"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"code": 0, "data": map[string]any{"video_model": string(modelBytes)}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParsePlayback(raw, "episode")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Streams) != 1 {
		t.Fatalf("streams = %+v", got.Streams)
	}
	if got.Streams[0].BackupURL != "https://media.invalid/backup-a.mp4" {
		t.Fatalf("backup URL = %q", got.Streams[0].BackupURL)
	}
}

func TestParsePlaybackAcceptsDirectVideoListAndEncodedRows(t *testing.T) {
	metaBytes, err := json.Marshal(map[string]any{
		"definition": "540p", "codec_type": "h264", "vwidth": "960", "vheight": "540",
	})
	if err != nil {
		t.Fatal(err)
	}
	rowBytes, err := json.Marshal(map[string]any{
		"main_url":   "https://media.invalid/direct-node.mp4",
		"video_meta": string(metaBytes),
	})
	if err != nil {
		t.Fatal(err)
	}
	// Here data itself is the video model: there is no video_model wrapper, and
	// the only rendition is a JSON-encoded string rather than an object.
	raw, err := json.Marshal(map[string]any{
		"code": 0,
		"data": map[string]any{
			"video_id":   "video",
			"video_list": []string{string(rowBytes)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	got, err := ParsePlayback(raw, "episode")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Streams) != 1 {
		t.Fatalf("streams = %+v", got.Streams)
	}
	stream := got.Streams[0]
	if stream.URL != "https://media.invalid/direct-node.mp4" {
		t.Fatalf("URL = %q", stream.URL)
	}
	if stream.Definition != "540p" || stream.Codec != "h264" || stream.Width != 960 || stream.Height != 540 {
		t.Fatalf("metadata = %+v", stream)
	}
}

func TestParsePlaybackUsesDynamicModelWhenVideoListEncodedEmpty(t *testing.T) {
	videoRow, err := json.Marshal(map[string]any{
		"main_url": "https://media.invalid/dynamic-video.mp4",
		"video_meta": map[string]any{
			"definition": "720p", "codec_type": "h264", "width": "1280", "height": "720",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	audioRow, err := json.Marshal(map[string]any{
		"main_url": []string{"https://media.invalid/dynamic-audio.m4a"},
	})
	if err != nil {
		t.Fatal(err)
	}
	dynamicBytes, err := json.Marshal(map[string]any{
		"dynamic_video_list": []string{string(videoRow)},
		"dynamic_audio_list": []string{string(audioRow)},
	})
	if err != nil {
		t.Fatal(err)
	}
	modelBytes, err := json.Marshal(map[string]any{
		"video_id": "video", "video_list": "[]", "dynamic_video": string(dynamicBytes),
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{
		"code": 0, "data": map[string]any{"video_model": string(modelBytes)},
	})
	if err != nil {
		t.Fatal(err)
	}

	got, err := ParsePlayback(raw, "episode")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Streams) != 1 || got.Streams[0].URL != "https://media.invalid/dynamic-video.mp4" {
		t.Fatalf("streams = %+v", got.Streams)
	}
	if got.Streams[0].Width != 1280 || got.Streams[0].Height != 720 {
		t.Fatalf("metadata = %+v", got.Streams[0])
	}
	if got.AudioURL != "https://media.invalid/dynamic-audio.m4a" {
		t.Fatalf("audio URL = %q", got.AudioURL)
	}
}

// TestParsePlaybackDoesNotInferDRMFromLegacyMetadata verifies that legacy
// gear_des_key/check_info fields alone do not turn a clear MP4 into protected
// media. Such rows are present in some clear video_tab playback models.
func TestParsePlaybackDoesNotInferDRMFromLegacyMetadata(t *testing.T) {
	model, err := json.Marshal(map[string]any{
		"status":         10,
		"video_id":       "clear-video-tab-episode",
		"media_type":     "video",
		"video_duration": 64.12,
		"video_list": []any{map[string]any{
			"main_url":     "https://media.invalid/clear-episode31.mp4",
			"gear_des_key": "legacy-metadata-not-a-content-key",
			"check_info":   map[string]any{"check_info": "segment metadata"},
			"video_meta": map[string]any{
				"definition": "720p",
				"codec_type": "bytevc1",
				"vwidth":     1280,
				"vheight":    720,
				"bitrate":    1800000,
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{
		"code": 0,
		"data": map[string]any{"video_model": string(model)},
	})
	if err != nil {
		t.Fatal(err)
	}

	got, err := ParsePlayback(raw, "episode31")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Streams) != 1 {
		t.Fatalf("streams = %+v", got.Streams)
	}
	if got.Protected || got.Streams[0].Protected || got.KeyMaterial != "" {
		t.Fatalf("clear stream was incorrectly marked protected: playback=%+v stream=%+v", got, got.Streams[0])
	}
	if got.Streams[0].URL != "https://media.invalid/clear-episode31.mp4" || got.Streams[0].Codec != "bytevc1" {
		t.Fatalf("stream was not preserved: %+v", got.Streams[0])
	}
}
