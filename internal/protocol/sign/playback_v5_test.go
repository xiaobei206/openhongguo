package sign

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
)

func TestPlaybackV5SignKeepsTheTicketSlot(t *testing.T) {
	s := NewPlaybackV5Signer(1_794_000_000_000)
	body := []byte("gzip bytes")
	query, headers, err := s.Sign([][2]string{{"a", "1"}, {"_rticket", ""}, {"device_id", "7100000000000001"}}, 1_794_000_000_123, body, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(query, "a=1&_rticket=") || !strings.HasSuffix(query, "&device_id=7100000000000001") || strings.Count(query, "_rticket=") != 1 {
		t.Fatalf("query = %s", query)
	}
	if headers["x-medusa"] == "" || headers["x-helios"] == "" || headers["x-ss-stub"] == "" {
		t.Fatalf("headers = %v", headers)
	}
	query, _, err = s.Sign([][2]string{{"a", "1"}, {"device_id", "7100000000000001"}}, 1_794_000_000_123, body, nil)
	if err != nil || !strings.HasPrefix(query, "a=1&device_id=7100000000000001&_rticket=") {
		t.Fatalf("appended ticket query = %s err %v", query, err)
	}
}

func TestPlaybackV5SignOmitsStubForBodylessRequest(t *testing.T) {
	s := NewPlaybackV5Signer(1_794_000_000_000)
	query, headers, err := s.Sign([][2]string{{"video_id", "7100000000000301"}}, 1_794_000_000_123, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "video_id=7100000000000301") || !strings.Contains(query, "_rticket=") {
		t.Fatalf("query = %s", query)
	}
	if headers["x-khronos"] == "" || headers["x-helios"] == "" || headers["x-medusa"] == "" {
		t.Fatalf("headers = %v", headers)
	}
	if _, ok := headers["x-ss-stub"]; ok {
		t.Fatalf("bodyless request carried x-ss-stub: %v", headers)
	}
	if _, ok := headers["Content-Type"]; ok {
		t.Fatalf("bodyless request carried Content-Type: %v", headers)
	}
}

func TestPlaybackV5EmptyBodyUsesMD5OfEmptyBytes(t *testing.T) {
	s := NewPlaybackV5Signer(1_794_000_000_000)
	_, headers, err := s.Sign([][2]string{{"video_id", "123"}}, 1_794_000_000_123, []byte{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	sum := md5.Sum([]byte{})
	if got, want := headers["x-ss-stub"], strings.ToUpper(hex.EncodeToString(sum[:])); got != want {
		t.Fatalf("empty-body x-ss-stub = %q, want MD5(empty) %q", got, want)
	}
	_, noBodyHeaders, err := s.Sign([][2]string{{"video_id", "123"}}, 1_794_000_000_123, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := noBodyHeaders["x-ss-stub"]; ok {
		t.Fatalf("nil body unexpectedly has x-ss-stub: %#v", noBodyHeaders)
	}
}

func TestPlaybackV5EmitsCompleteMobileHeaderSuite(t *testing.T) {
	s := NewPlaybackV5Signer(1_794_000_000_000)
	body := []byte("gzip bytes")
	_, headers, err := s.Sign([][2]string{
		{"device_id", "7100000000000001"},
		{"version_name", "7.4.3.32"},
		{"device_type", "24129PN74C"},
		{"device_brand", "Xiaomi"},
		{"os_version", "15"},
		{"channel", "xiaomi_8662_64"},
	}, 1_794_000_000_123, body, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"x-khronos", "x-gorgon", "x-argus", "x-ladon", "x-helios", "x-medusa"} {
		if headers[key] == "" {
			t.Errorf("missing V5 security header %q", key)
		}
	}
	if headers["x-xs-from-web"] != "0" {
		t.Fatalf("x-xs-from-web = %q", headers["x-xs-from-web"])
	}
	gorgon, err := hex.DecodeString(headers["x-gorgon"])
	if err != nil || len(gorgon) < 6 {
		t.Fatalf("invalid x-gorgon header: %v", err)
	}
	if gorgon[4] != 0 || gorgon[5] != 0 {
		t.Fatalf("playback V5 Gorgon risk flags are not clear: %x", gorgon[4:6])
	}
}
func TestPlaybackV5SecDeviceTokenIs25CharsAndPrefixed(t *testing.T) {
	token := playbackV5SecDeviceToken("abcdefghijklmnopqrstuvwx")
	if len(token) != 25 || token[0] != 'A' {
		t.Fatalf("sec_device_token = %q (len=%d)", token, len(token))
	}
}

func TestPlaybackV5UsesRealArgusAndLadonEnvelopes(t *testing.T) {
	s := NewPlaybackV5Signer(1_794_000_000_000)
	_, headers, err := s.Sign([][2]string{
		{"aid", "8662"},
		{"iid", "install-id"},
		{"device_id", "7100000000000001"},
		{"version_name", "7.4.3.32"},
		{"device_type", "24129PN74C"},
		{"device_brand", "Xiaomi"},
		{"os_version", "15"},
		{"channel", "xiaomi_8662_64"},
	}, 1_794_000_000_123, []byte("gzip request bytes"), nil)
	if err != nil {
		t.Fatal(err)
	}
	argus, err := base64.StdEncoding.DecodeString(headers["x-argus"])
	if err != nil {
		t.Fatalf("x-argus is not base64: %v", err)
	}
	if len(argus) < 34 || argus[0] != 0xf2 || argus[1] != 0x81 || (len(argus)-2)%16 != 0 {
		t.Fatalf("x-argus is not a complete Argus 551 envelope: len=%d prefix=%x", len(argus), argus[:min(len(argus), 4)])
	}
	ladon, err := base64.StdEncoding.DecodeString(headers["x-ladon"])
	if err != nil {
		t.Fatalf("x-ladon is not base64: %v", err)
	}
	if len(ladon) < 36 {
		t.Fatalf("x-ladon looks like a timestamp placeholder, decoded length=%d", len(ladon))
	}
	if headers["x-medusa"] == "" {
		t.Fatal("V5 mobile Medusa envelope was dropped")
	}
}

func TestPlaybackV5UsesMobileQueryEscaping(t *testing.T) {
	s := NewPlaybackV5Signer(1_794_000_000_000)
	query, _, err := s.Sign([][2]string{
		{"device_id", "7100000000000001"},
		{"version_name", "7.4.3.32"},
		{"device_type", "A! B('c')~*_"},
		{"os_version", "15"},
		{"channel", "xiaomi_8662_64"},
	}, 1_794_000_000_123, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "device_type=A%21%20B%28%27c%27%29~*_") {
		t.Fatalf("V5 query did not use mobile encoding: %s", query)
	}
}
