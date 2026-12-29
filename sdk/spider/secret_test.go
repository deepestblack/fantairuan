package spider

import (
	"context"
	"errors"
	"testing"
)

// recordingCaller 记录 SDK 交给宿主的 capability 请求，并回填预设结果。
type recordingCaller struct {
	requests []CapabilityRequest
	output   any
	err      error
}

func (r *recordingCaller) callCapability(_ context.Context, request CapabilityRequest, output any) error {
	r.requests = append(r.requests, request)
	if r.err != nil {
		return r.err
	}
	switch typed := output.(type) {
	case *struct {
		Value string `json:"value"`
	}:
		if payload, ok := r.output.(map[string]any); ok {
			typed.Value, _ = payload["value"].(string)
		}
	}
	return nil
}

func (r *recordingCaller) httpBodyLimit() int { return 1 << 20 }

// TestSecretReadsScopedField 是 SDK 侧的 conformance 等价用例（C-1）：
// Secret() 发出的能力 ID/操作/输入形状与 Host 契约一致，并解回 value。
func TestSecretReadsScopedField(t *testing.T) {
	caller := &recordingCaller{output: map[string]any{"value": "SESSDATA=abc"}}
	capabilities := hostCapabilities{caller: caller}
	value, err := capabilities.Secret(context.Background(), "cookie")
	if err != nil {
		t.Fatalf("secret: %v", err)
	}
	if value != "SESSDATA=abc" {
		t.Fatalf("value = %q", value)
	}
	if len(caller.requests) != 1 {
		t.Fatalf("requests = %+v", caller.requests)
	}
	request := caller.requests[0]
	if request.Capability != "source.secret.read" || request.Operation != "read" {
		t.Fatalf("request = %+v", request)
	}
	if request.Input["field"] != "cookie" {
		t.Fatalf("input = %#v", request.Input)
	}
}

// TestSecretEmptyWhenNotConfigured 覆盖 C-4：未配置返回空串且不报错。
func TestSecretEmptyWhenNotConfigured(t *testing.T) {
	caller := &recordingCaller{output: map[string]any{"value": ""}}
	value, err := hostCapabilities{caller: caller}.Secret(context.Background(), "cookie")
	if err != nil || value != "" {
		t.Fatalf("value = %q, err = %v", value, err)
	}
}

// TestSecretRejectsEmptyField 保持输入校验。
func TestSecretRejectsEmptyField(t *testing.T) {
	caller := &recordingCaller{}
	if _, err := (hostCapabilities{caller: caller}).Secret(context.Background(), ""); err == nil {
		t.Fatal("empty field must be rejected")
	}
	if len(caller.requests) != 0 {
		t.Fatalf("no capability call expected, got %+v", caller.requests)
	}
}

// TestSecretPropagatesHostDenial 覆盖 C-2/C-3 的 SDK 侧：Host 的拒绝原样上抛。
func TestSecretPropagatesHostDenial(t *testing.T) {
	denied := errors.New("PERMISSION_DENIED")
	caller := &recordingCaller{err: denied}
	if _, err := (hostCapabilities{caller: caller}).Secret(context.Background(), "cookie"); !errors.Is(err, denied) {
		t.Fatalf("err = %v, want host denial", err)
	}
}
