package spider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/deepestblack/fantairuan/generated/go/common"
	"github.com/deepestblack/fantairuan/generated/go/protocol"
	"github.com/deepestblack/fantairuan/sdk/clouddriveprovider"
	"github.com/deepestblack/fantairuan/sdk/liveprovider"
)

// hostCapabilityInvoke 由 wasm_export.go 接到 wasmimport；host 单测可替换为 fake。
var hostCapabilityInvoke func(request []byte) []byte

var (
	wasmRuntimeOnce  sync.Once
	wasmRuntimeValue *wasmRuntime
)

// wasmInvokeRequest 是宿主 → 插件的 invoke 请求：{"method":...,"params":{...}}。
type wasmInvokeRequest struct {
	Method string           `json:"method"`
	Params wasmInvokeParams `json:"params"`
}

// wasmInvokeParams is the ABI payload half: the host-scoped context plus the raw
// method input, which each handler decodes into its typed shape.
type wasmInvokeParams struct {
	Context RequestContext  `json:"context"`
	Input   json.RawMessage `json:"input"`
}

type wasmErrorPayload struct {
	Code         int            `json:"code,omitempty"`
	DomainCode   string         `json:"domain_code,omitempty"`
	Message      string         `json:"message"`
	Retryable    bool           `json:"retryable,omitempty"`
	RetryAfterMs int            `json:"retry_after_ms,omitempty"`
	Details      map[string]any `json:"details,omitempty"`
}

type wasmProtocolError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type wasmResultEnvelope struct {
	Result any `json:"result"`
}

type wasmErrorEnvelope struct {
	Error any `json:"error"`
}

type wasmRuntime struct {
	conn       *pluginRuntime
	live       liveprovider.Provider
	danmaku    DanmakuProvider
	cloudDrive clouddriveprovider.Provider
	ready      bool
	closed     bool
}

func newWASMRuntime(spider Spider, live liveprovider.Provider, danmaku DanmakuProvider, cloudDrive clouddriveprovider.Provider, metadata Metadata) *wasmRuntime {
	runtimeConn := &pluginRuntime{
		spider:           spider,
		metadata:         metadata,
		log:              os.Stderr,
		httpBodyMaxBytes: maxHTTPBodyBytes,
		startTime:        time.Now(),
	}
	runtime := &wasmRuntime{conn: runtimeConn, live: live, danmaku: danmaku, cloudDrive: cloudDrive}
	runtimeConn.capabilities = hostCapabilities{caller: wasmCapabilityCaller{runtime: runtime}}
	return runtime
}

func wasmRuntimeFor() *wasmRuntime {
	spider, live, danmaku, cloudDrive, metadata, ok := registered()
	if !ok {
		return nil
	}
	wasmRuntimeOnce.Do(func() {
		wasmRuntimeValue = newWASMRuntime(spider, live, danmaku, cloudDrive, metadata)
	})
	return wasmRuntimeValue
}

// dispatchWASM 是 invoke 导出的纯逻辑入口；无法装入 outCap 时返回 nil。
func dispatchWASM(request []byte, outCap int) []byte {
	runtime := wasmRuntimeFor()
	if runtime == nil {
		return fitWASM(encodeWASMError(&BusinessError{DomainCode: "INTERNAL_ERROR", Message: "plugin is not registered"}), outCap)
	}
	return fitWASM(runtime.invoke(request), outCap)
}

func fitWASM(response []byte, outCap int) []byte {
	if len(response) == 0 {
		response = encodeWASMError(&BusinessError{DomainCode: "INTERNAL_ERROR", Message: "插件响应为空"})
	} else if len(response) > outCap {
		response = encodeWASMError(&BusinessError{
			DomainCode: "RESOURCE_LIMIT_EXCEEDED",
			Message:    fmt.Sprintf("插件响应超过消息体积上限（%d 字节 > %d 字节）", len(response), outCap),
			Details: map[string]any{
				"actual_bytes":      len(response),
				"limit_bytes":       outCap,
				"response_overflow": true,
			},
		})
	}
	if outCap <= 0 || len(response) > outCap {
		return nil
	}
	return response
}

