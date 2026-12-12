package sdk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/beilunyang/openhongguo/internal/protocol"
	"github.com/beilunyang/openhongguo/internal/protocol/sign"
	"github.com/beilunyang/openhongguo/sdk/model"
)

const (
	webSuggestTimeout      = 1500 * time.Millisecond
	webSuggestCircuitAfter = 3
	webSuggestCircuitFor   = 60 * time.Second
	suggestRichCacheTTL    = 120 * time.Second
	suggestRichCacheLimit  = 64
)

type appSuggestResponse struct {
	Items  []model.Suggestion
	Series []model.SeriesSummary
}

type suggestRichCacheEntry struct {
	expiresAt time.Time
	value     model.SuggestResult
}

// SuggestRich merges native signed suggestions with public website short-drama cards.
// It is additive: callers that only need suggestion words can keep using Suggest.
// The public website request is anonymous and never carries account headers or cookies.
func (c *Client) SuggestRich(ctx context.Context, prefix string) (*model.SuggestResult, error) {
	query := strings.Join(strings.Fields(strings.TrimSpace(prefix)), " ")
	if query == "" {
		return nil, fmt.Errorf("missing search prefix")
	}
	if utf8.RuneCountInString(query) > 50 {
		return nil, fmt.Errorf("search prefix is too long")
	}
	key := strings.ToLower(query)
	if cached, ok := c.getSuggestRichCache(key); ok {
		return &cached, nil
	}

	appCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	type appOutcome struct {
		value *appSuggestResponse
		err   error
	}
	appCh := make(chan appOutcome, 1)
	go func() {
		value, err := c.suggestApp(appCtx, query, true)
		appCh <- appOutcome{value: value, err: err}
	}()
	var webSeries []model.SeriesSummary
	var webErr error
	if c.webSuggestOrigin != "" {
		webSeries, webErr = c.fetchWebSuggest(ctx, query)
	}
	app := <-appCh

	result := model.SuggestResult{
		Items:  make([]model.Suggestion, 0),
		Series: make([]model.SeriesSummary, 0),
	}
	if app.value != nil {
		result.Items = uniqueSuggestionItems(app.value.Items, 10)
		result.Series = mergeSuggestionSeries(app.value.Series, webSeries)
	} else {
		result.Series = mergeSuggestionSeries(webSeries)
	}
	if app.err != nil && len(webSeries) == 0 {
		return nil, app.err
	}
	if len(result.Items) == 0 && len(result.Series) == 0 {
		if app.err != nil {
			return nil, app.err
		}
		if webErr != nil {
			return nil, webErr
		}
	}
	if len(result.Items) > 0 || len(result.Series) > 0 {
		c.putSuggestRichCache(key, result)
	}
	result = cloneSuggestResult(result)
	return &result, nil
}

func (c *Client) suggestApp(ctx context.Context, prefix string, filterDirectCards bool) (*appSuggestResponse, error) {
	return withFreshDevice(ctx, c, false, func(ctx context.Context) (*appSuggestResponse, error) {
		prefix = strings.TrimSpace(prefix)
		if prefix == "" {
			return nil, fmt.Errorf("missing search prefix")
		}
		p, err := c.ensureSearchGuest(ctx)
		if err != nil {
			return nil, err
		}
		ticket := c.clock().UnixMilli()
		rawQuery, headers, err := sign.SignV3GET(
			c.apiOrigin+protocol.PathSuggest,
			protocol.SignedSuggestPairs(c.identity(p), prefix),
			ticket, p.DeviceID, protocol.VersionName, nil,
		)
		if err != nil {
			return nil, err
		}
		raw, _, err := c.doRaw(ctx, http.MethodGet, c.apiOrigin+protocol.PathSuggest+"?"+rawQuery,
			anonymousHeaders(c, p, ticket, headers), nil)
		if err != nil {
			return nil, err
		}
		items, err := protocol.ParseSuggest(raw)
		if err != nil {
			return nil, err
		}
		if filterDirectCards {
			items = filterAppSuggestionCards(raw, items)
		}
		return &appSuggestResponse{Items: items, Series: parseAppSuggestSeries(raw)}, nil
	})
}

