package sdk

import (
	"bytes"
	"context"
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
	for _, key := range []string{"x-khronos", "x-gorgon", "x-argus", "x-ladon", "x-helios", "x-medusa", "x-ss-stub", "x-ss-req-ticket"} {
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
