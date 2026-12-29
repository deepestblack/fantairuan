package contract

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/deepestblack/fantairuan/internal/protocol"
	"github.com/deepestblack/fantairuan/internal/tvmaxerr"
)

type fixture struct {
	Description  string          `json:"description"`
	Schema       string          `json:"schema"`
	ResultSchema string          `json:"result_schema"`
	Instance     json.RawMessage `json:"instance"`
}

func loadRegistry(t *testing.T) *Registry {
	t.Helper()
	reg, err := Load(os.DirFS("../.."), "schemas")
	if err != nil {
		t.Fatalf("加载 Schema 失败: %v", err)
	}
	return reg
}

func loadFixtures(t *testing.T, dir string) map[string]fixture {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", dir, err)
	}
	out := make(map[string]fixture, len(entries))
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatalf("读取 %s 失败: %v", e.Name(), err)
		}
		var f fixture
		if err := json.Unmarshal(raw, &f); err != nil {
			t.Fatalf("%s: %v", e.Name(), err)
		}
		out[e.Name()] = f
	}
	return out
}

func TestValidFixtures(t *testing.T) {
	reg := loadRegistry(t)
	fixtures := loadFixtures(t, "../../examples/valid")
	if len(fixtures) == 0 {
		t.Fatal("examples/valid 为空")
	}
	for name, f := range fixtures {
		t.Run(name, func(t *testing.T) {
			if err := reg.ValidateJSON(f.Schema, f.Instance); err != nil {
				t.Fatalf("%s 应通过校验: %v", f.Description, err)
			}
			if f.ResultSchema == "" {
				return
			}
			var envelope map[string]json.RawMessage
			if err := json.Unmarshal(f.Instance, &envelope); err != nil {
				t.Fatal(err)
			}
			result, ok := envelope["result"]
			if !ok {
				return
			}
			if err := reg.ValidateJSON(f.ResultSchema, result); err != nil {
				t.Fatalf("%s 的 result 应通过校验: %v", f.Description, err)
			}
		})
	}
}

func TestInvalidFixtures(t *testing.T) {
	reg := loadRegistry(t)
	fixtures := loadFixtures(t, "../../examples/invalid")
	if len(fixtures) == 0 {
		t.Fatal("examples/invalid 为空")
	}
	for name, f := range fixtures {
		t.Run(name, func(t *testing.T) {
			if err := reg.ValidateJSON(f.Schema, f.Instance); err != nil {
				return
			}
			if f.ResultSchema != "" {
				var envelope map[string]json.RawMessage
				if err := json.Unmarshal(f.Instance, &envelope); err != nil {
					t.Fatal(err)
				}
				if result, ok := envelope["result"]; ok {
					if err := reg.ValidateJSON(f.ResultSchema, result); err != nil {
						return
					}
				}
			}
			t.Fatalf("%s 应被拒绝，但通过了校验", f.Description)
		})
	}
}

func TestGoldenRoundTrip(t *testing.T) {
	for _, dir := range []string{"../../examples/valid"} {
		for name, f := range loadFixtures(t, dir) {
			var first any
			if err := json.Unmarshal(f.Instance, &first); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			encoded, err := json.Marshal(first)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			var second any
			if err := json.Unmarshal(encoded, &second); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if !reflect.DeepEqual(first, second) {
				t.Fatalf("%s: JSON 往返不一致", name)
			}
		}
	}
}

func TestMethodRegistryMatchesProtocol(t *testing.T) {
	reg := loadRegistry(t)
	for _, d := range []protocol.Domain{protocol.DomainVOD, protocol.DomainLive} {
		got := reg.Methods(d)
		want := append([]string(nil), protocol.Methods(d)...)
		sort.Strings(want)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s 方法集合不一致:\n got=%v\nwant=%v", d, got, want)
		}
		for _, m := range want {
			if _, ok := reg.InputSchema(d, m); !ok {
				t.Fatalf("%s 缺少输入 Schema", m)
			}
			if _, ok := reg.ResultSchema(d, m); !ok {
				t.Fatalf("%s 缺少结果 Schema", m)
			}
		}
	}
}

