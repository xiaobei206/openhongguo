package protocol

import (
	"bytes"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/beilunyang/openhongguo/sdk/model"
)

func TestPassportTTEncryptRoundTripAndTamperDetection(t *testing.T) {
	seed := bytes.Repeat([]byte{0x5a}, 32)
	plain := []byte("{\"magic_tag\":\"ss_app_log\",\"header\":{\"cdid\":\"mini-cdid\"},\"_gen_time\":1800000000123}")
	envelope, err := PassportTTEncrypt(plain, seed)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(envelope[:6], passportTTMagic) || !bytes.Equal(envelope[6:38], seed) {
		t.Fatalf("unexpected Passport envelope prefix")
	}
	got, err := PassportTTDecrypt(envelope)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("decrypted payload = %s, want %s", got, plain)
	}
	envelope[len(envelope)-1] ^= 1
	if _, err := PassportTTDecrypt(envelope); err == nil {
		t.Fatal("tampered envelope passed digest/padding validation")
	}
}

func TestBuildMiniReelRegisterRequestContract(t *testing.T) {
	seed := bytes.Repeat([]byte{0x31}, 32)
	now := time.UnixMilli(1_800_000_000_123).UTC()
	id := MiniReelIdentity{
		CDID:       "b6d31de8-14b7-4c48-93c9-f1bcd4fbb220",
		OpenUDID:   "0123456789abcdef",
		ClientUDID: "2bdff0b4-fcd4-4b9b-b0cb-2b65c49dd1aa",
		Device:     model.DefaultDevice,
	}
	req, err := BuildMiniReelRegisterRequest(id, now, seed, 0x1234)
	if err != nil {
		t.Fatal(err)
	}
	values, err := url.ParseQuery(req.Query)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"cdid":         id.CDID,
		"openudid":     id.OpenUDID,
		"device_type":  model.DefaultDevice.Model,
		"device_brand": model.DefaultDevice.Brand,
		"version_code": "74332",
		"version_name": "7.4.3.32",
		"tt_data":      "a",
		"ts":           "1800000000",
		"_rticket":     "1800000000123",
		"package":      "com.phoenix.read",
	} {
		if got := values.Get(key); got != want {
			t.Errorf("query %s = %q, want %q", key, got, want)
		}
	}
	if !strings.HasPrefix(req.Headers["X-Gorgon"], "84043412") || len(req.Headers["X-Gorgon"]) != 52 {
		t.Fatalf("Passport Gorgon = %q", req.Headers["X-Gorgon"])
	}
	argus, err := base64.StdEncoding.DecodeString(req.Headers["X-Argus"])
	if err != nil || !bytes.Equal(argus, miniReelLE32(1800000000)) {
		t.Fatalf("X-Argus = %q (%x), want little-endian timestamp", req.Headers["X-Argus"], argus)
	}
	if req.Headers["Passport-Sdk-Version"] != "60755" || req.Headers["Passport-Sdk-Settings"] != "device_transfer_s_0,device_transfer_ab_1" {
		t.Fatalf("Passport headers = %#v", req.Headers)
	}
	bodyMD5 := md5.Sum(req.Body)
	if req.Headers["X-SS-STUB"] != hex.EncodeToString(bodyMD5[:]) {
		t.Fatalf("X-SS-STUB does not match encrypted body")
	}
	plain, err := PassportTTDecrypt(req.Body)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(plain, &decoded); err != nil {
		t.Fatal(err)
	}
	header, ok := decoded["header"].(map[string]any)
	if !ok || decoded["magic_tag"] != "ss_app_log" {
		t.Fatalf("decoded registration payload = %#v", decoded)
	}
	if int64(decoded["_gen_time"].(float64)) != now.UnixMilli() {
		t.Fatalf("gen time = %#v", decoded["_gen_time"])
	}
	for key, want := range map[string]string{
		"cdid": id.CDID, "clientudid": id.ClientUDID, "openudid": id.OpenUDID,
		"device_id": "0", "install_id": "0", "req_id": id.ClientUDID,
	} {
		if got, _ := header[key].(string); got != want {
			t.Errorf("header %s = %q, want %q", key, got, want)
		}
	}
}

func TestBuildMiniReelRegisterRequestHonorsPadProfile(t *testing.T) {
	seed := bytes.Repeat([]byte{0x41}, 32)
	device := model.DefaultDevice
	device.Pad = true
	id := MiniReelIdentity{
		CDID: "pad-cdid", OpenUDID: "pad-openudid", ClientUDID: "pad-clientudid",
		Device: device,
	}
	req, err := BuildMiniReelRegisterRequest(id, time.UnixMilli(1_800_000_000_123), seed, 7)
	if err != nil {
		t.Fatal(err)
	}
	values, err := url.ParseQuery(req.Query)
	if err != nil {
		t.Fatal(err)
	}
	if values.Get("dragon_device_type") != "pad" || values.Get("is_android_pad_screen") != "1" {
		t.Fatalf("pad query fields = dragon_device_type=%q is_android_pad_screen=%q",
			values.Get("dragon_device_type"), values.Get("is_android_pad_screen"))
	}
	plain, err := PassportTTDecrypt(req.Body)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Header map[string]any `json:"header"`
	}
	if err := json.Unmarshal(plain, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Header["device_category"] != "pad" || payload.Header["custom"].(map[string]any)["is_android_pad"] != float64(1) {
		t.Fatalf("pad header fields = %#v", payload.Header)
	}
}

func TestPassportGorgonIsDeterministic(t *testing.T) {
	body := []byte("passport registration test body")
	got := PassportGorgon("aid=8662&device_id=0&ts=1800000000", body, 1800000000, 0x1234)
	if !strings.HasPrefix(got, "84043412") || len(got) != 52 {
		t.Fatalf("malformed PassportGorgon %q", got)
	}
	again := PassportGorgon("aid=8662&device_id=0&ts=1800000000", body, 1800000000, 0x1234)
	if again != got {
		t.Fatalf("signature changed for identical input: %q != %q", got, again)
	}
}

func TestParseMiniReelRegisterResponseDecryptsEnvelope(t *testing.T) {
	seed := bytes.Repeat([]byte{0x63}, 32)
	encrypted, err := PassportTTEncrypt([]byte("{\"device_id_str\":\"711\",\"install_id_str\":\"722\",\"egdi\":\"fixture-egdi\"}"), seed)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseMiniReelRegisterResponse(encrypted)
	if err != nil {
		t.Fatal(err)
	}
	if got.DeviceID != "711" || got.InstallID != "722" || got.KlinkEGDI != "fixture-egdi" {
		t.Fatalf("registration result = %+v", got)
	}
}

func TestPassportTTDecryptRejectsInvalidEnvelope(t *testing.T) {
	if _, err := PassportTTDecrypt([]byte("not an envelope")); err == nil {
		t.Fatal("invalid envelope accepted")
	}
	if _, err := PassportTTEncrypt([]byte("x"), make([]byte, 31)); err == nil {
		t.Fatal("invalid seed accepted")
	}
	if _, err := BuildMiniReelRegisterRequest(MiniReelIdentity{CDID: "c", OpenUDID: "o", ClientUDID: "u"}, time.Now(), make([]byte, 31), 0); err == nil {
		t.Fatal("short registration seed accepted")
	}
}
