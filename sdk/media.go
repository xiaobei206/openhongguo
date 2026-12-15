package sdk

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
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
	dynamicBody, err := protocol.PlaybackDynamicBodyFor(episodeID)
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

		sharedProfile := p
		playbackProfile, miniGeneration, miniErr := c.playbackIdentityProfile(ctx, sharedProfile, false, 0)
		if miniErr != nil {
			if c.logger != nil {
				c.logger.Printf("mini_reel_identity unavailable; using shared playback identity: error_type=%T", miniErr)
			}
			playbackProfile = sharedProfile
		}
		p = playbackProfile
		refreshMiniReelRoute := func(route string, call func() (*model.Playback, error)) (*model.Playback, error) {
			playback, routeErr := call()
			if miniErr != nil || !shouldRefreshMiniReel(routeErr) {
				return playback, routeErr
			}
			refreshed, generation, refreshErr := c.playbackIdentityProfile(ctx, sharedProfile, true, miniGeneration)
			if refreshErr != nil || generation == miniGeneration {
				if c.logger != nil && refreshErr != nil {
					c.logger.Printf("mini_reel_identity refresh failed route=%s error_type=%T", route, refreshErr)
				}
				return playback, routeErr
			}
			p = refreshed
			miniGeneration = generation
			if c.logger != nil {
				c.logger.Printf("mini_reel_identity refreshed route=%s reason=%s", route, playbackFallbackReason(routeErr))
			}
			return call()
		}
		resolveRoutes := func() (*model.Playback, error) {
			// Green Core 1.1.8 promotes the bodyless V5 video_tab route to the
			// first attempt. Keep this endpoint-specific ordering while preserving
			// the existing single, multi-model and legacy fallbacks.
			videoTabPlayback, tabErr := refreshMiniReelRoute("video_tab", func() (*model.Playback, error) {
				tabRaw, err := c.resolveVideoTab(ctx, p, episodeID)
				if err != nil {
					return nil, err
				}
				if len(tabRaw) == 0 {
					return nil, ErrAnonymousLimited
				}
				return c.parsePlaybackWithFallback(ctx, p, tabRaw, episodeID)
			})
			if tabErr == nil && videoTabPlayback != nil {
				if videoTabPlayback.Protected {
					return videoTabPlayback, ErrDRMProtected
				}
				return videoTabPlayback, nil
			}
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, ctxErr
			}
			if tabErr != nil && !playbackCanFallback(tabErr) {
				return nil, tabErr
			}
			if c.logger != nil {
				c.logger.Printf("playback fallback from=videotab to=single reason=%s", playbackFallbackReason(tabErr))
			}

			playback, err := refreshMiniReelRoute("single", func() (*model.Playback, error) {
				return c.resolvePlaybackV5Model(ctx, p, protocol.PathPlaybackSingle, singleBody, episodeID)
			})
			if err != nil {
				if !playbackCanFallback(err) {
					return nil, err
				}
				if c.logger != nil {
					c.logger.Printf("playback fallback from=single to=dynamic reason=%s", playbackFallbackReason(err))
				}
				playback, err = refreshMiniReelRoute("dynamic", func() (*model.Playback, error) {
					return c.resolvePlaybackV5Model(ctx, p, protocol.PathPlaybackDynamic, dynamicBody, episodeID)
				})
				if err != nil {
					if !playbackCanFallback(err) {
						return nil, err
					}
					if c.logger != nil {
						c.logger.Printf("playback fallback from=dynamic to=multi reason=%s", playbackFallbackReason(err))
					}
					playback, err = refreshMiniReelRoute("multi", func() (*model.Playback, error) {
						return c.resolvePlaybackV5Model(ctx, p, protocol.PathPlaybackV5, multiBody, episodeID)
					})
					if err != nil {
						if !playbackCanFallback(err) {
							return nil, err
						}
						multiErr := err
						playback, err = refreshMiniReelRoute("legacy", func() (*model.Playback, error) {
							legacyBody, bodyErr := protocol.PlaybackBody(episodeID)
							if bodyErr != nil {
								return nil, bodyErr
							}
							ticket := c.clock().UnixMilli()
							query, headers := sign.SignPlaybackPOST(protocol.PathPlayback, protocol.DeviceQueryPairs(c.identity(p)), ticket, p.DeviceID, protocol.VersionName, legacyBody, nil)
							raw, _, legacyErr := c.doRaw(ctx, "POST", c.apiOrigin+protocol.PathPlayback+"?"+query, anonymousHeaders(c, p, ticket, headers), legacyBody)
							if ctxErr := ctx.Err(); ctxErr != nil {
								return nil, ctxErr
							}
							if legacyErr != nil {
								if playbackRouteUnavailable(legacyErr) {
									return nil, multiErr
								}
								return nil, legacyErr
							}
							return c.parsePlaybackWithFallback(ctx, p, raw, episodeID)
						})
						if err != nil {
							return nil, err
						}
					}
				}
			}

			if playback.Protected {
				return playback, ErrDRMProtected
			}
			return playback, nil
		}

		return resolveRoutes()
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
	playback, err := c.parsePlaybackWithFallback(ctx, p, raw, episodeID)
	if err != nil {
		return nil, err
	}
	return playback, nil
}

