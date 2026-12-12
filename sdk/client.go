package sdk

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/beilunyang/openhongguo/internal/protocol"
	"github.com/beilunyang/openhongguo/internal/protocol/sign"

	"github.com/beilunyang/openhongguo/sdk/model"
)

const (
	defaultAPIOrigin        = "https://" + protocol.APIHost
	defaultRegisterOrigin   = "https://" + protocol.RegisterHost
	defaultActivationOrigin = "https://log5-applog-lf.fqnovel.com"
	// defaultDistributionOrigin 承载 /reading/distribution/ 和 activity_api。
	defaultDistributionOrigin = "https://" + protocol.DistributionHost
	defaultWebSuggestOrigin   = "https://hongguoduanju.com"
)

// Client 执行匿名片库读取。只要注入的 transport 和 profile store 可以并发使用，
// Client 也可以并发使用。
type Client struct {
	guestMu                sync.Mutex
	activationMu           sync.Mutex
	miniReelMu             sync.Mutex
	miniReelIdentity       protocol.MiniReelIdentity
	miniReelExpires        time.Time
	miniReelGeneration     uint64
	activatedDeviceID      string
	transport              Transport
	profileStore           ProfileStore
	signer                 Signer
	playbackSigner         *sign.PlaybackV5Signer
	authProvider           AuthProvider
	logger                 Logger
	clock                  func() time.Time
	apiOrigin              string
	registerOrigin         string
	miniReelRegisterOrigin string
	activationOrigin       string
	distOrigin             string
	webSuggestOrigin       string
	suggestRichMu          sync.Mutex
	suggestRichCache       map[string]suggestRichCacheEntry
	webSuggestFailures     int
	webSuggestOpenUntil    time.Time
	// device 是新档案注册时使用的设备（Options.Device）。
	device model.Device
	// retryAttempts 是单个请求最多执行的次数（1 表示不重试）。
	retryAttempts int
	// deviceResets 是一次调用最多换几台新设备（0 表示不换）。
	deviceResets int
	resetter     deviceResetter
	// episodeTypes caches content_type from catalogue responses for ID-only mobile playback calls.
	episodeTypeMu sync.RWMutex
	episodeTypes  map[string]model.ContentType
	// durations 记住各集的时长，供 ListDanmaku 使用。
	durations durationCache
}

// NewClient 根据 opts 创建客户端。Transport 和 ProfileStore 必填；
// 其他依赖和 origin 取默认值（见 Options）。
// 缺少必填依赖或 Options.Device 不可用时，返回 ErrInvalidOptions。
// 创建时不发送请求：匿名设备在首次读取时注册。
func NewClient(opts Options) (*Client, error) {
	if opts.Transport == nil || opts.ProfileStore == nil {
		return nil, ErrInvalidOptions
	}
	if opts.AuthProvider == nil {
		opts.AuthProvider = AnonymousProvider{}
	}
	if opts.Signer == nil {
		opts.Signer = UnavailableSigner{}
	}
	if opts.Clock == nil {
		opts.Clock = time.Now
	}
	api := strings.TrimRight(opts.APIOrigin, "/")
	if api == "" {
		api = defaultAPIOrigin
	}
	reg := strings.TrimRight(opts.RegisterOrigin, "/")
	if reg == "" {
		reg = defaultRegisterOrigin
	}
	miniReg := strings.TrimRight(opts.MiniReelRegisterOrigin, "/")
	if miniReg == "" && opts.APIOrigin == "" && opts.RegisterOrigin == "" && opts.ActivationOrigin == "" {
		miniReg = defaultMiniReelRegisterOrigin
	}
	activation := strings.TrimRight(opts.ActivationOrigin, "/")
	if activation == "" {
		activation = defaultActivationOrigin
	}
	dist := strings.TrimRight(opts.DistributionOrigin, "/")
	if dist == "" {
		dist = defaultDistributionOrigin
	}
	webSuggest := strings.TrimRight(opts.WebSuggestOrigin, "/")
	if webSuggest == "" && opts.APIOrigin == "" && opts.RegisterOrigin == "" &&
		opts.MiniReelRegisterOrigin == "" && opts.ActivationOrigin == "" && opts.DistributionOrigin == "" {
		webSuggest = defaultWebSuggestOrigin
	}
	if webSuggest != "" {
		u, err := url.Parse(webSuggest)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
			(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
			return nil, fmt.Errorf("%w: WebSuggestOrigin must be an http(s) origin without path or query", ErrInvalidOptions)
		}
		webSuggest = strings.TrimRight(u.String(), "/")
	}
	attempts := opts.RetryAttempts
	if attempts <= 0 {
		attempts = 1
	}
	resets := defaultDeviceResets
	if opts.DeviceResets != nil {
		resets = max(*opts.DeviceResets, 0)
	}
	if err := opts.Device.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidOptions, err)
	}
	transport := opts.Transport
	if opts.SignerURL != "" {
		u, err := url.Parse(opts.SignerURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("%w: SignerURL must be an http(s) address", ErrInvalidOptions)
		}
		transport = newRemoteSigner(transport, opts.SignerURL, opts.SignerToken)
	}
	return &Client{
		device:           opts.Device.OrDefault(),
		episodeTypes:     make(map[string]model.ContentType),
		suggestRichCache: make(map[string]suggestRichCacheEntry),
		retryAttempts:    attempts,
		deviceResets:     resets,
		transport:        transport, profileStore: opts.ProfileStore,
		miniReelRegisterOrigin: miniReg,
		signer:                 opts.Signer,
		playbackSigner:         sign.NewPlaybackV5Signer(opts.Clock().UnixMilli()),
		authProvider:           opts.AuthProvider,
		logger:                 opts.Logger, clock: opts.Clock,
		apiOrigin: api, registerOrigin: reg, activationOrigin: activation, distOrigin: dist,
		webSuggestOrigin: webSuggest,
	}, nil
}

