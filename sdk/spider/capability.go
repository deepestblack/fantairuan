package spider

import (
	"context"
	"encoding/base64"
	"fmt"
	"time"
)

const (
	capabilityMethod                = "host.capability.invoke"
	businessErrorCode               = -32000
	backgroundCapabilityMaxDeadline = 60 * time.Second
)

type CapabilityRequest struct {
	Capability    string         `json:"capability"`
	Operation     string         `json:"operation"`
	AccountHandle string         `json:"account_handle,omitempty"`
	Input         map[string]any `json:"input"`
}

type CapabilityOutput struct {
	Output map[string]any `json:"output"`
}

// capabilityCaller 是 hostCapabilities 的传输后端：stdio 连接或 WASM 宿主调用。
type capabilityCaller interface {
	callCapability(ctx context.Context, request CapabilityRequest, output any) error
	httpBodyLimit() int
}

type hostCapabilities struct {
	caller capabilityCaller
}

func (c hostCapabilities) HTTP(ctx context.Context, request HTTPRequest) (HTTPResponse, error) {
	if request.BodyBase64 != "" {
		decoded, err := base64.StdEncoding.DecodeString(request.BodyBase64)
		if err != nil {
			return HTTPResponse{}, &BusinessError{DomainCode: "INVALID_ARGUMENT", Message: "body_base64 is invalid", Err: err}
		}
		if len(decoded) > c.caller.httpBodyLimit() {
			return HTTPResponse{}, &BusinessError{DomainCode: "RESOURCE_LIMIT_EXCEEDED", Message: "HTTP request body exceeds limit"}
		}
	}
	var output HTTPResponse
	err := c.caller.callCapability(ctx, capabilityPayload(request), &output)
	if err != nil {
		return HTTPResponse{}, err
	}
	if output.BodyBase64 != "" {
		decoded, decodeErr := base64.StdEncoding.DecodeString(output.BodyBase64)
		if decodeErr != nil {
			return HTTPResponse{}, &BusinessError{DomainCode: "PARSE_ERROR", Message: "HTTP response body is invalid base64", Err: decodeErr}
		}
		if len(decoded) > c.caller.httpBodyLimit() {
			return HTTPResponse{}, &BusinessError{DomainCode: "RESOURCE_LIMIT_EXCEEDED", Message: "HTTP response body exceeds limit"}
		}
	}
	return output, nil
}

// Secret reads one sensitive field of the Source this call is scoped to (T-23).
//
// Only fields declared `secret: true` in the plugin's own source_definition
// config_schema can be read, and only for the Source bound to the current call
// context: a parent call without source scope (or a scope pointing at another
// plugin's Source) is rejected by the Host with PERMISSION_DENIED. An empty
// string means the user has not filled the field — that is not an error.
func (c hostCapabilities) Secret(ctx context.Context, field string) (string, error) {
	if field == "" {
		return "", &BusinessError{DomainCode: "INVALID_ARGUMENT", Message: "secret field is required"}
	}
	request := CapabilityRequest{
		Capability: "source.secret.read",
		Operation:  "read",
		Input:      map[string]any{"field": field},
	}
	var output struct {
		Value string `json:"value"`
	}
	if err := c.caller.callCapability(ctx, request, &output); err != nil {
		return "", err
	}
	return output.Value, nil
}

// CloudDrive invokes a host cloud_drive capability. account_handle travels
// outside input so it is never logged as share content.
func (c hostCapabilities) CloudDrive(ctx context.Context, request CapabilityRequest) (map[string]any, error) {
	var output map[string]any
	if err := c.caller.callCapability(ctx, request, &output); err != nil {
		return nil, err
	}
	return output, nil
}

// CloudDriveFromContext is the pluggable-capability entry point for
// cloud_drive. Harnesses that only implement HTTP return UNSUPPORTED_CAPABILITY.
func CloudDriveFromContext(ctx context.Context, request CapabilityRequest) (map[string]any, error) {
	capabilities, ok := CapabilitiesFromContext(ctx).(interface {
		CloudDrive(context.Context, CapabilityRequest) (map[string]any, error)
	})
	if !ok {
		return nil, &BusinessError{
			DomainCode: "UNSUPPORTED_CAPABILITY",
			Message:    "host does not provide cloud_drive capabilities",
		}
	}
	return capabilities.CloudDrive(ctx, request)
}

func capabilityPayload(request HTTPRequest) CapabilityRequest {
	input := map[string]any{
		"method": request.Method,
		"url":    request.URL,
	}
	if len(request.Headers) != 0 {
		input["headers"] = request.Headers
	}
	if request.BodyBase64 != "" {
		input["body_base64"] = request.BodyBase64
	}
	if request.TimeoutMs > 0 {
		input["timeout_ms"] = request.TimeoutMs
	}
	if request.FollowRedirects != nil {
		input["follow_redirects"] = *request.FollowRedirects
	}
	if request.Retry != nil {
		input["retry"] = *request.Retry
	}
	return CapabilityRequest{
		Capability: "http.request",
		Operation:  "request",
		Input:      input,
	}
}

