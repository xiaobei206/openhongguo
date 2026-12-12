package sdk

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/beilunyang/openhongguo/internal/protocol"
)

func TestDecodeBodyRejectsDecompressedResponseOverLimit(t *testing.T) {
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	if _, err := writer.Write(bytes.Repeat([]byte("x"), (8<<20)+1)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	_, err := decodeBody(&Response{
		StatusCode: 200,
		Headers:    map[string]string{"Content-Encoding": "gzip"},
		Body:       compressed.Bytes(),
	})
	if !errors.Is(err, ErrTransport) {
		t.Fatalf("decodeBody oversized response error = %v, want ErrTransport", err)
	}
}

func TestReadAnonymousPreservesHTTPStatusOnTypedErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   error
	}{
		{status: 401, want: ErrAuthenticationRequired},
		{status: 403, want: ErrAuthenticationRequired},
		{status: 429, want: ErrRateLimited},
	} {
		t.Run(fmt.Sprintf("http_%d", tc.status), func(t *testing.T) {
			_, err := readAnonymous(&Response{StatusCode: tc.status, Body: []byte(`{"code":0}`)})
			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want errors.Is(_, %v)", err, tc.want)
			}
			var apiErr *APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("error type = %T, want *APIError", err)
			}
			if apiErr.HTTPStatus != tc.status {
				t.Fatalf("HTTPStatus = %d, want %d", apiErr.HTTPStatus, tc.status)
			}
			if tc.status == 429 && !Retryable(err) {
				t.Fatal("HTTP 429 lost the existing retryable rate-limit behavior")
			}
			if tc.status != 429 && Retryable(err) {
				t.Fatalf("HTTP %d authentication error became retryable", tc.status)
			}
		})
	}

	_, err := readAnonymous(&Response{
		StatusCode: 200,
		Headers:    map[string]string{"Content-Type": "application/json"},
		Body:       []byte(`{"code":101108,"message":"please log in"}`),
	})
	if !errors.Is(err, ErrAuthenticationRequired) {
		t.Fatalf("business error = %v, want authentication required", err)
	}
	var codeErr *CodeError
	if !errors.As(err, &codeErr) {
		t.Fatalf("business error type = %T, want *CodeError", err)
	}
	if codeErr.HTTPStatus != 200 {
		t.Fatalf("business HTTPStatus = %d, want 200", codeErr.HTTPStatus)
	}

	_, err = readAnonymous(&Response{
		StatusCode: 200,
		Headers:    map[string]string{"Content-Type": "application/json"},
		Body:       []byte(`{"code":"auth_required","message":"please log in"}`),
	})
	if !errors.Is(err, ErrAuthenticationRequired) {
		t.Fatalf("string auth code = %v, want authentication required", err)
	}
	var authAPIError *APIError
	if !errors.As(err, &authAPIError) || authAPIError.HTTPStatus != 200 {
		t.Fatalf("string auth error = %#v, want HTTP status 200", err)
	}
	if stringsContains(err.Error(), "please log in") {
		t.Fatalf("string auth error leaked server message: %v", err)
	}
}

func TestAccountAndDRMErrorsStayDistinct(t *testing.T) {
	if errors.Is(ErrAuthenticationRequired, ErrDRMProtected) {
		t.Fatal("sentinels overlap")
	}
	auth := &APIError{HTTPStatus: 401, Code: "auth_required"}
	if !errors.Is(auth, ErrAuthenticationRequired) || errors.Is(auth, ErrDRMProtected) {
		t.Fatalf("auth classification failed: %v", auth)
	}
	if stringsContains(auth.Error(), "Bearer") || stringsContains(auth.Error(), "token") {
		t.Fatalf("api error text = %s", auth.Error())
	}
}

func stringsContains(s, sub string) bool {
	return len(sub) > 0 && len(s) >= len(sub) && (s == sub || len(s) > 0 && contains(s, sub))
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestCodeErrorMapsToOneSentinel(t *testing.T) {
	err := &CodeError{Code: 101108, Message: "请先登录", Kind: protocol.KindAuth}
	if !errors.Is(err, ErrAuthenticationRequired) {
		t.Fatal("auth code did not map to ErrAuthenticationRequired")
	}
	if errors.Is(err, ErrContentUnavailable) || Retryable(err) {
		t.Fatal("auth code classified as retryable or content")
	}
	gone := &CodeError{Code: 101001, Message: "合集已下架", Kind: protocol.KindContentGone}
	if !errors.Is(gone, ErrContentUnavailable) || Retryable(gone) {
		t.Fatal("content code classification is wrong")
	}
	limited := &CodeError{Code: 100, Message: `{"minBanTime":10,"maxBanTime":30}`, Kind: protocol.KindRateLimited}
	if !Retryable(limited) {
		t.Fatal("rate limit should be retryable")
	}
	if wait := RetryAfter(limited, time.Second); wait < 10*time.Second || wait > 30*time.Second {
		t.Fatalf("retry after = %v", wait)
	}
	if wait := RetryAfter(gone, 5*time.Second); wait != 5*time.Second {
		t.Fatalf("fallback retry after = %v", wait)
	}
}
