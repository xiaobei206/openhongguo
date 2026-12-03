package sign

import (
	"encoding/base64"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func TestSignV3GETUsesBranchZeroAndRealHeaders(t *testing.T) {
	const now = int64(1_700_000_000_123)
	entropy := &Entropy{
		NowSecs: 1_700_000_000, EnvLaunch: 103, EnvPID: 11691,
		MessageRandom: 0x12345678, Random: 0x23456789,
		PackedRandom: 0x3456789a, GorgonRandom: 0x1234, HeliosRandom: 0x456789ab,
	}
	pairs := [][2]string{
		{"iid", "7100000000000012"},
		{"device_id", "7100000000000011"},
		{"ac", "wifi"},
		{"channel", "update_64"},
		{"aid", "8662"},
		{"app_name", "novelread"},
		{"version_code", "74332"},
		{"version_name", "7.4.3.32"},
		{"device_platform", "android"},
		{"os", "android"},
	}
	query, headers, err := SignV3GET(
		"https://api5-normal-sinfonlinea.fqnovel.com/reading/bookapi/search/tab/v",
		pairs, now, "7100000000000011", "7.4.3.32", entropy,
	)
	if err != nil {
		t.Fatal(err)
	}
	values, err := url.ParseQuery(query)
	if err != nil {
		t.Fatal(err)
	}
	ts, _ := strconv.ParseUint(values.Get("ts"), 10, 32)
	ticket, _ := strconv.ParseInt(values.Get("_rticket"), 10, 64)
	if ts != uint64(now/1000) || ticket < now || ticket >= now+128 {
		t.Fatalf("unexpected V3 clock fields: ts=%d ticket=%d", ts, ticket)
	}
	queryHash := sm3Sum([]byte(query))
	if branchOf(queryHash[:], make([]byte, 16), le32(uint32(ts))) != 0 {
		t.Fatal("V3 query did not select branch zero")
	}
	if got := headers["x-khronos"]; got != values.Get("ts") {
		t.Fatalf("x-khronos=%q, ts=%q", got, values.Get("ts"))
	}
	if got := headers["x-ss-req-ticket"]; got != values.Get("_rticket") {
		t.Fatalf("request ticket=%q, query ticket=%q", got, values.Get("_rticket"))
	}
	if len(headers["x-argus"]) < 100 || len(headers["x-ladon"]) < 20 {
		t.Fatalf("real Argus/Ladon headers look truncated: argus=%d ladon=%d", len(headers["x-argus"]), len(headers["x-ladon"]))
	}
	argus, err := base64.StdEncoding.DecodeString(headers["x-argus"])
	if err != nil || len(argus) < 18 || argus[0] != 0xf2 || argus[1] != 0x81 || (len(argus)-2)%16 != 0 {
		t.Fatalf("invalid Argus envelope: len=%d err=%v", len(argus), err)
	}
	if got := headers["x-gorgon"]; len(got) != 52 || got[:4] != "8404" || got[8:12] != "0000" {
		t.Fatalf("V3 Gorgon flags/shape mismatch: %q", got)
	}
	if headers["x-medusa"] == "" || headers["x-helios"] == "" {
		t.Fatal("V3 Medusa/Helios header missing")
	}
	if headers["x-vc-bdturing-sdk-version"] != "" || headers["Content-Type"] != "" || headers["x-ss-stub"] != "" {
		t.Fatal("GET unexpectedly contains body-only headers")
	}
}

func TestSignV3GETDoesNotChangeLegacySignGET(t *testing.T) {
	const now = int64(1_700_000_000_123)
	entropy := &Entropy{NowSecs: 1_700_000_000, EnvLaunch: 103, EnvPID: 11691, GorgonRandom: 0x1234, HeliosRandom: 1, MessageRandom: 1, Random: 1, PackedRandom: 1}
	pairs := [][2]string{{"aid", "8662"}, {"iid", "7100000000000012"}, {"device_id", "7100000000000011"}}
	_, legacy := SignGET(pairs, now, "7100000000000011", "7.4.3.32", entropy)
	if len(legacy["x-argus"]) != 8 || len(legacy["x-ladon"]) != 8 {
		t.Fatalf("legacy signer behavior unexpectedly changed: argus=%q ladon=%q", legacy["x-argus"], legacy["x-ladon"])
	}
	_, v3, err := SignV3GET("https://api5-normal-sinfonlinea.fqnovel.com/test", pairs, now, "7100000000000011", "7.4.3.32", entropy)
	if err != nil {
		t.Fatal(err)
	}
	if len(v3["x-argus"]) <= 100 || len(v3["x-ladon"]) <= 20 {
		t.Fatal("V3 signer did not produce real Argus/Ladon")
	}
	if strings.HasPrefix(v3["x-argus"], legacy["x-argus"]) {
		t.Fatal("V3 signature unexpectedly reused the legacy placeholder")
	}
}

func TestEncodeV3QueryMatchesMobileEncoderEscaping(t *testing.T) {
	pairs := [][2]string{
		{"q", "A! B('c')~*_"},
		{"value", "中文/100%"},
	}
	got := encodeMobileQuery(pairs)
	want := "q=A%21%20B%28%27c%27%29~*_&value=%E4%B8%AD%E6%96%87%2F100%25"
	if got != want {
		t.Fatalf("encodeMobileQuery() = %q, want %q", got, want)
	}
}
