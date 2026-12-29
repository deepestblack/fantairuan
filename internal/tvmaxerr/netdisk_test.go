package tvmaxerr

import (
	"strings"
	"testing"
)

func TestNeedsNetdiskReauth(t *testing.T) {
	cases := []struct {
		code   string
		handle string
		want   bool
	}{
		{CodeAuthenticationRequired, "", true},
		{CodeCredentialRefreshFailed, "", true},
		{CodePermissionDenied, "acct_1", true},
		{CodePermissionDenied, "", false},
		{CodeMediaExpired, "acct_1", true},
		{CodeMediaExpired, "", false},
		{CodeNetworkError, "acct_1", false},
	}
	for _, tc := range cases {
		if got := NeedsNetdiskReauth(tc.code, tc.handle); got != tc.want {
			t.Errorf("NeedsNetdiskReauth(%q, %q) = %v, want %v", tc.code, tc.handle, got, tc.want)
		}
	}
}

func TestWithNetdiskReauthExpiredURLKeepsAccount(t *testing.T) {
	err := New(CodeMediaExpired, "播放地址已过期").
		WithNetdiskReauth("quark", "acct_1", "com.tvmax.wogg")
	action, _ := err.Details["action"].(map[string]any)
	if action["kind"] != NetdiskReauthAction || action["account_handle"] != "acct_1" {
		t.Fatalf("action = %#v", action)
	}
	if hint, _ := err.Details["hint"].(string); hint == "" {
		t.Fatal("media-expired reauth hint is empty")
	}
}

func TestWithNetdiskReauthHintDoesNotAssumeQRLogin(t *testing.T) {
	err := New(CodeAuthenticationRequired, "登录已过期").
		WithNetdiskReauth("ali", "acct_1", "host")
	hint, _ := err.Details["hint"].(string)
	if strings.Contains(hint, "扫码") {
		t.Fatalf("host cannot assume QR login, hint = %q", hint)
	}
}

func TestProviderUnavailableIsNotLoginExpiry(t *testing.T) {
	if NeedsNetdiskReauth(CodeProviderUnavailable, "acct_1") {
		t.Fatal("a generic provider failure must not claim the login expired")
	}
}
