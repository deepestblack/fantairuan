package tvmaxerr

import (
	"errors"
	"testing"
	"time"
)

func TestWithHelpersDoNotMutateTheSourceError(t *testing.T) {
	base := New(CodeProviderUnavailable, "网盘暂不可用")
	base.Details = map[string]any{"hint": "稍后重试"}

	decorated := base.
		WithRequestID("err_abc123").
		WithSource("plugin.demo", "source-1").
		WithRetry(2 * time.Second)

	if base.RequestID != "" || base.PluginID != "" || base.SourceID != "" || base.Retryable {
		t.Fatalf("source error was mutated: %#v", base)
	}
	if decorated.RequestID != "err_abc123" || decorated.PluginID != "plugin.demo" ||
		decorated.SourceID != "source-1" || !decorated.Retryable ||
		decorated.RetryAfter != 2*time.Second {
		t.Fatalf("decorated error = %#v", decorated)
	}
}

func TestCloneCopiesDetailsMap(t *testing.T) {
	base := New(CodePermissionDenied, "无权限")
	base.Details = map[string]any{"hint": "检查账号"}

	clone := base.Clone()
	clone.Details["hint"] = "已修改"

	if base.Details["hint"] != "检查账号" {
		t.Fatalf("clone shares Details with source: %v", base.Details["hint"])
	}

	reauth := base.WithNetdiskReauth("quark", "acct_1", "host")
	if _, ok := base.Details["action"]; ok {
		t.Fatal("WithNetdiskReauth mutated the source Details map")
	}
	if _, ok := reauth.Details["action"]; !ok {
		t.Fatal("WithNetdiskReauth did not decorate the clone")
	}
}

func TestErrorHelpersTolerateNil(t *testing.T) {
	var nilErr *Error
	if got := nilErr.Clone(); got != nil {
		t.Fatalf("Clone(nil) = %v", got)
	}
	if got := nilErr.WithRequestID("x"); got != nil {
		t.Fatalf("WithRequestID(nil) = %v", got)
	}
	if got := nilErr.WithNetdiskReauth("quark", "acct_1", "host"); got != nil {
		t.Fatalf("WithNetdiskReauth(nil) = %v", got)
	}
}

func TestAsReturnsTheOutermostErrorInAWrappedChain(t *testing.T) {
	inner := Wrap(CodeNetworkError, "连接失败", errors.New("dial tcp: refused"))
	outer := Wrap(CodeProviderUnavailable, "网盘不可用", inner)

	got, ok := As(outer)
	if !ok || got != outer {
		t.Fatalf("As(outer) = %v, %v; want the outer *Error", got, ok)
	}
	if Code(outer) != CodeProviderUnavailable {
		t.Fatalf("Code(outer) = %q", Code(outer))
	}
	if !Is(inner, CodeNetworkError) {
		t.Fatalf("Is(inner) = false")
	}
}