// resolveHostRequestContext 复刻 Host 能力调用所需的 context：
// parentRequestKey 优先，其次 capabilityScopeKey，deadline 取三者最早值。
func resolveHostRequestContext(ctx context.Context, requireSourceScope bool) (RequestContext, time.Time, error) {
	parent, hasParent := ctx.Value(parentRequestKey{}).(*RequestContext)
	requestContext := RequestContext{}
	var deadline time.Time
	if hasParent && parent != nil {
		requestContext = RequestContext{
			TraceID:        parent.TraceID,
			DeadlineUnixMs: parent.DeadlineUnixMs,
			SourceID:       parent.SourceID,
			LiveSourceID:   parent.LiveSourceID,
		}
		if parent.DeadlineUnixMs > 0 {
			deadline = time.UnixMilli(parent.DeadlineUnixMs)
		}
	} else {
		scope, _ := ctx.Value(capabilityScopeKey{}).(CapabilityScope)
		if requireSourceScope && scope.SourceID == "" && scope.LiveSourceID == "" {
			return RequestContext{}, time.Time{}, &BusinessError{DomainCode: "PERMISSION_DENIED", Message: "capability call requires source scope"}
		}
		requestContext.SourceID = scope.SourceID
		requestContext.LiveSourceID = scope.LiveSourceID
		requestContext.TraceID = scope.TraceID
		deadline = time.Now().Add(backgroundCapabilityMaxDeadline)
	}
	if requestContext.TraceID == "" {
		requestContext.TraceID = fmt.Sprintf("t-%d", time.Now().UnixNano())
	}
	if ctxDeadline, ok := ctx.Deadline(); ok && (deadline.IsZero() || ctxDeadline.Before(deadline)) {
		deadline = ctxDeadline
	}
	if deadline.IsZero() {
		deadline = time.Now().Add(backgroundCapabilityMaxDeadline)
	}
	if !deadline.After(time.Now()) {
		return RequestContext{}, time.Time{}, context.DeadlineExceeded
	}
	requestContext.DeadlineUnixMs = deadline.UnixMilli()
	return requestContext, deadline, nil
}

type parentRequestKey struct{}

// HTTPBatchResult 是批量并行请求中单条的结果。
type HTTPBatchResult struct {
	OK        bool         `json:"ok"`
	ElapsedMs int64        `json:"elapsed_ms"`
	Response  HTTPResponse `json:"-"`
	ErrorCode string       `json:"-"`
	Error     string       `json:"-"`
}

// HTTPBatch 把一批请求交给 Host 并行执行（插件 WASM 单线程、宿主调用
// 同步，插件内 goroutine 无法真并行）。结果与请求同序，单条失败不影响
// 其余；ElapsedMs 为 Host 实测耗时，可用于线路嗅探选延迟最低者。
func (c hostCapabilities) HTTPBatch(ctx context.Context, requests []HTTPRequest) ([]HTTPBatchResult, error) {
	items := make([]map[string]any, 0, len(requests))
	for _, request := range requests {
		items = append(items, capabilityPayload(request).Input)
	}
	var output struct {
		Results []struct {
			OK         bool              `json:"ok"`
			ElapsedMs  int64             `json:"elapsed_ms"`
			Status     int               `json:"status"`
			Headers    map[string]string `json:"headers"`
			BodyBase64 string            `json:"body_base64"`
			FinalURL   string            `json:"final_url"`
			Redirects  []string          `json:"redirects"`
			Error      *struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		} `json:"results"`
	}
	err := c.caller.callCapability(ctx, CapabilityRequest{
		Capability: "http.request", Operation: "batch",
		Input: map[string]any{"requests": items},
	}, &output)
	if err != nil {
		return nil, err
	}
	results := make([]HTTPBatchResult, 0, len(output.Results))
	for _, item := range output.Results {
		result := HTTPBatchResult{OK: item.OK, ElapsedMs: item.ElapsedMs, Response: HTTPResponse{
			Status: item.Status, Headers: item.Headers, BodyBase64: item.BodyBase64,
			FinalURL: item.FinalURL, Redirects: item.Redirects,
		}}
		if item.Error != nil {
			result.ErrorCode = item.Error.Code
			result.Error = item.Error.Message
		}
		results = append(results, result)
	}
	return results, nil
}

// HTTPBatchFromContext 是批量并行 HTTP 的入口（最新 Host 必备能力）。
func HTTPBatchFromContext(ctx context.Context, requests []HTTPRequest) ([]HTTPBatchResult, error) {
	capabilities, ok := CapabilitiesFromContext(ctx).(interface {
		HTTPBatch(context.Context, []HTTPRequest) ([]HTTPBatchResult, error)
	})
	if !ok {
		return nil, &BusinessError{DomainCode: "UNSUPPORTED_CAPABILITY", Message: "host does not provide http batch"}
	}
	return capabilities.HTTPBatch(ctx, requests)
}
