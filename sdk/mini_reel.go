package sdk

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/beilunyang/openhongguo/internal/protocol"
)

const (
	defaultMiniReelRegisterOrigin = "https://log5-applog-lq.fqnovel.com"
	miniReelIdentityTTL           = 2 * time.Hour
)

// playbackIdentityProfile returns a playback-only profile. The shared profile
// remains the fallback for catalog APIs and for registration failures.
func (c *Client) playbackIdentityProfile(ctx context.Context, shared *DeviceProfile, force bool, failedGeneration uint64) (*DeviceProfile, uint64, error) {
	c.miniReelMu.Lock()
	defer c.miniReelMu.Unlock()

	now := c.clock()
	valid := c.miniReelIdentity.DeviceID != "" &&
		c.miniReelIdentity.InstallID != "" &&
		now.Before(c.miniReelExpires)
	if valid && (!force || c.miniReelGeneration != failedGeneration) {
		return overlayMiniReelProfile(shared, c.miniReelIdentity), c.miniReelGeneration, nil
	}

	identity, err := c.registerMiniReelIdentity(ctx, shared)
	if err != nil {
		if valid {
			return overlayMiniReelProfile(shared, c.miniReelIdentity), c.miniReelGeneration, err
		}
		return nil, c.miniReelGeneration, err
	}
	c.miniReelIdentity = identity
	c.miniReelExpires = now.Add(miniReelIdentityTTL)
	c.miniReelGeneration++
	return overlayMiniReelProfile(shared, identity), c.miniReelGeneration, nil
}

func overlayMiniReelProfile(shared *DeviceProfile, identity protocol.MiniReelIdentity) *DeviceProfile {
	p := cloneDeviceProfile(shared)
	if p == nil {
		p = &DeviceProfile{}
	}
	p.DeviceID = identity.DeviceID
	p.InstallID = identity.InstallID
	p.CDID = identity.CDID
	p.OpenUDID = identity.OpenUDID
	p.ClientUDID = identity.ClientUDID
	p.KlinkEGDI = identity.KlinkEGDI
	// MiniReel IDs belong to a separate registration flow. Never pair them with
	// the catalog profile's ttreq/store-region cookie values.
	p.TTReq = ""
	p.StoreRegion = ""
	p.StoreRegionSrc = ""
	// Keep catalog cookies/profile persistence separate. These are request-local
	// playback values only; no ProfileStore.Save is performed on this clone.
	return p
}

func (c *Client) registerMiniReelIdentity(ctx context.Context, shared *DeviceProfile) (protocol.MiniReelIdentity, error) {
	if err := ctx.Err(); err != nil {
		return protocol.MiniReelIdentity{}, err
	}
	if c.miniReelRegisterOrigin == "" {
		return protocol.MiniReelIdentity{}, errors.New("MiniReel registration disabled for custom origins")
	}
	local, err := NewAnonymousDeviceProfile(rand.Reader, c.clock)
	if err != nil {
		return protocol.MiniReelIdentity{}, fmt.Errorf("generate MiniReel identity: %w", err)
	}
	device := c.deviceOf(shared)
	local.Device = &device
	var seed [32]byte
	if _, err := rand.Read(seed[:]); err != nil {
		return protocol.MiniReelIdentity{}, fmt.Errorf("generate MiniReel encryption seed: %w", err)
	}
	req, err := protocol.BuildMiniReelRegisterRequest(protocol.MiniReelIdentity{
		CDID: local.CDID, OpenUDID: local.OpenUDID, ClientUDID: local.ClientUDID, Device: device,
	}, c.clock(), seed[:], uint16(c.randomInt31()))
	if err != nil {
		return protocol.MiniReelIdentity{}, err
	}
	registerCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	raw, _, err := c.doRaw(registerCtx, "POST", c.miniReelRegisterOrigin+"/service/2/device_register/?"+req.Query, req.Headers, req.Body)
	if err != nil {
		return protocol.MiniReelIdentity{}, fmt.Errorf("MiniReel device registration request failed: %w", err)
	}
	registered, err := protocol.ParseMiniReelRegisterResponse(raw)
	if err != nil {
		return protocol.MiniReelIdentity{}, fmt.Errorf("MiniReel device registration response invalid: %w", err)
	}
	if registered.DeviceID == "" || registered.InstallID == "" || registered.DeviceID == "0" || registered.InstallID == "0" {
		return protocol.MiniReelIdentity{}, errors.New("MiniReel registration returned no usable identity")
	}
	identity := protocol.MiniReelIdentity{
		DeviceID: registered.DeviceID, InstallID: registered.InstallID,
		CDID: local.CDID, OpenUDID: local.OpenUDID, ClientUDID: local.ClientUDID,
		KlinkEGDI: registered.KlinkEGDI, Device: device,
	}
	c.activateMiniReelIdentity(ctx, identity)
	return identity, nil
}

func (c *Client) activateMiniReelIdentity(ctx context.Context, identity protocol.MiniReelIdentity) {
	// Activation is best effort, as in the reference implementation. A failure
	// does not discard a successfully registered playback identity.
	q := url.Values{
		"aid":             {protocol.AID},
		"app_name":        {protocol.AppName},
		"channel":         {identity.Device.OrDefault().Channel},
		"device_id":       {identity.DeviceID},
		"iid":             {identity.InstallID},
		"device_platform": {protocol.DevicePlatform},
		"os":              {"android"},
		"version_code":    {strconv.Itoa(protocol.PlaybackVersionCode)},
		"version_name":    {protocol.PlaybackVersionName},
		"_rticket":        {strconv.FormatInt(c.clock().UnixMilli(), 10)},
	}
	d := identity.Device.OrDefault()
	request := &Request{
		Method: "GET",
		URL:    c.activationOrigin + "/service/2/app_alert_check/?" + q.Encode(),
		Headers: map[string]string{
			"User-Agent": protocol.PlaybackUserAgent(d),
			"Accept":     "application/json",
		},
	}
	actCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	resp, err := c.transport.Do(actCtx, request)
	if c.logger != nil {
		if err != nil || resp == nil {
			c.logger.Printf("mini_reel_activation result=failed error_type=%T", err)
		} else {
			c.logger.Printf("mini_reel_activation status=%d response_bytes=%d", resp.StatusCode, len(resp.Body))
		}
	}
}

func shouldRefreshMiniReel(err error) bool {
	if errors.Is(err, ErrAnonymousLimited) {
		return true
	}
	var code *CodeError
	return errors.As(err, &code) && code.Code == 110001
}

func (c *Client) isMiniReelProfile(profile *DeviceProfile) bool {
	if profile == nil {
		return false
	}
	c.miniReelMu.Lock()
	defer c.miniReelMu.Unlock()
	return c.miniReelGeneration > 0 &&
		c.miniReelIdentity.DeviceID != "" &&
		profile.DeviceID == c.miniReelIdentity.DeviceID &&
		profile.InstallID == c.miniReelIdentity.InstallID
}

// invalidateMiniReelIdentity prevents a shared-profile reset from reusing the
// playback identity that just failed. It never mutates the catalog profile.
func (c *Client) invalidateMiniReelIdentity() {
	c.miniReelMu.Lock()
	defer c.miniReelMu.Unlock()
	if c.miniReelIdentity.DeviceID != "" || c.miniReelIdentity.InstallID != "" {
		c.miniReelGeneration++
	}
	c.miniReelIdentity = protocol.MiniReelIdentity{}
	c.miniReelExpires = time.Time{}
}
