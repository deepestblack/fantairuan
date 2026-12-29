// Package vod is the transport-neutral VOD conformance harness.
//
// It drives the plugin through the WASM ABI byte interface
// (internal/conformance/abi): every call is the exact `{method,params}` payload
// the host module hands to the exported `invoke`, and host capabilities are
// answered by the in-process bridge instead of a stdio connection. A real
// wasm module exercises the same payloads; see vod_wasm_test.go for the
// build-tagged integration variant.
package vod

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	protocolgen "github.com/deepestblack/fantairuan/generated/go/protocol"
	"github.com/deepestblack/fantairuan/internal/conformance/abi"
	"github.com/deepestblack/fantairuan/internal/contract"
	"github.com/deepestblack/fantairuan/internal/protocol"
	"github.com/deepestblack/fantairuan/sdk/spider"
)

const (
	// DefaultSource is the source id the harness configures by default.
	DefaultSource         = "src-conformance"
	protocolVersionString = spider.ProtocolVersion
)

// Call is one method invocation requested by a fixture.
type Call struct {
	Method string
	Input  any
}

// Options configures one conformance run.
type Options struct {
	Metadata      spider.Metadata
	Config        map[string]any
	PluginConfig  map[string]any
	SourceID      string
	HTTP          func(context.Context, spider.HTTPRequest) (spider.HTTPResponse, error)
	Inputs        map[string]any
	ProxyMethods  []string
	ProxyRanges   []string
	ProxyHeaders  map[string]string
	ProxyCheck    func(*testing.T, spider.ProxyHandleInput, spider.ProxyResponse)
	BusinessError *Call
	SlowCall      *Call
	CapabilityErr *Call
}

type wireError struct {
	Code    int
	Message string
	Data    *wireErrorData
}

type wireErrorData struct {
	DomainCode string
	Retryable  bool
}

// Frame is one decoded ABI response.
type Frame struct {
	Result json.RawMessage
	Error  *wireError
}

type capabilityRecord struct {
	Context spider.RequestContext
	Input   spider.CapabilityRequest
}

// Host is one connected conformance fixture: an ABI client plus the host-side
// capability bridge, frame decoding and schema validation.
type Host struct {
	t        *testing.T
	options  Options
	registry *contract.Registry
	client   *abi.Client
	caps     []capabilityRecord

	slowActive       bool
	capabilityErring bool
}

var registeredMetadata spider.Metadata

// Register installs the plugin under test. The WASM ABI carries exactly one
// plugin per module, so tests register once (from TestMain) and then call Run
// per fixture.
func Register(plugin spider.Spider, metadata spider.Metadata) error {
	if err := abi.Register(plugin, metadata); err != nil {
		return err
	}
	registeredMetadata = metadata
	return nil
}

// RunWith registers plugin on first use and runs the suite. Single-plugin test
// binaries (a plugin's own main_test.go) use it; packages that swap fixtures
// between tests call Register from TestMain and then Run.
func RunWith(t *testing.T, plugin spider.Spider, options Options) {
	t.Helper()
	if _, ok := abi.Registered(); ok {
		// A plugin's own init() already registered it (plugin main_test.go).
		registeredMetadata = options.Metadata
	} else if err := Register(plugin, options.Metadata); err != nil {
		t.Fatalf("register plugin: %v", err)
	}
	Run(t, options)
}

// Run executes the full VOD conformance suite against the registered plugin.
func Run(t *testing.T, options Options) {
	t.Helper()
	if options.Metadata.PluginID == "" {
		t.Fatal("conformance requires plugin metadata")
	}
	if registeredMetadata.PluginID == "" {
		t.Fatal("conformance requires Register(plugin, metadata) before Run (call it from TestMain)")
	}
	if registeredMetadata.PluginID != options.Metadata.PluginID {
		t.Fatalf("registered plugin %q != fixture %q", registeredMetadata.PluginID, options.Metadata.PluginID)
	}
	if options.Metadata.Descriptor.Vod == nil || len(options.Metadata.Descriptor.Vod.SourceDefinitions) == 0 {
		t.Fatal("conformance requires at least one source definition")
	}
	if options.Config == nil {
		options.Config = map[string]any{"base_url": "https://maccms.test"}
	}
	registry := LoadRegistry(t)
	host := NewHost(t, options, registry)
	defer host.Close()

	capabilities := host.Handshake()
	host.CheckHealth()
	host.RunMethods(capabilities)
	host.CheckProxyRanges(capabilities)
	host.CheckProtocolErrors()
	if options.BusinessError != nil {
		host.CheckBusinessError(*options.BusinessError)
	}
	if options.CapabilityErr != nil {
		host.CheckCapabilityError(*options.CapabilityErr)
	}
	if options.SlowCall != nil {
		host.CheckTimeout(*options.SlowCall)
	}
	host.CheckCapabilityContext()
	host.CheckSourceRelease()
	host.CloseGracefully()
}