func (c *Client) do(ctx context.Context, method, origin, path string, query url.Values, headers map[string]string, body []byte) ([]byte, map[string]string, error) {
	u, err := url.Parse(origin + path)
	if err != nil {
		return nil, nil, err
	}
	if query != nil {
		u.RawQuery = query.Encode()
	}
	return c.doRaw(ctx, method, u.String(), headers, body)
}

// doRaw 发送查询参数已签名的 URL，不会重新编码该查询参数。
func (c *Client) doRaw(ctx context.Context, method, rawURL string, headers map[string]string, body []byte) ([]byte, map[string]string, error) {
	for attempt := 0; ; attempt++ {
		raw, cookies, err := c.doOnce(ctx, method, rawURL, headers, body, attempt)
		if err == nil || !retryableInLoop(err) || attempt+1 >= c.retryAttempts {
			return raw, cookies, err
		}
		wait := retryWait(err, attempt)
		if wait > maxRetryWait {
			// 封禁窗口这么长，说明服务端要求调用方退避，
			// 而不是值得睡眠等过去的短暂抖动。
			return nil, nil, fmt.Errorf("%w; the service asks to wait about %s before retrying", err, wait.Round(time.Second))
		}
		if waitErr := sleepContext(ctx, wait); waitErr != nil {
			return nil, nil, waitErr
		}
	}
}

// maxRetryWait 限定单次原地重试的等待时长。重试会重发同一个已签名请求，
// 所以这个上限也让签名时间保持新鲜。
const maxRetryWait = 10 * time.Second

// retryableInLoop 标出值得原样重发的失败。
func retryableInLoop(err error) bool { return Retryable(err) }

// retryWait 返回本次尝试的退避时长；失败带有服务端封禁窗口时，返回该窗口。
func retryWait(err error, attempt int) time.Duration {
	backoff := time.Duration(300*(1<<uint(attempt))) * time.Millisecond
	if backoff > 5*time.Second {
		backoff = 5 * time.Second
	}
	// 把并发调用方分散到窗口内（0.8x .. 1.2x）。
	if crand, e := randInt64(); e == nil {
		backoff = time.Duration(float64(backoff) * (0.8 + 0.4*float64(crand%100)/100))
	}
	return RetryAfter(err, backoff)
}

