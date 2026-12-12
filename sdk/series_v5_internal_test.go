package sdk

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/beilunyang/openhongguo/internal/protocol"
	"github.com/beilunyang/openhongguo/sdk/model"
)

type seriesDetailTestStore struct{}

func (seriesDetailTestStore) Load(context.Context) (*DeviceProfile, error) {
	return nil, ErrProfileNotFound
}
func (seriesDetailTestStore) Save(context.Context, *DeviceProfile) error { return nil }
func (seriesDetailTestStore) Reset(context.Context) error                { return nil }

type seriesDetailTestTransport struct {
	requests []*Request
	respond  func(*Request) (*Response, error)
}

func (t *seriesDetailTestTransport) Do(ctx context.Context, req *Request) (*Response, error) {
	captured := *req
	captured.Body = append([]byte(nil), req.Body...)
	captured.Headers = make(map[string]string, len(req.Headers))
	for key, value := range req.Headers {
		captured.Headers[key] = value
	}
	t.requests = append(t.requests, &captured)
	return t.respond(&captured)
}

func newSeriesDetailTestClient(t *testing.T, transport *seriesDetailTestTransport, apiOrigin string) (*Client, *DeviceProfile) {
	t.Helper()
	opts := Options{
		Transport:    transport,
		ProfileStore: seriesDetailTestStore{},
		APIOrigin:    apiOrigin,
		Clock:        func() time.Time { return time.UnixMilli(1_800_000_000_123).UTC() },
		DeviceResets: Int(0),
	}
	client, err := NewClient(opts)
	if err != nil {
		t.Fatal(err)
	}
	device := model.DefaultDevice
	profile := &DeviceProfile{
		CDID: "test-cdid", OpenUDID: "test-openudid",
		DeviceID: "7100000000000001", InstallID: "7100000000000002",
		TTReq: "test-ttreq", StoreRegion: "cn", StoreRegionSrc: "did",
		Device: &device,
	}
	return client, profile
}

func assertSeriesV5Request(t *testing.T, req *Request, path string, wantBody []byte, device model.Device) {
	t.Helper()
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatal(err)
	}
	if req.Method != "POST" || u.Path != path {
		t.Fatalf("request = %s %s, want POST %s", req.Method, u.Path, path)
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"version_code": "74332",
		"version_name": "7.4.3.32",
		"rom_version":  device.PlaybackROMVersion(),
		"device_type":  device.Model,
		"device_brand": device.Brand,
		"iid":          "7100000000000002",
		"device_id":    "7100000000000001",
		"cdid":         "test-cdid",
	} {
		if got := query.Get(key); got != want {
			t.Errorf("query %s = %q, want %q", key, got, want)
		}
	}
	if !strings.HasPrefix(u.RawQuery, "device_platform=android&os=android&ssmix=a&_rticket=") {
		t.Errorf("V5 query order changed: %s", u.RawQuery)
	}
	if !bytes.Equal(req.Body, wantBody) {
		t.Fatalf("request body changed: got %q, want %q", req.Body, wantBody)
	}
	if got := req.Headers["User-Agent"]; got != protocol.PlaybackUserAgent(device) {
		t.Errorf("User-Agent = %q, want native playback UA %q", got, protocol.PlaybackUserAgent(device))
	}
	if got := req.Headers["Content-Encoding"]; got != "" {
		t.Errorf("detail body unexpectedly compressed: Content-Encoding=%q", got)
	}
	if got := req.Headers["Content-Type"]; got != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
	for _, key := range []string{"x-khronos", "x-gorgon", "x-argus", "x-ladon", "x-helios", "x-medusa", "x-ss-stub"} {
		if req.Headers[key] == "" {
			t.Errorf("missing V5 detail header %q", key)
		}
	}
	if req.Headers["x-reading-request"] == "" {
		t.Error("missing anonymous request correlation header")
	}
}

func TestSeriesDetailV5RetriesPrimaryBeforeBackup(t *testing.T) {
	response := []byte(`{"code":0,"data":{}}`)
	transport := &seriesDetailTestTransport{}
	transport.respond = func(req *Request) (*Response, error) {
		u, err := url.Parse(req.URL)
		if err != nil {
			return nil, err
		}
		if u.Hostname() == "api5-normal-sinfonlinea.fqnovel.com" {
			return &Response{StatusCode: 502, Headers: map[string]string{"Content-Type": "text/plain"}, Body: []byte("bad gateway")}, nil
		}
		if u.Hostname() == "api3-normal-sinfonlinea.fqnovel.com" {
			return &Response{StatusCode: 200, Headers: map[string]string{"Content-Type": "application/json"}, Body: response}, nil
		}
		t.Fatalf("unexpected host %q", u.Hostname())
		return nil, nil
	}
	client, profile := newSeriesDetailTestClient(t, transport, "")
	body := []byte(`{"series_id":"7100000000000123","biz_param":{"source":4}}`)
	got, err := client.seriesV5Request(context.Background(), profile, protocol.PathSeries, body)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, response) {
		t.Fatalf("response = %s", got)
	}
	if len(transport.requests) != 2 {
		t.Fatalf("requests = %d, want primary + backup", len(transport.requests))
	}
	first, _ := url.Parse(transport.requests[0].URL)
	second, _ := url.Parse(transport.requests[1].URL)
	if first.Hostname() != "api5-normal-sinfonlinea.fqnovel.com" || second.Hostname() != "api3-normal-sinfonlinea.fqnovel.com" {
		t.Fatalf("host order = %s then %s", first.Hostname(), second.Hostname())
	}
	device := profile.Device.OrDefault()
	assertSeriesV5Request(t, transport.requests[0], protocol.PathSeries, body, device)
	assertSeriesV5Request(t, transport.requests[1], protocol.PathSeries, body, device)
}