func NewHost(t *testing.T, options Options, registry *contract.Registry) *Host {
	t.Helper()
	if options.SourceID == "" {
		options.SourceID = DefaultSource
	}
	if options.PluginConfig == nil {
		options.PluginConfig = map[string]any{}
	}
	if options.HTTP == nil {
		options.HTTP = emptyHTTP
	}
	abi.Reset()
	host := &Host{t: t, options: options, registry: registry}
	host.client = abi.New(8<<20, host.answerCapability)
	return host
}

func (h *Host) Close() {
	if h.client != nil {
		h.client.Close()
	}
}

func (h *Host) sub(name string, fn func(t *testing.T)) bool {
	return h.t.Run(name, func(t *testing.T) {
		previous := h.t
		h.t = t
		defer func() { h.t = previous }()
		fn(t)
	})
}

func (h *Host) Handshake() []string {
	h.t.Helper()
	response := h.CallWithContext(spider.MethodInitialize, map[string]any{
		"host_version":                "1.0.0",
		"plugin_config":               h.options.PluginConfig,
		"supported_protocol_versions": []string{protocolVersionString},
		"limits": map[string]any{
			"max_message_bytes":             24 << 20,
			"max_concurrent_requests":       8,
			"max_inflight_capability_calls": 16,
			"default_timeout_ms":            15000,
			"http_body_max_bytes":           16 << 20,
		},
	}, map[string]any{
		"trace_id":         "t-initialize",
		"deadline_unix_ms": time.Now().Add(5 * time.Second).UnixMilli(),
	})
	h.ExpectNoError(response)
	var initialized protocolgen.InitializeResult
	if err := json.Unmarshal(response.Result, &initialized); err != nil {
		h.t.Fatalf("decode initialize result: %v", err)
	}
	if err := h.registry.ValidateJSON("urn:tvmax:schema:common/protocol#/$defs/InitializeResult", response.Result); err != nil {
		h.t.Fatalf("initialize result schema: %v", err)
	}
	if string(initialized.ProtocolVersion) != protocolVersionString ||
		string(initialized.PluginInfo.PluginId) != h.options.Metadata.PluginID ||
		string(initialized.PluginInfo.Version) != h.options.Metadata.Version ||
		initialized.PluginInfo.RuntimeVersion != h.options.Metadata.RuntimeVersion {
		h.t.Fatalf("initialize result = %+v, want %s/%s/%s", initialized,
			h.options.Metadata.PluginID, h.options.Metadata.Version, h.options.Metadata.RuntimeVersion)
	}
	definitions := h.options.Metadata.Descriptor.Vod.SourceDefinitions
	capabilities := make([]string, 0, len(definitions[0].Capabilities))
	for _, capability := range definitions[0].Capabilities {
		capabilities = append(capabilities, string(capability))
	}
	return capabilities
}

func (h *Host) CheckHealth() {
	h.t.Helper()
	response := h.CallWithContext(spider.MethodHealth, map[string]any{}, map[string]any{
		"trace_id":         "t-health",
		"deadline_unix_ms": time.Now().Add(5 * time.Second).UnixMilli(),
	})
	h.ExpectNoError(response)
	if err := h.registry.ValidateJSON("urn:tvmax:schema:common/protocol#/$defs/HealthResult", response.Result); err != nil {
		h.t.Fatalf("health result schema: %v", err)
	}
}