// sleepContext 等待 d，或等到 ctx 结束。
func sleepContext(ctx context.Context, wait time.Duration) error {
	if wait <= 0 {
		return nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (c *Client) doOnce(ctx context.Context, method, rawURL string, headers map[string]string, body []byte, attempt int) ([]byte, map[string]string, error) {
	if err := refuseCredentialHeaders(headers); err != nil {
		return nil, nil, err
	}
	if headers == nil {
		headers = map[string]string{}
	}
	if _, ok := headers["Accept"]; !ok {
		headers["Accept"] = "application/json"
	}
	req := &Request{Method: method, URL: rawURL, Headers: headers, Body: body}
	if err := c.authProvider.Apply(ctx, req); err != nil {
		return nil, nil, err
	}
	if err := refuseCredentialHeaders(req.Headers); err != nil {
		return nil, nil, err
	}

	started := time.Now()
	playback := isPlaybackRequest(req.URL)
	if c.logger != nil && playback {
		c.logger.Printf("playback request method=%s url=%s body_present=%t body_bytes=%d body_sha256_8=%s content_type=%s content_encoding=%s signer=%s attempt=%d profile={%s}",
			method, protocol.RedactedURL(req.URL), len(req.Body) > 0, len(req.Body), bodyDigest(req.Body),
			headerValue(req.Headers, "Content-Type"), headerValue(req.Headers, "Content-Encoding"),
			signatureFamily(req.Headers), attempt+1, safeRequestProfile(req.URL))
	}
	resp, err := c.transport.Do(ctx, req)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, nil, err
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, nil, ctxErr
		}
		if c.logger != nil && playback {
			c.logger.Printf("playback transport_error method=%s url=%s duration_ms=%d error_type=%T",
				method, protocol.RedactedURL(req.URL), time.Since(started).Milliseconds(), err)
		}
		if errors.Is(err, ErrSignerUnavailable) {
			return nil, nil, err
		}
		return nil, nil, fmt.Errorf("%w: %s", ErrTransport, protocol.RedactedURL(req.URL))
	}
	if c.logger != nil {
		c.logger.Printf("HTTP %s %s -> %d", method, protocol.RedactedURL(req.URL), statusOf(resp))
	}
	if resp == nil {
		return nil, nil, fmt.Errorf("%w: nil response", ErrTransport)
	}

	decodedBytes := -1
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if decoded, decodeErr := decodeBody(resp); decodeErr == nil {
			decodedBytes = len(decoded)
		}
	}
	raw, err := readAnonymous(resp)
	if c.logger != nil && playback {
		c.logger.Printf("playback response method=%s url=%s status=%d transferred_bytes=%d decoded_bytes=%s content_type=%s content_encoding=%s duration_ms=%d stage=%s server_trace=%s",
			method, protocol.RedactedURL(req.URL), resp.StatusCode, len(resp.Body), byteCount(decodedBytes),
			headerValue(resp.Headers, "Content-Type"), headerValue(resp.Headers, "Content-Encoding"),
			time.Since(started).Milliseconds(), playbackResultStage(err), safeServerTrace(resp.Headers))
	}
	if err != nil {
		return nil, nil, err
	}
	return raw, resp.Cookies, nil
}

func isPlaybackRequest(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	return strings.Contains(u.Path, "/player/") || strings.Contains(u.Path, "/video_tab/")
}

func bodyDigest(body []byte) string {
	if len(body) == 0 {
		return "none"
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:6])
}

func headerValue(headers map[string]string, name string) string {
	for key, value := range headers {
		if strings.EqualFold(key, name) {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func signatureFamily(headers map[string]string) string {
	switch {
	case headerValue(headers, "x-medusa") != "":
		return "v5(khronos,helios,medusa)"
	case headerValue(headers, "x-argus") != "":
		return "argus"
	case headerValue(headers, "x-gorgon") != "":
		return "gorgon"
	default:
		return "none_or_other"
	}
}

func safeRequestProfile(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "unavailable"
	}
	q := u.Query()
	keys := []string{"version_code", "version_name", "channel", "device_platform", "device_type", "os_version", "device_level", "video_id_type"}
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		if value := q.Get(key); value != "" {
			parts = append(parts, key+"="+value)
		}
	}
	return strings.Join(parts, ",")
}

func safeServerTrace(headers map[string]string) string {
	keys := []string{"x-tt-logid", "x-tt-trace-id", "x-request-id", "traceparent", "date"}
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		if value := headerValue(headers, key); value != "" {
			parts = append(parts, key+"="+value)
		}
	}
	return strings.Join(parts, ",")
}

