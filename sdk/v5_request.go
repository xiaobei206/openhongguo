package sdk

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/beilunyang/openhongguo/internal/protocol"
)

// v5RequestWithBackup sends a Mobile V5 request to the configured primary API
// host and, only for the built-in production origin, one configured backup.
// It creates a fresh ticket and signature for each host rather than
// replaying signed headers. Authentication and rate-limit failures never fail over.
func (c *Client) v5RequestWithBackup(ctx context.Context, p *DeviceProfile, method, path string, pairs [][2]string, body []byte) ([]byte, error) {
	origins := []string{c.apiOrigin}
	if c.apiOrigin == defaultAPIOrigin {
		origins = append(origins, defaultV5BackupOrigin)
	}
	var lastErr error
	for index, origin := range origins {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		ticket := c.clock().UnixMilli()
		query, signed, err := c.playbackSigner.Sign(pairs, ticket, body, nil)
		if err != nil {
			return nil, err
		}
		headers := anonymousHeaders(c, p, ticket, signed)
		headers["User-Agent"] = protocol.PlaybackUserAgent(c.deviceOf(p))
		headers["Accept"] = "application/json"
		// Enforce the bodyless GET header contract defensively. The current
		// signer only adds these headers for non-nil bodies, but future signer
		// changes must not accidentally put POST-only headers on a GET.
		if strings.EqualFold(method, "GET") && body == nil {
			delete(headers, "Content-Type")
			delete(headers, "x-ss-stub")
			delete(headers, "Content-Encoding")
		}
		if c.logger != nil {
			c.logger.Printf("v5 request method=%s path=%s host=%s attempt=%d/%d body_bytes=%d",
				method, path, strings.TrimPrefix(origin, "https://"), index+1, len(origins), len(body))
		}
		raw, _, requestErr := c.doRaw(ctx, method, origin+path+"?"+query, headers, body)
		if requestErr == nil {
			if c.logger != nil {
				c.logger.Printf("v5 response method=%s path=%s host=%s http_status=2xx result=ok response_bytes=%d route=mobile_v5",
					method, path, strings.TrimPrefix(origin, "https://"), len(raw))
			}
			return raw, nil
		}
		c.logV5ResponseFailure("mobile_v5", method, path, origin, requestErr)
		lastErr = requestErr
		// A transport can fail because the caller cancelled its context. Do not
		// log a failover that cannot run, and preserve the cancellation error.
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		if index+1 >= len(origins) || !v5BackupRetryable(requestErr) {
			return nil, requestErr
		}
		if c.logger != nil {
			c.logger.Printf("v5 failover path=%s from=%s to=%s reason=%s",
				path, strings.TrimPrefix(origin, "https://"), strings.TrimPrefix(origins[index+1], "https://"), v5RequestFailureClass(requestErr))
		}
	}
	return nil, lastErr
}

// logV5ResponseFailure records structured error metadata without copying the
// service-provided message or signed URL into logs. route distinguishes the
// shared V5 endpoints from the endpoint-specific VideoTab flow.
func (c *Client) logV5ResponseFailure(route, method, path, origin string, err error) {
	if c.logger == nil || err == nil {
		return
	}
	httpStatus := "unknown"
	if errors.Is(err, ErrAnonymousLimited) {
		httpStatus = "2xx"
	}
	apiCode, businessCode, businessName := "", "", ""
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		if apiErr.HTTPStatus > 0 {
			httpStatus = strconv.Itoa(apiErr.HTTPStatus)
		}
		apiCode = apiErr.Code
	}
	var codeErr *CodeError
	if errors.As(err, &codeErr) {
		if codeErr.HTTPStatus > 0 {
			httpStatus = strconv.Itoa(codeErr.HTTPStatus)
		}
		if codeErr.Code != 0 {
			businessCode = strconv.Itoa(codeErr.Code)
		}
		businessName = codeErr.Name
	}
	c.logger.Printf("v5 response method=%s path=%s host=%s http_status=%s result=error error_type=%T error_class=%s api_code=%s business_code=%s business_name=%s route=%s",
		method, path, strings.TrimPrefix(origin, "https://"), httpStatus, err,
		v5RequestFailureClass(err), apiCode, businessCode, businessName, route)
}
