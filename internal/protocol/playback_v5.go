package protocol

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"strconv"
	"strings"

	"github.com/beilunyang/openhongguo/sdk/model"
)

const (
	// PathPlaybackSingle is the preferred single-episode route introduced in
	// the current mobile playback flow.
	PathPlaybackSingle = "/novel/player/video_model/v1/"
	// PathPlaybackDynamic is the dedicated Dynamic player endpoint.
	PathPlaybackDynamic = "/novel/player/multi_video_model/player/v1/"
	// PathPlaybackV5 is the older multi-model compatibility route.
	PathPlaybackV5      = "/novel/player/multi_video_model/v1/"
	PathVideoTab        = "/reading/bookapi/video_tab/video_model/v1/"
	PlaybackVersionCode = 74332
	PlaybackVersionName = "7.4.3.32"
	VideoTabVersionCode = PlaybackVersionCode
	VideoTabVersionName = PlaybackVersionName
)

// PlaybackUserAgent matches the native Android player's tt-ok User-Agent.
func PlaybackUserAgent(d model.Device) string {
	d = d.OrDefault()
	return fmt.Sprintf("%s/%d (Linux; U; Android %s; zh_CN; %s; Build/%s;tt-ok/3.12.13.20)",
		Package, PlaybackVersionCode, d.OSVersion, d.Model, d.Build)
}

// PlaybackV5Pairs is the V5 playback query in the order the 7.4.3.32 client
// sends it (captured 2026-11-18), with the profile's device and anonymous
// install. The empty _rticket marks where the signer puts the ticket; order
// is part of the signature.
func PlaybackV5Pairs(id SearchIdentity) [][2]string {
	d := id.Device.OrDefault()
	kind, pad := "phone", "0"
	if d.Pad {
		kind, pad = "pad", "1"
	}
	version := strconv.Itoa(PlaybackVersionCode)
	pairs := [][2]string{
		{"device_platform", DevicePlatform},
		{"os", "android"},
		{"ssmix", "a"},
		{"_rticket", ""},
		{"cdid", id.CDID},
		{"channel", d.Channel},
		{"aid", AID},
		{"app_name", AppName},
		{"version_code", version},
		{"version_name", PlaybackVersionName},
		{"manifest_version_code", version},
		{"update_version_code", version},
		{"resolution", d.Resolution},
		{"dpi", strconv.Itoa(d.DPI)},
		{"device_type", d.Model},
		{"device_brand", d.Brand},
		{"language", "zh"},
		{"os_api", strconv.Itoa(d.OSAPI)},
		{"os_version", d.OSVersion},
		{"ac", "wifi"},
		{"host_abi", "arm64-v8a"},
		{"dragon_device_type", kind},
		{"pv_player", version},
		{"compliance_status", "0"},
		{"need_personal_recommend", "1"},
		{"player_so_load", "1"},
		{"is_android_pad_screen", pad},
		{"rom_version", d.PlaybackROMVersion()},
		{"iid", id.InstallID},
		{"device_id", id.DeviceID},
	}
	if id.KlinkEGDI != "" {
		pairs = append(pairs, [2]string{"klink_egdi", id.KlinkEGDI})
	}
	return pairs
}

// VideoTabPairs is the ordered, bodyless video_tab query used when the V5
// player endpoint answers with an empty model. Device fields come from the
// same persisted anonymous profile as the primary playback request.
func VideoTabPairs(episodeID string, id SearchIdentity) [][2]string {
	// Use the same persisted device profile as the POST playback routes. Reusing
	// registered IDs with a hard-coded second handset profile can desynchronize
	// the signature, User-Agent and query metadata.
	d := id.Device.OrDefault()
	kind, pad := "phone", "0"
	if d.Pad {
		kind, pad = "pad", "1"
	}
	version := strconv.Itoa(PlaybackVersionCode)
	pairs := [][2]string{
		{"device_platform", DevicePlatform},
		{"os", "android"},
		{"ssmix", "a"},
		{"_rticket", ""},
		{"cdid", id.CDID},
		{"channel", d.Channel},
		{"aid", AID},
		{"app_name", AppName},
		{"version_code", version},
		{"version_name", PlaybackVersionName},
		{"manifest_version_code", version},
		{"update_version_code", version},
		{"resolution", d.Resolution},
		{"dpi", strconv.Itoa(d.DPI)},
		{"device_type", d.Model},
		{"device_brand", d.Brand},
		{"language", "zh"},
		{"os_api", strconv.Itoa(d.OSAPI)},
		{"os_version", d.OSVersion},
		{"ac", "wifi"},
		{"host_abi", "arm64-v8a"},
		{"dragon_device_type", kind},
		{"pv_player", version},
		{"compliance_status", "0"},
		{"need_personal_recommend", "1"},
		{"player_so_load", "1"},
		{"is_android_pad_screen", pad},
		{"rom_version", d.PlaybackROMVersion()},
		{"iid", id.InstallID},
		{"device_id", id.DeviceID},
	}
	if id.KlinkEGDI != "" {
		pairs = append(pairs, [2]string{"klink_egdi", id.KlinkEGDI})
	}
	return append(pairs,
		[2]string{"video_id", episodeID},
		[2]string{"video_id_type", "0"},
		[2]string{"device_level", "1"},
		[2]string{"need_all_video_definition", "true"},
		[2]string{"need_mp4_align", "false"},
		[2]string{"use_os_player", "false"},
		[2]string{"video_platform", "1024"},
		[2]string{"source", "0"},
		[2]string{"from_video_id", ""},
	)
}