func TestMergePlaybackModelsNeverMixProtectionOrKeyMaterial(t *testing.T) {
	primary := &model.Playback{
		Protected: true, KeyMaterial: "key-a",
		Streams: []model.Stream{{URL: "https://media.invalid/a.mp4", Protected: true}},
	}
	otherKey := &model.Playback{
		Protected: true, KeyMaterial: "key-b",
		Streams: []model.Stream{{URL: "https://media.invalid/b.mp4", Protected: true}},
	}
	if got := mergePlaybackModels(primary, otherKey); got != primary || len(got.Streams) != 1 {
		t.Fatalf("different protected keys were merged: %+v", got)
	}
	clear := &model.Playback{
		Protected: false,
		Streams:   []model.Stream{{URL: "https://media.invalid/clear.mp4", Protected: false}},
	}
	if got := mergePlaybackModels(primary, clear); got != primary || len(got.Streams) != 1 {
		t.Fatalf("clear and protected models were merged: %+v", got)
	}
	sameKey := &model.Playback{
		Protected: true, KeyMaterial: "key-a",
		Streams: []model.Stream{{URL: "https://media.invalid/b.mp4", Protected: true}},
	}
	if got := mergePlaybackModels(primary, sameKey); len(got.Streams) != 2 || got.KeyMaterial != "key-a" || !got.Protected {
		t.Fatalf("matching protected models did not merge safely: %+v", got)
	}
}

