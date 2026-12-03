package sign

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
)

// SignV3GET signs an App API GET using the mobile sign_v3 request family.
// baseURL is the exact origin plus path used on the wire; it is included in
// the Medusa input. Existing query-pair order is preserved, with ts and
// _rticket appended (or updated in place) as in the official request flow.
func SignV3GET(baseURL string, pairs [][2]string, nowMillis int64, deviceID, versionName string, entropy *Entropy) (string, map[string]string, error) {
	if baseURL == "" || nowMillis <= 0 {
		return "", nil, fmt.Errorf("invalid sign_v3 request input")
	}

	ent := Entropy{}
	if entropy != nil {
		ent = *entropy
	} else {
		ent = drawEntropy(nowMillis)
	}
	if ent.NowSecs == 0 {
		ent.NowSecs = nowMillis / 1000
	}

	ts := uint32(nowMillis / 1000)
	var query string
	var ticket int64
	found := false
	for offset := int64(0); offset < 128; offset++ {
		ticket = nowMillis + offset
		merged := append([][2]string(nil), pairs...)
		setV3Param(&merged, "ts", strconv.FormatUint(uint64(ts), 10))
		setV3Param(&merged, "_rticket", strconv.FormatInt(ticket, 10))
		query = encodeMobileQuery(merged)

		queryHash := sm3Sum([]byte(query))
		if branchOf(queryHash[:], make([]byte, 16), le32(ts)) == 0 {
			found = true
			break
		}
	}
	if !found {
		return "", nil, fmt.Errorf("sign_v3 query branch unavailable")
	}

	aid := queryValue(query, "aid")
	if aid == "" {
		aid = "8662"
	}
	bodyMD5 := [16]byte{}
	rnd := ent.GorgonRandom
	rawURL := baseURL + "?" + query
	medusa := assembleMedusaV3(rawURL, nil, false, ts, deviceID, versionName, ent)

	headers := map[string]string{
		"Accept":               "application/json; charset=utf-8,application/x-protobuf",
		"x-xs-from-web":        "0",
		"x-ss-req-ticket":      strconv.FormatInt(ticket, 10),
		"x-tt-request-tag":     "t=0;n=0",
		"sdk-version":          "2",
		"passport-sdk-version": "50561",
		"x-khronos":            strconv.FormatUint(uint64(ts), 10),
		"x-ladon":              ladonHeader(ts, randUint32()|1, aid),
		"x-argus":              argusHeader(query, bodyMD5, ts, randUint32()|1, aid, deviceID, queryValue(query, "iid")),
		"x-gorgon":             xGorgonWithFlags(query, nil, false, ts, rnd, [2]byte{}, 67503104),
		"x-helios":             assembleHelios(ts, rnd),
		"x-medusa":             medusa,
		"x-tt-dt":              "",
	}
	if _, err := base64.StdEncoding.DecodeString(headers["x-argus"]); err != nil {
		return "", nil, fmt.Errorf("sign_v3 generated invalid x-argus: %w", err)
	}
	return query, headers, nil
}

func encodeMobileQuery(pairs [][2]string) string {
	parts := make([]string, len(pairs))
	for i, pair := range pairs {
		parts[i] = encodeMobileComponent(pair[0]) + "=" + encodeMobileComponent(pair[1])
	}
	return strings.Join(parts, "&")
}

// encodeMobileComponent follows lvguo-core's mobile endpoint encoder: only
// alphanumeric, underscore, dot, hyphen, tilde and asterisk remain literal.
func encodeMobileComponent(value string) string {
	const safe = "_.-~*"
	var b strings.Builder
	for _, c := range []byte(value) {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || strings.ContainsRune(safe, rune(c)) {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}

func setV3Param(pairs *[][2]string, key, value string) {
	for i := range *pairs {
		if (*pairs)[i][0] == key {
			(*pairs)[i][1] = value
			return
		}
	}
	*pairs = append(*pairs, [2]string{key, value})
}
