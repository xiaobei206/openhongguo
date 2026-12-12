package sdk

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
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
		if u.Query().Get("version_code") != "74332" || u.Query().Get("version_name") != "7.4.3.32" {
			return nil, fmt.Errorf("MiniReel activation version mismatch: %s", u.RawQuery)
		}
		if !strings.Contains(req.Headers["User-Agent"], "/74332 ") {
			return nil, fmt.Errorf("MiniReel activation User-Agent version mismatch: %q", req.Headers["User-Agent"])
		}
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

type heartbeatRaceStore struct {
	mu      sync.Mutex
	profile *DeviceProfile
}

func (s *heartbeatRaceStore) Load(context.Context) (*DeviceProfile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.profile == nil {
		return nil, ErrProfileNotFound
	}
	return cloneDeviceProfile(s.profile), nil
}
func (s *heartbeatRaceStore) Save(_ context.Context, p *DeviceProfile) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.profile = cloneDeviceProfile(p)
	return nil
}
func (s *heartbeatRaceStore) Reset(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.profile = nil
	return nil
}

type heartbeatRaceTransport struct {
	calls            atomic.Int32
	heartbeatStarted chan struct{}
	releaseHeartbeat chan struct{}
}

func (t *heartbeatRaceTransport) Do(ctx context.Context, req *Request) (*Response, error) {
	if t.calls.Add(1) == 1 {
		close(t.heartbeatStarted)
		select {
		case <-t.releaseHeartbeat:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return &Response{StatusCode: 200, Body: []byte(`{"device_id_str":"old-device","install_id_str":"old-install","klink_egdi":"old-egdi"}`)}, nil
	}
	return &Response{StatusCode: 200, Body: []byte(`{"device_id_str":"new-device","install_id_str":"new-install","klink_egdi":"new-egdi"}`)}, nil
}

func TestStaleHeartbeatCannotOverwriteResetDevice(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	device := model.DefaultDevice
	store := &heartbeatRaceStore{profile: &DeviceProfile{
		DeviceID: "old-device", InstallID: "old-install", CDID: "old-cdid", ReqID: "old-req",
		OpenUDID: "old-openudid", ClientUDID: "old-client", LastDeviceHeartbeatAt: now.Add(-7 * time.Hour).UnixMilli(),
		Device: &device,
	}}
	transport := &heartbeatRaceTransport{heartbeatStarted: make(chan struct{}), releaseHeartbeat: make(chan struct{})}
	c, err := NewClient(Options{
		Transport: transport, ProfileStore: store,
		Clock:     func() time.Time { return now },
		APIOrigin: "https://api.test", RegisterOrigin: "https://register.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := store.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	heartbeatDone := make(chan struct{})
	go func() {
		defer close(heartbeatDone)
		c.ensureDeviceHeartbeat(context.Background(), profile)
	}()
	<-transport.heartbeatStarted
	if err := c.ResetDevice(context.Background()); err != nil {
		t.Fatal(err)
	}
	close(transport.releaseHeartbeat)
	<-heartbeatDone

	final, err := store.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if final.DeviceID != "new-device" || final.InstallID != "new-install" || final.KlinkEGDI != "new-egdi" {
		t.Fatalf("stale heartbeat overwrote reset identity: %+v", final)
	}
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

type fixedErrorTransport struct{ err error }

func (t fixedErrorTransport) Do(context.Context, *Request) (*Response, error) {
	return nil, t.err
}

func TestContextCancellationAndDeadlineAreNotRewritten(t *testing.T) {
	for _, terminalErr := range []error{context.Canceled, context.DeadlineExceeded} {
		t.Run(terminalErr.Error(), func(t *testing.T) {
			store := &heartbeatRaceStore{}
			c, err := NewClient(Options{Transport: fixedErrorTransport{err: terminalErr}, ProfileStore: store})
			if err != nil {
				t.Fatal(err)
			}
			_, _, err = c.doOnce(context.Background(), "GET", "https://api.invalid/test", nil, nil, 0)
			if !errors.Is(err, terminalErr) || errors.Is(err, ErrTransport) {
				t.Fatalf("doOnce error = %v, want unwrapped %v", err, terminalErr)
			}

			remote := newRemoteSigner(fixedErrorTransport{err: terminalErr}, "https://signer.invalid", "")
			_, err = remote.Do(context.Background(), &Request{
				Method: "GET", URL: "https://api.invalid/test",
				Headers: map[string]string{"x-medusa": "needs-signing"},
			})
			if !errors.Is(err, terminalErr) || errors.Is(err, ErrSignerUnavailable) {
				t.Fatalf("remote signer error = %v, want unwrapped %v", err, terminalErr)
			}
		})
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
