package sdk_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/beilunyang/openhongguo/adapters/httptransport"
	"github.com/beilunyang/openhongguo/adapters/memstore"
	"github.com/beilunyang/openhongguo/internal/protocol"
	"github.com/beilunyang/openhongguo/sdk"
)

type fallbackInterceptTransport struct {
	next        sdk.Transport
	fallback    []byte
	mu          sync.Mutex
	fallbackURL []string
}

func (t *fallbackInterceptTransport) Do(ctx context.Context, req *sdk.Request) (*sdk.Response, error) {
	u, err := url.Parse(req.URL)
	if err == nil && strings.HasSuffix(strings.ToLower(u.Hostname()), ".fqnovel.com") {
		t.mu.Lock()
		t.fallbackURL = append(t.fallbackURL, u.String())
		t.mu.Unlock()
		return &sdk.Response{
			StatusCode: 200,
			Headers:    map[string]string{"Content-Type": "application/json"},
			Body:       t.fallback,
		}, nil
	}
	return t.next.Do(ctx, req)
}

func TestResolvePlaybackUsesFallbackAPIForByteVC2OnlyModel(t *testing.T) {
	const episodeID = "7100000000000201"
	modelBytes, err := json.Marshal(map[string]any{
		"status":     10,
		"video_id":   "primary-video",
		"media_type":     "video",
		"video_list": []any{
			map[string]any{
				"main_url": "https://media.invalid/bytevc2.mp4",
				"video_meta": map[string]any{
					"definition": "720p", "codec_type": "bytevc2",
					"vwidth":     1280, "vheight":    720, "bitrate": 950000,
				},
			},
		},
		"fallback_api": "https://play-test.fqnovel.com/fallback?sig=preserved",
	})
	if err != nil {
		t.Fatal(err)
	}
	primary, err := json.Marshal(map[string]any{
		"code": 0,
		"data": map[string]any{"video_model": string(modelBytes)},
	})
	if err != nil {
		t.Fatal(err)
	}
	fallback, err := json.Marshal(map[string]any{
		"code": 0,
		"video_info": map[string]any{
			"data": map[string]any{
				"video_id":       "fallback-video",
				"media_type": "video",
				"video_duration": 42,
				"video_list": []any{
					map[string]any{
						"main_url": "https://media.invalid/h264.mp4",
						"video_meta": map[string]any{
							"definition": "720p", "codec_type": "h264",
							"vwidth": 1280, "vheight": 720, "bitrate":    900000,
						},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case protocol.PathRegister:
			_, _ = w.Write(fixture(t, "register-response.json"))
		case "/service/2/app_alert_check/":
			w.WriteHeader(http.StatusOK)
		case protocol.PathPlaybackSingle:
			_, _ = w.Write(primary)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	transport := &fallbackInterceptTransport{next: httptransport.New(), fallback: fallback}
	client, err := sdk.NewClient(sdk.Options{
		Transport:          transport,
		ProfileStore:       memstore.New(),
		APIOrigin:          server.URL,
		RegisterOrigin:     server.URL,
		ActivationOrigin:   server.URL,
		DistributionOrigin: server.URL,
		Clock:              func() time.Time { return time.UnixMilli(1_700_000_000_123).UTC() },
	})
	if err != nil {
		t.Fatal(err)
	}

	playback, err := client.ResolvePlayback(context.Background(), episodeID, sdk.PlaybackOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if playback == nil || len(playback.Streams) != 1 {
		t.Fatalf("playback = %+v", playback)
	}
	if playback.Streams[0].Codec != "h264" || playback.Streams[0].URL != "https://media.invalid/h264.mp4" {
		t.Fatalf("fallback stream = %+v", playback.Streams[0])
	}
	transport.mu.Lock()
	defer transport.mu.Unlock()
	if len(transport.fallbackURL) != 1 {
		t.Fatalf("fallback requests = %v", transport.fallbackURL)
	}
	if !strings.Contains(transport.fallbackURL[0], "codec_type=1&force_codec=h264") ||
		!strings.Contains(transport.fallbackURL[0], "sig=preserved") {
		t.Fatalf("fallback URL did not preserve signature/ask for H.264: %s", transport.fallbackURL[0])
	}
}
