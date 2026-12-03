package sdk

import (
	"context"
	"strings"

	"github.com/beilunyang/openhongguo/internal/protocol"
)

// v5RequestWithBackup sends a Mobile V5 request to the configured primary API
// host and, only for the built-in production origin, one configured backup.
// It signs separately for each host because the endpoint URL is part of V5
// signing input. Authentication and rate-limit failures never fail over.
func (c *Client) v5RequestWithBackup(ctx context.Context, p *DeviceProfile, method, path string, pairs [][2]string, body []byte) ([]byte, error) {
	origins := []string{c.apiOrigin}
	if c.apiOrigin == defaultAPIOrigin {
		origins = append(origins, defaultSeriesBackupOrigin)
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
		if c.logger != nil {
			c.logger.Printf("v5 request method=%s path=%s host=%s attempt=%d/%d body_bytes=%d",
				method, strings.TrimPrefix(origin, "https://"), index+1, len(origins), len(body))
		}
		raw, _, requestErr := c.doRaw(ctx, method, origin+path+"?"+query, headers, body)
		if requestErr == nil {
			return raw, nil
		}
		lastErr = requestErr
		if index+1 >= len(origins) || !seriesBackupRetryable(requestErr) {
			return nil, requestErr
		}
		if c.logger != nil {
			c.logger.Printf("v5 failover path=%s from=%s to=%s reason=%s",
				path, strings.TrimPrefix(origin, "https://"), strings.TrimPrefix(origins[index+1], "https://"), seriesRequestFailureClass(requestErr))
		}
	}
	return nil, lastErr
}