func (h *Host) RunMethods(capabilities []string) {
	h.t.Helper()
	declared := make(map[string]bool, len(capabilities))
	for _, capability := range capabilities {
		declared[capability] = true
	}
	inputs := defaultInputs(h.options)
	order := []string{
		"vod.source.configure",
		"vod.home.get",
		"vod.catalog.get_categories",
		"vod.catalog.get_content",
		"vod.catalog.get_filters",
		"vod.catalog.get_cache_policy",
		"vod.search",
		"vod.media.get_detail",
		"vod.playback.get_sources",
		"vod.playback.resolve",
		"vod.proxy.handle",
		"vod.extension.invoke",
	}
	for _, method := range order {
		method := method
		h.sub(method, func(t *testing.T) {
			rawInput, err := json.Marshal(inputs[method])
			if err != nil {
				t.Fatalf("encode %s input: %v", method, err)
			}
			var input any
			if err := json.Unmarshal(rawInput, &input); err != nil {
				t.Fatalf("decode %s input: %v", method, err)
			}
			if err := h.registry.ValidateMethodInput(protocol.DomainVOD, method, input); err != nil {
				t.Fatalf("conformance input is invalid: %v", err)
			}
			response := h.Call(method, inputs[method])
			if capability, gated := methodCapability(method); gated && !declared[capability] {
				h.ExpectDomainError(response, "UNSUPPORTED_CAPABILITY")
				return
			}
			h.ExpectNoError(response)
			var result any
			if err := json.Unmarshal(response.Result, &result); err != nil {
				t.Fatalf("decode %s result: %v", method, err)
			}
			if err := h.registry.ValidateMethodResult(protocol.DomainVOD, method, result); err != nil {
				t.Fatalf("result does not match %s: %v\nresult=%s", method, err, response.Result)
			}
		})
	}
}

func (h *Host) CheckProxyRanges(capabilities []string) {
	h.t.Helper()
	declared := false
	for _, capability := range capabilities {
		if capability == "proxy" {
			declared = true
			break
		}
	}
	if !declared {
		return
	}
	ranges := h.options.ProxyRanges
	if len(ranges) == 0 {
		ranges = []string{"bytes=0-0", "bytes=1-3", "bytes=-2", "bytes=0-"}
	}
	methods := h.options.ProxyMethods
	if len(methods) == 0 {
		methods = []string{"GET"}
	}
	for _, proxyMethod := range methods {
		for _, proxyRange := range ranges {
			proxyMethod := proxyMethod
			proxyRange := proxyRange
			h.sub("vod.proxy.handle "+proxyMethod+" "+proxyRange, func(t *testing.T) {
				headers := make(map[string]string, len(h.options.ProxyHeaders))
				for name, value := range h.options.ProxyHeaders {
					headers[name] = value
				}
				response := h.Call("vod.proxy.handle", map[string]any{
					"proxy_path": "/media/1",
					"method":     proxyMethod,
					"headers":    headers,
					"range":      proxyRange,
				})
				h.ExpectNoError(response)
				var result any
				if err := json.Unmarshal(response.Result, &result); err != nil {
					t.Fatalf("decode proxy result: %v", err)
				}
				if err := h.registry.ValidateMethodResult(protocol.DomainVOD, "vod.proxy.handle", result); err != nil {
					t.Fatalf("proxy result does not match schema: %v", err)
				}
				if h.options.ProxyCheck != nil {
					var proxyResponse spider.ProxyResponse
					if err := json.Unmarshal(response.Result, &proxyResponse); err != nil {
						t.Fatalf("decode typed proxy result: %v", err)
					}
					h.options.ProxyCheck(t, spider.ProxyHandleInput{
						ProxyPath: "/media/1",
						Method:    proxyMethod,
						Headers:   headers,
						Range:     proxyRange,
					}, proxyResponse)
				}
			})
		}
	}
}

func (h *Host) CheckProtocolErrors() {
	h.t.Helper()
	h.sub("unknown method", func(t *testing.T) {
		response := h.Call("vod.unknown", map[string]any{})
		if response.Error == nil || response.Error.Code != -32601 {
			t.Fatalf("unknown method response = %+v", response)
		}
	})
	h.sub("invalid params", func(t *testing.T) {
		response := h.Call("vod.search", map[string]any{"keyword": "", "page_request": map[string]any{}})
		if response.Error == nil || response.Error.Code != -32602 {
			t.Fatalf("invalid params response = %+v", response)
		}
	})
}

func (h *Host) CheckBusinessError(call Call) {
	h.t.Helper()
	h.sub("business error", func(t *testing.T) {
		response := h.Call(call.Method, call.Input)
		if response.Error == nil || response.Error.Data == nil || response.Error.Data.DomainCode == "" {
			t.Fatalf("business error response = %+v", response)
		}
	})
}

func (h *Host) CheckCapabilityError(call Call) {
	h.t.Helper()
	h.sub("capability error propagation", func(t *testing.T) {
		h.capabilityErring = true
		defer func() { h.capabilityErring = false }()
		response := h.Call(call.Method, call.Input)
		h.ExpectDomainError(response, "PERMISSION_DENIED")
	})
}

