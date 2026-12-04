package sdk_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/beilunyang/openhongguo/adapters/httptransport"
	"github.com/beilunyang/openhongguo/adapters/memstore"
	"github.com/beilunyang/openhongguo/internal/protocol"
	"github.com/beilunyang/openhongguo/sdk"
)

// devicePerRequest 模拟服务端对指定匿名档案返回空结果、明确设备拒绝或 110001。
type devicePerRequest struct {
	mu                sync.Mutex
	registers         int
	playbacks         int
	singleCalls       int
	multiCalls        int
	dynamicCalls      int
	videoTabCalls     int
	legacyCalls       int
	dynamicResponse   []byte
	singleUnavailable bool
	emptyFor          int
	rejectFor         int
	rejectPlaybackFor int
	rejectSearchCode  bool
	searchErr         bool
	registerFail      bool
}

func (s *devicePerRequest) handler(t *testing.T) http.Handler {
	reg := fixture(t, "register-response.json")
	// These tests isolate device-reset behavior from the separate EGDI heartbeat.
	reg = []byte(strings.TrimSuffix(strings.TrimSpace(string(reg)), "}") + `, "klink_egdi":"fixture-egdi"}`)
	clear := fixture(t, "clear-playback.json")
	search := fixture(t, "search-response.json")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case protocol.PathRegister:
			s.registers++
			if s.registerFail {
				http.Error(w, "registration unavailable", http.StatusServiceUnavailable)
				return
			}
			w.Header().Add("Set-Cookie", "ttreq=fixture-ticket; Path=/")
			_, _ = w.Write(reg)
		case protocol.PathPlayback:
			s.playbacks++
			if r.Header.Get("Content-Encoding") == "gzip" {
				s.singleCalls++
				if s.singleUnavailable {
					http.NotFound(w, r)
					return
				}
			} else {
				s.legacyCalls++
			}
			if s.registers <= s.rejectPlaybackFor {
				_, _ = w.Write([]byte(`{"code":110001,"message":"未知异常"}`))
				return
			}
			if s.registers <= s.emptyFor {
				return
			}
			_, _ = w.Write(clear)
		case protocol.PathPlaybackDynamic:
			s.dynamicCalls++
			if len(s.dynamicResponse) > 0 {
				_, _ = w.Write(s.dynamicResponse)
				return
			}
			http.NotFound(w, r)
		case protocol.PathPlaybackV5:
			s.multiCalls++
			http.NotFound(w, r)
		case protocol.PathVideoTab:
			s.videoTabCalls++
			http.NotFound(w, r)
		case protocol.PathSearch:
			if s.searchErr {
				return
			}
			if s.rejectSearchCode {
				_, _ = w.Write([]byte(`{"code":110001,"message":"未知异常"}`))
				return
			}
			if s.registers <= s.rejectFor {
				_, _ = w.Write([]byte(`{"BaseResp":{"StatusCode":263175}}`))
				return
			}
			_, _ = w.Write(search)
		default:
			http.NotFound(w, r)
		}
	})
}

// syncLog 是可并发写入的 Logger。
type syncLog struct {
	mu    sync.Mutex
	lines []string
}

func (l *syncLog) Printf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
}

func resetClient(t *testing.T, h http.Handler, resets *int) (*sdk.Client, *syncLog) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	logs := &syncLog{}
	client, err := sdk.NewClient(sdk.Options{
		Transport: httptransport.New(), ProfileStore: memstore.New(),
		APIOrigin: srv.URL, RegisterOrigin: srv.URL, ActivationOrigin: srv.URL, DistributionOrigin: srv.URL,
		Logger: logs, DeviceResets: resets,
		Clock: func() time.Time { return time.UnixMilli(1_700_000_000_123).UTC() },
	})
	if err != nil {
		t.Fatal(err)
	}
	return client, logs
}

