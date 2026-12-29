package spider

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/deepestblack/fantairuan/generated/go/common"
	"github.com/deepestblack/fantairuan/generated/go/danmakuproviderprotocol"
	"github.com/deepestblack/fantairuan/generated/go/livedomain"
	"github.com/deepestblack/fantairuan/generated/go/liveproviderprotocol"
	"github.com/deepestblack/fantairuan/sdk/liveprovider"
)

type wasmTestResponse struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code       int    `json:"code"`
		DomainCode string `json:"domain_code"`
		Message    string `json:"message"`
		Retryable  bool   `json:"retryable"`
	} `json:"error"`
}

func resetWASMRegistry(t *testing.T, spider Spider, metadata Metadata) {
	resetWASMRegistryFull(t, spider, nil, nil, metadata)
}

func resetWASMRegistryFull(t *testing.T, spider Spider, live liveprovider.Provider, danmaku DanmakuProvider, metadata Metadata) {
	t.Helper()
	registryMu.Lock()
	registeredSpider, registeredLive, registeredDanmaku = spider, live, danmaku
	registeredMetadata, hasRegistration = metadata, true
	registryMu.Unlock()
	wasmRuntimeOnce = sync.Once{}
	wasmRuntimeValue = nil
	t.Cleanup(func() {
		registryMu.Lock()
		registeredSpider, registeredLive, registeredDanmaku = nil, nil, nil
		registeredMetadata, hasRegistration = Metadata{}, false
		registryMu.Unlock()
		wasmRuntimeOnce = sync.Once{}
		wasmRuntimeValue = nil
	})
}

func wasmCall(t *testing.T, method string, requestContext map[string]any, input any) wasmTestResponse {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"method": method,
		"params": map[string]any{"context": requestContext, "input": input},
	})
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	response := dispatchWASM(raw, DefaultMaxMessageBytes)
	if response == nil {
		t.Fatalf("%s: dispatch returned nil", method)
	}
	var decoded wasmTestResponse
	if err := json.Unmarshal(response, &decoded); err != nil {
		t.Fatalf("%s: decode response %q: %v", method, response, err)
	}
	return decoded
}

func wasmSystemContext() map[string]any {
	return map[string]any{
		"trace_id":         "t-test",
		"deadline_unix_ms": time.Now().Add(5 * time.Second).UnixMilli(),
	}
}

func wasmBusinessContext() map[string]any {
	ctx := wasmSystemContext()
	ctx["source_id"] = "src-1"
	return ctx
}

func wasmLiveContext() map[string]any {
	ctx := wasmSystemContext()
	ctx["live_source_id"] = "live-1"
	return ctx
}

func wasmInitializeInput() map[string]any {
	return map[string]any{
		"host_version":                "1.0.0",
		"supported_protocol_versions": []string{ProtocolVersion},
		"plugin_config":               map[string]any{"k": "v"},
		"limits": map[string]any{
			"max_message_bytes":             8 << 20,
			"max_concurrent_requests":       8,
			"max_inflight_capability_calls": 16,
			"default_timeout_ms":            15000,
			"http_body_max_bytes":           4 << 20,
		},
	}
}

func initializeWASM(t *testing.T) {
	t.Helper()
	response := wasmCall(t, MethodInitialize, wasmSystemContext(), wasmInitializeInput())
	if response.Error != nil {
		t.Fatalf("initialize failed: %+v", response.Error)
	}
}

func TestWASMInitialize(t *testing.T) {
	resetWASMRegistry(t, &fakeSpider{}, testMetadata())
	initializeWASM(t)

	response := wasmCall(t, MethodInitialize, wasmSystemContext(), wasmInitializeInput())
	if response.Error == nil || response.Error.DomainCode != "ALREADY_INITIALIZED" {
		t.Fatalf("second initialize = %+v", response)
	}
}

func TestWASMInitializeOversizedHostLimitsClamped(t *testing.T) {
	resetWASMRegistry(t, &fakeSpider{}, testMetadata())
	input := wasmInitializeInput()
	input["limits"] = map[string]any{
		"max_message_bytes":             64 << 20,
		"max_concurrent_requests":       8,
		"max_inflight_capability_calls": 16,
		"default_timeout_ms":            15000,
		"http_body_max_bytes":           64 << 20,
	}
	response := wasmCall(t, MethodInitialize, wasmSystemContext(), input)
	if response.Error != nil {
		t.Fatalf("initialize with oversized host limits failed: %+v", response.Error)
	}
}

