package protocol

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/beilunyang/openhongguo/sdk/model"
)

func TestVideoTabPairsUseIdentityDevice(t *testing.T) {
	device := model.DefaultDevice
	id := SearchIdentity{
		DeviceID:  "device-id",
		InstallID: "install-id",
		CDID:      "cdid",
		Device:    device,
		KlinkEGDI: "server-egdi-value",
	}
	got := make(map[string]string)
	for _, pair := range VideoTabPairs("episode-id", id) {
		got[pair[0]] = pair[1]
	}
	for key, want := range map[string]string{
		"channel":               device.Channel,
		"device_type":           device.Model,
		"os_version":            device.OSVersion,
		"version_code":          "74332",
		"version_name":          "7.4.3.32",
		"manifest_version_code": "74332",
		"device_brand":          device.Brand,
		"rom_version":           device.PlaybackROMVersion(),
		"pv_player":             "74332",
		"klink_egdi":            "server-egdi-value",
	} {
		if got[key] != want {
			t.Errorf("VideoTabPairs[%q] = %q, want %q", key, got[key], want)
		}
	}
	if device.Brand != "Xiaomi" || device.Model != "24129PN74C" || device.OSVersion != "15" || device.OSAPI != 35 {
		t.Fatalf("SDK default device is not the configured Xiaomi 15: %+v", device)
	}
	if got["iid"] != id.InstallID || got["cdid"] != id.CDID || got["device_id"] != id.DeviceID {
		t.Fatalf("VideoTabPairs lost persisted anonymous identity: %#v", got)
	}
	for key, want := range map[string]string{
		"need_all_video_definition": "true",
		"need_mp4_align":            "false",
		"use_os_player":             "false",
	} {
		if got[key] != want {
			t.Errorf("VideoTabPairs[%q] = %q, want %q", key, got[key], want)
		}
	}
}

func TestPlaybackV5PairsCarryKlinkEGDIOnlyWhenPresent(t *testing.T) {
	id := SearchIdentity{
		DeviceID: "device-id", InstallID: "install-id", CDID: "cdid",
		KlinkEGDI: "server-egdi-value", Device: model.DefaultDevice,
	}
	got := make(map[string]string)
	for _, pair := range PlaybackV5Pairs(id) {
		got[pair[0]] = pair[1]
	}
	if got["klink_egdi"] != id.KlinkEGDI {
		t.Fatalf("playback V5 KlinkEGDI = %q", got["klink_egdi"])
	}
	id.KlinkEGDI = ""
	for _, pair := range PlaybackV5Pairs(id) {
		if pair[0] == "klink_egdi" {
			t.Fatal("empty KlinkEGDI was added to the signed query")
		}
	}
}

func TestPlaybackSingleBodyUsesSingleEpisodeRequestShape(t *testing.T) {
	const episodeID = "7100000000000301"
	body, err := PlaybackSingleBodyFor(episodeID, model.ContentMotionComic, 3)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(decoded, &payload); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if len(payload["video_id"]) == 0 || string(payload["video_id"]) != `"`+episodeID+`"` {
		t.Fatalf("video_id = %s", payload["video_id"])
	}
	if _, ok := payload["mixed_video_id_map"]; ok {
		t.Fatal("single route unexpectedly carried mixed_video_id_map")
	}
	if _, ok := payload["dr_scene"]; ok {
		t.Fatal("single route unexpectedly carried dr_scene")
	}
	var biz map[string]any
	if err := json.Unmarshal(payload["biz_param"], &biz); err != nil {
		t.Fatal(err)
	}
	if biz["device_level"] != float64(3) || biz["video_platform"] != float64(3) || biz["need_all_video_definition"] != true {
		t.Fatalf("single route biz_param = %#v", biz)
	}
	for key, want := range map[string]any{
		"disable_digg_stat":         false,
		"disable_video_relate_book": false,
		"from_video_id":             "",
		"source":                    float64(4),
	} {
		if biz[key] != want {
			t.Errorf("biz_param[%q] = %#v, want %#v", key, biz[key], want)
		}
	}
	var contentType int
	if err := json.Unmarshal(payload["content_type"], &contentType); err != nil || contentType != int(model.ContentMotionComic) {
		t.Fatalf("content_type = %s, err=%v", payload["content_type"], err)
	}
}

func TestPlaybackV5BodyIncludesDynamicPlayerScene(t *testing.T) {
	const episodeID = "7100000000000301"
	body, err := PlaybackV5BodyFor(episodeID, model.ContentShortSeries)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}

	var payload map[string]json.RawMessage
	if err := json.Unmarshal(decoded, &payload); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if string(payload["dr_scene"]) != `"player"` {
		t.Errorf("dr_scene = %s, want %q", payload["dr_scene"], "player")
	}
	var mixed map[string][]string
	if err := json.Unmarshal(payload["mixed_video_id_map"], &mixed); err != nil {
		t.Fatalf("mixed_video_id_map is invalid: %v", err)
	}
	if len(mixed["1"]) != 1 || mixed["1"][0] != episodeID {
		t.Errorf("mixed_video_id_map = %#v, want short-series episode %q", mixed, episodeID)
	}
	var biz map[string]any
	if err := json.Unmarshal(payload["biz_param"], &biz); err != nil {
		t.Fatal(err)
	}
	if biz["caller_scene"] != "player" {
		t.Errorf("biz_param caller_scene = %#v, want %q", biz["caller_scene"], "player")
	}
	if biz["device_level"] != float64(1) || biz["video_platform"] != float64(1024) {
		t.Errorf("dynamic V5 profile = %#v, want device_level=1 and video_platform=1024", biz)
	}
}