func (c *Client) fetchWebSuggest(ctx context.Context, query string) ([]model.SeriesSummary, error) {
	if c.webSuggestOrigin == "" {
		return nil, errors.New("website suggestions are disabled for this client")
	}
	now := c.clock()
	c.suggestRichMu.Lock()
	if now.Before(c.webSuggestOpenUntil) {
		c.suggestRichMu.Unlock()
		return nil, errors.New("website suggestions circuit breaker is open")
	}
	c.suggestRichMu.Unlock()

	reqCtx, cancel := context.WithTimeout(ctx, webSuggestTimeout)
	defer cancel()
	u, err := url.Parse(c.webSuggestOrigin + "/incent_resource/suggestion")
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("app_id", protocol.AID)
	q.Set("count", "20")
	q.Set("query", query)
	u.RawQuery = q.Encode()
	resp, err := c.transport.Do(reqCtx, &Request{
		Method: http.MethodGet,
		URL:    u.String(),
		Headers: map[string]string{
			"User-Agent":      "Mozilla/5.0 (Linux; Android 10) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/122.0.0.0 Mobile Safari/537.36",
			"Accept":          "application/json",
			"Accept-Language": "zh-CN,zh;q=0.9",
			"Referer":         "https://hongguoduanju.com/",
		},
	})
	if err != nil {
		if ctx.Err() == nil {
			c.recordWebSuggestFailure()
		}
		return nil, fmt.Errorf("website suggestions request failed: %w", err)
	}
	if resp == nil {
		c.recordWebSuggestFailure()
		return nil, errors.New("website suggestions returned no response")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		c.recordWebSuggestFailure()
		return nil, fmt.Errorf("website suggestions returned HTTP %d", resp.StatusCode)
	}
	body, err := decodeBody(resp)
	if err != nil {
		c.recordWebSuggestFailure()
		return nil, fmt.Errorf("website suggestions response could not be decoded: %w", err)
	}
	series, err := parseWebSuggestSeries(body)
	if err != nil {
		c.recordWebSuggestFailure()
		return nil, fmt.Errorf("website suggestions response was invalid: %w", err)
	}
	c.recordWebSuggestSuccess()
	return series, nil
}

func (c *Client) recordWebSuggestFailure() {
	c.suggestRichMu.Lock()
	defer c.suggestRichMu.Unlock()
	c.webSuggestFailures++
	if c.webSuggestFailures >= webSuggestCircuitAfter {
		c.webSuggestFailures = 0
		c.webSuggestOpenUntil = c.clock().Add(webSuggestCircuitFor)
	}
}

func (c *Client) recordWebSuggestSuccess() {
	c.suggestRichMu.Lock()
	c.webSuggestFailures = 0
	c.webSuggestOpenUntil = time.Time{}
	c.suggestRichMu.Unlock()
}

func (c *Client) getSuggestRichCache(key string) (model.SuggestResult, bool) {
	now := c.clock()
	c.suggestRichMu.Lock()
	defer c.suggestRichMu.Unlock()
	entry, ok := c.suggestRichCache[key]
	if !ok {
		return model.SuggestResult{}, false
	}
	if !now.Before(entry.expiresAt) {
		delete(c.suggestRichCache, key)
		return model.SuggestResult{}, false
	}
	return cloneSuggestResult(entry.value), true
}

func (c *Client) putSuggestRichCache(key string, value model.SuggestResult) {
	now := c.clock()
	c.suggestRichMu.Lock()
	defer c.suggestRichMu.Unlock()
	for k, entry := range c.suggestRichCache {
		if !now.Before(entry.expiresAt) {
			delete(c.suggestRichCache, k)
		}
	}
	if len(c.suggestRichCache) >= suggestRichCacheLimit {
		var oldestKey string
		var oldest time.Time
		for k, entry := range c.suggestRichCache {
			if oldestKey == "" || entry.expiresAt.Before(oldest) {
				oldestKey, oldest = k, entry.expiresAt
			}
		}
		if oldestKey != "" {
			delete(c.suggestRichCache, oldestKey)
		}
	}
	c.suggestRichCache[key] = suggestRichCacheEntry{
		expiresAt: now.Add(suggestRichCacheTTL),
		value:     cloneSuggestResult(value),
	}
}

