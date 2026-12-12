package protocol

import (
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"net/url"
	"strconv"
	"time"

	"github.com/beilunyang/openhongguo/sdk/model"
)

var passportTTMagic = []byte{0x74, 0x63, 0x05, 0x10, 0x00, 0x00}

const passportTTSaltHex = "4dd4c2e6b83162090e52b3c7a6733ba41cb2462b829ab58a196b39db57177524f49baf7f08e8d68d26a72e37c1a95a2f1f05a51892aef2949732b62a38aadd58"

// MiniReelIdentity is a playback-only identity registered through the
// MiniReel device endpoint. It is intentionally separate from DeviceProfile.
type MiniReelIdentity struct {
	DeviceID   string
	InstallID  string
	CDID       string
	OpenUDID   string
	ClientUDID string
	KlinkEGDI  string
	Device     model.Device
}

// MiniReelRegisterRequest contains the complete wire contract for one
// Passport-style MiniReel registration request.
type MiniReelRegisterRequest struct {
	Query   string
	Headers map[string]string
	Body    []byte
}

// BuildMiniReelRegisterRequest builds an independently encrypted MiniReel
// registration payload and its endpoint-specific Passport Gorgon headers.
// seed and nonce are caller-supplied to make protocol tests deterministic.
func BuildMiniReelRegisterRequest(id MiniReelIdentity, now time.Time, seed []byte, nonce uint16) (MiniReelRegisterRequest, error) {
	if id.CDID == "" || id.OpenUDID == "" || id.ClientUDID == "" {
		return MiniReelRegisterRequest{}, errors.New("mini-reel registration identity is incomplete")
	}
	if len(seed) != 32 {
		return MiniReelRegisterRequest{}, errors.New("mini-reel registration seed must be 32 bytes")
	}
	if now.IsZero() {
		return MiniReelRegisterRequest{}, errors.New("mini-reel registration timestamp is missing")
	}
	d := id.Device.OrDefault()
	deviceKind, padFlag := "phone", 0
	if d.Pad {
		deviceKind, padFlag = "pad", 1
	}
	stamp := now.UnixMilli()
	ts := uint32(stamp / 1000)
	versionCode := PlaybackVersionCode
	oaid := map[string]any{
		"req_id":             id.CDID,
		"hw_id_version_code": "0",
		"take_ms":            "6",
		"is_track_limited":   "false",
		"query_times":        "1",
		"id":                 id.CDID,
		"time":               strconv.FormatInt(stamp-200, 10),
	}
	header := map[string]any{
		"aid":                    8662,
		"access":                 "wifi",
		"app_version":            PlaybackVersionName,
		"app_version_minor":      PlaybackVersionName,
		"channel":                d.Channel,
		"device_brand":           d.Brand,
		"device_manufacturer":    d.Brand,
		"device_model":           d.Model,
		"device_category":        deviceKind,
		"device_platform":        "android",
		"os":                     "Android",
		"os_api":                 d.OSAPI,
		"os_version":             d.OSVersion,
		"density_dpi":            d.DPI,
		"display_density":        "xhdpi",
		"resolution":             d.Resolution,
		"language":               "zh",
		"timezone":               8,
		"tz_name":                "Asia/Shanghai",
		"tz_offset":              28800,
		"region":                 "CN",
		"package":                Package,
		"version_code":           versionCode,
		"manifest_version_code":  versionCode,
		"update_version_code":    versionCode,
		"apk_first_install_time": stamp,
		"cdid":                   id.CDID,
		"clientudid":             id.ClientUDID,
		"openudid":               id.OpenUDID,
		"cpu_abi":                "arm64-v8a",
		"display_name":           "红果免费短剧",
		"sdk_version":            "3.7.2",
		"sdk_target_version":     29,
		"sdk_flavor":             "china",
		"guest_mode":             0,
		"is_system_app":          0,
		"not_request_sender":     0,
		"oaid_may_support":       true,
		"ipv6_list":              []any{},
		"sim_serial_number":      []any{},
		"device_id":              "0",
		"install_id":             "0",
		"req_id":                 id.ClientUDID,
		"oaid":                   oaid,
		"custom": map[string]any{
			"is_android_fold": 0, "filter_warn": 0, "web_ua": "",
			"is_android_pad": padFlag, "client_ipv4": "",
		},
	}
	payload, err := json.Marshal(map[string]any{
		"magic_tag": "ss_app_log",
		"header":    header,
		"_gen_time": stamp,
	})
	if err != nil {
		return MiniReelRegisterRequest{}, fmt.Errorf("marshal mini-reel registration: %w", err)
	}
	body, err := PassportTTEncrypt(payload, seed)
	if err != nil {
		return MiniReelRegisterRequest{}, err
	}

	values := url.Values{
		"channel":                 {d.Channel},
		"cdid":                    {id.CDID},
		"openudid":                {id.OpenUDID},
		"version_code":            {strconv.Itoa(versionCode)},
		"version_name":            {PlaybackVersionName},
		"device_platform":         {"android"},
		"os":                      {"android"},
		"ssmix":                   {"a"},
		"device_type":             {d.Model},
		"device_brand":            {d.Brand},
		"language":                {"zh"},
		"os_api":                  {strconv.Itoa(d.OSAPI)},
		"os_version":              {d.OSVersion},
		"manifest_version_code":   {strconv.Itoa(versionCode)},
		"resolution":              {d.Resolution},
		"dpi":                     {strconv.Itoa(d.DPI)},
		"update_version_code":     {strconv.Itoa(versionCode)},
		"host_abi":                {"arm64-v8a"},
		"dragon_device_type":      {deviceKind},
		"pv_player":               {strconv.Itoa(versionCode)},
		"compliance_status":       {"0"},
		"need_personal_recommend": {"1"},
		"player_so_load":          {"1"},
		"is_android_pad_screen":   {strconv.Itoa(padFlag)},
		"tt_data":                 {"a"},
		"ts":                      {strconv.FormatUint(uint64(ts), 10)},
		"_rticket":                {strconv.FormatInt(stamp, 10)},
		"package":                 {Package},
	}
	query := values.Encode()
	bodyMD5 := md5.Sum(body)
	headers := map[string]string{
		"User-Agent":                PlaybackUserAgent(d),
		"Content-Type":              "application/octet-stream;tt-data=a",
		"Accept":                    "application/json; charset=utf-8,application/x-protobuf",
		"Content-Encoding":          "gzip",
		"X-Tt-Request-Tag":          "t=0;n=1",
		"Log-Encode-Type":           "gzip",
		"Lc":                        "102",
		"Sdk-Version":               "2",
		"Passport-Sdk-Version":      "60755",
		"Passport-Sdk-Settings":     "device_transfer_s_0,device_transfer_ab_1",
		"X-SS-DP":                   AID,
		"X-Vc-Bdturing-Sdk-Version": "4.0.3.cn",
		"X-Tt-Store-Region":         "cn",
		"X-Tt-Store-Region-Src":     "did",
		"X-Khronos":                 strconv.FormatUint(uint64(ts), 10),
		"X-Argus":                   base64.StdEncoding.EncodeToString(miniReelLE32(ts)),
		"X-SS-Req-Ticket":           strconv.FormatInt(stamp, 10),
		"X-SS-STUB":                 hex.EncodeToString(bodyMD5[:]),
		"X-Gorgon":                  PassportGorgon(query, body, ts, nonce),
	}
	return MiniReelRegisterRequest{Query: query, Headers: headers, Body: body}, nil
}