func TestWASMInitializeSucceeds(t *testing.T) {
	resetWASMRegistry(t, &fakeSpider{}, testMetadata())
	response := wasmCall(t, MethodInitialize, wasmSystemContext(), wasmInitializeInput())
	if response.Error != nil {
		t.Fatalf("initialize error: %+v", response.Error)
	}
	var result struct {
		ProtocolVersion string `json:"protocol_version"`
		PluginInfo      struct {
			PluginID string `json:"plugin_id"`
		} `json:"plugin_info"`
	}
	if err := json.Unmarshal(response.Result, &result); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	if result.ProtocolVersion != ProtocolVersion || result.PluginInfo.PluginID != "com.tvmax.maccms" {
		t.Fatalf("result = %+v", result)
	}
}

func TestWASMInitializeInvalid(t *testing.T) {
	resetWASMRegistry(t, &fakeSpider{}, testMetadata())
	input := wasmInitializeInput()
	input["host_version"] = ""
	response := wasmCall(t, MethodInitialize, wasmSystemContext(), input)
	if response.Error == nil || response.Error.Code != invalidParamsCode {
		t.Fatalf("invalid initialize = %+v", response)
	}
}

func TestWASMInitializeAcceptsOlderHostProtocol(t *testing.T) {
	resetWASMRegistry(t, &fakeSpider{}, testMetadata())
	input := wasmInitializeInput()
	input["supported_protocol_versions"] = []string{"0.0.1"}
	response := wasmCall(t, MethodInitialize, wasmSystemContext(), input)
	if response.Error != nil {
		t.Fatalf("initialize error: %+v", response.Error)
	}
	var result struct {
		ProtocolVersion string `json:"protocol_version"`
	}
	if err := json.Unmarshal(response.Result, &result); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	if result.ProtocolVersion != "0.0.1" {
		t.Fatalf("protocol version = %q, want 0.0.1", result.ProtocolVersion)
	}
}

func TestWASMHomeAndSearch(t *testing.T) {
	spider := &fakeSpider{searchResult: PageResult[MediaItem]{Items: []MediaItem{sampleMediaItem()}}}
	resetWASMRegistry(t, spider, testMetadata())
	initializeWASM(t)

	home := wasmCall(t, "vod.home.get", wasmBusinessContext(), map[string]any{})
	if home.Error != nil || len(home.Result) == 0 {
		t.Fatalf("home = %+v", home)
	}
	var homeResult HomeResult
	if err := json.Unmarshal(home.Result, &homeResult); err != nil || len(homeResult.Sections) != 1 {
		t.Fatalf("home result = %+v, %v", homeResult, err)
	}

	search := wasmCall(t, "vod.search", wasmBusinessContext(), map[string]any{
		"keyword":      "示例",
		"page_request": map[string]any{"limit": 20},
		"filters":      []any{},
	})
	if search.Error != nil {
		t.Fatalf("search error: %+v", search.Error)
	}
	var searchResult struct {
		Items []MediaItem `json:"items"`
	}
	if err := json.Unmarshal(search.Result, &searchResult); err != nil || len(searchResult.Items) != 1 {
		t.Fatalf("search result = %+v, %v", searchResult, err)
	}
}

func TestWASMUnknownMethod(t *testing.T) {
	resetWASMRegistry(t, &fakeSpider{}, testMetadata())
	response := wasmCall(t, "vod.not.real", wasmBusinessContext(), map[string]any{})
	if response.Error == nil || response.Error.Code != methodErrorCode {
		t.Fatalf("unknown method = %+v", response)
	}
}

func TestWASMNotRegistered(t *testing.T) {
	registryMu.Lock()
	registeredSpider, registeredMetadata, hasRegistration = nil, Metadata{}, false
	registryMu.Unlock()
	wasmRuntimeOnce = sync.Once{}
	wasmRuntimeValue = nil

	raw := []byte(`{"method":"system.health","params":{"context":{"trace_id":"t","deadline_unix_ms":1},"input":{}}}`)
	response := dispatchWASM(raw, DefaultMaxMessageBytes)
	if response == nil {
		t.Fatal("dispatch returned nil")
	}
	var decoded wasmTestResponse
	if err := json.Unmarshal(response, &decoded); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if decoded.Error == nil || decoded.Error.DomainCode != "INTERNAL_ERROR" {
		t.Fatalf("not registered = %+v", decoded)
	}
}

func TestWASMPanicBecomesInternalError(t *testing.T) {
	spider := &fakeSpider{homeFunc: func(context.Context, Request[HomeGetInput]) (HomeResult, error) {
		panic("boom")
	}}
	resetWASMRegistry(t, spider, testMetadata())
	initializeWASM(t)

	response := wasmCall(t, "vod.home.get", wasmBusinessContext(), map[string]any{})
	if response.Error == nil || response.Error.DomainCode != "INTERNAL_ERROR" {
		t.Fatalf("panic response = %+v", response)
	}
}