func (c *Client) parsePlaybackWithFallback(ctx context.Context, p *DeviceProfile, raw []byte, episodeID string) (*model.Playback, error) {
	playback, parseErr := protocol.ParsePlayback(raw, episodeID)
	fallbackAPI := protocol.PlaybackFallbackAPI(raw, episodeID)
	if fallbackAPI == "" {
		if parseErr != nil {
			return nil, &playbackModelError{cause: parseErr}
		}
		return playback, nil
	}

	alternate, _ := c.resolvePlaybackFallback(ctx, p, fallbackAPI, episodeID)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if parseErr != nil {
		if alternate != nil {
			return alternate, nil
		}
		return nil, &playbackModelError{cause: parseErr}
	}
	if alternate == nil {
		return playback, nil
	}
	return mergePlaybackModels(playback, alternate), nil
}

func (c *Client) resolvePlaybackFallback(ctx context.Context, p *DeviceProfile, fallbackAPI, episodeID string) (*model.Playback, error) {
	variants := []string{
		"codec_type=1&force_codec=h264",
		"codec_type=1",
		"codec_type=3",
		"codec_type=0&force_codec=h264",
		"",
	}
	for i, variant := range variants {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rawURL, err := protocol.PlaybackFallbackURL(fallbackAPI, variant)
		if err != nil {
			return nil, err
		}
		headers := map[string]string{
			"User-Agent": protocol.PlaybackUserAgent(c.deviceOf(p)),
			"Accept":     "application/json",
		}
		body, _, requestErr := c.doRaw(ctx, "GET", rawURL, headers, nil)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if requestErr != nil {
			if c.logger != nil {
				c.logger.Printf("playback fallback_api attempt=%d/%d result=request_error", i+1, len(variants))
			}
			continue
		}
		alternate, parseErr := protocol.ParsePlaybackFallback(body, episodeID)
		if parseErr != nil {
			if c.logger != nil {
				c.logger.Printf("playback fallback_api attempt=%d/%d result=model_unavailable", i+1, len(variants))
			}
			continue
		}
		if c.logger != nil {
			c.logger.Printf("playback fallback_api attempt=%d/%d result=success", i+1, len(variants))
		}
		return alternate, nil
	}
	return nil, fmt.Errorf("playback fallback API has no usable rendition")
}