func (r *wasmRuntime) invoke(request []byte) (response []byte) {
	defer func() {
		if recovered := recover(); recovered != nil {
			_, _ = fmt.Fprintf(os.Stderr, "wasm plugin panic: %v\n", recovered)
			response = encodeWASMError(&BusinessError{DomainCode: "INTERNAL_ERROR", Message: "plugin internal error"})
		}
	}()

	var invoke wasmInvokeRequest
	if err := decodeStrict(request, &invoke); err != nil {
		return encodeWASMProtocolError(parseErrorCode, "parse error")
	}
	if err := r.conn.validateHostRequestContext(invoke.Method, invoke.Params.Context); err != nil {
		return encodeWASMProtocolError(invalidParamsCode, "invalid params")
	}
	switch invoke.Method {
	case MethodInitialize:
		return r.handleInitialize(invoke.Params.Input)
	case MethodDescribe:
		return r.handleDescribe()
	case MethodHealth:
		return encodeWASMResult(HealthResult{Status: "healthy", UptimeMs: time.Since(r.conn.startTime).Milliseconds()})
	case MethodClose:
		return r.handleClose(invoke.Params.Input)
	}
	var domain string
	switch {
	case strings.HasPrefix(invoke.Method, "vod."):
		domain = "vod"
	case strings.HasPrefix(invoke.Method, "live."):
		domain = "live"
	case strings.HasPrefix(invoke.Method, "danmaku."):
		domain = "danmaku"
	case strings.HasPrefix(invoke.Method, "clouddrive."):
		domain = "clouddrive"
	default:
		return encodeWASMProtocolError(methodErrorCode, "method not found")
	}
	if !r.ready {
		return encodeWASMProtocolError(methodErrorCode, "method not found")
	}
	if r.closed {
		return encodeWASMError(&BusinessError{DomainCode: "INTERNAL_ERROR", Message: "plugin is closed"})
	}
	return r.dispatchBusiness(domain, invoke)
}

// handleDescribe answers before initialize on purpose: the packager probes a
// freshly instantiated module without starting a host session.
func (r *wasmRuntime) handleDescribe() []byte {
	return encodeWASMResult(DescribeResult{
		Name:       r.conn.metadata.Name,
		Version:    r.conn.metadata.Version,
		Descriptor: r.conn.metadata.Descriptor,
	})
}

func (r *wasmRuntime) handleInitialize(rawInput json.RawMessage) []byte {
	if r.ready {
		return encodeWASMError(&BusinessError{DomainCode: "ALREADY_INITIALIZED", Message: "plugin already initialized"})
	}
	var input InitializeInput
	if err := decodeStrict(rawInput, &input); err != nil {
		return encodeWASMProtocolError(invalidParamsCode, "invalid params")
	}
	protocolVersion, ok := validInitializeInput(input)
	if !ok {
		return encodeWASMProtocolError(invalidParamsCode, "invalid params")
	}
	r.conn.pluginConfig = input.PluginConfig
	r.ready = true
	if input.Limits.HTTPBodyMaxBytes > 0 {
		r.conn.httpBodyMaxBytes = input.Limits.HTTPBodyMaxBytes
	}
	return encodeWASMResult(protocol.InitializeResult{
		ProtocolVersion: common.SemVer(protocolVersion),
		PluginInfo: protocol.InitializeResultPluginInfo{
			PluginId:       common.PluginId(r.conn.metadata.PluginID),
			Version:        common.SemVer(r.conn.metadata.Version),
			RuntimeVersion: r.conn.metadata.RuntimeVersion,
		},
	})
}

func (r *wasmRuntime) handleClose(rawInput json.RawMessage) []byte {
	var input struct {
		Graceful *bool  `json:"graceful"`
		Reason   string `json:"reason"`
	}
	if err := decodeStrict(rawInput, &input); err != nil || input.Graceful == nil {
		return encodeWASMProtocolError(invalidParamsCode, "invalid params")
	}
	r.closed = true
	return encodeWASMResult(map[string]bool{"closed": true})
}

