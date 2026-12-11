package protocol

import (
	"strconv"
	"testing"
)

func TestNormalizeFeedFilterIDs(t *testing.T) {
	got := NormalizeFeedFilterIDs([]string{" 101 ", "202", "101", "not-an-id", "", "303"})
	want := []string{"101", "202", "303"}
	if len(got) != len(want) {
		t.Fatalf("normalized ids = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("normalized ids = %v, want %v", got, want)
		}
	}
	many := make([]string, 0, 80)
	for i := 1; i <= 80; i++ {
		many = append(many, strconv.Itoa(i))
	}
	if got := NormalizeFeedFilterIDs(many); len(got) != 60 || got[0] != "1" || got[59] != "60" {
		t.Fatalf("normalized cap result = %v (len %d)", got, len(got))
	}
}

func TestSignedCellChangePairsIncludesRecentImpressions(t *testing.T) {
	pairs := SignedCellChangePairs(SearchIdentity{}, FeedContinuation{
		CellID: "7100000000000301", SessionID: "feed-session", ClientTemplate: "7",
		ShowType: "407", TabType: "16", Offset: "12",
		FilterIDs: []string{"101", "202", "101", "invalid"},
	})
	got := make(map[string]string, len(pairs))
	for _, pair := range pairs {
		got[pair[0]] = pair[1]
	}
	for key, want := range map[string]string{
		"client_req_type":  "2",
		"filter_ids":       "101,202",
		"force_filter_ids": "101,202",
		"recent_impr_gid":  "101",
	} {
		if got[key] != want {
			t.Errorf("%s = %q, want %q", key, got[key], want)
		}
	}
	first := SignedCellChangePairs(SearchIdentity{}, FeedContinuation{CellID: "1", ShowType: "407", TabType: "16", Offset: "0"})
	for _, pair := range first {
		if pair[0] == "client_req_type" && pair[1] != "1" {
			t.Fatalf("first empty-session page type = %q, want 1", pair[1])
		}
	}
}

func TestFeedCursorRoundTripsFilterIDsAndReadsLegacyShape(t *testing.T) {
	original := FeedContinuation{
		CellID: "7100000000000301", SessionID: "feed-session", ClientTemplate: "7",
		ShowType: "407", TabType: "16", Offset: "6", FilterIDs: []string{"101", "202", "101"},
	}
	token, err := EncodeFeedCursor(original)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeFeedCursor(token)
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded.FilterIDs) != 2 || decoded.FilterIDs[0] != "101" || decoded.FilterIDs[1] != "202" {
		t.Fatalf("decoded filter IDs = %v", decoded.FilterIDs)
	}
	legacy, err := EncodeFeedCursor(FeedContinuation{
		CellID: original.CellID, SessionID: original.SessionID, ClientTemplate: original.ClientTemplate,
		ShowType: original.ShowType, TabType: original.TabType, Offset: original.Offset,
	})
	if err != nil {
		t.Fatal(err)
	}
	decodedLegacy, err := DecodeFeedCursor(legacy)
	if err != nil || len(decodedLegacy.FilterIDs) != 0 {
		t.Fatalf("legacy cursor decode = %+v, err=%v", decodedLegacy, err)
	}
}
