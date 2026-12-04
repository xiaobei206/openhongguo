package sdk_test

import (
	"context"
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

const (
	miniReelRouteEmptySingle  = "empty-single"
	miniReelRouteBusinessCode = "business-code"
	miniReelRouteGlobalReset  = "global-reset"
)

type miniReelPlaybackFixture struct {
	mu sync.Mutex

	mode                string
	normalRegistrations int
	miniRegistrations   int
	videoTabCalls       int
	singleCalls         int
	dynamicCalls        int
	multiCalls          int
	legacyCalls         int
}

func (f *miniReelPlaybackFixture) apiHandler(t *testing.T) http.Handler {
	t.Helper()
	register := fixture(t, "register-response.json")
	register = []byte(strings.TrimSuffix(strings.TrimSpace(string(register)), "}") + ", \"klink_egdi\":\"fixture-egdi\"}")
	clear := fixture(t, "clear-playback.json")
	search := fixture(t, "search-response.json")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")

		switch r.URL.Path {
		case protocol.PathRegister:
			f.normalRegistrations++
			w.Header().Add("Set-Cookie", "ttreq=fixture-ticket; Path=/")
			_, _ = w.Write(register)
		case protocol.PathSearch:
			_, _ = w.Write(search)
		case protocol.PathVideoTab:
			f.videoTabCalls++
			deviceID := r.URL.Query().Get("device_id")
			switch f.mode {
			case miniReelRouteBusinessCode:
				if deviceID == "mini-device-1" {
					_, _ = w.Write([]byte("{\"code\":110001,\"message\":\"未知异常\"}"))
					return
				}
				_, _ = w.Write(clear)
			case miniReelRouteGlobalReset:
				if deviceID != "mini-device-3" {
					_, _ = w.Write([]byte("{\"code\":110001,\"message\":\"未知异常\"}"))
					return
				}
				_, _ = w.Write(clear)
			default:
				http.NotFound(w, r)
			}
		case protocol.PathPlaybackSingle:
			f.singleCalls++
			deviceID := r.URL.Query().Get("device_id")
			if f.mode == miniReelRouteEmptySingle && deviceID == "mini-device-1" {
				// Empty HTTP 200: the caller must refresh MiniReel identity and retry this route.
				return
			}
			_, _ = w.Write(clear)
		case protocol.PathPlaybackDynamic:
			f.dynamicCalls++
			http.NotFound(w, r)
		case protocol.PathPlaybackV5:
			f.multiCalls++
			http.NotFound(w, r)
		case protocol.PathPlayback:
			f.legacyCalls++
			http.NotFound(w, r)
		case "/service/2/app_alert_check/":
			_, _ = w.Write([]byte("{}"))
		default:
			http.NotFound(w, r)
		}
	})
}

func (f *miniReelPlaybackFixture) miniRegisterHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.URL.Path != "/service/2/device_register/" {
			http.NotFound(w, r)
			return
		}
		f.miniRegistrations++
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w,
			"{\"device_id_str\":\"mini-device-%d\",\"install_id_str\":\"mini-install-%d\",\"klink_egdi\":\"mini-egdi-%d\"}",
			f.miniRegistrations, f.miniRegistrations, f.miniRegistrations,
		)
	})
}

func (f *miniReelPlaybackFixture) snapshot() (normalRegs, miniRegs, tab, single, dynamic, multi, legacy int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.normalRegistrations, f.miniRegistrations, f.videoTabCalls, f.singleCalls, f.dynamicCalls, f.multiCalls, f.legacyCalls
}

func newMiniReelRouteClient(t *testing.T, f *miniReelPlaybackFixture, resets int) *sdk.Client {
	t.Helper()
	api := httptest.NewServer(f.apiHandler(t))
	t.Cleanup(api.Close)
	mini := httptest.NewServer(f.miniRegisterHandler())
	t.Cleanup(mini.Close)

	client, err := sdk.NewClient(sdk.Options{
		Transport:              httptransport.New(),
		ProfileStore:           memstore.New(),
		APIOrigin:              api.URL,
		RegisterOrigin:         api.URL,
		ActivationOrigin:       api.URL,
		DistributionOrigin:     api.URL,
		MiniReelRegisterOrigin: mini.URL,
		DeviceResets:           sdk.Int(resets),
		Clock:                  func() time.Time { return time.UnixMilli(1_800_000_000_123).UTC() },
	})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestMiniReelRefreshesIdentityAndRetriesCurrentRouteAfterEmptyResponse(t *testing.T) {
	f := &miniReelPlaybackFixture{mode: miniReelRouteEmptySingle}
	client := newMiniReelRouteClient(t, f, 0)

	playback, err := client.ResolvePlayback(context.Background(), "7100000000000201", sdk.PlaybackOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if playback == nil || len(playback.Streams) == 0 {
		t.Fatalf("playback = %+v", playback)
	}
	normalRegs, miniRegs, tab, single, dynamic, multi, legacy := f.snapshot()
	if normalRegs != 1 || miniRegs != 2 {
		t.Fatalf("normal/MiniReel registrations = %d/%d, want 1/2", normalRegs, miniRegs)
	}
	if tab != 1 || single != 2 || dynamic != 0 || multi != 0 || legacy != 0 {
		t.Fatalf("route counts video_tab=%d single=%d dynamic=%d multi=%d legacy=%d", tab, single, dynamic, multi, legacy)
	}
}

func TestMiniReelRefreshesIdentityOn110001BeforeSharedDeviceRotation(t *testing.T) {
	f := &miniReelPlaybackFixture{mode: miniReelRouteBusinessCode}
	client := newMiniReelRouteClient(t, f, 0)

	playback, err := client.ResolvePlayback(context.Background(), "7100000000000201", sdk.PlaybackOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if playback == nil || len(playback.Streams) == 0 {
		t.Fatalf("playback = %+v", playback)
	}
	normalRegs, miniRegs, tab, single, dynamic, multi, legacy := f.snapshot()
	if normalRegs != 1 || miniRegs != 2 {
		t.Fatalf("normal/MiniReel registrations = %d/%d, want 1/2", normalRegs, miniRegs)
	}
	if tab != 2 || single != 0 || dynamic != 0 || multi != 0 || legacy != 0 {
		t.Fatalf("route counts video_tab=%d single=%d dynamic=%d multi=%d legacy=%d", tab, single, dynamic, multi, legacy)
	}
}

func TestGlobalDeviceRotationInvalidatesRejectedMiniReelIdentity(t *testing.T) {
	f := &miniReelPlaybackFixture{mode: miniReelRouteGlobalReset}
	client := newMiniReelRouteClient(t, f, 1)

	playback, err := client.ResolvePlayback(context.Background(), "7100000000000201", sdk.PlaybackOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if playback == nil || len(playback.Streams) == 0 {
		t.Fatalf("playback = %+v", playback)
	}
	normalRegs, miniRegs, tab, _, _, _, _ := f.snapshot()
	if normalRegs != 2 || miniRegs != 3 {
		t.Fatalf("normal/MiniReel registrations = %d/%d, want 2/3 after one bounded global rotation", normalRegs, miniRegs)
	}
	if tab != 3 {
		t.Fatalf("video_tab calls = %d, want 3 (rejected identity, refreshed identity, post-reset identity)", tab)
	}
}
