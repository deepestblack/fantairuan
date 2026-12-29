package spider

import (
	"context"
	"encoding/base64"
	"fmt"
	"math"
	"strconv"
	"strings"
)

const DefaultProxyMaxBytes = 4 << 20

type proxyByteRange struct {
	start    int64
	end      int64
	startSet bool
	suffix   int64
}

type proxyContentRange struct {
	start       int64
	end         int64
	total       int64
	hasTotal    bool
	unsatisfied bool
}

func HandleProxyRange(
	ctx context.Context,
	capabilities Capabilities,
	upstreamURL string,
	method string,
	headers map[string]string,
	rangeHeader string,
	maxBytes int,
) (ProxyResponse, error) {
	if capabilities == nil {
		return ProxyResponse{}, &BusinessError{DomainCode: "INTERNAL_ERROR", Message: "capabilities are unavailable"}
	}
	if upstreamURL == "" {
		return ProxyResponse{}, invalidProxyArgument("upstream URL is required")
	}
	method = strings.ToUpper(strings.TrimSpace(method))
	if method != "GET" && method != "HEAD" {
		return ProxyResponse{}, invalidProxyArgument("method must be GET or HEAD")
	}
	parsedRange, err := parseProxyByteRange(rangeHeader)
	if err != nil {
		return ProxyResponse{}, err
	}
	if maxBytes <= 0 || maxBytes > DefaultProxyMaxBytes {
		maxBytes = DefaultProxyMaxBytes
	}
	upstreamRange, err := parsedRange.upstreamRange(int64(maxBytes))
	if err != nil {
		return ProxyResponse{}, err
	}
	response, err := capabilities.HTTP(ctx, HTTPRequest{
		Method:  method,
		URL:     upstreamURL,
		Headers: proxyRequestHeaders(headers, upstreamRange),
	})
	if err != nil {
		return ProxyResponse{}, err
	}
	if method == "HEAD" {
		return headProxyResponse(response, parsedRange, maxBytes)
	}
	body, err := decodeProxyBody(response.BodyBase64)
	if err != nil {
		return ProxyResponse{}, err
	}
	switch response.Status {
	case 206:
		return partialProxyResponse(response.Headers, body, parsedRange, maxBytes)
	case 200:
		return fullProxyResponse(response.Headers, body, parsedRange, maxBytes)
	case 416:
		return unsatisfiedProxyResponse(response.Headers), nil
	default:
		return passthroughProxyResponse(response.Status, response.Headers, body, maxBytes), nil
	}
}

func parseProxyByteRange(value string) (proxyByteRange, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		value = "bytes=0-"
	}
	unit, spec, ok := strings.Cut(value, "=")
	if !ok || !strings.EqualFold(strings.TrimSpace(unit), "bytes") {
		return proxyByteRange{}, invalidProxyArgument("range must use bytes unit")
	}
	spec = strings.TrimSpace(spec)
	if spec == "" || strings.Contains(spec, ",") {
		return proxyByteRange{}, invalidProxyArgument("range must contain exactly one byte range")
	}
	if strings.HasPrefix(spec, "-") {
		suffix, ok := parseProxyInt(spec[1:])
		if !ok || suffix <= 0 {
			return proxyByteRange{}, invalidProxyArgument("range suffix is invalid")
		}
		return proxyByteRange{suffix: suffix}, nil
	}
	startText, endText, ok := strings.Cut(spec, "-")
	if !ok {
		return proxyByteRange{}, invalidProxyArgument("range is invalid")
	}
	start, ok := parseProxyInt(startText)
	if !ok {
		return proxyByteRange{}, invalidProxyArgument("range start is invalid")
	}
	result := proxyByteRange{start: start, end: -1, startSet: true}
	if endText == "" {
		return result, nil
	}
	end, ok := parseProxyInt(endText)
	if !ok || end < start {
		return proxyByteRange{}, invalidProxyArgument("range end is invalid")
	}
	result.end = end
	return result, nil
}