func miniReelLE32(v uint32) []byte {
	return []byte{byte(v), byte(v >> 8), byte(v >> 16), byte(v >> 24)}
}

// PassportTTEncrypt gzip-compresses, SHA-512 authenticates, and AES-CBC
// encrypts a Passport tt-data payload. The random seed is carried in the
// envelope so a compatible response can derive the same key material.
func PassportTTEncrypt(plain, seed []byte) ([]byte, error) {
	if len(seed) != 32 {
		return nil, errors.New("passport tt-data seed must be 32 bytes")
	}
	var compressed bytes.Buffer
	gz, err := gzip.NewWriterLevel(&compressed, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	gz.Header.ModTime = time.Unix(0, 0).UTC()
	gz.Header.OS = 0
	if _, err := gz.Write(plain); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	zipBody := compressed.Bytes()
	if len(zipBody) >= 10 {
		copy(zipBody[:10], []byte{0x1f, 0x8b, 8, 0, 0, 0, 0, 0, 0, 0})
	}
	digest := sha512.Sum512(zipBody)
	payload := make([]byte, 0, sha512.Size+len(zipBody)+aes.BlockSize)
	payload = append(payload, digest[:]...)
	payload = append(payload, zipBody...)
	padding := aes.BlockSize - len(payload)%aes.BlockSize
	for i := 0; i < padding; i++ {
		payload = append(payload, byte(padding))
	}
	key, iv := passportTTKey(seed)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	encrypted := make([]byte, len(payload))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(encrypted, payload)
	out := make([]byte, 0, len(passportTTMagic)+len(seed)+len(encrypted))
	out = append(out, passportTTMagic...)
	out = append(out, seed...)
	out = append(out, encrypted...)
	return out, nil
}

// PassportTTDecrypt validates and opens a Passport tt-data response envelope.
func PassportTTDecrypt(envelope []byte) ([]byte, error) {
	if len(envelope) < 6+32+80 || !bytes.Equal(envelope[:6], passportTTMagic) || (len(envelope)-38)%aes.BlockSize != 0 {
		return nil, errors.New("invalid passport tt-data envelope")
	}
	seed := envelope[6:38]
	key, iv := passportTTKey(seed)
	ciphertext := envelope[38:]
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	plain := make([]byte, len(ciphertext))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, ciphertext)
	if len(plain) == 0 {
		return nil, errors.New("empty passport tt-data payload")
	}
	padding := int(plain[len(plain)-1])
	if padding < 1 || padding > aes.BlockSize || padding > len(plain) {
		return nil, errors.New("invalid passport tt-data padding")
	}
	for _, b := range plain[len(plain)-padding:] {
		if int(b) != padding {
			return nil, errors.New("invalid passport tt-data padding")
		}
	}
	plain = plain[:len(plain)-padding]
	if len(plain) < sha512.Size {
		return nil, errors.New("passport tt-data digest is missing")
	}
	compressed := plain[sha512.Size:]
	digest := sha512.Sum512(compressed)
	if !bytes.Equal(plain[:sha512.Size], digest[:]) {
		return nil, errors.New("passport tt-data digest mismatch")
	}
	gz, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, fmt.Errorf("open passport gzip payload: %w", err)
	}
	defer gz.Close()
	out, err := io.ReadAll(io.LimitReader(gz, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("read passport gzip payload: %w", err)
	}
	if len(out) >= 8<<20 {
		return nil, errors.New("passport tt-data payload exceeds size limit")
	}
	return out, nil
}