func mergePlaybackModels(primary, alternate *model.Playback) *model.Playback {
	if primary == nil {
		return alternate
	}
	if alternate == nil {
		return primary
	}
	// Core keeps key material on each rendition. Merge the rendition and its
	// paired material together instead of assuming every quality shares one key.
	primaryKeys := playbackStreamKeyMaterials(primary)
	alternateKeys := playbackStreamKeyMaterials(alternate)
	merged := *primary
	merged.Streams = append([]model.Stream(nil), primary.Streams...)
	merged.StreamKeyMaterials = append([]string(nil), primaryKeys...)
	for candidateIndex, candidate := range alternate.Streams {
		candidateKey := ""
		if candidateIndex < len(alternateKeys) {
			candidateKey = alternateKeys[candidateIndex]
		}
		key := playbackStreamKey(candidate)
		match := -1
		for i, existing := range merged.Streams {
			if playbackStreamKey(existing) == key {
				match = i
				break
			}
		}
		if match < 0 {
			merged.Streams = append(merged.Streams, candidate)
			merged.StreamKeyMaterials = append(merged.StreamKeyMaterials, candidateKey)
			continue
		}
		if playbackCodecRank(candidate.Codec) < playbackCodecRank(merged.Streams[match].Codec) {
			merged.Streams[match] = candidate
			merged.StreamKeyMaterials[match] = candidateKey
		}
	}
	if merged.VideoID == "" {
		merged.VideoID = alternate.VideoID
	}
	if merged.MediaType == "" {
		merged.MediaType = alternate.MediaType
	}
	if merged.DurationSeconds == 0 {
		merged.DurationSeconds = alternate.DurationSeconds
	}
	if merged.ExpiresAt == 0 {
		merged.ExpiresAt = alternate.ExpiresAt
	}
	if merged.AudioURL == "" {
		merged.AudioURL = alternate.AudioURL
	}
	merged.Protected = primary.Protected || alternate.Protected
	merged.KeyMaterial = ""
	for i, stream := range merged.Streams {
		if stream.Protected {
			merged.Protected = true
			if merged.KeyMaterial == "" && i < len(merged.StreamKeyMaterials) {
				merged.KeyMaterial = merged.StreamKeyMaterials[i]
			}
		}
	}
	if merged.KeyMaterial == "" {
		merged.KeyMaterial = primary.KeyMaterial
		if merged.KeyMaterial == "" {
			merged.KeyMaterial = alternate.KeyMaterial
		}
	}
	return &merged
}

// playbackStreamKeyMaterials returns the per-stream materials while preserving
// compatibility with models created before the per-rendition representation.
func playbackStreamKeyMaterials(pb *model.Playback) []string {
	if pb == nil {
		return nil
	}
	if len(pb.StreamKeyMaterials) == len(pb.Streams) {
		return append([]string(nil), pb.StreamKeyMaterials...)
	}
	keys := make([]string, len(pb.Streams))
	for i, stream := range pb.Streams {
		if stream.Protected {
			keys[i] = pb.KeyMaterial
		}
	}
	return keys
}

func playbackStreamKey(stream model.Stream) string {
	if definition := strings.TrimSpace(stream.Definition); definition != "" {
		return "definition:" + strings.ToLower(definition)
	}
	if stream.Width > 0 && stream.Height > 0 {
		return fmt.Sprintf("size:%dx%d", stream.Width, stream.Height)
	}
	return "url:" + stream.URL
}

func playbackCodecRank(codec string) int {
	codec = strings.ToLower(strings.TrimSpace(codec))
	codec = strings.NewReplacer(".", "", "-", "", "_", "", " ", "").Replace(codec)
	switch {
	case strings.Contains(codec, "h264"), strings.Contains(codec, "avc"):
		return 0
	case strings.Contains(codec, "h265"), strings.Contains(codec, "hevc"):
		return 1
	case strings.Contains(codec, "bytevc2"), strings.Contains(codec, "bvc2"), strings.Contains(codec, "vvc"), strings.Contains(codec, "h266"):
		return 3
	default:
		return 2
	}
}

