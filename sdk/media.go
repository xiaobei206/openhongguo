package sdk

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/beilunyang/openhongguo/internal/drm"
	"github.com/beilunyang/openhongguo/internal/protocol"
	"github.com/beilunyang/openhongguo/internal/protocol/sign"
	"github.com/beilunyang/openhongguo/sdk/model"
)

// PlaybackOptions controls the native playback request profile. ContentType can
// be supplied when playback is resolved without first loading the episode's series.
// DeviceLevel defaults to 3, matching the captured native single-episode flow.
type PlaybackOptions struct {
	ContentType model.ContentType
	DeviceLevel int
}

// ResolvePlayback 加载一集的各清晰度地址、编码和码率。
// 优先使用 V5 手机端协议，空响应或接口不支持时兼容旧播放接口。
// 受保护的模型与 ErrDRMProtected 一起返回，可继续交给 ContentKey。
func (c *Client) ResolvePlayback(ctx context.Context, episodeID string, opts PlaybackOptions) (*model.Playback, error) {
	if !validID(episodeID) {
		return nil, fmt.Errorf("invalid episode ID")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	contentType := opts.ContentType
	if contentType == model.ContentUnknown {
		contentType = c.playbackContentType(episodeID)
	}
	if contentType == model.ContentUnknown {
		contentType = model.ContentShortSeries
	}
	deviceLevel := opts.DeviceLevel
	if deviceLevel <= 0 {
		deviceLevel = 3
	}
	singleBody, err := protocol.PlaybackSingleBodyFor(episodeID, contentType, deviceLevel)
	if err != nil {
		return nil, err
	}
	multiBody, err := protocol.PlaybackV5BodyFor(episodeID, contentType)
	if err != nil {
		return nil, err
	}
	return withFreshDevice(ctx, c, true, func(ctx context.Context) (*model.Playback, error) {
		p, err := c.ensureSearchGuest(ctx)
		if err != nil {
			return nil, err
		}
		c.ensurePlaybackDeviceActivated(ctx, p)
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		// Match the current Core route order: the single-episode video_tab
		// endpoint first, then the native POST route, mixed route and legacy
		// endpoint. Keep the verified V5 signer unchanged.
		var multiErr error
		routes := []struct {
			name    string
			resolve func() (*model.Playback, error)
		}{
			{
				name: "video_tab",
				resolve: func() (*model.Playback, error) {
					raw, routeErr := c.resolveVideoTab(ctx, p, episodeID)
					if routeErr != nil {
						return nil, routeErr
					}
					result, parseErr := protocol.ParsePlayback(raw, episodeID)
					if parseErr != nil {
						return nil, &playbackModelError{cause: parseErr}
					}
					return result, nil
				},
			},
			{
				name: "single",
				resolve: func() (*model.Playback, error) {
					return c.resolvePlaybackV5Model(ctx, p, protocol.PathPlaybackSingle, singleBody, episodeID)
				},
			},
			{
				name: "multi",
				resolve: func() (*model.Playback, error) {
					result, routeErr := c.resolvePlaybackV5Model(ctx, p, protocol.PathPlaybackV5, multiBody, episodeID)
					multiErr = routeErr
					return result, routeErr
				},
			},
			{
				name: "legacy",
				resolve: func() (*model.Playback, error) {
					legacyBody, bodyErr := protocol.PlaybackBody(episodeID)
					if bodyErr != nil {
						return nil, bodyErr
					}
					ticket := c.clock().UnixMilli()
					query, headers := sign.SignPlaybackPOST(protocol.PathPlayback, protocol.DeviceQueryPairs(c.identity(p)), ticket, p.DeviceID, protocol.VersionName, legacyBody, nil)
					raw, _, legacyErr := c.doRaw(ctx, "POST", c.apiOrigin+protocol.PathPlayback+"?"+query, anonymousHeaders(c, p, ticket, headers), legacyBody)
					if legacyErr != nil {
						if playbackRouteUnavailable(legacyErr) && multiErr != nil {
							return nil, multiErr
						}
						return nil, legacyErr
					}
					result, parseErr := protocol.ParsePlayback(raw, episodeID)
					if parseErr != nil {
						return nil, &playbackModelError{cause: parseErr}
					}
					return result, nil
				},
			},
		}

		var lastErr error
		for i, route := range routes {
			playback, routeErr := route.resolve()
			if routeErr == nil {
				if playback.Protected {
					return playback, ErrDRMProtected
				}
				return playback, nil
			}
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, ctxErr
			}
			if !playbackCanFallback(routeErr) {
				return nil, routeErr
			}
			lastErr = routeErr
			if c.logger != nil && i+1 < len(routes) {
				c.logger.Printf("playback fallback from=%s to=%s reason=%s", route.name, routes[i+1].name, playbackFallbackReason(routeErr))
			}
		}
		if lastErr == nil {
			lastErr = ErrAnonymousLimited
		}
		return nil, lastErr
	})
}

type playbackModelError struct {
	cause error
}

func (e *playbackModelError) Error() string {
	return "playback model unavailable: " + e.cause.Error()
}

func (e *playbackModelError) Unwrap() error {
	return e.cause
}

// resolvePlaybackV5Model signs, sends and parses a V5 route. Parsing errors
// are marked separately so the caller can try another route for unusable data.
func (c *Client) resolvePlaybackV5Model(ctx context.Context, p *DeviceProfile, path string, body []byte, episodeID string) (*model.Playback, error) {
	raw, err := c.resolvePlaybackV5Route(ctx, p, path, body)
	if err != nil {
		return nil, err
	}
	playback, err := protocol.ParsePlayback(raw, episodeID)
	if err != nil {
		return nil, &playbackModelError{cause: err}
	}
	return playback, nil
}