func passportTTKey(seed []byte) ([]byte, []byte) {
	first := sha512.Sum512(seed)
	salt, _ := hex.DecodeString(passportTTSaltHex)
	material := make([]byte, 0, len(first)+len(salt))
	material = append(material, first[:]...)
	material = append(material, salt...)
	derived := sha512.Sum512(material)
	return derived[:16], derived[16:32]
}

// ParseMiniReelRegisterResponse transparently accepts encrypted Passport
// responses and the plaintext JSON form used by deterministic test servers.
func ParseMiniReelRegisterResponse(raw []byte) (RegisterResult, error) {
	if bytes.HasPrefix(raw, passportTTMagic) {
		plain, err := PassportTTDecrypt(raw)
		if err != nil {
			return RegisterResult{}, err
		}
		raw = plain
	}
	return ParseRegister(raw)
}

// PassportGorgon builds the endpoint-specific Passport Gorgon header.
func PassportGorgon(query string, body []byte, ts uint32, nonce uint16) string {
	queryMD5 := md5.Sum([]byte(query))
	bodyMD5 := [16]byte{}
	if len(body) > 0 {
		bodyMD5 = md5.Sum(body)
	}
	var data [20]byte
	copy(data[0:4], queryMD5[:4])
	copy(data[4:8], bodyMD5[:4])
	copy(data[12:16], miniReelLE32(67503104))
	data[16] = byte(ts >> 24)
	data[17] = byte(ts >> 16)
	data[18] = byte(ts >> 8)
	data[19] = byte(ts)

	key := [8]byte{0x4a, 0, 0x16, byte(nonce >> 8), 0x47, 0x6c, 0, byte(nonce)}
	var s [256]byte
	for i := range s {
		s[i] = byte(i)
	}
	j := 0
	for i := 0; i < 256; i++ {
		j = (j + int(s[i]) + int(key[i%len(key)])) & 255
		s[i] = s[j]
	}
	j = 0
	for i := range data {
		j = (j + int(s[i+1])) & 255
		y := s[j]
		s[i+1] = y
		data[i] ^= s[(int(y)*2)&255]
	}
	snapshot := data
	for i := range data {
		rot := bits.RotateLeft8(snapshot[i], 4)
		next := snapshot[(i+1)%len(snapshot)]
		data[i] = ^(bits.Reverse8(rot^next) ^ 20)
	}
	out := []byte{0x84, 4, byte(nonce), byte(nonce >> 8), 0, 0}
	out = append(out, data[:]...)
	return hex.EncodeToString(out)
}