func (h *Host) CheckTimeout(call Call) {
	h.t.Helper()
	h.sub("timeout", func(t *testing.T) {
		h.slowActive = true
		response := h.CallWithContext(call.Method, call.Input, map[string]any{
			"trace_id":         "t-timeout",
			"deadline_unix_ms": time.Now().Add(200 * time.Millisecond).UnixMilli(),
			"source_id":        h.options.SourceID,
		})
		h.slowActive = false
		h.ExpectDomainError(response, "TIMEOUT")
		h.sub("no late response mixup", func(t *testing.T) {
			time.Sleep(50 * time.Millisecond)
			h.ExpectNoError(h.Call("vod.catalog.get_categories", map[string]any{}))
		})
	})
}

func (h *Host) CheckCapabilityContext() {
	h.t.Helper()
	h.sub("capability context", func(t *testing.T) {
		if len(h.caps) == 0 {
			t.Skip("plugin did not invoke a capability")
		}
		record := h.caps[len(h.caps)-1]
		if record.Context.SourceID != h.options.SourceID {
			t.Fatalf("capability source_id = %q", record.Context.SourceID)
		}
		if record.Context.TraceID == "" {
			t.Fatal("capability trace_id is empty")
		}
		if record.Context.DeadlineUnixMs == 0 {
			t.Fatal("capability deadline is missing")
		}
		raw, err := json.Marshal(record.Input)
		if err != nil {
			t.Fatalf("encode capability request: %v", err)
		}
		if err := h.registry.ValidateJSON("urn:tvmax:schema:host-capability/models#/$defs/CapabilityRequest", raw); err != nil {
			t.Fatalf("capability request schema: %v", err)
		}
	})
}

func (h *Host) CheckSourceRelease() {
	h.sub("source release", func(t *testing.T) {
		response := h.Call("vod.source.release", map[string]any{})
		h.ExpectNoError(response)
		var result any
		if err := json.Unmarshal(response.Result, &result); err != nil {
			t.Fatalf("decode source release result: %v", err)
		}
		if err := h.registry.ValidateMethodResult(protocol.DomainVOD, "vod.source.release", result); err != nil {
			t.Fatalf("source release result schema: %v", err)
		}
	})
}

func (h *Host) CloseGracefully() {
	h.t.Helper()
	h.sub("graceful close", func(t *testing.T) {
		response := h.CallWithContext(spider.MethodClose, map[string]any{"graceful": true, "reason": "conformance"},
			map[string]any{
				"trace_id":         "t-close",
				"deadline_unix_ms": time.Now().Add(2 * time.Second).UnixMilli(),
			})
		h.ExpectNoError(response)
	})
}

func (h *Host) Call(method string, input any) Frame {
	h.t.Helper()
	return h.CallWithContext(method, input, map[string]any{
		"trace_id":         "t-conformance",
		"deadline_unix_ms": time.Now().Add(5 * time.Second).UnixMilli(),
		"source_id":        h.options.SourceID,
	})
}

func (h *Host) CallWithContext(method string, input any, requestContext map[string]any) Frame {
	h.t.Helper()
	if requestContext == nil {
		requestContext = map[string]any{}
	}
	// system.* methods carry a system context, which must not include a source
	// scope; business methods must carry exactly one.
	if _, ok := requestContext["source_id"]; !ok && !strings.HasPrefix(method, "system.") {
		requestContext["source_id"] = h.options.SourceID
	}
	if _, ok := requestContext["trace_id"]; !ok {
		requestContext["trace_id"] = "t-conformance"
	}
	if _, ok := requestContext["deadline_unix_ms"]; !ok {
		requestContext["deadline_unix_ms"] = time.Now().Add(5 * time.Second).UnixMilli()
	}
	response := h.client.Invoke(method, requestContext, input)
	frame := Frame{Result: response.Result}
	if response.Error != nil {
		frame.Error = &wireError{Code: response.Error.Code, Message: response.Error.Message}
		if response.Error.DomainCode != "" {
			frame.Error.Data = &wireErrorData{DomainCode: response.Error.DomainCode, Retryable: response.Error.Retryable}
		}
	}
	return frame
}