func (r *wasmRuntime) dispatchBusiness(domain string, request wasmInvokeRequest) []byte {
	ctx := context.Background()
	if deadlineMs := request.Params.Context.DeadlineUnixMs; deadlineMs > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, time.UnixMilli(deadlineMs))
		defer cancel()
	}
	ctx = context.WithValue(ctx, parentRequestKey{}, &request.Params.Context)
	ctx = context.WithValue(ctx, capabilitiesContextKey{}, r.conn.capabilities)
	ctx = context.WithValue(ctx, pluginConfigContextKey{}, r.conn.pluginConfig)
	var result any
	var err error
	switch domain {
	case "vod":
		if r.conn.spider == nil {
			return encodeWASMProtocolError(methodErrorCode, "method not found")
		}
		result, err = r.conn.callVOD(ctx, request.Method, request.Params.Input, request.Params.Context)
	case "live":
		if r.live == nil {
			return encodeWASMProtocolError(methodErrorCode, "method not found")
		}
		result, err = liveprovider.Invoke(ctx, r.live, request.Method, liveprovider.RequestContext{
			TraceID:        request.Params.Context.TraceID,
			DeadlineUnixMs: request.Params.Context.DeadlineUnixMs,
			LiveSourceID:   request.Params.Context.LiveSourceID,
			Locale:         request.Params.Context.Locale,
		}, request.Params.Input, request.Params.Context.TraceID)
	case "danmaku":
		if r.danmaku == nil {
			return encodeWASMProtocolError(methodErrorCode, "method not found")
		}
		result, err = callDanmaku(ctx, r.danmaku, request.Method, request.Params.Input)
	case "clouddrive":
		if r.cloudDrive == nil {
			return encodeWASMProtocolError(methodErrorCode, "method not found")
		}
		result, err = clouddriveprovider.Invoke(ctx, r.cloudDrive, request.Method, clouddriveprovider.RequestContext{
			TraceID:        request.Params.Context.TraceID,
			DeadlineUnixMs: request.Params.Context.DeadlineUnixMs,
			Locale:         request.Params.Context.Locale,
		}, request.Params.Input, request.Params.Context.TraceID)
	}
	if err != nil {
		return encodeWASMError(err)
	}
	return encodeWASMResult(ensureNonNilSlice(result))
}

type wasmCapabilityCaller struct {
	runtime *wasmRuntime
}

func (c wasmCapabilityCaller) httpBodyLimit() int {
	return c.runtime.conn.httpBodyMaxBytes
}

func (c wasmCapabilityCaller) callCapability(ctx context.Context, request CapabilityRequest, output any) error {
	requestContext, deadline, err := resolveHostRequestContext(ctx, true)
	if err != nil {
		return err
	}
	if !deadline.After(time.Now()) {
		return context.DeadlineExceeded
	}
	payload, err := json.Marshal(Params[CapabilityRequest]{Context: requestContext, Input: request})
	if err != nil {
		return err
	}
	if hostCapabilityInvoke == nil {
		return &BusinessError{DomainCode: "INTERNAL_ERROR", Message: "host capability channel unavailable"}
	}
	raw := hostCapabilityInvoke(payload)
	if raw == nil {
		return &BusinessError{DomainCode: "INTERNAL_ERROR", Message: "host capability call failed"}
	}
	var response struct {
		Result *CapabilityOutput `json:"result"`
		Error  *wasmErrorPayload `json:"error"`
	}
	if err := decodeStrict(raw, &response); err != nil {
		return fmt.Errorf("capability response decode failed: %w", err)
	}
	if response.Error != nil {
		if response.Error.DomainCode == "" {
			return &BusinessError{DomainCode: "INTERNAL_ERROR", Message: response.Error.Message}
		}
		return &BusinessError{
			DomainCode:   response.Error.DomainCode,
			Message:      response.Error.Message,
			Retryable:    response.Error.Retryable,
			RetryAfterMs: response.Error.RetryAfterMs,
			Details:      response.Error.Details,
		}
	}
	if response.Result == nil {
		return fmt.Errorf("capability response missing result")
	}
	rawOutput, err := json.Marshal(response.Result.Output)
	if err != nil {
		return err
	}
	if err := decodeStrict(rawOutput, output); err != nil {
		return fmt.Errorf("capability output decode failed: %w", err)
	}
	return nil
}