func TestWASMResponseExceedsOutCap(t *testing.T) {
	resetWASMRegistry(t, &fakeSpider{}, testMetadata())
	initializeWASM(t)

	raw, err := json.Marshal(map[string]any{
		"method": "vod.home.get",
		"params": map[string]any{"context": wasmBusinessContext(), "input": map[string]any{}},
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if response := dispatchWASM(raw, 8); response != nil {
		t.Fatalf("expected nil for tiny outCap, got %q", response)
	}
}

func TestFitWASMReportsOversizedResponseDetails(t *testing.T) {
	const outCap = 1024
	response := []byte(`{"result":"` + strings.Repeat("x", 4096) + `"}`)
	fitted := fitWASM(response, outCap)
	if fitted == nil {
		t.Fatal("error envelope should fit in outCap")
	}
	var envelope struct {
		Error struct {
			DomainCode string         `json:"domain_code"`
			Details    map[string]any `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(fitted, &envelope); err != nil {
		t.Fatalf("decode fitted response: %v (%s)", err, fitted)
	}
	if envelope.Error.DomainCode != "RESOURCE_LIMIT_EXCEEDED" {
		t.Fatalf("domain_code = %q", envelope.Error.DomainCode)
	}
	if got := envelope.Error.Details["actual_bytes"]; got != float64(len(response)) {
		t.Fatalf("actual_bytes = %v, want %d", got, len(response))
	}
	if got := envelope.Error.Details["limit_bytes"]; got != float64(outCap) {
		t.Fatalf("limit_bytes = %v, want %d", got, outCap)
	}
	if got := envelope.Error.Details["response_overflow"]; got != true {
		t.Fatalf("response_overflow = %v, want true", got)
	}
}

type wasmLiveProvider struct {
	liveprovider.Unimplemented
}

func (p *wasmLiveProvider) CatalogGetGroups(context.Context, liveprovider.Request[liveproviderprotocol.GetGroupsInput]) ([]livedomain.LiveGroup, error) {
	return []livedomain.LiveGroup{{ExternalId: "g1", Name: "央视", Order: 1}}, nil
}

func (p *wasmLiveProvider) ResolveChannel(context.Context, liveprovider.Request[liveproviderprotocol.ResolveChannelInput]) (livedomain.ResolveChannelResult, error) {
	url := common.MediaUri("https://example.com/live.m3u8")
	return livedomain.ResolveChannelResult{
		RefreshSupported: true,
		Streams: []livedomain.LiveStream{{
			StreamId: "s1",
			Protocol: livedomain.LiveStreamProtocolHls,
			Url:      &url,
			Priority: 1,
		}},
	}, nil
}

type wasmDanmakuProvider struct{}

func (wasmDanmakuProvider) DanmakuSearch(context.Context, danmakuproviderprotocol.SearchInput) (danmakuproviderprotocol.SearchResult, error) {
	name := "示例 - 第 1 集"
	return danmakuproviderprotocol.SearchResult{Items: []danmakuproviderprotocol.SearchItem{{
		Name: &name,
		Url:  common.MediaUri("https://api.bilibili.com/x/v1/dm/list.so?oid=1"),
	}}}, nil
}

func (wasmDanmakuProvider) DanmakuFetch(context.Context, danmakuproviderprotocol.FetchInput) (danmakuproviderprotocol.FetchResult, error) {
	color := "#ffffff"
	mode := 1
	return danmakuproviderprotocol.FetchResult{Comments: []danmakuproviderprotocol.Comment{{
		Text: "hi", Time: 1.5, Color: &color, Mode: &mode,
	}}}, nil
}

func TestWASMLiveAndDanmaku(t *testing.T) {
	resetWASMRegistryFull(t, &fakeSpider{}, &wasmLiveProvider{}, wasmDanmakuProvider{}, testMetadata())
	initializeWASM(t)

	groups := wasmCall(t, "live.catalog.get_groups", wasmLiveContext(), map[string]any{})
	if groups.Error != nil {
		t.Fatalf("live groups error: %+v", groups.Error)
	}
	var groupList []livedomain.LiveGroup
	if err := json.Unmarshal(groups.Result, &groupList); err != nil || len(groupList) != 1 || groupList[0].Name != "央视" {
		t.Fatalf("live groups = %s, %v", groups.Result, err)
	}

	resolve := wasmCall(t, "live.playback.resolve_channel", wasmLiveContext(), map[string]any{
		"channel_external_id": "c1",
	})
	if resolve.Error != nil {
		t.Fatalf("live resolve error: %+v", resolve.Error)
	}

	search := wasmCall(t, "danmaku.search", wasmSystemContext(), map[string]any{
		"name": "示例", "episode": "1",
	})
	if search.Error != nil {
		t.Fatalf("danmaku search error: %+v", search.Error)
	}
	var found danmakuproviderprotocol.SearchResult
	if err := json.Unmarshal(search.Result, &found); err != nil || len(found.Items) != 1 {
		t.Fatalf("danmaku search = %s, %v", search.Result, err)
	}

	fetch := wasmCall(t, "danmaku.fetch", wasmSystemContext(), map[string]any{
		"url": "https://api.bilibili.com/x/v1/dm/list.so?oid=1",
	})
	if fetch.Error != nil {
		t.Fatalf("danmaku fetch error: %+v", fetch.Error)
	}
}

func TestWASMCapabilityHTTP(t *testing.T) {
	var gotRequest struct {
		Context RequestContext    `json:"context"`
		Input   CapabilityRequest `json:"input"`
	}
	var gotResponse HTTPResponse
	spider := &fakeSpider{homeFunc: func(ctx context.Context, _ Request[HomeGetInput]) (HomeResult, error) {
		response, err := CapabilitiesFromContext(ctx).HTTP(ctx, HTTPRequest{Method: "GET", URL: "https://example.com/data"})
		if err != nil {
			return HomeResult{}, err
		}
		gotResponse = response
		return HomeResult{}, nil
	}}
	resetWASMRegistry(t, spider, testMetadata())
	initializeWASM(t)

	previous := hostCapabilityInvoke
	hostCapabilityInvoke = func(raw []byte) []byte {
		if err := json.Unmarshal(raw, &gotRequest); err != nil {
			t.Errorf("decode capability request: %v", err)
			return nil
		}
		return []byte(`{"result":{"output":{"status":200,"headers":{},"body_base64":"aGk=","final_url":"https://example.com/data","redirects":[]}}}`)
	}
	t.Cleanup(func() { hostCapabilityInvoke = previous })

	response := wasmCall(t, "vod.home.get", wasmBusinessContext(), map[string]any{})
	if response.Error != nil {
		t.Fatalf("home error: %+v", response.Error)
	}
	if gotRequest.Input.Capability != "http.request" || gotRequest.Input.Operation != "request" {
		t.Fatalf("capability request = %+v", gotRequest)
	}
	if gotRequest.Context.TraceID != "t-test" || gotRequest.Context.SourceID != "src-1" || gotRequest.Context.DeadlineUnixMs <= 0 {
		t.Fatalf("capability context = %+v", gotRequest.Context)
	}
	if gotResponse.Status != 200 || gotResponse.BodyBase64 != "aGk=" {
		t.Fatalf("capability response = %+v", gotResponse)
	}
}

func TestWASMCapabilityDomainError(t *testing.T) {
	spider := &fakeSpider{homeFunc: func(ctx context.Context, _ Request[HomeGetInput]) (HomeResult, error) {
		_, err := CapabilitiesFromContext(ctx).HTTP(ctx, HTTPRequest{Method: "GET", URL: "https://example.com/data"})
		return HomeResult{}, err
	}}
	resetWASMRegistry(t, spider, testMetadata())
	initializeWASM(t)

	previous := hostCapabilityInvoke
	hostCapabilityInvoke = func([]byte) []byte {
		return []byte(`{"error":{"domain_code":"UPSTREAM_ERROR","message":"boom","retryable":true,"retry_after_ms":100}}`)
	}
	t.Cleanup(func() { hostCapabilityInvoke = previous })

	response := wasmCall(t, "vod.home.get", wasmBusinessContext(), map[string]any{})
	if response.Error == nil || response.Error.DomainCode != "UPSTREAM_ERROR" || !response.Error.Retryable {
		t.Fatalf("domain error = %+v", response)
	}
}

func TestWASMCapabilityRequiresSourceScope(t *testing.T) {
	spider := &fakeSpider{homeFunc: func(ctx context.Context, _ Request[HomeGetInput]) (HomeResult, error) {
		_, err := CapabilitiesFromContext(ctx).HTTP(context.Background(), HTTPRequest{Method: "GET", URL: "https://example.com"})
		return HomeResult{}, err
	}}
	resetWASMRegistry(t, spider, testMetadata())
	initializeWASM(t)

	previous := hostCapabilityInvoke
	hostCapabilityInvoke = func([]byte) []byte {
		t.Error("host capability must not be called without source scope")
		return nil
	}
	t.Cleanup(func() { hostCapabilityInvoke = previous })

	response := wasmCall(t, "vod.home.get", wasmBusinessContext(), map[string]any{})
	if response.Error == nil || response.Error.DomainCode != "PERMISSION_DENIED" {
		t.Fatalf("permission error = %+v", response)
	}
}