// answerCapability is the host side of the capability channel: the plugin calls
// it through the ABI bridge instead of writing frames on a connection.
func (h *Host) answerCapability(request abi.CapabilityRequest) (map[string]any, *abi.Error) {
	h.caps = append(h.caps, capabilityRecord{Context: request.Context, Input: request.Input})

	ctx, cancel := capabilityContext(request.Context)
	defer cancel()
	if h.capabilityErring {
		return nil, &abi.Error{Code: -32000, DomainCode: "PERMISSION_DENIED", Message: "conformance denied capability"}
	}
	if h.slowActive {
		select {
		case <-ctx.Done():
		case <-time.After(500 * time.Millisecond):
		}
		return nil, &abi.Error{Code: -32000, DomainCode: "TIMEOUT", Message: "conformance capability timed out"}
	}
	if request.Input.Capability != "http.request" ||
		(request.Input.Operation != "request" && request.Input.Operation != "batch") {
		return nil, &abi.Error{Code: -32000, DomainCode: "UNSUPPORTED_CAPABILITY", Message: "conformance only implements http.request"}
	}
	if request.Input.Operation == "batch" {
		return h.answerHTTPBatch(ctx, request)
	}
	rawInput, err := json.Marshal(request.Input.Input)
	if err != nil {
		h.t.Fatalf("encode capability input: %v", err)
	}
	var httpRequest spider.HTTPRequest
	if err := json.Unmarshal(rawInput, &httpRequest); err != nil {
		h.t.Fatalf("decode capability input: %v", err)
	}
	response, err := h.options.HTTP(ctx, httpRequest)
	if err != nil {
		var businessErr *spider.BusinessError
		if errors.As(err, &businessErr) {
			return nil, &abi.Error{Code: -32000, DomainCode: businessErr.DomainCode, Message: businessErr.Message}
		}
		return nil, &abi.Error{Code: -32000, DomainCode: "NETWORK_ERROR", Message: "conformance HTTP failure"}
	}
	if response.FinalURL == "" {
		response.FinalURL = httpRequest.URL
	}
	if response.Redirects == nil {
		response.Redirects = []string{}
	}
	rawOutput, err := json.Marshal(response)
	if err != nil {
		h.t.Fatalf("encode capability output: %v", err)
	}
	var output map[string]any
	if err := json.Unmarshal(rawOutput, &output); err != nil {
		h.t.Fatalf("decode capability output: %v", err)
	}
	if err := h.registry.ValidateCapabilityOutput("http.request", "request", output); err != nil {
		h.t.Fatalf("capability output schema: %v", err)
	}
	return output, nil
}

// answerHTTPBatch 实现宿主必备的 http.request/batch：逐条走 fixture HTTP
// 并按宿主形状返回 results（插件用它并行拉首页分区/嗅探线路）。
func (h *Host) answerHTTPBatch(ctx context.Context, request abi.CapabilityRequest) (map[string]any, *abi.Error) {
	rawInput, err := json.Marshal(request.Input.Input)
	if err != nil {
		h.t.Fatalf("encode capability input: %v", err)
	}
	var batch struct {
		Requests []spider.HTTPRequest `json:"requests"`
	}
	if err := json.Unmarshal(rawInput, &batch); err != nil {
		h.t.Fatalf("decode batch input: %v", err)
	}
	results := make([]map[string]any, len(batch.Requests))
	for index, httpRequest := range batch.Requests {
		started := time.Now()
		response, err := h.options.HTTP(ctx, httpRequest)
		elapsed := time.Since(started).Milliseconds()
		if err != nil {
			code := "NETWORK_ERROR"
			var businessErr *spider.BusinessError
			if errors.As(err, &businessErr) && businessErr.DomainCode != "" {
				code = businessErr.DomainCode
			}
			results[index] = map[string]any{
				"ok": false, "elapsed_ms": elapsed,
				"error": map[string]any{"code": code, "message": err.Error()},
			}
			continue
		}
		if response.FinalURL == "" {
			response.FinalURL = httpRequest.URL
		}
		results[index] = map[string]any{
			"ok": true, "elapsed_ms": elapsed,
			"status": response.Status, "headers": response.Headers,
			"body_base64": response.BodyBase64, "final_url": response.FinalURL,
		}
	}
	output := map[string]any{"results": results}
	if err := h.registry.ValidateCapabilityOutput("http.request", "batch", output); err != nil {
		h.t.Fatalf("capability output schema: %v", err)
	}
	return output, nil
}

