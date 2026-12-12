package sdk

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/beilunyang/openhongguo/internal/protocol"
	"github.com/beilunyang/openhongguo/sdk/model"
)

type miniReelTestTransport struct {
	mu            sync.Mutex
	registrations int
	activations   int
}

func (t *miniReelTestTransport) Do(ctx context.Context, req *Request) (*Response, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	switch {
	case strings.HasSuffix(u.Path, "/service/2/device_register/"):
		t.registrations++
		body := fmt.Sprintf(
			"{\"device_id_str\":\"mini-device-%d\",\"install_id_str\":\"mini-install-%d\",\"klink_egdi\":\"mini-egdi-%d\"}",
			t.registrations, t.registrations, t.registrations,
		)
		return &Response{
			StatusCode: 200,
			Headers:    map[string]string{"Content-Type": "application/json"},
			Body:       []byte(body),
		}, nil
	case strings.HasSuffix(u.Path, "/service/2/app_alert_check/"):
		t.activations++
		return &Response{StatusCode: 200, Body: []byte("{}")}, nil
	default:
		return nil, fmt.Errorf("unexpected MiniReel test request path %q", u.Path)
	}
}

func (t *miniReelTestTransport) counts() (int, int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.registrations, t.activations
}

func TestOverlayMiniReelProfileDoesNotReuseCatalogCookies(t *testing.T) {
	shared := &DeviceProfile{
		DeviceID: "catalog-device", InstallID: "catalog-install",
		TTReq: "catalog-ttreq", StoreRegion: "cn", StoreRegionSrc: "source",
	}
	identity := protocol.MiniReelIdentity{DeviceID: "mini-device", InstallID: "mini-install", KlinkEGDI: "mini-egdi"}
	got := overlayMiniReelProfile(shared, identity)
	if got.TTReq != "" || got.StoreRegion != "" || got.StoreRegionSrc != "" {
		t.Fatalf("MiniReel profile retained catalog cookies: %+v", got)
	}
	if shared.TTReq != "catalog-ttreq" || shared.StoreRegion != "cn" || shared.StoreRegionSrc != "source" {
		t.Fatalf("shared catalog profile was mutated: %+v", shared)
	}
}

func TestPlaybackTicketMatchesTicketEmbeddedInSignedQuery(t *testing.T) {
	const signedTicket = int64(1_800_000_000_999)
	if got := playbackTicketFromQuery("_rticket=1800000000999&aid=1967", 1_800_000_000_123); got != signedTicket {
		t.Fatalf("header ticket = %d, want signed query ticket %d", got, signedTicket)
	}
	if got := playbackTicketFromQuery("aid=1967", 1_800_000_000_123); got != 1_800_000_000_123 {
		t.Fatalf("fallback ticket = %d", got)
	}
}

func TestMiniReelIdentityCacheTTLAndCatalogIsolation(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	transport := &miniReelTestTransport{}
	c := &Client{
		transport:              transport,
		authProvider:           AnonymousProvider{},
		clock:                  func() time.Time { return now },
		activationOrigin:       "https://activation.test",
		miniReelRegisterOrigin: "https://mini.test",
		device:                 model.DefaultDevice,
		retryAttempts:          1,
	}
	shared := &DeviceProfile{
		DeviceID: "catalog-device", InstallID: "catalog-install",
		CDID: "catalog-cdid", OpenUDID: "catalog-openudid",
		ClientUDID: "catalog-client", KlinkEGDI: "catalog-egdi",
	}

	first, generation, err := c.playbackIdentityProfile(context.Background(), shared, false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if generation != 1 || first.DeviceID != "mini-device-1" || first.InstallID != "mini-install-1" {
		t.Fatalf("first playback identity = %+v generation=%d", first, generation)
	}
	second, generation2, err := c.playbackIdentityProfile(context.Background(), shared, false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if generation2 != generation || second.DeviceID != first.DeviceID {
		t.Fatalf("cache miss before TTL: generations=%d/%d", generation, generation2)
	}
	if shared.DeviceID != "catalog-device" || shared.InstallID != "catalog-install" || shared.CDID != "catalog-cdid" {
		t.Fatalf("shared catalog profile mutated: %+v", shared)
	}

	now = now.Add(3 * time.Hour)
	expired, generation3, err := c.playbackIdentityProfile(context.Background(), shared, false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if generation3 != 2 || expired.DeviceID != "mini-device-2" {
		t.Fatalf("expired identity=%+v generation=%d", expired, generation3)
	}
	registers, activations := transport.counts()
	if registers != 2 || activations != 2 {
		t.Fatalf("registration/activation counts=%d/%d", registers, activations)
	}
}

func TestMiniReelConcurrentRefreshRegistersOnlyOncePerGeneration(t *testing.T) {
	transport := &miniReelTestTransport{}
	c := &Client{
		transport:              transport,
		authProvider:           AnonymousProvider{},
		clock:                  func() time.Time { return time.Unix(1_800_000_000, 0).UTC() },
		activationOrigin:       "https://activation.test",
		miniReelRegisterOrigin: "https://mini.test",
		device:                 model.DefaultDevice,
		retryAttempts:          1,
	}
	shared := &DeviceProfile{DeviceID: "catalog-device", InstallID: "catalog-install", CDID: "catalog-cdid"}
	_, failedGeneration, err := c.playbackIdentityProfile(context.Background(), shared, false, 0)
	if err != nil {
		t.Fatal(err)
	}

	const workers = 24
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, generation, err := c.playbackIdentityProfile(context.Background(), shared, true, failedGeneration)
			if err != nil {
				errs <- err
				return
			}
			if generation != failedGeneration+1 || p.DeviceID != "mini-device-2" {
				errs <- fmt.Errorf("refresh result generation=%d profile=%+v", generation, p)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	registers, activations := transport.counts()
	if registers != 2 || activations != 2 {
		t.Fatalf("concurrent refresh counts=%d/%d, want 2/2 total", registers, activations)
	}
	if shared.DeviceID != "catalog-device" || shared.CDID != "catalog-cdid" {
		t.Fatalf("shared catalog profile mutated: %+v", shared)
	}
}