func TestSeriesBatchDetailUsesV5WithRawJSONBody(t *testing.T) {
	response := []byte(`{"code":0,"data":{}}`)
	transport := &seriesDetailTestTransport{
		respond: func(req *Request) (*Response, error) {
			return &Response{StatusCode: 200, Headers: map[string]string{"Content-Type": "application/json"}, Body: response}, nil
		},
	}
	client, profile := newSeriesDetailTestClient(t, transport, "https://detail-test.example")
	body, err := protocol.SeriesBatchBody([]string{"7100000000000123", "7100000000000456"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.seriesV5Request(context.Background(), profile, protocol.PathSeriesBatch, body); err != nil {
		t.Fatal(err)
	}
	if len(transport.requests) != 1 {
		t.Fatalf("custom APIOrigin requests = %d, want 1", len(transport.requests))
	}
	assertSeriesV5Request(t, transport.requests[0], protocol.PathSeriesBatch, body, profile.Device.OrDefault())
	if !bytes.Contains(body, []byte(`"series_id":"7100000000000123,7100000000000456"`)) ||
		!bytes.Contains(body, []byte(`"dr_scene":"player"`)) {
		t.Fatalf("batch request body lost player fields: %s", body)
	}
}

func TestSeriesRequestFallsBackToLegacyOnlyAfterEmptyV5Responses(t *testing.T) {
	legacyResponse := []byte(`{"code":0,"data":{}}`)
	transport := &seriesDetailTestTransport{}
	transport.respond = func(req *Request) (*Response, error) {
		u, err := url.Parse(req.URL)
		if err != nil {
			return nil, err
		}
		query, err := url.ParseQuery(u.RawQuery)
		if err != nil {
			return nil, err
		}
		if query.Get("version_name") == "7.4.3.32" {
			return &Response{StatusCode: 200, Headers: map[string]string{"Content-Type": "application/json"}}, nil
		}
		return &Response{StatusCode: 200, Headers: map[string]string{"Content-Type": "application/json"}, Body: legacyResponse}, nil
	}
	client, profile := newSeriesDetailTestClient(t, transport, "")
	body := []byte(`{"series_id":"7100000000000123","biz_param":{"source":4}}`)
	got, err := client.seriesRequest(context.Background(), profile, protocol.PathSeries, body)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, legacyResponse) {
		t.Fatalf("legacy response = %s", got)
	}
	if len(transport.requests) != 3 {
		t.Fatalf("requests = %d, want two V5 hosts followed by one legacy request", len(transport.requests))
	}
	lastURL, _ := url.Parse(transport.requests[2].URL)
	lastQuery, _ := url.ParseQuery(lastURL.RawQuery)
	if lastURL.Hostname() != "api5-normal-sinfonlinea.fqnovel.com" || lastQuery.Get("version_name") != "7.3.9.32" {
		t.Fatalf("legacy fallback request = %s?%s", lastURL.Host, lastURL.RawQuery)
	}
}

func TestVideoTabRetriesTransientFailureOnBackup(t *testing.T) {
	transport := &seriesDetailTestTransport{
		respond: func(req *Request) (*Response, error) {
			u, err := url.Parse(req.URL)
			if err != nil {
				return nil, err
			}
			switch u.Hostname() {
			case "api5-normal-sinfonlineb.fqnovel.com":
				return &Response{StatusCode: 502, Headers: map[string]string{"Content-Type": "text/plain"}, Body: []byte("bad gateway")}, nil
			case "api5-normal-sinfonlinea.fqnovel.com":
				return &Response{StatusCode: 200, Headers: map[string]string{"Content-Type": "application/json"}, Body: []byte(`{"code":0,"data":{}}`)}, nil
			default:
				t.Fatalf("unexpected VideoTab host %q", u.Hostname())
				return nil, nil
			}
		},
	}
	client, profile := newSeriesDetailTestClient(t, transport, "")
	var logs bytes.Buffer
	client.logger = log.New(&logs, "", 0)

	const episodeID = "7100000000000312"
	raw, err := client.resolveVideoTab(context.Background(), profile, episodeID)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte(`"code":0`)) {
		t.Fatalf("response = %s", raw)
	}
	if len(transport.requests) != 2 {
		t.Fatalf("requests = %d, want VideoTab primary + backup", len(transport.requests))
	}
	for i, wantHost := range []string{"api5-normal-sinfonlineb.fqnovel.com", "api5-normal-sinfonlinea.fqnovel.com"} {
		req := transport.requests[i]
		u, err := url.Parse(req.URL)
		if err != nil {
			t.Fatal(err)
		}
		if req.Method != "GET" || u.Hostname() != wantHost || u.Path != protocol.PathVideoTab {
			t.Fatalf("attempt %d = %s %s, want GET %s%s", i+1, req.Method, req.URL, wantHost, protocol.PathVideoTab)
		}
		if req.Body != nil {
			t.Fatalf("attempt %d body = %#v, want nil", i+1, req.Body)
		}
		if req.Headers["User-Agent"] != protocol.PlaybackUserAgent(profile.Device.OrDefault()) {
			t.Errorf("attempt %d User-Agent = %q, want playback UA", i+1, req.Headers["User-Agent"])
		}
		if req.Headers["Accept"] != "application/json; charset=utf-8" {
			t.Errorf("attempt %d Accept = %q, want application/json; charset=utf-8", i+1, req.Headers["Accept"])
		}
		q, err := url.ParseQuery(u.RawQuery)
		if err != nil {
			t.Fatal(err)
		}
		device := profile.Device.OrDefault()
		for key, want := range map[string]string{
			"version_code":              "74332",
			"version_name":              "7.4.3.32",
			"device_id":                 profile.DeviceID,
			"iid":                       profile.InstallID,
			"cdid":                      profile.CDID,
			"rom_version":               device.PlaybackROMVersion(),
			"device_type":               device.Model,
			"device_brand":              device.Brand,
			"video_id":                  episodeID,
			"video_id_type":             "0",
			"device_level":              "1",
			"need_all_video_definition": "true",
			"need_mp4_align":            "false",
			"use_os_player":             "false",
			"video_platform":            "1024",
			"source":                    "0",
			"from_video_id":             "",
		} {
			if got := q.Get(key); got != want {
				t.Errorf("attempt %d query %s = %q, want %q", i+1, key, got, want)
			}
		}
		if _, ok := q["from_video_id"]; !ok {
			t.Errorf("attempt %d query omitted empty from_video_id: %s", i+1, u.RawQuery)
		}
		for _, key := range []string{"Content-Type", "x-ss-stub", "Content-Encoding"} {
			if headerValue(req.Headers, key) != "" {
				t.Errorf("attempt %d bodyless GET contains %s", i+1, key)
			}
		}
		for _, key := range []string{"x-khronos", "x-gorgon", "x-argus", "x-ladon", "x-helios", "x-medusa"} {
			if headerValue(req.Headers, key) == "" {
				t.Errorf("attempt %d missing %s", i+1, key)
			}
		}
	}
	for _, key := range []string{"x-argus", "x-medusa"} {
		if transport.requests[0].Headers[key] == transport.requests[1].Headers[key] {
			t.Errorf("VideoTab backup reused primary %s signature", key)
		}
	}
	got := logs.String()
	for _, want := range []string{
		"playback video_tab attempt=1/2 host=api5-normal-sinfonlineb.fqnovel.com signer=v5",
		"v5 response method=GET path=" + protocol.PathVideoTab + " host=api5-normal-sinfonlineb.fqnovel.com http_status=502 result=error",
		"error_class=http_5xx",
		"route=video_tab",
		"playback video_tab failover from=api5-normal-sinfonlineb.fqnovel.com to=api5-normal-sinfonlinea.fqnovel.com reason=http_5xx",
		"playback video_tab attempt=2/2 host=api5-normal-sinfonlinea.fqnovel.com signer=v5",
		"v5 response method=GET path=" + protocol.PathVideoTab + " host=api5-normal-sinfonlinea.fqnovel.com http_status=2xx result=ok response_bytes=",
		"route=video_tab",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("VideoTab diagnostics missing %q:\n%s", want, got)
		}
	}
}