func byteCount(n int) string {
	if n < 0 {
		return "unavailable"
	}
	return strconv.Itoa(n)
}

func playbackResultStage(err error) string {
	switch {
	case err == nil:
		return "decoded_nonempty_response"
	case errors.Is(err, ErrAnonymousLimited):
		return "http_success_empty_body"
	case errors.Is(err, ErrAuthenticationRequired):
		return "authentication_rejected"
	case errors.Is(err, ErrRateLimited):
		return "rate_limited"
	case errors.Is(err, ErrTransport):
		return "transport_or_decode_error"
	default:
		var api *APIError
		if errors.As(err, &api) {
			return "http_error"
		}
		var code *CodeError
		if errors.As(err, &code) {
			return "server_business_error"
		}
		return "parse_or_protocol_error"
	}
}

func statusOf(resp *Response) int {
	if resp == nil {
		return 0
	}
	return resp.StatusCode
}

func readAnonymous(resp *Response) ([]byte, error) {
	if resp == nil {
		return nil, fmt.Errorf("%w: nil response", ErrTransport)
	}
	switch resp.StatusCode {
	case 401, 403:
		return nil, &APIError{HTTPStatus: resp.StatusCode, Code: "auth_required", Message: "HTTP request failed"}
	case 429:
		return nil, &APIError{HTTPStatus: resp.StatusCode, Code: "rate_limited", Message: "HTTP request failed"}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &APIError{HTTPStatus: resp.StatusCode, Message: "HTTP request failed"}
	}
	body, err := decodeBody(resp)
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return nil, ErrAnonymousLimited
	}
	if code, message, ok := protocol.BusinessCode(body); ok && code != "0" {
		n, convErr := strconv.Atoi(code)
		if convErr != nil {
			if protocol.AuthCode(code, message) {
				return nil, &APIError{HTTPStatus: resp.StatusCode, Code: "auth_required", Message: "HTTP request failed"}
			}
			return nil, &CodeError{Message: message, Kind: protocol.Classify(0, message), HTTPStatus: resp.StatusCode}
		}
		kind := protocol.Classify(n, message)
		return nil, &CodeError{
			Code: n, Name: protocol.CodeName(n), Message: message, Kind: kind, HTTPStatus: resp.StatusCode,
		}
	}
	if status := protocol.BaseStatus(body); protocol.DeviceRejected(status) {
		return nil, &CodeError{Code: status, Name: "DEVICE_REJECTED", Kind: protocol.KindDeviceRejected, HTTPStatus: resp.StatusCode}
	}
	return body, nil
}

