package sdk_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/beilunyang/openhongguo/adapters/httptransport"
	"github.com/beilunyang/openhongguo/adapters/memstore"
	"github.com/beilunyang/openhongguo/internal/protocol"
	"github.com/beilunyang/openhongguo/sdk"
)

func TestSuggestRichMergesSourcesAndCachesResults(t *testing.T) {
	var appRequests atomic.Int32
	apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case protocol.PathRegister:
			_, _ = w.Write(fixture(t, "register-response.json"))
		case "/service/2/app_alert_check/":
			w.WriteHeader(http.StatusOK)
		case protocol.PathSuggest:
			appRequests.Add(1)
			_, _ = w.Write([]byte(`{"code":0,"data":{"query_result_v2":[
				{"name":"App Drama","keyword":"app","word_type":1,"show_type":2,"series_id":"7100000000000101","thumb_url":"https://img.example/app.jpg?x-expires=1800003600","episode_count":12},
				{"name":"玄幻","keyword":"玄幻","word_type":1,"show_type":1}
			]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiServer.Close()

	var webRequests atomic.Int32
	webServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/incent_resource/suggestion" {
			http.NotFound(w, r)
			return
		}
		webRequests.Add(1)
		if r.URL.Query().Get("query") != "玄幻" || r.URL.Query().Get("app_id") != protocol.AID || r.URL.Query().Get("count") != "20" {
			t.Errorf("unexpected website query: %s", r.URL.RawQuery)
		}
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Errorf("public website request leaked credentials")
		}
		if r.Header.Get("Referer") != "https://hongguoduanju.com/" {
			t.Errorf("unexpected referer: %q", r.Header.Get("Referer"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"suggest_list":[
			{"word_type":"short_play_name","video_data":{"series_id":"7100000000000101","series_title":"App Drama","series_cover":"https://img.example/web-duplicate.jpg","episode_cnt":20}},
			{"word_type":"short_play_name","video_data":{"series_id":"7100000000000102","series_title":"Web Drama","series_cover":"//img.example/web.jpg","episode_cnt":8,"series_intro":"From the web","category_list":[{"name":"都市"},{"name":"悬疑"}]}}
		]}`))
	}))
	defer webServer.Close()

	client, err := sdk.NewClient(sdk.Options{
		Transport:          httptransport.New(),
		ProfileStore:       memstore.New(),
		APIOrigin:          apiServer.URL,
		RegisterOrigin:     apiServer.URL,
		ActivationOrigin:   apiServer.URL,
		DistributionOrigin: apiServer.URL,
		WebSuggestOrigin:   webServer.URL,
	})
	if err != nil {
		t.Fatal(err)
	}

	first, err := client.SuggestRich(context.Background(), " 玄幻 ")
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Items) == 0 || first.Items[0].Text != "玄幻" {
		t.Fatalf("native word suggestions missing or direct card leaked into words: %+v", first.Items)
	}
	if len(first.Series) != 2 || first.Series[0].ID != "7100000000000101" || first.Series[1].ID != "7100000000000102" {
		t.Fatalf("unexpected merged series: %+v", first.Series)
	}
	if first.Series[0].CoverURL != "https://img.example/app.jpg?x-expires=1800003600" || first.Series[0].EpisodeCount != 12 {
		t.Fatalf("native metadata should win over duplicate website row: %+v", first.Series[0])
	}
	if first.Series[1].CoverURL != "https://img.example/web.jpg" || first.Series[1].Category != "都市/悬疑" {
		t.Fatalf("website metadata was not normalized: %+v", first.Series[1])
	}
	if first.Series[0].CoverExpiresAt.Unix() != 1800003600 {
		t.Fatalf("native CoverExpiresAt = %v", first.Series[0].CoverExpiresAt)
	}

	second, err := client.SuggestRich(context.Background(), "玄幻")
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Series) != 2 || appRequests.Load() != 1 || webRequests.Load() != 1 {
		t.Fatalf("cache miss: app=%d web=%d result=%+v", appRequests.Load(), webRequests.Load(), second)
	}
}