func TestResolvePlaybackUsesDynamicAfterSingleRouteUnavailable(t *testing.T) {
	const episodeID = "7100000000000401"
	videoModel := map[string]any{
		"status":         10,
		"video_id":       "dynamic-route-video",
		"media_type":     "video",
		"video_duration": 18,
		"video_list": []any{
			map[string]any{
				"main_url": "https://media.invalid/dynamic-route.mp4",
				"video_meta": map[string]any{
					"definition": "720p",
					"codec_type": "h264",
					"vwidth":     1280,
					"vheight":    720,
					"bitrate":    900000,
				},
			},
		},
	}
	dynamicResponse, err := json.Marshal(map[string]any{
		"code": 0,
		"data": map[string]any{
			"1": map[string]any{
				episodeID: map[string]any{"video_model": videoModel},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	server := &devicePerRequest{
		singleUnavailable: true,
		dynamicResponse:   dynamicResponse,
	}
	client, _ := resetClient(t, server.handler(t), sdk.Int(0))
	playback, err := client.ResolvePlayback(context.Background(), episodeID, sdk.PlaybackOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if playback == nil || playback.VideoID != "dynamic-route-video" || len(playback.Streams) != 1 {
		t.Fatalf("playback = %+v", playback)
	}
	if server.videoTabCalls != 1 || server.singleCalls != 1 || server.dynamicCalls != 1 {
		t.Fatalf("route counts: video_tab=%d single=%d dynamic=%d", server.videoTabCalls, server.singleCalls, server.dynamicCalls)
	}
	if server.multiCalls != 0 || server.legacyCalls != 0 {
		t.Fatalf("playback should stop after Dynamic success: multi=%d legacy=%d", server.multiCalls, server.legacyCalls)
	}
}

func TestEmptyPlaybackMovesToFreshDevice(t *testing.T) {
	s := &devicePerRequest{emptyFor: 1}
	client, logs := resetClient(t, s.handler(t), nil)
	pb, err := client.ResolvePlayback(context.Background(), "7100000000000201", sdk.PlaybackOptions{})
	if err != nil || pb == nil {
		t.Fatalf("pb = %v err = %v", pb, err)
	}
	if s.registers != 2 || s.playbacks != 4 || s.singleCalls != 3 || s.multiCalls != 1 || s.videoTabCalls != 2 || s.legacyCalls != 1 {
		t.Fatalf("registers=%d playback=%d single=%d multi=%d video_tab=%d legacy=%d",
			s.registers, s.playbacks, s.singleCalls, s.multiCalls, s.videoTabCalls, s.legacyCalls)
	}
	if !strings.Contains(strings.Join(logs.lines, "\n"), "registering a new one") {
		t.Fatalf("reset not logged: %q", logs.lines)
	}
}

func TestPlaybackCode110001MovesToFreshDevice(t *testing.T) {
	s := &devicePerRequest{rejectPlaybackFor: 1}
	client, logs := resetClient(t, s.handler(t), nil)

	pb, err := client.ResolvePlayback(context.Background(), "7100000000000201", sdk.PlaybackOptions{})
	if err != nil || pb == nil {
		t.Fatalf("pb = %v err = %v", pb, err)
	}
	if s.registers != 2 || s.playbacks < 2 {
		t.Fatalf("registers=%d playback calls=%d; want a single profile rotation and a successful retry", s.registers, s.playbacks)
	}
	if !strings.Contains(strings.Join(logs.lines, "\n"), "registering a new one") {
		t.Fatalf("identity rotation not logged: %q", logs.lines)
	}
}

func TestPlaybackCode110001RotationIsBounded(t *testing.T) {
	s := &devicePerRequest{rejectPlaybackFor: 99}
	client, _ := resetClient(t, s.handler(t), nil)

	_, err := client.ResolvePlayback(context.Background(), "7100000000000201", sdk.PlaybackOptions{})
	var code *sdk.CodeError
	if !errors.As(err, &code) || code.Code != 110001 {
		t.Fatalf("err = %v; want final CodeError 110001", err)
	}
	if s.registers != 3 || s.playbacks < 3 {
		t.Fatalf("registers=%d playback calls=%d; want initial profile + 2 configured rotations", s.registers, s.playbacks)
	}
}

func TestPlaybackCode110001DoesNotRotateWhenDisabled(t *testing.T) {
	s := &devicePerRequest{rejectPlaybackFor: 99}
	client, _ := resetClient(t, s.handler(t), sdk.Int(0))

	_, err := client.ResolvePlayback(context.Background(), "7100000000000201", sdk.PlaybackOptions{})
	var code *sdk.CodeError
	if !errors.As(err, &code) || code.Code != 110001 || s.registers != 1 || s.playbacks < 1 {
		t.Fatalf("err=%v registers=%d playback calls=%d; want no rotation", err, s.registers, s.playbacks)
	}
}

func TestCode110001OutsidePlaybackDoesNotRotateIdentity(t *testing.T) {
	s := &devicePerRequest{rejectSearchCode: true}
	client, _ := resetClient(t, s.handler(t), nil)

	_, err := client.Search(context.Background(), "短剧", sdk.SearchOptions{})
	var code *sdk.CodeError
	if !errors.As(err, &code) || code.Code != 110001 || s.registers != 1 {
		t.Fatalf("err=%v registers=%d; want same identity for non-playback business errors", err, s.registers)
	}
}

func TestEmptyPlaybackGivesUpAfterDefaultResets(t *testing.T) {
	s := &devicePerRequest{emptyFor: 99}
	client, _ := resetClient(t, s.handler(t), nil)
	_, err := client.ResolvePlayback(context.Background(), "7100000000000201", sdk.PlaybackOptions{})
	if !errors.Is(err, sdk.ErrAnonymousLimited) {
		t.Fatalf("err = %v", err)
	}
	if s.registers != 3 || s.playbacks != 9 || s.singleCalls != 6 || s.multiCalls != 3 || s.videoTabCalls != 3 || s.legacyCalls != 3 {
		t.Fatalf("registers=%d playback=%d single=%d multi=%d video_tab=%d legacy=%d",
			s.registers, s.playbacks, s.singleCalls, s.multiCalls, s.videoTabCalls, s.legacyCalls)
	}
}

func TestZeroDeviceResetsDisablesRecovery(t *testing.T) {
	s := &devicePerRequest{emptyFor: 1}
	client, _ := resetClient(t, s.handler(t), sdk.Int(0))
	_, err := client.ResolvePlayback(context.Background(), "7100000000000201", sdk.PlaybackOptions{})
	if !errors.Is(err, sdk.ErrAnonymousLimited) || s.registers != 1 {
		t.Fatalf("err = %v registers = %d", err, s.registers)
	}
}

func TestEmptyReadOutsidePlaybackKeepsDevice(t *testing.T) {
	s := &devicePerRequest{searchErr: true}
	client, _ := resetClient(t, s.handler(t), nil)
	_, err := client.Search(context.Background(), "短剧", sdk.SearchOptions{})
	if !errors.Is(err, sdk.ErrAnonymousLimited) || s.registers != 1 {
		t.Fatalf("err = %v registers = %d", err, s.registers)
	}
}

func TestRejectedDeviceIsReplacedOnAnyRead(t *testing.T) {
	s := &devicePerRequest{rejectFor: 1}
	client, _ := resetClient(t, s.handler(t), nil)
	if _, err := client.Search(context.Background(), "短剧", sdk.SearchOptions{}); err != nil {
		t.Fatal(err)
	}
	if s.registers != 2 {
		t.Fatalf("registers = %d", s.registers)
	}
}

func TestManualResetRestoresPreviousProfileWhenRegistrationFails(t *testing.T) {
	s := &devicePerRequest{}
	srv := httptest.NewServer(s.handler(t))
	t.Cleanup(srv.Close)
	store := memstore.New()
	client, err := sdk.NewClient(sdk.Options{
		Transport: httptransport.New(), ProfileStore: store,
		APIOrigin: srv.URL, RegisterOrigin: srv.URL, ActivationOrigin: srv.URL, DistributionOrigin: srv.URL,
		DeviceResets: sdk.Int(0),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Search(context.Background(), "短剧", sdk.SearchOptions{}); err != nil {
		t.Fatal(err)
	}
	before, err := store.Load(context.Background())
	if err != nil || before == nil || before.DeviceID == "" {
		t.Fatalf("initial profile = %#v, err = %v", before, err)
	}

	s.mu.Lock()
	s.registerFail = true
	s.mu.Unlock()
	if err := client.ResetDevice(context.Background()); err == nil {
		t.Fatal("ResetDevice succeeded despite registration failure")
	}
	after, err := store.Load(context.Background())
	if err != nil || after == nil {
		t.Fatalf("previous profile was not restored: profile=%#v err=%v", after, err)
	}
	if after.DeviceID != before.DeviceID || after.InstallID != before.InstallID {
		t.Fatalf("profile changed after failed reset: before=(%s,%s) after=(%s,%s)",
			before.DeviceID, before.InstallID, after.DeviceID, after.InstallID)
	}
}

func TestConcurrentFailuresRegisterOneDevice(t *testing.T) {
	s := &devicePerRequest{emptyFor: 1}
	client, _ := resetClient(t, s.handler(t), nil)
	// 先注册第一台设备，让并发调用都从同一台设备出发。
	if _, err := client.Search(context.Background(), "短剧", sdk.SearchOptions{}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := client.ResolvePlayback(context.Background(), "7100000000000201", sdk.PlaybackOptions{})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if s.registers != 2 {
		t.Fatalf("registers = %d, want 2", s.registers)
	}
}
