package model

import (
	"fmt"
	"sort"
	"strings"
)

// Playback 是一个已解析的匿名媒体模型。它描述服务端提供的内容，
// 从不携带解密密钥或许可证材料。
type Playback struct {
	EpisodeID string `json:"episode_id"`
	// VideoID 是分集背后的媒体 id。
	VideoID string `json:"video_id,omitempty"`
	// MediaType 是服务端的媒体类型，例如 "video"。
	MediaType       string `json:"media_type,omitempty"`
	DurationSeconds int    `json:"duration_seconds,omitempty"`
	// ExpiresAt 是流 URL 失效的时间，单位是 unix 秒。
	ExpiresAt int64 `json:"expires_at,omitempty"`
	// Protected 标记剧集中至少有一个受保护的清晰度；每条流另有自己的 Protected 标记。
	Protected bool     `json:"protected"`
	Streams   []Stream `json:"streams"`
	// AudioURL 是分段（DASH）作品（如长片电影）的独立音轨。
	// 单文件的表示形式留空。
	AudioURL string `json:"audio_url,omitempty"`
	// KeyMaterial 是旧 API 兼容字段：首个可用的服务端包装密钥。
	// 新代码应按选中的清晰度使用 StreamKeyMaterials / sdk.ContentKeyForStream。
	// 该字段只供本地解密路径使用，不会序列化。
	KeyMaterial string `json:"-"`
	// StreamKeyMaterials 与 Streams 按索引一一对应。每种清晰度的 spade_a
	// 可能不同，必须在选择清晰度后再解析；它们不进入 JSON 响应。
	StreamKeyMaterials []string `json:"-"`
}

// ContentKey 是受保护播放模型的 CENC（cenc-aes-ctr）内容密钥，
// 由 sdk.ContentKey 或 sdk.ContentKeyForStream 还原。
type ContentKey struct {
	// Hex 是 16 字节 AES 密钥的小写十六进制形式，
	// 即 ffmpeg 的 -decryption_key 和播放器的 ClearKey 配置接受的形式。
	Hex string `json:"key"`
	// Version 是播放器在密钥旁读取的方案标记。
	Version string `json:"version,omitempty"`
}

// Stream 是媒体模型中的一个表示形式。Protected 标记此清晰度是否需要本地解密。
// 密钥材料不复制进 Stream 或序列化输出；按 Streams 索引保存于 Playback。
type Stream struct {
	// Definition 是分辨率标签（"720p"）；Quality 是服务端的画质标签
	// （"normal"）。
	Definition string `json:"definition,omitempty"`
	Quality    string `json:"quality,omitempty"`
	Codec      string `json:"codec,omitempty"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	// Bitrate 的单位是 bit/s；Size 是文件大小，单位是字节。
	Bitrate int64 `json:"bitrate,omitempty"`
	Size    int64 `json:"size,omitempty"`
	// BackupURL 是同一文件的首个备用 CDN 地址。BackupURLs 按优先顺序保留全部备用地址。
	URL        string   `json:"url,omitempty"`
	BackupURL  string   `json:"backup_url,omitempty"`
	BackupURLs []string `json:"backup_urls,omitempty"`
	// HLS 标记 m3u8 播放列表；Dash 标记分段（DASH）的表示形式。
	HLS       bool `json:"hls,omitempty"`
	Dash      bool `json:"dash,omitempty"`
	Protected bool `json:"protected"`
	// Encryption 是受保护流的加密方案，例如 "cenc-aes-ctr"。
	Encryption string `json:"encryption,omitempty"`
}

// Select 选出一个可播放的表示形式。quality 为空时，先选最高分辨率，
// 再选最高码率。需要针对硬解兼容性优先 AVC 时使用 SelectCompatible。
// "worst" 选最低的。其他值匹配分辨率标签（"720p"）、
// 画质标签（"normal"）或编码。没有 URL 的流永远不会被选中。
func (p *Playback) Select(quality string) (Stream, error) {
	if p == nil {
		return Stream{}, fmt.Errorf("playback model is missing")
	}
	usable := make([]Stream, 0, len(p.Streams))
	for _, s := range p.Streams {
		if strings.TrimSpace(s.URL) != "" {
			usable = append(usable, s)
		}
	}
	if len(usable) == 0 {
		return Stream{}, fmt.Errorf("playback model has no stream URL")
	}
	sort.SliceStable(usable, func(i, j int) bool {
		hi, hj := heightRank(usable[i]), heightRank(usable[j])
		if hi != hj {
			return hi < hj
		}
		return usable[i].Bitrate < usable[j].Bitrate
	})
	want := strings.ToLower(strings.TrimSpace(quality))
	switch want {
	case "", "best":
		return usable[len(usable)-1], nil
	case "worst":
		return usable[0], nil
	}
	for _, s := range usable {
		if strings.EqualFold(s.Definition, quality) || strings.EqualFold(s.Quality, quality) || strings.EqualFold(s.Codec, quality) {
			return s, nil
		}
	}
	return Stream{}, fmt.Errorf("quality %q is not offered (available: %s)", quality, strings.Join(definitions(usable), " "))
}

// SelectCompatible prefers the best available H.264/AVC rendition for a default
// playback choice. This avoids audio-only playback on devices whose hardware
// decoder rejects some HEVC profile/level combinations. If no AVC stream exists,
// it falls back to Select. Explicit quality requests are never overridden.
func (p *Playback) SelectCompatible(quality string) (Stream, error) {
	want := strings.ToLower(strings.TrimSpace(quality))
	if want != "" && want != "best" {
		return p.Select(quality)
	}
	if p == nil {
		return Stream{}, fmt.Errorf("playback model is missing")
	}
	var compatible []Stream
	for _, stream := range p.Streams {
		if strings.TrimSpace(stream.URL) != "" && isAVC(stream.Codec) {
			compatible = append(compatible, stream)
		}
	}
	if len(compatible) == 0 {
		return p.Select(quality)
	}
	sort.SliceStable(compatible, func(i, j int) bool {
		hi, hj := heightRank(compatible[i]), heightRank(compatible[j])
		if hi != hj {
			return hi < hj
		}
		return compatible[i].Bitrate < compatible[j].Bitrate
	})
	return compatible[len(compatible)-1], nil
}

func isAVC(codec string) bool {
	codec = strings.ToLower(strings.TrimSpace(codec))
	codec = strings.NewReplacer(".", "", "-", "", "_", "", " ", "").Replace(codec)
	return strings.Contains(codec, "h264") || strings.Contains(codec, "avc")
}

// heightRank 给表示形式排序。显式的高度优先；
// 否则取分辨率标签开头的数字（"1080p"、"720p"）。
func heightRank(s Stream) int {
	if s.Height > 0 {
		return s.Height
	}
	digits := 0
	for _, r := range s.Definition {
		if r < '0' || r > '9' {
			break
		}
		digits = digits*10 + int(r-'0')
	}
	if digits > 0 {
		return digits
	}
	return s.Width
}

func definitions(streams []Stream) []string {
	out := make([]string, 0, len(streams))
	for _, s := range streams {
		switch {
		case s.Definition != "":
			out = append(out, s.Definition)
		case s.Quality != "":
			out = append(out, s.Quality)
		default:
			out = append(out, "unknown")
		}
	}
	return out
}