func TestSuggestRetainsDirectResultRowsForBackwardCompatibility(t *testing.T) {
	apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case protocol.PathRegister:
			_, _ = w.Write(fixture(t, "register-response.json"))
		case "/service/2/app_alert_check/":
			w.WriteHeader(http.StatusOK)
		case protocol.PathSuggest:
			_, _ = w.Write([]byte(`{"code":0,"data":{"query_result_v2":[
				{"name":"Direct Drama","keyword":"7100000000000101","word_type":1,"show_type":2,"series_id":"7100000000000101"},
				{"name":"Ordinary Word","keyword":"Ordinary Word","word_type":1,"show_type":1}
			]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiServer.Close()
	client, err := sdk.NewClient(sdk.Options{
		Transport: httptransport.New(), ProfileStore: memstore.New(),
		APIOrigin: apiServer.URL, RegisterOrigin: apiServer.URL,
		ActivationOrigin: apiServer.URL, DistributionOrigin: apiServer.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	items, err := client.Suggest(context.Background(), "Direct")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Text != "Direct Drama" {
		t.Fatalf("legacy Suggest lost direct-result compatibility: %+v", items)
	}
}

func TestSuggestRichDoesNotSwallowErrorWhenOnlyInvalidCardsRemain(t *testing.T) {
	apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case protocol.PathRegister:
			_, _ = w.Write(fixture(t, "register-response.json"))
		case "/service/2/app_alert_check/":
			w.WriteHeader(http.StatusOK)
		case protocol.PathSuggest:
			_, _ = w.Write([]byte(`{"code":0,"data":{"query_result_v2":[
				{"name":"Placeholder","keyword":"Placeholder","word_type":1,"show_type":2,"series_id":"0"}
			]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiServer.Close()
	webServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer webServer.Close()
	client, err := sdk.NewClient(sdk.Options{
		Transport: httptransport.New(), ProfileStore: memstore.New(),
		APIOrigin: apiServer.URL, RegisterOrigin: apiServer.URL,
		ActivationOrigin: apiServer.URL, DistributionOrigin: apiServer.URL,
		WebSuggestOrigin: webServer.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.SuggestRich(context.Background(), "placeholder")
	if err == nil || result != nil {
		t.Fatalf("empty filtered sources should return their error, result=%+v err=%v", result, err)
	}
}

func TestSuggestRichFallsBackWhenWebsiteFails(t *testing.T) {
	apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case protocol.PathRegister:
			_, _ = w.Write(fixture(t, "register-response.json"))
		case "/service/2/app_alert_check/":
			w.WriteHeader(http.StatusOK)
		case protocol.PathSuggest:
			_, _ = w.Write([]byte(`{"code":0,"data":{"query_result_v2":[{"name":"Native Word","keyword":"Native Word","word_type":1}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiServer.Close()
	webServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer webServer.Close()

	client, err := sdk.NewClient(sdk.Options{
		Transport:          httptransport.New(),
		ProfileStore:       memstore.New(),
		APIOrigin:          apiServer.URL,
		RegisterOrigin:     apiServer.URL,
		ActivationOrigin:   apiServer.URL,
		DistributionOrigin: apiServer.URL,
		WebSuggestOrigin:   webServer.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.SuggestRich(context.Background(), "native")
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Items) != 1 || result.Items[0].Text != "Native Word" || len(result.Series) != 0 {
		t.Fatalf("unexpected fallback result: %+v", result)
	}
}

func TestSuggestRichReturnsEmptyWhenWebsiteSuggestionsAreDisabled(t *testing.T) {
	apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case protocol.PathRegister:
			_, _ = w.Write(fixture(t, "register-response.json"))
		case "/service/2/app_alert_check/":
			w.WriteHeader(http.StatusOK)
		case protocol.PathSuggest:
			_, _ = w.Write([]byte(`{"code":0,"data":{"query_result_v2":[]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiServer.Close()

	// Custom API origins intentionally disable the production website source.
	client, err := sdk.NewClient(sdk.Options{
		Transport: httptransport.New(), ProfileStore: memstore.New(),
		APIOrigin: apiServer.URL, RegisterOrigin: apiServer.URL,
		ActivationOrigin: apiServer.URL, DistributionOrigin: apiServer.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.SuggestRich(context.Background(), "no matching suggestions")
	if err != nil {
		t.Fatalf("an empty native result is not an error when website suggestions are disabled: %v", err)
	}
	if result == nil || len(result.Items) != 0 || len(result.Series) != 0 {
		t.Fatalf("unexpected empty suggestion result: %+v", result)
	}
}