func parseProxyInt(value string) (int64, bool) {
	if value == "" {
		return 0, false
	}
	for index := 0; index < len(value); index++ {
		if value[index] < '0' || value[index] > '9' {
			return 0, false
		}
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	return parsed, err == nil
}

func (r proxyByteRange) upstreamRange(maxBytes int64) (string, error) {
	if maxBytes <= 0 {
		return "", invalidProxyArgument("maxBytes must be positive")
	}
	if r.startSet {
		end := int64(math.MaxInt64)
		if r.start <= int64(math.MaxInt64)-maxBytes+1 {
			end = r.start + maxBytes - 1
		}
		if r.end >= 0 && r.end < end {
			end = r.end
		}
		return fmt.Sprintf("bytes=%d-%d", r.start, end), nil
	}
	suffix := r.suffix
	if suffix > maxBytes {
		suffix = maxBytes
	}
	return fmt.Sprintf("bytes=-%d", suffix), nil
}

func proxyRequestHeaders(headers map[string]string, rangeHeader string) map[string]string {
	result := make(map[string]string, len(headers)+1)
	for name, value := range headers {
		if strings.EqualFold(name, "Range") {
			continue
		}
		result[name] = value
	}
	result["Range"] = rangeHeader
	return result
}

func decodeProxyBody(value string) ([]byte, error) {
	if value == "" {
		return nil, nil
	}
	if decoded, err := base64.StdEncoding.DecodeString(value); err == nil {
		return decoded, nil
	}
	if decoded, err := base64.RawStdEncoding.DecodeString(value); err == nil {
		return decoded, nil
	}
	return nil, &BusinessError{DomainCode: "PARSE_ERROR", Message: "proxy body is invalid base64"}
}

func partialProxyResponse(sourceHeaders map[string]string, body []byte, requested proxyByteRange, maxBytes int) (ProxyResponse, error) {
	contentRange, err := parseProxyContentRange(proxyHeader(sourceHeaders, "Content-Range"))
	if err != nil || contentRange == nil {
		return ProxyResponse{}, &BusinessError{DomainCode: "PARSE_ERROR", Message: "proxy Content-Range is invalid"}
	}
	if contentRange.unsatisfied {
		return unsatisfiedProxyContentRange(contentRange), nil
	}
	if err := validateProxyContentRange(requested, contentRange); err != nil {
		return ProxyResponse{}, err
	}
	if contentRange.hasTotal && contentRange.start >= contentRange.total {
		return unsatisfiedProxyContentRange(contentRange), nil
	}
	if int64(len(body)) > int64(maxBytes) {
		body = body[:maxBytes]
	}
	if span := proxyRangeSpan(contentRange.start, contentRange.end); int64(len(body)) > span {
		body = body[:int(span)]
	}
	if contentRange.hasTotal {
		available := contentRange.total - contentRange.start
		if int64(len(body)) > available {
			body = body[:available]
		}
	}
	if len(body) == 0 {
		return unsatisfiedProxyContentRange(contentRange), nil
	}
	end := contentRange.start + int64(len(body)) - 1
	headers := proxyResponseHeaders(sourceHeaders)
	setProxyContentRange(headers, contentRange.start, end, contentRange.total, contentRange.hasTotal)
	setProxyContentLength(headers, int64(len(body)))
	return proxyResponseWithBody(206, headers, body), nil
}

func fullProxyResponse(sourceHeaders map[string]string, body []byte, requested proxyByteRange, maxBytes int) (ProxyResponse, error) {
	available := int64(len(body))
	total := available
	if contentLength, ok := proxyContentLength(sourceHeaders); ok && contentLength > total {
		total = contentLength
	}
	if total == 0 {
		if requested.startSet && requested.start > 0 || !requested.startSet && requested.suffix > 0 {
			return unsatisfiedProxyResponse(sourceHeaders), nil
		}
		headers := proxyResponseHeaders(sourceHeaders)
		setProxyContentLength(headers, 0)
		return proxyResponseWithBody(200, headers, nil), nil
	}
	start := int64(0)
	if requested.startSet {
		start = requested.start
	} else if requested.suffix < total {
		start = total - requested.suffix
	}
	if start >= total {
		return unsatisfiedProxyResponse(sourceHeaders), nil
	}
	if start >= available {
		return ProxyResponse{}, &BusinessError{
			DomainCode: "UPSTREAM_ERROR",
			Message:    "requested window is beyond the available upstream body; retry with a later range",
			Retryable:  true,
		}
	}
	end := total - 1
	if requested.startSet && requested.end >= 0 && requested.end < end {
		end = requested.end
	}
	if end-start >= int64(maxBytes) {
		end = start + int64(maxBytes) - 1
	}
	if end >= available {
		end = available - 1
	}
	if end < start {
		return unsatisfiedProxyResponse(sourceHeaders), nil
	}
	segment := body[start : end+1]
	if requested.startSet && requested.start == 0 && requested.end < 0 && end == total-1 && total == available {
		headers := proxyResponseHeaders(sourceHeaders)
		setProxyContentLength(headers, int64(len(segment)))
		return proxyResponseWithBody(200, headers, segment), nil
	}
	headers := proxyResponseHeaders(sourceHeaders)
	setProxyContentRange(headers, start, end, total, true)
	setProxyContentLength(headers, int64(len(segment)))
	return proxyResponseWithBody(206, headers, segment), nil
}

func headProxyResponse(response HTTPResponse, requested proxyByteRange, maxBytes int) (ProxyResponse, error) {
	headers := proxyResponseHeaders(response.Headers)
	if contentRange, err := parseProxyContentRange(proxyHeader(response.Headers, "Content-Range")); err == nil && contentRange != nil {
		if contentRange.unsatisfied {
			return unsatisfiedProxyContentRange(contentRange), nil
		}
		if err := validateProxyContentRange(requested, contentRange); err != nil {
			return ProxyResponse{}, err
		}
		length := proxyRangeSpan(contentRange.start, contentRange.end)
		setProxyContentRange(headers, contentRange.start, contentRange.end, contentRange.total, contentRange.hasTotal)
		setProxyContentLength(headers, length)
		return ProxyResponse{
			Status:        206,
			Headers:       headers,
			BodyBase64:    "",
			ContentLength: &length,
		}, nil
	}
	if response.Status == 416 {
		return unsatisfiedProxyResponse(response.Headers), nil
	}
	total, ok := proxyContentLength(response.Headers)
	if !ok {
		return ProxyResponse{
			Status:        response.Status,
			Headers:       headers,
			BodyBase64:    "",
			ContentLength: nil,
		}, nil
	}
	if total == 0 {
		setProxyContentLength(headers, 0)
		zero := int64(0)
		return ProxyResponse{Status: 200, Headers: headers, ContentLength: &zero}, nil
	}
	start := int64(0)
	if requested.startSet {
		start = requested.start
	} else if requested.suffix < total {
		start = total - requested.suffix
	}
	if start >= total {
		return unsatisfiedProxyResponse(response.Headers), nil
	}
	end := total - 1
	if requested.startSet && requested.end >= 0 && requested.end < end {
		end = requested.end
	}
	if end-start >= int64(maxBytes) {
		end = start + int64(maxBytes) - 1
	}
	if requested.startSet && requested.start == 0 && requested.end < 0 && end == total-1 {
		setProxyContentLength(headers, total)
		return ProxyResponse{Status: 200, Headers: headers, ContentLength: &total}, nil
	}
	length := proxyRangeSpan(start, end)
	setProxyContentRange(headers, start, end, total, true)
	setProxyContentLength(headers, length)
	return ProxyResponse{Status: 206, Headers: headers, ContentLength: &length}, nil
}

// validateProxyContentRange 校验上游 206 返回的区间确实是本次请求的窗口。
// 上游回错误区间时不能把错误字节当作请求结果透传。
func validateProxyContentRange(requested proxyByteRange, contentRange *proxyContentRange) error {
	if contentRange == nil || contentRange.unsatisfied {
		return nil
	}
	if requested.startSet {
		if contentRange.start != requested.start {
			return &BusinessError{DomainCode: "PARSE_ERROR", Message: "proxy Content-Range start does not match request"}
		}
		if requested.end >= 0 && contentRange.end > requested.end {
			return &BusinessError{DomainCode: "PARSE_ERROR", Message: "proxy Content-Range end exceeds request"}
		}
		return nil
	}
	if requested.suffix > 0 && contentRange.hasTotal {
		expected := contentRange.total - requested.suffix
		if expected < 0 {
			expected = 0
		}
		if contentRange.start != expected {
			return &BusinessError{DomainCode: "PARSE_ERROR", Message: "proxy Content-Range does not match suffix request"}
		}
	}
	return nil
}

func unsatisfiedProxyResponse(sourceHeaders map[string]string) ProxyResponse {
	headers := proxyResponseHeaders(sourceHeaders)
	if contentRange, err := parseProxyContentRange(proxyHeader(sourceHeaders, "Content-Range")); err == nil && contentRange != nil && contentRange.hasTotal {
		headers["Content-Range"] = fmt.Sprintf("bytes */%d", contentRange.total)
	} else if contentLength, ok := proxyContentLength(sourceHeaders); ok {
		headers["Content-Range"] = fmt.Sprintf("bytes */%d", contentLength)
	}
	setProxyContentLength(headers, 0)
	return proxyResponseWithBody(416, headers, nil)
}

func unsatisfiedProxyContentRange(contentRange *proxyContentRange) ProxyResponse {
	headers := proxyResponseHeaders(nil)
	if contentRange.hasTotal {
		headers["Content-Range"] = fmt.Sprintf("bytes */%d", contentRange.total)
	}
	setProxyContentLength(headers, 0)
	return proxyResponseWithBody(416, headers, nil)
}

func passthroughProxyResponse(status int, sourceHeaders map[string]string, body []byte, maxBytes int) ProxyResponse {
	if len(body) > maxBytes {
		body = body[:maxBytes]
	}
	headers := proxyResponseHeaders(sourceHeaders)
	setProxyContentLength(headers, int64(len(body)))
	return proxyResponseWithBody(status, headers, body)
}

func proxyResponseWithBody(status int, headers map[string]string, body []byte) ProxyResponse {
	length := int64(len(body))
	return ProxyResponse{
		Status:        status,
		Headers:       headers,
		BodyBase64:    base64.StdEncoding.EncodeToString(body),
		ContentLength: &length,
	}
}

func proxyResponseHeaders(source map[string]string) map[string]string {
	headers := make(map[string]string)
	for _, name := range []string{"Content-Type", "Last-Modified", "ETag"} {
		if value := proxyHeader(source, name); value != "" {
			headers[name] = value
		}
	}
	if headers["Content-Type"] == "" {
		headers["Content-Type"] = "application/octet-stream"
	}
	headers["Accept-Ranges"] = "bytes"
	headers["Cache-Control"] = "no-store"
	return headers
}

func proxyHeader(headers map[string]string, name string) string {
	for key, value := range headers {
		if strings.EqualFold(key, name) {
			return value
		}
	}
	return ""
}

func proxyContentLength(headers map[string]string) (int64, bool) {
	value := strings.TrimSpace(proxyHeader(headers, "Content-Length"))
	if value == "" {
		return 0, false
	}
	length, ok := parseProxyInt(value)
	return length, ok
}

func setProxyContentLength(headers map[string]string, length int64) {
	headers["Content-Length"] = strconv.FormatInt(length, 10)
}

func setProxyContentRange(headers map[string]string, start, end, total int64, hasTotal bool) {
	totalText := "*"
	if hasTotal {
		totalText = strconv.FormatInt(total, 10)
	}
	headers["Content-Range"] = fmt.Sprintf("bytes %d-%d/%s", start, end, totalText)
}

func proxyRangeSpan(start, end int64) int64 {
	if end <= start {
		return 1
	}
	if end-start == math.MaxInt64 {
		return math.MaxInt64
	}
	return end - start + 1
}

func parseProxyContentRange(value string) (*proxyContentRange, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, fmt.Errorf("empty Content-Range")
	}
	unit, rest, ok := strings.Cut(value, " ")
	if !ok || !strings.EqualFold(strings.TrimSpace(unit), "bytes") {
		return nil, fmt.Errorf("invalid Content-Range unit")
	}
	rest = strings.TrimSpace(rest)
	if strings.HasPrefix(rest, "*/") {
		total, ok := parseProxyInt(strings.TrimSpace(rest[2:]))
		if !ok {
			return nil, fmt.Errorf("invalid Content-Range total")
		}
		return &proxyContentRange{total: total, hasTotal: true, unsatisfied: true}, nil
	}
	rangeText, totalText, ok := strings.Cut(rest, "/")
	if !ok {
		return nil, fmt.Errorf("invalid Content-Range")
	}
	startText, endText, ok := strings.Cut(rangeText, "-")
	if !ok {
		return nil, fmt.Errorf("invalid Content-Range")
	}
	start, startOK := parseProxyInt(strings.TrimSpace(startText))
	end, endOK := parseProxyInt(strings.TrimSpace(endText))
	if !startOK || !endOK || end < start {
		return nil, fmt.Errorf("invalid Content-Range bounds")
	}
	result := &proxyContentRange{start: start, end: end}
	totalText = strings.TrimSpace(totalText)
	if totalText != "*" {
		total, ok := parseProxyInt(totalText)
		if !ok || total <= end {
			return nil, fmt.Errorf("invalid Content-Range total")
		}
		result.total = total
		result.hasTotal = true
	}
	return result, nil
}

func invalidProxyArgument(message string) *BusinessError {
	return &BusinessError{DomainCode: "INVALID_ARGUMENT", Message: message}
}