func TestVideoTabRetriesUnavailableRouteOnBackup(t *testing.T) {
	for _, status := range []int{404, 405} {
		t.Run(fmt.Sprintf("http_%d", status), func(t *testing.T) {
			transport := &seriesDetailTestTransport{
				respond: func(req *Request) (*Response, error) {
					u, err := url.Parse(req.URL)
					if err != nil {
						return nil, err
					}
					if u.Hostname() == "api5-normal-sinfonlineb.fqnovel.com" {
						return &Response{
							StatusCode: status,
							Headers:    map[string]string{"Content-Type": "text/plain"},
							Body:       []byte("route unavailable"),
						}, nil
					}
					return &Response{
						StatusCode: 200,
						Headers:    map[string]string{"Content-Type": "application/json"},
						Body:       []byte(`{"code":0,"data":{}}`),
					}, nil
				},
			}
			client, profile := newSeriesDetailTestClient(t, transport, "")
			var logs bytes.Buffer
			client.logger = log.New(&logs, "", 0)

			if _, err := client.resolveVideoTab(context.Background(), profile, "7100000000000312"); err != nil {
				t.Fatal(err)
			}
			if len(transport.requests) != 2 {
				t.Fatalf("HTTP %d made %d requests, want primary + backup", status, len(transport.requests))
			}
			for i, wantHost := range []string{"api5-normal-sinfonlineb.fqnovel.com", "api5-normal-sinfonlinea.fqnovel.com"} {
				u, err := url.Parse(transport.requests[i].URL)
				if err != nil {
					t.Fatal(err)
				}
				if u.Hostname() != wantHost {
					t.Errorf("attempt %d host = %q, want %q", i+1, u.Hostname(), wantHost)
				}
			}
			want := "playback video_tab failover from=api5-normal-sinfonlineb.fqnovel.com to=api5-normal-sinfonlinea.fqnovel.com reason=v5_route_unavailable"
			if !strings.Contains(logs.String(), want) {
				t.Fatalf("missing route failover diagnostic %q:\n%s", want, logs.String())
			}
		})
	}
}

func TestVideoTabDoesNotFailoverAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	transport := &seriesDetailTestTransport{
		respond: func(req *Request) (*Response, error) {
			cancel()
			return nil, context.Canceled
		},
	}
	client, profile := newSeriesDetailTestClient(t, transport, "")
	var logs bytes.Buffer
	client.logger = log.New(&logs, "", 0)

	_, err := client.resolveVideoTab(ctx, profile, "7100000000000312")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context cancellation", err)
	}
	if len(transport.requests) != 1 {
		t.Fatalf("cancelled VideoTab request made %d attempts, want one", len(transport.requests))
	}
	if strings.Contains(logs.String(), "playback video_tab failover") {
		t.Fatalf("VideoTab logged failover after cancellation:\n%s", logs.String())
	}
}