func TestCapabilityRegistry(t *testing.T) {
	reg := loadRegistry(t)
	cases := map[string][]string{
		"http.request":           {"batch", "request"},
		"session.cookie.write":   {"delete", "set"},
		"storage.read":           {"list", "read"},
		"storage.write":          {"delete", "write"},
		"cloud_drive.share.read": {"list_files", "register_share"},
		"media.fetch":            nil,
	}
	for capability, want := range cases {
		got := reg.CapabilityOperations(capability)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s operations = %v, want %v", capability, got, want)
		}
	}
	if err := reg.ValidateCapabilityInput("http.request", "request", map[string]any{
		"method": "GET",
		"url":    "https://example.com/a",
	}); err != nil {
		t.Fatalf("合法输入被拒: %v", err)
	}
	if err := reg.ValidateCapabilityInput("http.request", "request", map[string]any{
		"method": "TRACE",
		"url":    "https://example.com/a",
	}); err == nil {
		t.Fatal("非法 method 未被拒绝")
	}
	if err := reg.ValidateCapabilityInput("media.fetch", "request", map[string]any{}); err == nil {
		t.Fatal("media.fetch 不应允许调用")
	}
}

// 回归：云端网盘 list_files 的分页字段曾误用 page_size，
// 与 Schema 的 limit 不一致导致所有分页请求在 Host 校验阶段被拒绝。
func TestCloudDriveListFilesUsesLimitField(t *testing.T) {
	reg := loadRegistry(t)
	valid := map[string]any{
		"cloud_resource_id": "cr_01HZYexample",
		"page_request":      map[string]any{"limit": 50},
	}
	if err := reg.ValidateCapabilityInput("cloud_drive.share.read", "list_files", valid); err != nil {
		t.Fatalf("limit 分页应通过校验: %v", err)
	}
	legacy := map[string]any{
		"cloud_resource_id": "cr_01HZYexample",
		"page_request":      map[string]any{"page_size": 50},
	}
	if err := reg.ValidateCapabilityInput("cloud_drive.share.read", "list_files", legacy); err == nil {
		t.Fatal("旧 page_size 字段不应通过校验")
	}
}

func TestProxyResponseBodyLimit(t *testing.T) {
	reg := loadRegistry(t)
	schemaID, ok := reg.ResultSchema(protocol.DomainVOD, "vod.proxy.handle")
	if !ok {
		t.Fatal("缺少 vod.proxy.handle 结果 Schema")
	}

	atLimit := base64.StdEncoding.EncodeToString(make([]byte, maxProxyBodyBytes))
	if err := reg.ValidateJSON(schemaID, proxyResponseJSON(t, atLimit)); err != nil {
		t.Fatalf("4 MiB 响应应通过校验: %v", err)
	}

	overLimit := base64.StdEncoding.EncodeToString(make([]byte, maxProxyBodyBytes+1))
	assertResourceLimit(t, reg.ValidateJSON(schemaID, proxyResponseJSON(t, overLimit)))

	unpadded := base64.RawStdEncoding.EncodeToString(make([]byte, maxProxyBodyBytes+2))
	if err := reg.ValidateJSON(schemaID, proxyResponseJSON(t, unpadded)); err == nil {
		t.Fatal("非规范（无填充）base64 响应应被拒绝")
	}
}

func TestValidateCapabilityOutputAcceptsGoNativeMaps(t *testing.T) {
	reg := loadRegistry(t)
	out := map[string]any{
		"status":      200,
		"headers":     map[string]string{"Content-Type": "text/html"},
		"body_base64": base64.StdEncoding.EncodeToString([]byte("<html></html>")),
		"final_url":   "https://example.com/",
	}
	if err := reg.ValidateCapabilityOutput("http.request", "request", out); err != nil {
		t.Fatalf("http.request output 应通过校验: %v", err)
	}
}