// resolvePlaybackV5Route signs and sends one compressed V5 route. Empty 200
// responses are retried once on the same identity before the caller advances
// to the next route.
func (c *Client) resolvePlaybackV5Route(ctx context.Context, p *DeviceProfile, path string, body []byte) ([]byte, error) {
	for attempt := 0; attempt < 2; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		ticket := c.clock().UnixMilli()
		query, headers, err := c.playbackSigner.Sign(protocol.PlaybackV5Pairs(c.identity(p)), ticket, body, nil)
		if err != nil {
			return nil, err
		}
		headers = anonymousHeaders(c, p, ticket, headers)
		headers["User-Agent"] = protocol.PlaybackUserAgent(c.deviceOf(p))
		headers["Accept"] = "application/json; charset=utf-8,application/x-protobuf"
		headers["x-ss-req-ticket"] = fmt.Sprint(ticket)
		headers["sdk-version"] = "2"
		headers["passport-sdk-version"] = "5051452"
		headers["x-vc-bdturing-sdk-version"] = "4.0.3.cn"
		if p.StoreRegion != "" {
			headers["x-tt-store-region"] = p.StoreRegion
		}
		if p.StoreRegionSrc != "" {
			headers["x-tt-store-region-src"] = p.StoreRegionSrc
		}
		headers["x-xs-from-web"] = "0"
		headers["Content-Encoding"] = "gzip"
		raw, _, err := c.doRaw(ctx, "POST", c.apiOrigin+path+"?"+query, headers, body)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		if !errors.Is(err, ErrAnonymousLimited) || attempt == 1 {
			return raw, err
		}
		if c.logger != nil {
			c.logger.Printf("playback route_empty_retry path=%s attempt=%d/2", path, attempt+1)
		}
		if err := sleepContext(ctx, 300*time.Millisecond); err != nil {
			return nil, err
		}
	}
	return nil, ErrAnonymousLimited
}

func playbackCanFallback(err error) bool {
	var modelErr *playbackModelError
	return errors.Is(err, ErrAnonymousLimited) || playbackRouteUnavailable(err) || errors.As(err, &modelErr)
}

func playbackFallbackReason(err error) string {
	if errors.Is(err, ErrAnonymousLimited) {
		return "http_success_empty_body"
	}
	if playbackRouteUnavailable(err) {
		return "route_unavailable"
	}
	var modelErr *playbackModelError
	if errors.As(err, &modelErr) {
		return "playback_model_unavailable"
	}
	return "other"
}
func playbackRouteUnavailable(err error) bool {
	var api *APIError
	return errors.As(err, &api) && (api.HTTPStatus == 404 || api.HTTPStatus == 405)
}

// resolveVideoTab asks the bodyless video_tab route for the episode model.
// It is the preferred single-episode route, with a host failover for empty or unavailable responses.
func (c *Client) resolveVideoTab(ctx context.Context, p *DeviceProfile, episodeID string) ([]byte, error) {
	// []byte{} means MD5(empty) to PlaybackV5Signer. nil means a 16-byte zero
	// digest and is not equivalent. The actual GET remains bodyless.
	origins := []string{c.apiOrigin}
	if c.apiOrigin == defaultAPIOrigin {
		origins = []string{c.apiOrigin, "https://api5-normal-sinfonlineb.fqnovel.com"}
	}
	var lastErr error
	for index, origin := range origins {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		query, signed, err := c.playbackSigner.Sign(
			protocol.VideoTabPairs(episodeID, c.identity(p)), c.clock().UnixMilli(), nil, nil,
		)
		if err != nil {
			return nil, err
		}
		// Empty bytes are signing input only; these are POST-only headers.
		delete(signed, "x-ss-stub")
		delete(signed, "Content-Type")
		delete(signed, "Content-Encoding")
		headers := map[string]string{
			"User-Agent": protocol.PlaybackUserAgent(c.deviceOf(p)),
			"Accept":     "application/json; charset=utf-8",
		}
		for name, value := range signed {
			headers[name] = value
		}
		if c.logger != nil {
			c.logger.Printf("playback video_tab attempt=%d/%d host=%s signer=v5 profile=shared-device body=none signing_digest=md5(empty)",
				index+1, len(origins), origin)
		}
		raw, _, err := c.doRaw(ctx, "GET", origin+protocol.PathVideoTab+"?"+query, headers, nil)
		if err == nil && len(raw) > 0 {
			return raw, nil
		}
		lastErr = err
		if err != nil && !errors.Is(err, ErrAnonymousLimited) && !playbackRouteUnavailable(err) {
			return nil, err
		}
	}
	if lastErr == nil {
		lastErr = ErrAnonymousLimited
	}
	return nil, lastErr
}

// ContentKey 从播放模型算出加密分集的内容密钥。
// 播放模型就是 ResolvePlayback 连同 ErrDRMProtected 一起返回的那个。这是纯本地计算：
// 按官方播放器的方式从模型的 KeyMaterial 解包出密钥，不再发出任何请求。
// 模型的所有流共用这个密钥（同一集的每种清晰度都带有相同的 spade_a 和 kid，
// 2026-10-24 观察）。
//
// 未加密的模型返回 ErrNotProtected；当前版本无法解包的密钥材料返回
// ErrDRMProtected。
func ContentKey(pb *model.Playback) (model.ContentKey, error) {
	if pb == nil {
		return model.ContentKey{}, fmt.Errorf("playback model is missing")
	}
	if !pb.Protected {
		return model.ContentKey{}, ErrNotProtected
	}
	k, err := drm.Derive(pb.KeyMaterial)
	if err != nil {
		return model.ContentKey{}, fmt.Errorf("%w: %v", ErrDRMProtected, err)
	}
	return model.ContentKey{Hex: k.Hex, Version: k.Version}, nil
}