// resolvePlaybackV5Route signs and sends one compressed V5 route. A shared
// identity keeps its bounded same-identity retry; MiniReel failures return to
// the route coordinator, which refreshes the playback identity and retries here.
func (c *Client) resolvePlaybackV5Route(ctx context.Context, p *DeviceProfile, path string, body []byte) ([]byte, error) {
	attempts := 2
	if c.isMiniReelProfile(p) {
		// The caller refreshes the isolated identity and retries this route once.
		attempts = 1
	}
	for attempt := 0; attempt < attempts; attempt++ {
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
		// The signer may advance _rticket while searching for a valid branch.
		// The unsigned header must match the exact ticket embedded in the signed query.
		headers["x-ss-req-ticket"] = fmt.Sprint(playbackTicketFromQuery(query, ticket))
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
		if !errors.Is(err, ErrAnonymousLimited) || attempt+1 >= attempts {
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
// It is preferred first and uses bounded host failover for empty/transient failures
// and unavailable routes; authentication and rate-limit errors do not switch hosts.
func (c *Client) resolveVideoTab(ctx context.Context, p *DeviceProfile, episodeID string) ([]byte, error) {
	// []byte{} means MD5(empty) to PlaybackV5Signer. nil means a 16-byte zero
	// digest and is not equivalent. The actual GET remains bodyless.
	origins := []string{c.apiOrigin}
	if c.apiOrigin == defaultAPIOrigin {
		origins = []string{"https://api5-normal-sinfonlineb.fqnovel.com", c.apiOrigin}
	}
	var lastErr error
	for index, origin := range origins {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		query, signed, err := c.playbackSigner.Sign(
			protocol.VideoTabPairs(episodeID, c.identity(p)), c.clock().UnixMilli(), []byte{}, nil,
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
			c.logger.Printf("playback video_tab attempt=%d/%d host=%s signer=v5 profile=active-playback-identity body=none signing_digest=md5(empty)",
				index+1, len(origins), strings.TrimPrefix(origin, "https://"))
		}
		raw, _, requestErr := c.doRaw(ctx, "GET", origin+protocol.PathVideoTab+"?"+query, headers, nil)
		if requestErr == nil && len(raw) > 0 {
			if c.logger != nil {
				c.logger.Printf("v5 response method=GET path=%s host=%s http_status=2xx result=ok response_bytes=%d route=video_tab",
					protocol.PathVideoTab, strings.TrimPrefix(origin, "https://"), len(raw))
			}
			return raw, nil
		}
		if requestErr == nil {
			requestErr = ErrAnonymousLimited
		}
		c.logV5ResponseFailure("video_tab", "GET", protocol.PathVideoTab, origin, requestErr)
		lastErr = requestErr
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		if index+1 >= len(origins) || (!v5BackupRetryable(requestErr) && !playbackRouteUnavailable(requestErr)) {
			return nil, requestErr
		}
		if c.logger != nil {
			c.logger.Printf("playback video_tab failover from=%s to=%s reason=%s",
				strings.TrimPrefix(origin, "https://"), strings.TrimPrefix(origins[index+1], "https://"), v5RequestFailureClass(requestErr))
		}
	}
	return nil, lastErr
}

// ContentKeyForStream derives the key for one selected rendition. The index
// is the index of that rendition in Playback.Streams, and its paired wrapped
// material comes from the same upstream video_list entry.
func ContentKeyForStream(pb *model.Playback, streamIndex int) (model.ContentKey, error) {
	if pb == nil {
		return model.ContentKey{}, fmt.Errorf("playback model is missing")
	}
	if streamIndex < 0 || streamIndex >= len(pb.Streams) {
		return model.ContentKey{}, fmt.Errorf("playback stream index out of range")
	}
	if !pb.Streams[streamIndex].Protected {
		return model.ContentKey{}, ErrNotProtected
	}
	material := ""
	if len(pb.StreamKeyMaterials) == len(pb.Streams) {
		material = pb.StreamKeyMaterials[streamIndex]
	} else {
		// Compatibility for callers constructing Playback by hand or holding a
		// model produced before per-rendition key materials were added.
		material = pb.KeyMaterial
	}
	if strings.TrimSpace(material) == "" {
		return model.ContentKey{}, fmt.Errorf("%w: missing key material for stream %d", ErrDRMProtected, streamIndex)
	}
	k, err := drm.Derive(material)
	if err != nil {
		return model.ContentKey{}, fmt.Errorf("%w: %v", ErrDRMProtected, err)
	}
	return model.ContentKey{Hex: k.Hex, Version: k.Version}, nil
}

// ContentKey is the backwards-compatible model-level helper. It returns the
// first stream key that can be derived; code selecting a particular rendition
// should call ContentKeyForStream with that rendition's index.
func ContentKey(pb *model.Playback) (model.ContentKey, error) {
	if pb == nil {
		return model.ContentKey{}, fmt.Errorf("playback model is missing")
	}
	if !pb.Protected {
		return model.ContentKey{}, ErrNotProtected
	}
	if len(pb.StreamKeyMaterials) == len(pb.Streams) && len(pb.Streams) > 0 {
		var lastErr error
		for i, stream := range pb.Streams {
			if !stream.Protected {
				continue
			}
			key, err := ContentKeyForStream(pb, i)
			if err == nil {
				return key, nil
			}
			lastErr = err
		}
		if lastErr != nil {
			return model.ContentKey{}, lastErr
		}
	}
	k, err := drm.Derive(pb.KeyMaterial)
	if err != nil {
		return model.ContentKey{}, fmt.Errorf("%w: %v", ErrDRMProtected, err)
	}
	return model.ContentKey{Hex: k.Hex, Version: k.Version}, nil
}

func playbackTicketFromQuery(query string, fallback int64) int64 {
	values, err := url.ParseQuery(query)
	if err != nil {
		return fallback
	}
	value := values.Get("_rticket")
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return fallback
	}
	return parsed
}