func decodeBody(resp *Response) ([]byte, error) {
	encoding := ""
	for k, v := range resp.Headers {
		if strings.EqualFold(k, "Content-Encoding") {
			encoding = strings.ToLower(v)
		}
	}
	var r io.Reader = bytes.NewReader(resp.Body)
	switch encoding {
	case "gzip":
		zr, err := gzip.NewReader(r)
		if err != nil {
			return nil, err
		}
		defer zr.Close()
		r = zr
	case "":
	default:
		return nil, fmt.Errorf("%w: unsupported content encoding", ErrTransport)
	}
	const maxDecodedResponseBody = 8 << 20
	body, err := io.ReadAll(io.LimitReader(r, maxDecodedResponseBody+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxDecodedResponseBody {
		return nil, fmt.Errorf("%w: decoded response body exceeds %d bytes", ErrTransport, maxDecodedResponseBody)
	}
	return body, nil
}

func refuseCredentialHeaders(headers map[string]string) error {
	for name := range headers {
		for _, banned := range protocol.CredentialHeaderNames {
			if strings.EqualFold(name, banned) {
				return fmt.Errorf("%w: credential header refused", ErrAuthenticationRequired)
			}
		}
	}
	return nil
}

func (c *Client) ensureGuest(ctx context.Context) (*DeviceProfile, error) {
	return c.loadOrRegister(ctx, false)
}

// ensureSearchGuest 在已保存的游客没有 ttreq 时重新注册。
// 注册响应设置了 cookie 却缺少 ttreq，视为错误。注册响应不带 cookie 时，
// ticket 留空，这样 fixture 调用无需游客 cookie 也能搜索。
func (c *Client) ensureSearchGuest(ctx context.Context) (*DeviceProfile, error) {
	return c.loadOrRegister(ctx, true)
}

func (c *Client) loadOrRegister(ctx context.Context, needTicket bool) (*DeviceProfile, error) {
	c.guestMu.Lock()
	defer c.guestMu.Unlock()
	return c.loadOrRegisterLocked(ctx, needTicket)
}

// loadOrRegisterLocked must only be called while guestMu is held.
func (c *Client) loadOrRegisterLocked(ctx context.Context, needTicket bool) (*DeviceProfile, error) {
	p, err := c.profileStore.Load(ctx)
	if err != nil && !errors.Is(err, ErrProfileNotFound) {
		return nil, err
	}
	if p != nil && p.Device == nil {
		// 在保存设备之前创建的档案，从此固定使用客户端的设备，
		// 这样它的机型不会在不同运行之间变化。
		d := c.device
		p.Device = &d
		if err = c.profileStore.Save(ctx, p); err != nil {
			return nil, err
		}
	}
	if guestReady(p) && (!needTicket || p.TTReq != "") {
		return p, nil
	}
	if p == nil {
		p, err = NewAnonymousDeviceProfile(nil, c.clock)
		if err != nil {
			return nil, err
		}
		d := c.device
		p.Device = &d
		if err = c.profileStore.Save(ctx, p); err != nil {
			return nil, err
		}
	}
	body, err := protocol.BuildRegisterBody(protocol.RegisterIdentity{
		CDID: p.CDID, OpenUDID: p.OpenUDID, ClientUDID: p.ClientUDID, OAID: p.OAID, ReqID: p.ReqID,
		Device: *p.Device,
	}, c.clock())
	if err != nil {
		return nil, err
	}
	if len(body) < 6 || body[0] != 0x74 || body[1] != 0x63 {
		return nil, ErrSignerUnavailable
	}
	q := url.Values{}
	// bdinstall.a1.k 先加上 req_id，加密的注册请求体再追加 tt_data=a。
	q.Set("req_id", p.ReqID)
	q.Set("tt_data", "a")
	headers := map[string]string{
		"User-Agent":                protocol.UserAgent(*p.Device),
		"Content-Type":              "application/octet-stream;tt-data=a",
		"log-encode-type":           "gzip",
		"sdk-version":               "2",
		"passport-sdk-version":      "5051452",
		"x-vc-bdturing-sdk-version": "4.0.3.cn",
		"x-ss-dp":                   protocol.AID,
	}
	// X-SS-STUB 是请求体的可移植 MD5。它会被发送，但从不写入日志。
	headers["X-SS-STUB"] = protocol.ContentMD5(body)
	raw, cookies, err := c.do(ctx, "POST", c.registerOrigin, protocol.PathRegister, q, headers, body)
	if err != nil {
		return nil, err
	}
	registered, err := protocol.ParseRegister(raw)
	if err != nil {
		return nil, err
	}
	p.DeviceID = registered.DeviceID
	p.InstallID = registered.InstallID
	if registered.KlinkEGDI != "" {
		p.KlinkEGDI = registered.KlinkEGDI
		p.LastDeviceHeartbeatAt = c.clock().UnixMilli()
	}
	p.DeviceToken = ""
	applyGuestCookies(p, cookies)
	if needTicket && len(cookies) > 0 && p.TTReq == "" {
		return nil, fmt.Errorf("%w: guest ticket missing", ErrAnonymousLimited)
	}
	if err := c.profileStore.Save(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}

func guestReady(p *DeviceProfile) bool {
	return p != nil && p.DeviceID != "" && p.InstallID != "" && p.DeviceID != "0" && p.InstallID != "0"
}

func applyGuestCookies(p *DeviceProfile, cookies map[string]string) {
	if p == nil || len(cookies) == 0 {
		return
	}
	if v := cookies["ttreq"]; v != "" {
		p.TTReq = v
	}
	if v := cookies["store-region"]; v != "" {
		p.StoreRegion = v
	}
	if v := cookies["store-region-src"]; v != "" {
		p.StoreRegionSrc = v
	}
}

func guestCookie(p *DeviceProfile) string {
	return "passport_csrf_token=; passport_csrf_token_default=; store-region=" + p.StoreRegion +
		"; store-region-src=" + p.StoreRegionSrc + "; install_id=" + p.InstallID + "; ttreq=" + p.TTReq
}

func (c *Client) randomInt31() int32 {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 1
	}
	return int32(binary.BigEndian.Uint32(b[:]) & 0x7fffffff)
}

// randomUUID 返回 v4 UUID 字符串，用作 session_uuid 查询参数。
func randomUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "00000000-0000-4000-8000-000000000000"
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// randInt64 返回一个非负随机数，用于抖动。
func randInt64() (int64, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0, err
	}
	v := int64(binary.BigEndian.Uint64(b[:]) & 0x7fffffffffffffff)
	return v, nil
}

// identity 返回 p 的设备查询身份：注册所得的 id 和注册时使用的设备。
func (c *Client) identity(p *DeviceProfile) protocol.SearchIdentity {
	return protocol.SearchIdentity{
		DeviceID: p.DeviceID, InstallID: p.InstallID, CDID: p.CDID, OpenUDID: p.OpenUDID,
		KlinkEGDI: p.KlinkEGDI,
		Device:    c.deviceOf(p),
	}
}

// ensureDeviceHeartbeat refreshes server-issued EGDI for old profiles and keeps
// the device_id/install_id pair stable. A failed/mismatched heartbeat never rotates identity.
func (c *Client) ensureDeviceHeartbeat(ctx context.Context, p *DeviceProfile) {
	if c == nil || p == nil || !guestReady(p) || c.transport == nil {
		return
	}
	// Preserve the caller's profile pointer; p may later be rebound to a locked snapshot.
	target := p
	const heartbeatInterval = int64((6 * time.Hour) / time.Millisecond)
	const retryInterval = int64((30 * time.Minute) / time.Millisecond)

	// Reload and reserve the attempt under guestMu. This serializes heartbeat
	// scheduling with ResetDevice without holding the lock during network I/O.
	c.guestMu.Lock()
	current, err := c.profileStore.Load(ctx)
	if err != nil || !sameProfileIdentity(current, p) {
		c.guestMu.Unlock()
		return
	}
	current = cloneDeviceProfile(current)
	now := c.clock()
	nowMs := now.UnixMilli()
	due := current.KlinkEGDI == "" || current.LastDeviceHeartbeatAt <= 0 ||
		nowMs-current.LastDeviceHeartbeatAt >= heartbeatInterval
	if !due || (current.LastDeviceHeartbeatAttemptAt > 0 &&
		(nowMs < current.LastDeviceHeartbeatAttemptAt || nowMs-current.LastDeviceHeartbeatAttemptAt < retryInterval)) {
		c.guestMu.Unlock()
		return
	}
	current.LastDeviceHeartbeatAttemptAt = nowMs
	if err := c.profileStore.Save(ctx, current); err != nil {
		c.guestMu.Unlock()
		if c.logger != nil {
			c.logger.Printf("playback device heartbeat attempt timestamp save failed: error_type=%T", err)
		}
		return
	}
	p = current
	c.guestMu.Unlock()

	identity := protocol.RegisterIdentity{
		CDID: p.CDID, OpenUDID: p.OpenUDID, ClientUDID: p.ClientUDID,
		OAID: p.OAID, ReqID: p.ReqID, Device: c.deviceOf(p),
	}
	body, err := protocol.BuildHeartbeatBody(identity, p.DeviceID, p.InstallID, now)
	if err != nil {
		if c.logger != nil {
			c.logger.Printf("playback device heartbeat body failed: error_type=%T", err)
		}
		return
	}
	q := url.Values{"req_id": {p.ReqID}, "tt_data": {"a"}}
	headers := map[string]string{
		"User-Agent":                protocol.UserAgent(c.deviceOf(p)),
		"Content-Type":              "application/octet-stream;tt-data=a",
		"log-encode-type":           "gzip",
		"sdk-version":               "2",
		"passport-sdk-version":      "5051452",
		"x-vc-bdturing-sdk-version": "4.0.3.cn",
		"x-ss-dp":                   protocol.AID,
		"X-SS-STUB":                 protocol.ContentMD5(body),
	}
	heartbeatCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	raw, cookies, err := c.do(heartbeatCtx, "POST", c.registerOrigin, protocol.PathRegister, q, headers, body)
	if err != nil {
		if c.logger != nil {
			c.logger.Printf("playback device heartbeat failed: error_type=%T", err)
		}
		return
	}
	registered, err := protocol.ParseRegister(raw)
	if err != nil {
		if c.logger != nil {
			c.logger.Printf("playback device heartbeat response invalid: error_type=%T", err)
		}
		return
	}
	if registered.DeviceID != p.DeviceID || registered.InstallID != p.InstallID {
		if c.logger != nil {
			c.logger.Printf("playback device heartbeat identity mismatch; original profile retained")
		}
		return
	}
	if ctx.Err() != nil {
		return
	}

	// The profile may have been reset during the request. Re-read and validate
	// under guestMu before saving any new EGDI, cookies, or timestamps.
	c.guestMu.Lock()
	defer c.guestMu.Unlock()
	latest, err := c.profileStore.Load(ctx)
	if err != nil || !sameProfileIdentity(latest, p) {
		if c.logger != nil {
			c.logger.Printf("playback device heartbeat result discarded: profile identity changed")
		}
		return
	}
	latest = cloneDeviceProfile(latest)
	if registered.KlinkEGDI != "" {
		latest.KlinkEGDI = registered.KlinkEGDI
	}
	applyGuestCookies(latest, cookies)
	latest.LastDeviceHeartbeatAt = c.clock().UnixMilli()
	latest.LastDeviceHeartbeatAttemptAt = p.LastDeviceHeartbeatAttemptAt
	if err := c.profileStore.Save(ctx, latest); err != nil {
		if c.logger != nil {
			c.logger.Printf("playback device heartbeat profile save failed: error_type=%T", err)
		}
		return
	}
	*target = *latest
	if c.logger != nil {
		c.logger.Printf("playback device heartbeat accepted: egdi_present=%t", latest.KlinkEGDI != "")
	}
}

// ensurePlaybackDeviceActivated best-effort activates a persisted anonymous device
// before playback. Existing profiles are handled too; no identity is cleared or rotated.
func (c *Client) ensurePlaybackDeviceActivated(ctx context.Context, p *DeviceProfile) {
	if c == nil || p == nil || !guestReady(p) || c.transport == nil {
		return
	}
	c.activationMu.Lock()
	defer c.activationMu.Unlock()
	c.ensureDeviceHeartbeat(ctx, p)
	if c.activatedDeviceID == p.DeviceID {
		return
	}
	started := time.Now()
	actCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	q := url.Values{
		"aid":             {protocol.AID},
		"app_name":        {protocol.AppName},
		"channel":         {c.deviceOf(p).Channel},
		"device_id":       {p.DeviceID},
		"iid":             {p.InstallID},
		"device_platform": {protocol.DevicePlatform},
		"os":              {"android"},
		"version_code":    {protocol.VersionCode},
		"version_name":    {protocol.VersionName},
		"_rticket":        {strconv.FormatInt(c.clock().UnixMilli(), 10)},
	}
	request := &Request{
		Method: "GET",
		URL:    c.activationOrigin + "/service/2/app_alert_check/?" + q.Encode(),
		Headers: map[string]string{
			"User-Agent": protocol.UserAgent(c.deviceOf(p)),
			"Accept":     "application/json",
		},
	}
	resp, err := c.transport.Do(actCtx, request)
	if err != nil || resp == nil {
		if c.logger != nil {
			c.logger.Printf("playback device activation failed: error_type=%T duration_ms=%d", err, time.Since(started).Milliseconds())
		}
		return
	}
	if c.logger != nil {
		c.logger.Printf("playback device activation response: status=%d response_bytes=%d duration_ms=%d",
			resp.StatusCode, len(resp.Body), time.Since(started).Milliseconds())
	}
	if resp.StatusCode == 200 {
		c.activatedDeviceID = p.DeviceID
	}
}

// deviceOf 返回 p 注册时使用的设备；档案未指定设备时，返回客户端的设备。
func (c *Client) deviceOf(p *DeviceProfile) model.Device {
	if p != nil && p.Device != nil {
		return p.Device.OrDefault()
	}
	return c.device
}