func TestPlaybackV5PairsUseROMVersionAndNativeUserAgent(t *testing.T) {
	device := model.DefaultDevice
	id := SearchIdentity{Device: device}
	pairs := make(map[string]string)
	for _, pair := range PlaybackV5Pairs(id) {
		pairs[pair[0]] = pair[1]
	}
	if got, want := pairs["rom_version"], device.PlaybackROMVersion(); got != want {
		t.Fatalf("rom_version = %q, want %q", got, want)
	}
	ua := PlaybackUserAgent(device)
	if !strings.Contains(ua, "tt-ok/3.12.13.20") || strings.Contains(ua, "Cronet/") {
		t.Fatalf("playback User-Agent does not match native app: %q", ua)
	}
}

func TestPlaybackShortRankPairsUseV5ProfileAndKeepCursor(t *testing.T) {
	device := model.DefaultDevice
	id := SearchIdentity{
		DeviceID: "device-id", InstallID: "install-id", CDID: "cdid",
		Device: device, KlinkEGDI: "server-egdi",
	}
	cursor := ShortCursor{
		Offset: 20, Session: "rank-session",
		Seen: []string{"7100000000000101", "7100000000000102"},
	}
	pairs := PlaybackShortRankPairs(id, "human", "human_hot_play", cursor)
	values := make(map[string][]string)
	for _, pair := range pairs {
		values[pair[0]] = append(values[pair[0]], pair[1])
	}
	for key, want := range map[string]string{
		"version_code":                   "74332",
		"version_name":                   "7.4.3.32",
		"device_id":                      "device-id",
		"iid":                            "install-id",
		"cdid":                           "cdid",
		"rom_version":                    device.PlaybackROMVersion(),
		"klink_egdi":                     "server-egdi",
		"cell_id":                        ShortRankCell,
		"tab_type":                       "26",
		"selected_items":                 "human",
		"sub_selected_items":             "human_hot_play",
		"offset":                         "20",
		"limit":                          "0",
		"client_req_type":                "2",
		"client_template":                "2",
		"unlimited_selector_change_type": "2",
		"filter_ids":                     "7100000000000101,7100000000000102",
		"session_id":                     "rank-session",
		"user_is_login":                  "0",
	} {
		if got := values[key]; len(got) != 1 || got[0] != want {
			t.Errorf("%s = %v, want %q", key, got, want)
		}
	}
	if len(values["_rticket"]) != 1 || values["_rticket"][0] != "" {
		t.Fatalf("_rticket placeholder = %v", values["_rticket"])
	}
	if len(values["device_id"]) != 1 || len(values["iid"]) != 1 {
		t.Fatalf("duplicate device identity fields: %#v", values)
	}
}

func TestPlaybackDynamicBodyUsesDedicatedMGetVideoModelV2Shape(t *testing.T) {
	const episodeID = "7100000000000317"
	if PathPlaybackDynamic != "/novel/player/multi_video_model/player/v1/" {
		t.Fatalf("dynamic path = %q", PathPlaybackDynamic)
	}
	body, err := PlaybackDynamicBodyFor(episodeID)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}

	var payload map[string]json.RawMessage
	if err := json.Unmarshal(decoded, &payload); err != nil {
		t.Fatalf("dynamic body is not JSON: %v", err)
	}
	if string(payload["dr_scene"]) != `"player"` {
		t.Fatalf("dr_scene = %s", payload["dr_scene"])
	}
	if len(payload["video_id"]) != 0 || len(payload["content_type"]) != 0 {
		t.Fatalf("Dynamic must not carry top-level video_id/content_type: %s", decoded)
	}
	var mixed map[string][]string
	if err := json.Unmarshal(payload["mixed_video_id_map"], &mixed); err != nil {
		t.Fatal(err)
	}
	if len(mixed) != 1 || len(mixed["1"]) != 1 || mixed["1"][0] != episodeID {
		t.Fatalf("mixed_video_id_map = %#v", mixed)
	}
	var biz map[string]any
	if err := json.Unmarshal(payload["biz_param"], &biz); err != nil {
		t.Fatal(err)
	}
	if biz["caller_scene"] != "player" || biz["device_level"] != float64(1) || biz["video_platform"] != float64(1024) || biz["need_all_video_definition"] != true {
		t.Fatalf("Dynamic biz_param = %#v", biz)
	}
}
