package httptransport

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"net/http/httptest"
	"testing"

	"github.com/beilunyang/openhongguo/sdk"
)

func TestTransportRefusesCredentialHeaders(t *testing.T) {
	tr := New()
	_, err := tr.Do(context.Background(), &sdk.Request{
		Method: http.MethodGet, URL: "http://127.0.0.1/unused",
		Headers: map[string]string{"Cookie": "session=nope"},
	})
	if !errors.Is(err, sdk.ErrAuthenticationRequired) {
		t.Fatalf("err = %v", err)
	}
}

func TestGuestCookieRejectsAppendedOrDuplicateAccountCookies(t *testing.T) {
	valid := "passport_csrf_token=; passport_csrf_token_default=; store-region=cn; store-region-src=did; install_id=1; ttreq=abc"
	for _, cookie := range []string{
		valid + "; sessionid=account",
		valid + "; odin_tt=account",
		valid + "; install_id=account",
		"passport_csrf_token=; passport_csrf_token_default=; install_id=1; ttreq=abc; unknown=value",
	} {
		if guestCookieAllowed(cookie) {
			t.Errorf("guest cookie accepted unsafe extension: %q", cookie)
		}
	}
}

func TestTransportRejectsOversizedResponseInsteadOfTruncating(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat("x", (8<<20)+1))
	}))
	defer server.Close()
	_, err := New().Do(context.Background(), &sdk.Request{Method: http.MethodGet, URL: server.URL})
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("oversized response error = %v", err)
	}
}

func TestTransportAllowsAnonymousGuestCookie(t *testing.T) {
	tr := New()
	_, err := tr.Do(context.Background(), &sdk.Request{
		Method: http.MethodGet, URL: "http://127.0.0.1:1/unused",
		Headers: map[string]string{"Cookie": "passport_csrf_token=; passport_csrf_token_default=; store-region=cn; store-region-src=did; install_id=1; ttreq=abc"},
	})
	if errors.Is(err, sdk.ErrAuthenticationRequired) {
		t.Fatal("guest cookie refused")
	}
}