func TestVideoTabDoesNotFailoverAuthenticationOrRateLimit(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		body    string
		want    error
		wantLog string
	}{
		{
			name: "HTTP authentication", status: 401, body: `{"code":401,"message":"unauthorized"}`,
			want: ErrAuthenticationRequired, wantLog: "http_status=401 result=error error_type=*sdk.APIError error_class=authentication_required",
		},
		{
			name: "HTTP rate limit", status: 429, body: `{"code":429,"message":"slow down"}`,
			want: ErrRateLimited, wantLog: "http_status=429 result=error error_type=*sdk.APIError error_class=rate_limited",
		},
		{
			name: "business authentication", status: 200, body: `{"code":101108,"message":"login required"}`,
			want: ErrAuthenticationRequired, wantLog: "http_status=200 result=error error_type=*sdk.CodeError error_class=authentication_required api_code= business_code=101108 business_name=USER_NOT_LOGIN",
		},
		{
			name: "business rate limit", status: 200, body: `{"code":100,"message":"rate limit"}`,
			want: ErrRateLimited, wantLog: "http_status=200 result=error error_type=*sdk.CodeError error_class=rate_limited api_code= business_code=100 business_name=FAST_REJECT",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transport := &seriesDetailTestTransport{
				respond: func(req *Request) (*Response, error) {
					return &Response{
						StatusCode: tc.status,
						Headers:    map[string]string{"Content-Type": "application/json"},
						Body:       []byte(tc.body),
					}, nil
				},
			}
			client, profile := newSeriesDetailTestClient(t, transport, "")
			var logs bytes.Buffer
			client.logger = log.New(&logs, "", 0)
			_, err := client.resolveVideoTab(context.Background(), profile, "7100000000000312")
			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want errors.Is(_, %v)", err, tc.want)
			}
			if len(transport.requests) != 1 {
				t.Fatalf("%s made %d attempts; auth/rate-limit must not switch host", tc.name, len(transport.requests))
			}
			if !strings.Contains(logs.String(), tc.wantLog) {
				t.Errorf("diagnostics missing %q:\n%s", tc.wantLog, logs.String())
			}
			if strings.Contains(logs.String(), tc.body) || strings.Contains(logs.String(), "login required") ||
				strings.Contains(logs.String(), "unauthorized") || strings.Contains(logs.String(), "slow down") {
				t.Fatalf("diagnostics leaked business error details:\n%s", logs.String())
			}
		})
	}
}
func TestV5RequestWithBackupRetriesTransportFailure(t *testing.T) {
	transport := &seriesDetailTestTransport{
		respond: func(req *Request) (*Response, error) {
			u, err := url.Parse(req.URL)
			if err != nil {
				return nil, err
			}
			if u.Hostname() == "api5-normal-sinfonlinea.fqnovel.com" {
				return nil, errors.New("simulated connection reset")
			}
			if u.Hostname() == "api3-normal-sinfonlinea.fqnovel.com" {
				return &Response{
					StatusCode: 200,
					Headers:    map[string]string{"Content-Type": "application/json"},
					Body:       []byte(`{"code":0,"data":{}}`),
				}, nil
			}
			t.Fatalf("unexpected host %q", u.Hostname())
			return nil, nil
		},
	}
	client, profile := newSeriesDetailTestClient(t, transport, "")
	var logs bytes.Buffer
	client.logger = log.New(&logs, "", 0)

	_, err := client.v5RequestWithBackup(context.Background(), profile, "GET", protocol.PathRankCells,
		protocol.PlaybackShortRankPairs(client.identity(profile), "human", "", protocol.ShortCursor{}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(transport.requests) != 2 {
		t.Fatalf("requests = %d, want primary transport failure + backup success", len(transport.requests))
	}
	first, _ := url.Parse(transport.requests[0].URL)
	second, _ := url.Parse(transport.requests[1].URL)
	if first.Hostname() != "api5-normal-sinfonlinea.fqnovel.com" || second.Hostname() != "api3-normal-sinfonlinea.fqnovel.com" {
		t.Fatalf("host order = %s then %s", first.Hostname(), second.Hostname())
	}
	for _, want := range []string{
		"http_status=unknown result=error",
		"error_class=transport_error",
		"v5 failover path=" + protocol.PathRankCells + " from=api5-normal-sinfonlinea.fqnovel.com to=api3-normal-sinfonlinea.fqnovel.com reason=transport_error",
	} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("diagnostics missing %q:\n%s", want, logs.String())
		}
	}
	if strings.Contains(logs.String(), "simulated connection reset") {
		t.Fatalf("diagnostics leaked transport error text:\n%s", logs.String())
	}
}