func encodeWASMResult(result any) []byte {
	raw, err := json.Marshal(wasmResultEnvelope{Result: result})
	if err != nil {
		return encodeWASMError(err)
	}
	return raw
}

func encodeWASMProtocolError(code int, message string) []byte {
	return marshalWASM(wasmErrorEnvelope{Error: wasmProtocolError{Code: code, Message: message}})
}

func encodeWASMError(err error) []byte {
	var cloudProtocolErr *clouddriveprovider.ProtocolError
	if errors.As(err, &cloudProtocolErr) {
		return encodeWASMProtocolError(cloudProtocolErr.Code, cloudProtocolErr.Message)
	}
	var cloudBusinessErr *clouddriveprovider.BusinessError
	if errors.As(err, &cloudBusinessErr) {
		return encodeWASMError(&BusinessError{
			DomainCode:   string(cloudBusinessErr.DomainCode),
			Message:      cloudBusinessErr.Message,
			Retryable:    cloudBusinessErr.Retryable,
			RetryAfterMs: int(cloudBusinessErr.RetryAfterMs),
			Details:      cloudBusinessErr.Details,
			Err:          cloudBusinessErr.Err,
		})
	}
	var liveProtocolErr *liveprovider.ProtocolError
	if errors.As(err, &liveProtocolErr) {
		return encodeWASMProtocolError(liveProtocolErr.Code, liveProtocolErr.Message)
	}
	var liveBusinessErr *liveprovider.BusinessError
	if errors.As(err, &liveBusinessErr) {
		return encodeWASMError(&BusinessError{
			DomainCode:   string(liveBusinessErr.DomainCode),
			Message:      liveBusinessErr.Message,
			Retryable:    liveBusinessErr.Retryable,
			RetryAfterMs: int(liveBusinessErr.RetryAfterMs),
			Details:      liveBusinessErr.Details,
			Err:          liveBusinessErr.Err,
		})
	}
	var protocolErr *ProtocolError
	if errors.As(err, &protocolErr) {
		return encodeWASMProtocolError(protocolErr.Code, protocolErr.Message)
	}
	if errors.Is(err, context.Canceled) {
		return encodeWASMError(&BusinessError{DomainCode: "CANCELLED", Message: "cancelled"})
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return encodeWASMError(&BusinessError{DomainCode: "TIMEOUT", Message: "deadline exceeded"})
	}
	var businessErr *BusinessError
	if !errors.As(err, &businessErr) || businessErr.DomainCode == "" {
		message := err.Error()
		if len(message) > 1024 {
			message = message[:1024]
		}
		return marshalWASM(wasmErrorEnvelope{Error: wasmErrorPayload{DomainCode: "INTERNAL_ERROR", Message: message}})
	}
	message := businessErr.Message
	if message == "" {
		message = businessErr.Error()
	}
	if len(message) > 1024 {
		message = message[:1024]
	}
	return marshalWASM(wasmErrorEnvelope{Error: wasmErrorPayload{
		DomainCode:   businessErr.DomainCode,
		Message:      message,
		Retryable:    businessErr.Retryable,
		RetryAfterMs: businessErr.RetryAfterMs,
		Details:      businessErr.Details,
	}})
}

func marshalWASM(value any) []byte {
	raw, err := json.Marshal(value)
	if err != nil {
		return []byte(`{"error":{"domain_code":"INTERNAL_ERROR","message":"response marshal failed"}}`)
	}
	return raw
}