// 回归：http.request/batch 在 x-operations 已声明，但 CapabilityRequest
// allOf 枚举曾只允许 "request"，插件一用 batch 就被 Schema 校验拒绝
// （"value must be 'request'"）。batch 请求必须通过整请求校验，
// 且 input 仍按 HttpRequestBatchInput 校验。
func TestValidateCapabilityRequestAcceptsHTTPBatch(t *testing.T) {
	reg := loadRegistry(t)
	valid := map[string]any{
		"capability": "http.request",
		"operation":  "batch",
		"input": map[string]any{
			"requests": []any{
				map[string]any{"method": "GET", "url": "https://example.com/a"},
				map[string]any{"method": "HEAD", "url": "https://example.com/b"},
			},
		},
	}
	if err := reg.ValidateCapabilityRequest(valid); err != nil {
		t.Fatalf("http.request/batch 应通过校验: %v", err)
	}
	invalid := map[string]any{
		"capability": "http.request",
		"operation":  "batch",
		"input":      map[string]any{"requests": []any{}},
	}
	if err := reg.ValidateCapabilityRequest(invalid); err == nil {
		t.Fatal("空 requests 的 batch 未被拒绝")
	}
}

func TestMediaUriAcceptsNonASCIIPath(t *testing.T) {
	reg := loadRegistry(t)
	const schemaID = "urn:tvmax:schema:vod-domain/models#/$defs/VODMediaCandidate"
	check := func(url string) error {
		raw, err := json.Marshal(map[string]any{
			"id": "c1", "protocol": "hls", "delivery": "direct", "url": url,
		})
		if err != nil {
			t.Fatal(err)
		}
		return reg.ValidateJSON(schemaID, raw)
	}
	for _, url := range []string{
		"https://c1.ddbbffcdn.com/video/wulinwaichuan2006/第01集/index.m3u8",
		"https://cdn.example.com/live/第1集.m3u8?token=中文",
		"HTTPS://cdn.example.com/live/index.m3u8",
	} {
		if err := check(url); err != nil {
			t.Fatalf("媒体地址应通过校验 %q: %v", url, err)
		}
	}
	for _, url := range []string{"https://", "javascript:alert(1)", "https://cdn.example.com/a b.m3u8"} {
		if err := check(url); err == nil {
			t.Fatalf("非法媒体地址应被拒绝: %q", url)
		}
	}
}

func TestHttpUriAcceptsUppercaseScheme(t *testing.T) {
	reg := loadRegistry(t)
	const schemaID = "urn:tvmax:schema:common/primitives#/$defs/HttpUri"
	for _, url := range []string{"HTTP://example.com/", "HTTPS://example.com/archives/1/"} {
		raw, err := json.Marshal(url)
		if err != nil {
			t.Fatal(err)
		}
		if err := reg.ValidateJSON(schemaID, raw); err != nil {
			t.Fatalf("URL scheme 大小写不敏感，应通过校验 %q: %v", url, err)
		}
	}
}

func proxyResponseJSON(t *testing.T, bodyBase64 string) []byte {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"status":      200,
		"headers":     map[string]string{},
		"body_base64": bodyBase64,
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func assertResourceLimit(t *testing.T, err error) {
	t.Helper()
	if !tvmaxerr.Is(err, tvmaxerr.CodeResourceLimitExceeded) {
		t.Fatalf("err = %v, want RESOURCE_LIMIT_EXCEEDED", err)
	}
}

// 合法请求头/URL 曾被 schema 正则误判为不匹配，导致插件无法发请求。
func TestHttpRequestAcceptsLegalValues(t *testing.T) {
	reg := loadRegistry(t)
	input := map[string]any{
		"method": "GET",
		"url":    "https://51cg1.com/archives/284898/",
		"headers": map[string]any{
			"Accept-Language": "zh-CN,zh;q=0.9,en;q=0.6",
			"Accept":          "text/html,application/xhtml+xml;q=0.9,*/*;q=0.8",
			"User-Agent":      "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36",
		},
	}
	if err := reg.ValidateCapabilityInput("http.request", "request", input); err != nil {
		t.Fatalf("合法请求应通过校验: %v", err)
	}
}