func TestV5RequestWithBackupUsesPrimaryThenResignsForBackup(t *testing.T) {
	for _, tc := range []struct {
		name   string
		method string
		path   string
		pairs  func(*Client, *DeviceProfile) [][2]string
		body   []byte
	}{
		{
			name:   "short rank GET",
			method: "GET",
			path:   protocol.PathRankCells,
			pairs: func(c *Client, p *DeviceProfile) [][2]string {
				return protocol.PlaybackShortRankPairs(c.identity(p), "human", "", protocol.ShortCursor{})
			},
		},
		{
			name:   "danmaku POST",
			method: "POST",
			path:   "/novel/commentapi/comment/list/7100000000000201/v1/",
			pairs: func(c *Client, p *DeviceProfile) [][2]string {
				return protocol.PlaybackV5Pairs(c.identity(p))
			},
			body: []byte(`{"group_id":"7100000000000201","count":90}`),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transport := &seriesDetailTestTransport{}
			transport.respond = func(req *Request) (*Response, error) {
				u, err := url.Parse(req.URL)
				if err != nil {
					return nil, err
				}
				if u.Hostname() == "api5-normal-sinfonlinea.fqnovel.com" {
					return &Response{StatusCode: 502, Headers: map[string]string{"Content-Type": "text/plain"}, Body: []byte("bad gateway")}, nil
				}
				if u.Hostname() == "api3-normal-sinfonlinea.fqnovel.com" {
					return &Response{StatusCode: 200, Headers: map[string]string{"Content-Type": "application/json"}, Body: []byte(`{"code":0,"data":{}}`)}, nil
				}
				t.Fatalf("unexpected host %q", u.Hostname())
				return nil, nil
			}
			client, profile := newSeriesDetailTestClient(t, transport, "")
			raw, err := client.v5RequestWithBackup(context.Background(), profile, tc.method, tc.path, tc.pairs(client, profile), tc.body)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(raw, []byte(`"code":0`)) {
				t.Fatalf("response = %s", raw)
			}
			if len(transport.requests) != 2 {
				t.Fatalf("requests = %d, want primary + backup", len(transport.requests))
			}
			for i, wantHost := range []string{"api5-normal-sinfonlinea.fqnovel.com", "api3-normal-sinfonlinea.fqnovel.com"} {
				req := transport.requests[i]
				u, err := url.Parse(req.URL)
				if err != nil {
					t.Fatal(err)
				}
				if u.Hostname() != wantHost || req.Method != tc.method || u.Path != tc.path {
					t.Fatalf("attempt %d = %s %s, want %s %s", i+1, req.Method, req.URL, tc.method, wantHost+tc.path)
				}
				if req.Headers["User-Agent"] != protocol.PlaybackUserAgent(profile.Device.OrDefault()) ||
					req.Headers["Accept"] != "application/json" {
					t.Fatalf("attempt %d missing native V5 headers: %v", i+1, req.Headers)
				}
				for _, key := range []string{"x-khronos", "x-gorgon", "x-argus", "x-ladon", "x-helios", "x-medusa"} {
					if req.Headers[key] == "" {
						t.Errorf("attempt %d missing %s", i+1, key)
					}
				}
				if !bytes.Equal(req.Body, tc.body) {
					t.Fatalf("attempt %d body = %q, want %q", i+1, req.Body, tc.body)
				}
				if tc.body == nil && (req.Headers["Content-Type"] != "" || req.Headers["x-ss-stub"] != "" || req.Headers["Content-Encoding"] != "") {
					t.Fatalf("bodyless V5 GET has body headers: %v", req.Headers)
				}
				if tc.body != nil && (req.Headers["Content-Type"] != "application/json; charset=utf-8" || req.Headers["x-ss-stub"] == "") {
					t.Fatalf("V5 POST is missing body headers: %v", req.Headers)
				}
			}
			for _, key := range []string{"x-argus", "x-medusa"} {
				if transport.requests[0].Headers[key] == transport.requests[1].Headers[key] {
					t.Errorf("backup reused the primary %s signature", key)
				}
			}
		})
	}
}

func TestV5RequestFailureClassDistinguishesFailureKinds(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{name: "empty response", err: ErrAnonymousLimited, want: "empty_v5_response"},
		{name: "cancelled", err: context.Canceled, want: "context_canceled"},
		{name: "deadline", err: context.DeadlineExceeded, want: "deadline_exceeded"},
		{name: "transport", err: ErrTransport, want: "transport_error"},
		{name: "host unavailable", err: &APIError{HTTPStatus: 404}, want: "v5_route_unavailable"},
		{name: "server error", err: &APIError{HTTPStatus: 502}, want: "http_5xx"},
		{name: "rate limited", err: &APIError{HTTPStatus: 429}, want: "rate_limited"},
		{name: "authentication", err: &APIError{HTTPStatus: 401}, want: "authentication_required"},
		{name: "transient service code", err: &CodeError{Code: 101116}, want: "transient_service_code_101116"},
		{name: "unclassified", err: errors.New("parser failed"), want: "other"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := v5RequestFailureClass(tc.err); got != tc.want {
				t.Fatalf("v5RequestFailureClass(%v) = %q, want %q", tc.err, got, tc.want)
			}
		})
	}
}