func capabilityContext(requestContext spider.RequestContext) (context.Context, context.CancelFunc) {
	ctx := context.Background()
	if requestContext.DeadlineUnixMs > 0 {
		return context.WithDeadline(ctx, time.UnixMilli(requestContext.DeadlineUnixMs))
	}
	return context.WithTimeout(ctx, 5*time.Second)
}

func (h *Host) ExpectNoError(frame Frame) {
	h.t.Helper()
	if frame.Error != nil {
		h.t.Fatalf("unexpected error: code=%d message=%s domain=%v", frame.Error.Code, frame.Error.Message, frame.Error.Data)
	}
	if len(frame.Result) == 0 {
		h.t.Fatal("missing result")
	}
}

func (h *Host) ExpectDomainError(frame Frame, domainCode string) {
	h.t.Helper()
	if frame.Error == nil || frame.Error.Data == nil || frame.Error.Data.DomainCode != domainCode {
		h.t.Fatalf("expected domain error %s, got %+v", domainCode, frame)
	}
}

func defaultInputs(options Options) map[string]any {
	sourceDefinitionID := options.Metadata.Descriptor.Vod.SourceDefinitions[0].Id
	inputs := map[string]any{
		"vod.source.configure":       map[string]any{"source_definition_id": sourceDefinitionID, "config": options.Config, "config_revision": 1},
		"vod.source.release":         map[string]any{},
		"vod.home.get":               map[string]any{},
		"vod.catalog.get_categories": map[string]any{},
		"vod.catalog.get_content":    map[string]any{"category_external_id": "1", "page_request": map[string]any{"limit": 20}, "filters": []any{}, "sort": []any{}},
		"vod.catalog.get_filters":    map[string]any{"category_external_id": "1"},
		"vod.catalog.get_cache_policy": map[string]any{
			"category_external_id": "1", "page_request": map[string]any{"limit": 20}, "filters": []any{}, "sort": []any{},
		},
		"vod.search":               map[string]any{"keyword": "test", "page_request": map[string]any{"limit": 20}, "filters": []any{}},
		"vod.media.get_detail":     map[string]any{"external_id": "1"},
		"vod.playback.get_sources": map[string]any{"media_external_id": "1", "episode_group_external_id": "1:0"},
		"vod.playback.resolve":     map[string]any{"resource_ref": map[string]any{"id": "1:0:0", "kind": "spider_play_id", "external_id": "1:0:0"}},
		"vod.proxy.handle":         map[string]any{"proxy_path": "/media/1", "method": "GET", "headers": map[string]string{}, "range": "bytes=0-"},
		"vod.extension.invoke":     map[string]any{"extension_id": "test.ext", "input": map[string]any{}},
	}
	for method, input := range options.Inputs {
		inputs[method] = input
	}
	return inputs
}

func methodCapability(method string) (string, bool) {
	switch method {
	case "vod.home.get":
		return "home", true
	case "vod.catalog.get_categories", "vod.catalog.get_content":
		return "catalog", true
	case "vod.catalog.get_filters":
		return "filters", true
	case "vod.catalog.get_cache_policy":
		return "cache_policy", true
	case "vod.search":
		return "search", true
	case "vod.media.get_detail":
		return "detail", true
	case "vod.playback.get_sources":
		return "play_sources", true
	case "vod.playback.resolve":
		return "resolve_play", true
	case "vod.proxy.handle":
		return "proxy", true
	case "vod.extension.invoke":
		return "extension", true
	default:
		return "", false
	}
}

// ValidateManifestFile checks one manifest.json against the host-capability
// manifest schema.
func ValidateManifestFile(t *testing.T, path string) {
	t.Helper()
	registry := LoadRegistry(t)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	if err := registry.ValidateJSON("urn:tvmax:schema:host-capability/manifest", raw); err != nil {
		t.Fatalf("manifest does not match schema: %v", err)
	}
}

// LoadRegistry loads the repository's schema bundle for result validation.
func LoadRegistry(t *testing.T) *contract.Registry {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve conformance source path")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "../../.."))
	registry, err := contract.Load(os.DirFS(root), "schemas")
	if err != nil {
		t.Fatalf("load schemas: %v", err)
	}
	return registry
}

func emptyHTTP(context.Context, spider.HTTPRequest) (spider.HTTPResponse, error) {
	body := base64.StdEncoding.EncodeToString([]byte(`{}`))
	return spider.HTTPResponse{Status: 200, Headers: map[string]string{}, BodyBase64: body}, nil
}