func cloneSuggestResult(in model.SuggestResult) model.SuggestResult {
	return model.SuggestResult{
		Items:  append(make([]model.Suggestion, 0, len(in.Items)), in.Items...),
		Series: append(make([]model.SeriesSummary, 0, len(in.Series)), in.Series...),
	}
}

func uniqueSuggestionItems(in []model.Suggestion, limit int) []model.Suggestion {
	seen := make(map[string]struct{}, len(in))
	out := make([]model.Suggestion, 0, min(len(in), limit))
	for _, item := range in {
		item.Text = strings.TrimSpace(item.Text)
		if item.Text == "" {
			continue
		}
		key := strings.ToLower(item.Text)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, item)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func mergeSuggestionSeries(groups ...[]model.SeriesSummary) []model.SeriesSummary {
	out := make([]model.SeriesSummary, 0, 20)
	positions := make(map[string]int, 20)
	for _, group := range groups {
		for _, candidate := range group {
			candidate.ID = strings.TrimSpace(candidate.ID)
			candidate.Title = strings.TrimSpace(candidate.Title)
			if !validNumericSeriesID(candidate.ID) || candidate.Title == "" ||
				(candidate.CoverURL == "" && candidate.EpisodeCount <= 0) {
				continue
			}
			if index, ok := positions[candidate.ID]; ok {
				current := &out[index]
				if current.Description == "" {
					current.Description = candidate.Description
				}
				if current.CoverURL == "" && candidate.CoverURL != "" {
					current.CoverURL = candidate.CoverURL
					current.CoverExpiresAt = candidate.CoverExpiresAt
				} else if current.CoverURL != "" && current.CoverURL == candidate.CoverURL &&
					current.CoverExpiresAt.IsZero() && !candidate.CoverExpiresAt.IsZero() {
					current.CoverExpiresAt = candidate.CoverExpiresAt
				}
				if current.Category == "" {
					current.Category = candidate.Category
				}
				if current.EpisodeCount <= 0 {
					current.EpisodeCount = candidate.EpisodeCount
				}
				continue
			}
			positions[candidate.ID] = len(out)
			out = append(out, candidate)
			if len(out) >= 20 {
				return out
			}
		}
	}
	return out
}

func validNumericSeriesID(id string) bool {
	if id == "" || id == "0" || len(id) > 25 {
		return false
	}
	for _, r := range id {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// filterAppSuggestionCards removes rows that the signed App API marks as
// direct series cards (show_type=2), while leaving ordinary text suggestions intact.
func filterAppSuggestionCards(raw []byte, items []model.Suggestion) []model.Suggestion {
	var env struct {
		Data struct {
			Rows []json.RawMessage `json:"query_result_v2"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &env) != nil || len(env.Data.Rows) == 0 {
		return items
	}
	cards := make(map[string]int)
	for _, row := range env.Data.Rows {
		if suggestInt(suggestField(row, "show_type")) != 2 {
			continue
		}
		name := firstSuggestString(
			suggestField(row, "name"),
			suggestField(row, "book_name"),
			suggestField(row, "title"),
		)
		if name != "" {
			cards[name]++
		}
	}
	if len(cards) == 0 {
		return items
	}
	out := make([]model.Suggestion, 0, len(items))
	for _, item := range items {
		if cards[item.Text] > 0 {
			cards[item.Text]--
			continue
		}
		out = append(out, item)
	}
	return out
}

func parseAppSuggestSeries(raw []byte) []model.SeriesSummary {
	var env struct {
		Data struct {
			Rows []json.RawMessage `json:"query_result_v2"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &env) != nil {
		return nil
	}
	out := make([]model.SeriesSummary, 0, 20)
	for _, rowRaw := range env.Data.Rows {
		id := firstSuggestString(
			suggestField(rowRaw, "series_id"),
			suggestField(rowRaw, "book_id"),
			suggestNestedField(rowRaw, "video_data", "series_id"),
			suggestNestedField(rowRaw, "book_info", "book_id"),
		)
		title := firstSuggestString(
			suggestField(rowRaw, "name"),
			suggestField(rowRaw, "book_name"),
			suggestField(rowRaw, "title"),
		)
		if !validNumericSeriesID(id) || title == "" {
			continue
		}
		cover := firstSuggestString(
			suggestField(rowRaw, "thumb_url"),
			suggestField(rowRaw, "cover"),
			suggestField(rowRaw, "series_cover"),
			suggestField(rowRaw, "cover_url"),
			suggestNestedField(rowRaw, "video_data", "series_cover"),
			suggestNestedField(rowRaw, "video_data", "cover"),
			suggestNestedField(rowRaw, "book_info", "thumb_url"),
			suggestNestedField(rowRaw, "book_info", "cover"),
		)
		episodes := max(
			suggestInt(suggestField(rowRaw, "episode_count")),
			suggestInt(suggestField(rowRaw, "serial_count")),
			suggestInt(suggestNestedField(rowRaw, "video_data", "episode_cnt")),
		)
		category := firstSuggestString(
			suggestField(rowRaw, "category"),
			suggestField(rowRaw, "tag"),
			suggestNestedField(rowRaw, "video_data", "category"),
		)
		cover = normalizeSuggestImageURL(cover)
		out = append(out, model.SeriesSummary{ID: id, Title: title, CoverURL: cover, CoverExpiresAt: protocol.URLLifetime(cover), EpisodeCount: episodes, Category: category})
		if len(out) >= 20 {
			break
		}
	}
	return out
}

func parseWebSuggestSeries(raw []byte) ([]model.SeriesSummary, error) {
	var env struct {
		Suggestions []json.RawMessage `json:"suggest_list"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, err
	}
	out := make([]model.SeriesSummary, 0, 20)
	seen := make(map[string]struct{}, 20)
	for _, rowRaw := range env.Suggestions {
		if firstSuggestString(suggestField(rowRaw, "word_type")) != "short_play_name" {
			continue
		}
		id := firstSuggestString(suggestNestedField(rowRaw, "video_data", "series_id"))
		title := firstSuggestString(suggestNestedField(rowRaw, "video_data", "series_title"))
		if !validNumericSeriesID(id) || title == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		cover := firstSuggestString(suggestNestedField(rowRaw, "video_data", "series_cover"))
		episodes := suggestInt(suggestNestedField(rowRaw, "video_data", "episode_cnt"))
		description := firstSuggestString(suggestNestedField(rowRaw, "video_data", "series_intro"))
		category := parseSuggestCategories(suggestNestedField(rowRaw, "video_data", "category_list"))
		if category == "" {
			category = firstSuggestString(suggestNestedField(rowRaw, "video_data", "category"))
		}
		out = append(out, model.SeriesSummary{
			ID: id, Title: title, Description: description,
			CoverURL: normalizeSuggestImageURL(cover), CoverExpiresAt: protocol.URLLifetime(normalizeSuggestImageURL(cover)), EpisodeCount: episodes, Category: category,
		})
		if len(out) >= 20 {
			break
		}
	}
	return out, nil
}

func parseSuggestCategories(raw json.RawMessage) string {
	var categories []json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &categories) != nil {
		return ""
	}
	parts := make([]string, 0, 3)
	seen := make(map[string]struct{}, 3)
	for _, category := range categories {
		name := firstSuggestString(suggestField(category, "name"))
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		parts = append(parts, name)
		if len(parts) == 3 {
			break
		}
	}
	return strings.Join(parts, "/")
}

func suggestField(raw json.RawMessage, key string) json.RawMessage {
	var object map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &object) != nil {
		return nil
	}
	return object[key]
}

func suggestNestedField(raw json.RawMessage, objectKey, key string) json.RawMessage {
	return suggestField(suggestField(raw, objectKey), key)
}

func firstSuggestString(values ...json.RawMessage) string {
	for _, raw := range values {
		if len(raw) == 0 {
			continue
		}
		var text string
		if json.Unmarshal(raw, &text) == nil {
			if text = strings.TrimSpace(text); text != "" {
				return text
			}
			continue
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		var number json.Number
		if decoder.Decode(&number) == nil {
			return number.String()
		}
	}
	return ""
}

func suggestInt(raw json.RawMessage) int {
	value := firstSuggestString(raw)
	n, _ := strconv.Atoi(value)
	return n
}

func normalizeSuggestImageURL(value string) string {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "//") {
		return "https:" + value
	}
	return value
}