// PlaybackV5Body builds the compatibility multi-model request. It keeps the
// conservative ByteVC1 profile for clients whose decoders cannot handle ByteVC2.
func PlaybackV5Body(episodeID string) ([]byte, error) {
	return PlaybackV5BodyFor(episodeID, model.ContentMotionComic)
}

// PlaybackV5BodyFor selects the mixed-video map using the episode's real
// content type, rather than assuming every episode is a motion comic.
func PlaybackV5BodyFor(episodeID string, contentType model.ContentType) ([]byte, error) {
	if contentType == model.ContentUnknown {
		contentType = model.ContentShortSeries
	}
	body, err := jsonMarshal(map[string]any{
		"biz_param": map[string]any{
			"detail_page_version": 0, "device_level": 1, "disable_digg_stat": false,
			"disable_video_relate_book": false, "need_all_video_definition": true,
			"need_mp4_align": false, "use_os_player": false, "use_server_dns": false, "video_platform": 1024,
			"caller_scene": "player",
		},
		"mixed_video_id_map": map[string][]string{strconv.Itoa(int(contentType)): {episodeID}},
		"dr_scene":           "player",
	})
	if err != nil {
		return nil, err
	}
	return gzipPlaybackBody(body)
}

// PlaybackDynamicBodyFor builds the dedicated Dynamic request (MGetVideoModelV2Request).
// It is distinct from the compatibility multi-model request: the scene is in
// the URL, the mixed map is keyed by "1", and video_id/content_type are omitted.
func PlaybackDynamicBodyFor(episodeID string) ([]byte, error) {
	body, err := jsonMarshal(map[string]any{
		"biz_param": map[string]any{
			"detail_page_version":       0,
			"device_level":              1,
			"disable_digg_stat":         false,
			"disable_video_relate_book": false,
			"need_all_video_definition": true,
			"need_mp4_align":            false,
			"use_os_player":             false,
			"use_server_dns":            false,
			"video_platform":            1024,
			"caller_scene":              "player",
		},
		"dr_scene":           "player",
		"mixed_video_id_map": map[string][]string{"1": {episodeID}},
	})
	if err != nil {
		return nil, err
	}
	return gzipPlaybackBody(body)
}

// PlaybackSingleBody mirrors the native single-episode request for a regular
// short-series episode. ResolvePlayback uses PlaybackSingleBodyFor with the
// content type learned from the episode catalogue.
func PlaybackSingleBody(episodeID string) ([]byte, error) {
	return PlaybackSingleBodyFor(episodeID, model.ContentShortSeries, 3)
}

// PlaybackSingleBodyFor builds the captured /novel/player/video_model/v1/
// body, including content_type and the full biz_param set used by the app.
func PlaybackSingleBodyFor(episodeID string, contentType model.ContentType, deviceLevel int) ([]byte, error) {
	if contentType == model.ContentUnknown {
		contentType = model.ContentShortSeries
	}
	if deviceLevel <= 0 {
		deviceLevel = 3
	}
	body, err := jsonMarshal(map[string]any{
		"biz_param": map[string]any{
			"detail_page_version":       0,
			"device_level":              deviceLevel,
			"disable_digg_stat":         false,
			"disable_video_relate_book": false,
			"from_video_id":             "",
			"need_all_video_definition": true,
			"need_mp4_align":            false,
			"source":                    4,
			"use_os_player":             false,
			"use_server_dns":            false,
			"video_platform":            3,
		},
		"content_type": int(contentType),
		"video_id":     episodeID,
	})
	if err != nil {
		return nil, err
	}
	return gzipPlaybackBody(body)
}

func gzipPlaybackBody(body []byte) ([]byte, error) {
	var output bytes.Buffer
	writer := gzip.NewWriter(&output)
	if _, err := writer.Write(body); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

// PlaybackShortRankPairs builds a short-drama ranking query on the mobile V5
// device profile. The short-rank cell/change endpoint is configured as V5 by
// the current upstream implementation; keep its business query fields while
// replacing the legacy catalogue identity with the playback profile.
func PlaybackShortRankPairs(id SearchIdentity, content, list string, cur ShortCursor) [][2]string {
	change := "1"
	if cur.Offset > 0 {
		change = "2"
	}
	pairs := append(PlaybackV5Pairs(id),
		[2]string{"cell_id", ShortRankCell},
		[2]string{"tab_type", "26"},
		[2]string{"selected_items", content},
	)
	if list != "" {
		pairs = append(pairs, [2]string{"sub_selected_items", list})
	}
	pairs = append(pairs,
		[2]string{"offset", strconv.Itoa(cur.Offset)},
		[2]string{"limit", "0"},
		[2]string{"client_req_type", "2"},
		[2]string{"client_template", "2"},
		[2]string{"unlimited_selector_change_type", change},
	)
	if len(cur.Seen) > 0 && content != ShortRankActors {
		pairs = append(pairs, [2]string{"filter_ids", strings.Join(cur.Seen, ",")})
	}
	if cur.Session != "" {
		pairs = append(pairs, [2]string{"session_id", cur.Session})
	}
	return append(pairs, [2]string{"user_is_login", "0"})
}
