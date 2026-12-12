package protocol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/beilunyang/openhongguo/sdk/model"
)

// PlaybackFallbackAPI extracts the optional fallback_api URL from a playback
// model, including the string-encoded video_model envelope used by V5.
func PlaybackFallbackAPI(raw []byte, episodeID string) string {
	entry, err := playbackEntry(raw, episodeID)
	if err != nil {
		return ""
	}
	if body, err := playbackObject(entry["video_model"]); err == nil {
		var fields map[string]json.RawMessage
		if json.Unmarshal(body, &fields) == nil {
			if value := fallbackAPIValue(fields["fallback_api"]); value != "" {
				return value
			}
		}
	}
	return fallbackAPIValue(entry["fallback_api"])
}

func playbackEntry(raw []byte, episodeID string) (map[string]json.RawMessage, error) {
	var env struct {
		Code flexString                 `json:"code"`
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, err
	}
	if env.Code.String() != "" && env.Code.String() != "0" {
		return nil, fmt.Errorf("playback code %s", env.Code.String())
	}
	entry := env.Data
	if _, hasModel := entry["video_model"]; !hasModel {
		selected := false
		for _, groupName := range []string{"1", "1004", "video_model_data"} {
			groupRaw, ok := env.Data[groupName]
			if !ok {
				continue
			}
			var grouped map[string]json.RawMessage
			if err := json.Unmarshal(groupRaw, &grouped); err != nil {
				// An unrelated or malformed group must not hide a valid later group.
				continue
			}
			if row, ok := grouped[episodeID]; ok {
				var selectedEntry map[string]json.RawMessage
				if err := json.Unmarshal(row, &selectedEntry); err != nil {
					return nil, err
				}
				entry = selectedEntry
				selected = true
				break
			}
			if _, hasModel := grouped["video_model"]; hasModel {
				entry = grouped
				selected = true
				break
			}
		}
		if !selected {
			row, ok := env.Data[episodeID]
			if !ok {
				return nil, fmt.Errorf("playback model missing for requested episode")
			}
			var selectedEntry map[string]json.RawMessage
			if err := json.Unmarshal(row, &selectedEntry); err != nil {
				return nil, err
			}
			entry = selectedEntry
		}
	}
	return entry, nil
}

func fallbackAPIValue(raw json.RawMessage) string {
	b := bytes.TrimSpace(raw)
	if len(b) == 0 || string(b) == "null" {
		return ""
	}
	switch b[0] {
	case '"':
		var value string
		if json.Unmarshal(b, &value) != nil {
			return ""
		}
		value = strings.TrimSpace(value)
		if strings.HasPrefix(strings.ToLower(value), "https://") || strings.HasPrefix(strings.ToLower(value), "http://") {
			return value
		}
		nested := []byte(value)
		if len(nested) > 0 && (nested[0] == '{' || nested[0] == '[' || nested[0] == '"') {
			return fallbackAPIValue(nested)
		}
	case '{':
		var fields map[string]json.RawMessage
		if json.Unmarshal(b, &fields) != nil {
			return ""
		}
		return fallbackAPIValue(fields["fallback_api"])
	case '[':
		var items []json.RawMessage
		if json.Unmarshal(b, &items) != nil {
			return ""
		}
		for _, item := range items {
			if value := fallbackAPIValue(item); value != "" {
				return value
			}
		}
	}
	return ""
}

// PlaybackFallbackURL applies one of the upstream's compatible-codec query
// variants to a fallback_api URL. Only official playback hosts are allowed;
// unrelated signed query components remain byte-for-byte intact.
func PlaybackFallbackURL(rawURL, codecQuery string) (string, error) {
	switch codecQuery {
	case "", "codec_type=1&force_codec=h264", "codec_type=1", "codec_type=3", "codec_type=0&force_codec=h264":
	default:
		return "", fmt.Errorf("unsupported playback fallback codec query")
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Hostname() == "" || u.User != nil {
		return "", fmt.Errorf("playback fallback URL is invalid")
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return "", fmt.Errorf("playback fallback URL must use HTTPS")
	}
	host := strings.ToLower(u.Hostname())
	if !fallbackHostAllowed(host) {
		return "", fmt.Errorf("playback fallback host is not allowed")
	}
	if codecQuery != "" {
		parts := make([]string, 0, 8)
		for _, part := range strings.Split(u.RawQuery, "&") {
			if part == "" {
				continue
			}
			name := strings.SplitN(part, "=", 2)[0]
			if decoded, decodeErr := url.QueryUnescape(name); decodeErr == nil {
				name = decoded
			}
			if name == "codec_type" || name == "force_codec" {
				continue
			}
			parts = append(parts, part)
		}
		parts = append(parts, strings.Split(codecQuery, "&")...)
		u.RawQuery = strings.Join(parts, "&")
		u.ForceQuery = false
	}
	return u.String(), nil
}

func fallbackHostAllowed(host string) bool {
	for _, domain := range []string{"fqnovel.com", "snssdk.com"} {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

// ParsePlaybackFallback parses the outer response of fallback_api. Depending
// on the backend revision, the playable model is in video_info.data or data.
func ParsePlaybackFallback(raw []byte, episodeID string) (*model.Playback, error) {
	if playback, err := ParsePlayback(raw, episodeID); err == nil {
		return playback, nil
	}
	var outer map[string]json.RawMessage
	if err := json.Unmarshal(raw, &outer); err != nil {
		return nil, fmt.Errorf("playback fallback response is not JSON: %w", err)
	}
	var inner json.RawMessage
	if videoInfoRaw, ok := outer["video_info"]; ok {
		var videoInfo map[string]json.RawMessage
		if json.Unmarshal(videoInfoRaw, &videoInfo) == nil {
			inner = videoInfo["data"]
		}
	}
	if len(bytes.TrimSpace(inner)) == 0 || string(bytes.TrimSpace(inner)) == "null" {
		inner = outer["data"]
	}
	modelBytes, err := playbackObject(inner)
	if err != nil {
		return nil, fmt.Errorf("playback fallback has no video model: %w", err)
	}
	var modelFields map[string]json.RawMessage
	if json.Unmarshal(modelBytes, &modelFields) == nil {
		if nested, ok := modelFields["video_model"]; ok {
			if nestedBytes, nestedErr := playbackObject(nested); nestedErr == nil {
				modelBytes = nestedBytes
			}
		}
	}
	envelope, err := json.Marshal(map[string]any{
		"code": 0,
		"data": map[string]any{"video_model": string(modelBytes)},
	})
	if err != nil {
		return nil, err
	}
	return ParsePlayback(envelope, episodeID)
}