func TestV5RequestWithBackupLogsBusinessCodeWithoutMessage(t *testing.T) {
	transport := &seriesDetailTestTransport{
		respond: func(req *Request) (*Response, error) {
			u, err := url.Parse(req.URL)
			if err != nil {
				return nil, err
			}
			if u.Hostname() == "api5-normal-sinfonlinea.fqnovel.com" {
				return &Response{
					StatusCode: 200,
					Headers:    map[string]string{"Content-Type": "application/json"},
					Body:       []byte(`{"code":101116,"message":"service unavailable private detail"}`),
				}, nil
			}
			return &Response{
				StatusCode: 200,
				Headers:    map[string]string{"Content-Type": "application/json"},
				Body:       []byte(`{"code":0,"data":{}}`),
			}, nil
		},
	}
	client, profile := newSeriesDetailTestClient(t, transport, "")
	var logs bytes.Buffer
	client.logger = log.New(&logs, "", 0)

	_, err := client.v5RequestWithBackup(context.Background(), profile, "GET", protocol.PathRankCells,
		protocol.PlaybackShortRankPairs(client.identity(profile), "human", "", protocol.ShortCursor{}), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := logs.String()
	for _, want := range []string{
		"v5 response method=GET path=" + protocol.PathRankCells + " host=api5-normal-sinfonlinea.fqnovel.com http_status=200 result=error",
		"error_class=transient_service_code_101116",
		"business_code=101116 business_name=SERVICE_ERROR",
		"v5 failover path=" + protocol.PathRankCells + " from=api5-normal-sinfonlinea.fqnovel.com to=api3-normal-sinfonlinea.fqnovel.com reason=transient_service_code_101116",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("diagnostic logs missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "service unavailable private detail") {
		t.Fatalf("diagnostics leaked the server message:\n%s", got)
	}
}

func TestV5RequestWithBackupLogsCorrectAttemptFields(t *testing.T) {
	transport := &seriesDetailTestTransport{
		respond: func(req *Request) (*Response, error) {
			u, err := url.Parse(req.URL)
			if err != nil {
				return nil, err
			}
			if u.Hostname() == "api5-normal-sinfonlinea.fqnovel.com" {
				return &Response{StatusCode: 502, Headers: map[string]string{"Content-Type": "text/plain"}, Body: []byte("bad gateway")}, nil
			}
			return &Response{StatusCode: 200, Headers: map[string]string{"Content-Type": "application/json"}, Body: []byte(`{"code":0,"data":{}}`)}, nil
		},
	}
	client, profile := newSeriesDetailTestClient(t, transport, "")
	var logs bytes.Buffer
	client.logger = log.New(&logs, "", 0)

	_, err := client.v5RequestWithBackup(context.Background(), profile, "GET", protocol.PathRankCells,
		protocol.PlaybackShortRankPairs(client.identity(profile), "human", "", protocol.ShortCursor{}), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := logs.String()
	for _, want := range []string{
		"method=GET path=" + protocol.PathRankCells + " host=api5-normal-sinfonlinea.fqnovel.com attempt=1/2 body_bytes=0",
		"v5 response method=GET path=" + protocol.PathRankCells + " host=api5-normal-sinfonlinea.fqnovel.com http_status=502 result=error error_type=",
		"method=GET path=" + protocol.PathRankCells + " host=api3-normal-sinfonlinea.fqnovel.com attempt=2/2 body_bytes=0",
		"v5 response method=GET path=" + protocol.PathRankCells + " host=api3-normal-sinfonlinea.fqnovel.com http_status=2xx result=ok response_bytes=",
		"route=mobile_v5",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("diagnostic logs missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "%!") || strings.Contains(got, "MISSING") {
		t.Fatalf("diagnostic log formatting error:\n%s", got)
	}
}

func TestV5RequestWithBackupDoesNotLogFailoverAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	transport := &seriesDetailTestTransport{
		respond: func(req *Request) (*Response, error) {
			cancel()
			return nil, context.Canceled
		},
	}
	client, profile := newSeriesDetailTestClient(t, transport, "")
	var logs bytes.Buffer
	client.logger = log.New(&logs, "", 0)

	_, err := client.v5RequestWithBackup(ctx, profile, "GET", protocol.PathRankCells,
		protocol.PlaybackShortRankPairs(client.identity(profile), "human", "", protocol.ShortCursor{}), nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context cancellation", err)
	}
	if len(transport.requests) != 1 {
		t.Fatalf("cancelled request made %d attempts, want 1", len(transport.requests))
	}
	if strings.Contains(logs.String(), "v5 failover") {
		t.Fatalf("logged a failover after cancellation:\n%s", logs.String())
	}
}

func TestV5RequestWithBackupKeepsCustomOriginIsolated(t *testing.T) {
	transport := &seriesDetailTestTransport{
		respond: func(req *Request) (*Response, error) {
			return &Response{StatusCode: 200, Headers: map[string]string{"Content-Type": "application/json"}, Body: []byte(`{"code":0,"data":{}}`)}, nil
		},
	}
	client, profile := newSeriesDetailTestClient(t, transport, "https://custom-api.example")
	_, err := client.v5RequestWithBackup(context.Background(), profile, "GET", protocol.PathRankCells,
		protocol.PlaybackShortRankPairs(client.identity(profile), "human", "", protocol.ShortCursor{}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(transport.requests) != 1 {
		t.Fatalf("custom API origin requests = %d, want 1", len(transport.requests))
	}
	u, _ := url.Parse(transport.requests[0].URL)
	if u.Hostname() != "custom-api.example" {
		t.Fatalf("custom API origin was not preserved: %s", transport.requests[0].URL)
	}
}

func TestV5RequestWithBackupDoesNotRetryRateLimit(t *testing.T) {
	transport := &seriesDetailTestTransport{
		respond: func(req *Request) (*Response, error) {
			return &Response{StatusCode: 429, Headers: map[string]string{"Content-Type": "application/json"}, Body: []byte(`{"code":"rate_limited","message":"slow down"}`)}, nil
		},
	}
	client, profile := newSeriesDetailTestClient(t, transport, "")
	var logs bytes.Buffer
	client.logger = log.New(&logs, "", 0)
	_, err := client.v5RequestWithBackup(context.Background(), profile, "GET", protocol.PathRankCells,
		protocol.PlaybackShortRankPairs(client.identity(profile), "human", "", protocol.ShortCursor{}), nil)
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("error = %v, want rate limit", err)
	}
	if len(transport.requests) != 1 {
		t.Fatalf("rate-limited request made %d attempts, want 1", len(transport.requests))
	}
	if !strings.Contains(logs.String(), "http_status=429 result=error") {
		t.Fatalf("rate-limit diagnostics lost the HTTP status:\n%s", logs.String())
	}
}

func TestV5RequestWithBackupDoesNotRetryParameterErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{name: "HTTP 400", status: 400, body: `{"code":400,"message":"invalid request"}`},
		{name: "business parameter error", status: 200, body: `{"code":100103,"message":"invalid parameter"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transport := &seriesDetailTestTransport{
				respond: func(req *Request) (*Response, error) {
					return &Response{
						StatusCode: tc.status,
						Headers:    map[string]string{"Content-Type": "application/json"},
						Body:       []byte(tc.body),
					}, nil
				},
			}
			client, profile := newSeriesDetailTestClient(t, transport, "")
			_, err := client.v5RequestWithBackup(context.Background(), profile, "GET", protocol.PathRankCells,
				protocol.PlaybackShortRankPairs(client.identity(profile), "human", "", protocol.ShortCursor{}), nil)
			if err == nil {
				t.Fatal("parameter failure unexpectedly succeeded")
			}
			if len(transport.requests) != 1 {
				t.Fatalf("%s caused %d requests; parameter failures must not switch host", tc.name, len(transport.requests))
			}
		})
	}
}

func TestV5RequestWithBackupDoesNotRetryAuthenticationFailures(t *testing.T) {
	transport := &seriesDetailTestTransport{
		respond: func(req *Request) (*Response, error) {
			return &Response{StatusCode: 401, Headers: map[string]string{"Content-Type": "application/json"}, Body: []byte(`{"code":401,"message":"unauthorized"}`)}, nil
		},
	}
	client, profile := newSeriesDetailTestClient(t, transport, "")
	var logs bytes.Buffer
	client.logger = log.New(&logs, "", 0)
	_, err := client.v5RequestWithBackup(context.Background(), profile, "GET", protocol.PathRankCells,
		protocol.PlaybackShortRankPairs(client.identity(profile), "human", "", protocol.ShortCursor{}), nil)
	if !errors.Is(err, ErrAuthenticationRequired) {
		t.Fatalf("error = %v, want authentication required", err)
	}
	if len(transport.requests) != 1 {
		t.Fatalf("authentication failure made %d attempts, want 1", len(transport.requests))
	}
	if !strings.Contains(logs.String(), "http_status=401 result=error") {
		t.Fatalf("authentication diagnostics lost the HTTP status:\n%s", logs.String())
	}
}

func TestPlaybackDynamicRouteUsesV5SignerAndDedicatedEndpoint(t *testing.T) {
	const episodeID = "7100000000000317"
	transport := &seriesDetailTestTransport{
		respond: func(req *Request) (*Response, error) {
			return &Response{
				StatusCode: 200,
				Headers:    map[string]string{"Content-Type": "application/json"},
				Body:       []byte(`{"code":0,"data":{}}`),
			}, nil
		},
	}
	client, profile := newSeriesDetailTestClient(t, transport, "https://playback-test.example")
	body, err := protocol.PlaybackDynamicBodyFor(episodeID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.resolvePlaybackV5Route(context.Background(), profile, protocol.PathPlaybackDynamic, body); err != nil {
		t.Fatal(err)
	}
	if len(transport.requests) != 1 {
		t.Fatalf("requests = %d, want one", len(transport.requests))
	}
	req := transport.requests[0]
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatal(err)
	}
	if req.Method != "POST" || u.Path != protocol.PathPlaybackDynamic {
		t.Fatalf("request = %s %s", req.Method, u.Path)
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := req.Headers["x-ss-req-ticket"], query.Get("_rticket"); got != want || want == "" {
		t.Fatalf("x-ss-req-ticket header = %q, signed _rticket = %q", got, want)
	}
	if !bytes.Equal(req.Body, body) {
		t.Fatal("Dynamic request body changed after signing")
	}
	if req.Headers["Content-Encoding"] != "gzip" || req.Headers["User-Agent"] != protocol.PlaybackUserAgent(profile.Device.OrDefault()) {
		t.Fatalf("Dynamic headers missing gzip/native UA: %#v", req.Headers)
	}
	for _, key := range []string{"x-khronos", "x-gorgon", "x-argus", "x-ladon", "x-helios", "x-medusa", "x-ss-stub"} {
		if req.Headers[key] == "" {
			t.Errorf("Dynamic V5 signature missing %q", key)
		}
	}
}
