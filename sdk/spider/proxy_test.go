package spider

import (
	"context"
	"encoding/base64"
	"errors"
	"testing"
)

type proxyCapabilityFunc func(context.Context, HTTPRequest) (HTTPResponse, error)

func (f proxyCapabilityFunc) HTTP(ctx context.Context, request HTTPRequest) (HTTPResponse, error) {
	return f(ctx, request)
}

func (f proxyCapabilityFunc) Secret(context.Context, string) (string, error) {
	return "", errors.New("secret unavailable in proxy tests")
}

func TestHandleProxyRangeFullContent(t *testing.T) {
	content := []byte("hello, world")
	responses := proxyCapabilityFunc(func(_ context.Context, request HTTPRequest) (HTTPResponse, error) {
		if request.Method != "GET" {
			t.Fatalf("method = %s, want GET", request.Method)
		}
		if got := proxyHeader(request.Headers, "Range"); got != "bytes=0-4194303" {
			t.Fatalf("upstream range = %q", got)
		}
		return proxyHTTPResponse(200, content, map[string]string{
			"Content-Type": "video/mp4",
			"Set-Cookie":   "leak=1",
		}), nil
	})

	response, err := HandleProxyRange(context.Background(), responses, "https://media.test/1", "GET", nil, "bytes=0-", 0)
	if err != nil {
		t.Fatalf("HandleProxyRange() error = %v", err)
	}
	if response.Status != 200 {
		t.Fatalf("status = %d, want 200", response.Status)
	}
	if got := decodedProxyBody(t, response); string(got) != string(content) {
		t.Fatalf("body = %q, want %q", got, content)
	}
	assertProxyResponseHeader(t, response, "Content-Length", "12")
	assertProxyResponseHeader(t, response, "Content-Type", "video/mp4")
	assertProxyResponseHeader(t, response, "Accept-Ranges", "bytes")
	assertProxyResponseHeader(t, response, "Cache-Control", "no-store")
	if proxyHeader(response.Headers, "Set-Cookie") != "" {
		t.Fatal("Set-Cookie must not be returned")
	}
}

func TestHandleProxyRangeTrimsToMax(t *testing.T) {
	content := []byte("0123456789abcdefghij")
	responses := proxyCapabilityFunc(func(_ context.Context, request HTTPRequest) (HTTPResponse, error) {
		if got := proxyHeader(request.Headers, "Range"); got != "bytes=10-14" {
			t.Fatalf("upstream range = %q, want bytes=10-14", got)
		}
		return proxyHTTPResponse(206, content[10:], map[string]string{
			"Content-Range": "bytes 10-19/100",
			"Content-Type":  "video/mp4",
		}), nil
	})

	response, err := HandleProxyRange(context.Background(), responses, "https://media.test/1", "GET", nil, "bytes=10-19", 5)
	if err != nil {
		t.Fatalf("HandleProxyRange() error = %v", err)
	}
	if response.Status != 206 {
		t.Fatalf("status = %d, want 206", response.Status)
	}
	if got := string(decodedProxyBody(t, response)); got != "abcde" {
		t.Fatalf("body = %q, want abcde", got)
	}
	assertProxyResponseHeader(t, response, "Content-Range", "bytes 10-14/100")
	assertProxyResponseHeader(t, response, "Content-Length", "5")
}

func TestHandleProxyRangeShortRead(t *testing.T) {
	responses := proxyCapabilityFunc(func(context.Context, HTTPRequest) (HTTPResponse, error) {
		return proxyHTTPResponse(206, []byte("abcd"), map[string]string{
			"Content-Range":  "bytes 10-19/100",
			"Content-Length": "10",
		}), nil
	})

	response, err := HandleProxyRange(context.Background(), responses, "https://media.test/1", "GET", nil, "bytes=10-19", 0)
	if err != nil {
		t.Fatalf("HandleProxyRange() error = %v", err)
	}
	if response.Status != 206 {
		t.Fatalf("status = %d, want 206", response.Status)
	}
	if got := string(decodedProxyBody(t, response)); got != "abcd" {
		t.Fatalf("body = %q, want abcd", got)
	}
	assertProxyResponseHeader(t, response, "Content-Range", "bytes 10-13/100")
	assertProxyResponseHeader(t, response, "Content-Length", "4")
}

func TestHandleProxyRangeUnknownTotalDoesNotOverflow(t *testing.T) {
	responses := proxyCapabilityFunc(func(context.Context, HTTPRequest) (HTTPResponse, error) {
		return proxyHTTPResponse(206, []byte("abc"), map[string]string{
			"Content-Range": "bytes 0-9223372036854775807/*",
		}), nil
	})

	response, err := HandleProxyRange(context.Background(), responses, "https://media.test/1", "GET", nil, "bytes=0-", 0)
	if err != nil {
		t.Fatalf("HandleProxyRange() error = %v", err)
	}
	if got := string(decodedProxyBody(t, response)); got != "abc" {
		t.Fatalf("body = %q, want abc", got)
	}
	assertProxyResponseHeader(t, response, "Content-Range", "bytes 0-2/*")
	assertProxyResponseHeader(t, response, "Content-Length", "3")
}

func TestHandleProxyRangeFallsBackTo200(t *testing.T) {
	content := []byte("0123456789abcdefghij")
	responses := proxyCapabilityFunc(func(context.Context, HTTPRequest) (HTTPResponse, error) {
		return proxyHTTPResponse(200, content, map[string]string{"Content-Type": "video/mp4"}), nil
	})

	response, err := HandleProxyRange(context.Background(), responses, "https://media.test/1", "GET", nil, "bytes=10-19", 4)
	if err != nil {
		t.Fatalf("HandleProxyRange() error = %v", err)
	}
	if response.Status != 206 {
		t.Fatalf("status = %d, want 206", response.Status)
	}
	if got := string(decodedProxyBody(t, response)); got != "abcd" {
		t.Fatalf("body = %q, want abcd", got)
	}
	assertProxyResponseHeader(t, response, "Content-Range", "bytes 10-13/20")
	assertProxyResponseHeader(t, response, "Content-Length", "4")
}

func TestHandleProxyRangeCapsOpen200Response(t *testing.T) {
	content := []byte("0123456789")
	responses := proxyCapabilityFunc(func(context.Context, HTTPRequest) (HTTPResponse, error) {
		return proxyHTTPResponse(200, content, map[string]string{"Content-Type": "video/mp4"}), nil
	})

	response, err := HandleProxyRange(context.Background(), responses, "https://media.test/1", "GET", nil, "bytes=0-", 4)
	if err != nil {
		t.Fatalf("HandleProxyRange() error = %v", err)
	}
	if response.Status != 206 {
		t.Fatalf("status = %d, want 206", response.Status)
	}
	if got := string(decodedProxyBody(t, response)); got != "0123" {
		t.Fatalf("body = %q, want 0123", got)
	}
	assertProxyResponseHeader(t, response, "Content-Range", "bytes 0-3/10")
	assertProxyResponseHeader(t, response, "Content-Length", "4")
}

func TestHandleProxyRangeSuffix(t *testing.T) {
	content := []byte("0123456789abcdefghij")
	responses := proxyCapabilityFunc(func(context.Context, HTTPRequest) (HTTPResponse, error) {
		return proxyHTTPResponse(200, content, map[string]string{"Content-Type": "video/mp4"}), nil
	})

	response, err := HandleProxyRange(context.Background(), responses, "https://media.test/1", "GET", nil, "bytes=-2", 0)
	if err != nil {
		t.Fatalf("HandleProxyRange() error = %v", err)
	}
	if response.Status != 206 {
		t.Fatalf("status = %d, want 206", response.Status)
	}
	if got := string(decodedProxyBody(t, response)); got != "ij" {
		t.Fatalf("body = %q, want ij", got)
	}
	assertProxyResponseHeader(t, response, "Content-Range", "bytes 18-19/20")
}

func TestHandleProxyRangeHead(t *testing.T) {
	responses := proxyCapabilityFunc(func(_ context.Context, request HTTPRequest) (HTTPResponse, error) {
		if request.Method != "HEAD" {
			t.Fatalf("method = %s, want HEAD", request.Method)
		}
		if got := proxyHeader(request.Headers, "Range"); got != "bytes=10-14" {
			t.Fatalf("upstream range = %q, want bytes=10-14", got)
		}
		return HTTPResponse{
			Status: 206,
			Headers: map[string]string{
				"Content-Type":   "video/mp4",
				"Content-Length": "5",
				"Content-Range":  "bytes 10-14/100",
				"Set-Cookie":     "leak=1",
			},
		}, nil
	})

	response, err := HandleProxyRange(context.Background(), responses, "https://media.test/1", "HEAD", nil, "bytes=10-19", 5)
	if err != nil {
		t.Fatalf("HandleProxyRange() error = %v", err)
	}
	if response.Status != 206 {
		t.Fatalf("status = %d, want 206", response.Status)
	}
	if response.BodyBase64 != "" {
		t.Fatalf("HEAD body = %q, want empty", response.BodyBase64)
	}
	if response.ContentLength == nil || *response.ContentLength != 5 {
		t.Fatalf("content length = %v, want 5", response.ContentLength)
	}
	assertProxyResponseHeader(t, response, "Content-Length", "5")
	assertProxyResponseHeader(t, response, "Content-Range", "bytes 10-14/100")
	assertProxyResponseHeader(t, response, "Accept-Ranges", "bytes")
	if proxyHeader(response.Headers, "Set-Cookie") != "" {
		t.Fatal("Set-Cookie must not be returned")
	}
}

func TestHandleProxyRangeHeadPreservesUnknownLength(t *testing.T) {
	responses := proxyCapabilityFunc(func(context.Context, HTTPRequest) (HTTPResponse, error) {
		return HTTPResponse{Status: 200, Headers: map[string]string{"Content-Type": "video/mp4"}}, nil
	})

	response, err := HandleProxyRange(context.Background(), responses, "https://media.test/1", "HEAD", nil, "bytes=0-", 0)
	if err != nil {
		t.Fatalf("HandleProxyRange() error = %v", err)
	}
	if response.ContentLength != nil {
		t.Fatalf("content length = %v, want nil", *response.ContentLength)
	}
	if got := proxyHeader(response.Headers, "Content-Length"); got != "" {
		t.Fatalf("Content-Length = %q, want empty", got)
	}
}

func TestHandleProxyRangeUnsatisfied(t *testing.T) {
	responses := proxyCapabilityFunc(func(context.Context, HTTPRequest) (HTTPResponse, error) {
		return proxyHTTPResponse(200, []byte("0123456789"), map[string]string{"Content-Length": "10"}), nil
	})

	response, err := HandleProxyRange(context.Background(), responses, "https://media.test/1", "GET", nil, "bytes=20-", 0)
	if err != nil {
		t.Fatalf("HandleProxyRange() error = %v", err)
	}
	if response.Status != 416 {
		t.Fatalf("status = %d, want 416", response.Status)
	}
	if response.BodyBase64 != "" {
		t.Fatalf("416 body = %q, want empty", response.BodyBase64)
	}
	assertProxyResponseHeader(t, response, "Content-Range", "bytes */10")
	assertProxyResponseHeader(t, response, "Content-Length", "0")
}

func TestHandleProxyRangeEmptyResourceUnsatisfied(t *testing.T) {
	responses := proxyCapabilityFunc(func(context.Context, HTTPRequest) (HTTPResponse, error) {
		return proxyHTTPResponse(200, nil, map[string]string{"Content-Length": "0"}), nil
	})

	response, err := HandleProxyRange(context.Background(), responses, "https://media.test/empty", "GET", nil, "bytes=1-", 0)
	if err != nil {
		t.Fatalf("HandleProxyRange() error = %v", err)
	}
	if response.Status != 416 {
		t.Fatalf("status = %d, want 416", response.Status)
	}
	assertProxyResponseHeader(t, response, "Content-Range", "bytes */0")
}

func TestHandleProxyRangeUpstream416(t *testing.T) {
	responses := proxyCapabilityFunc(func(context.Context, HTTPRequest) (HTTPResponse, error) {
		return proxyHTTPResponse(416, nil, map[string]string{"Content-Range": "bytes */100"}), nil
	})

	response, err := HandleProxyRange(context.Background(), responses, "https://media.test/1", "GET", nil, "bytes=200-", 0)
	if err != nil {
		t.Fatalf("HandleProxyRange() error = %v", err)
	}
	if response.Status != 416 {
		t.Fatalf("status = %d, want 416", response.Status)
	}
	assertProxyResponseHeader(t, response, "Content-Range", "bytes */100")
}

func TestHandleProxyRangeRejectsInvalidRange(t *testing.T) {
	called := false
	responses := proxyCapabilityFunc(func(context.Context, HTTPRequest) (HTTPResponse, error) {
		called = true
		return proxyHTTPResponse(200, nil, nil), nil
	})
	for _, rangeHeader := range []string{
		"items=0-1",
		"bytes=0-1,2-3",
		"bytes=10-1",
		"bytes=-0",
		"bytes=-",
		"bytes=abc",
		"bytes=1",
	} {
		rangeHeader := rangeHeader
		t.Run(rangeHeader, func(t *testing.T) {
			_, err := HandleProxyRange(context.Background(), responses, "https://media.test/1", "GET", nil, rangeHeader, 0)
			var businessErr *BusinessError
			if !errors.As(err, &businessErr) || businessErr.DomainCode != "INVALID_ARGUMENT" {
				t.Fatalf("error = %v, want INVALID_ARGUMENT", err)
			}
		})
	}
	if called {
		t.Fatal("invalid range must not call upstream")
	}
}

func TestHandleProxyRangeRejectsMismatchedContentRange(t *testing.T) {
	responses := proxyCapabilityFunc(func(context.Context, HTTPRequest) (HTTPResponse, error) {
		return proxyHTTPResponse(206, []byte("abcde"), map[string]string{
			"Content-Range": "bytes 0-4/100",
		}), nil
	})
	if _, err := HandleProxyRange(context.Background(), responses, "https://media.test/1", "GET", nil, "bytes=10-14", 0); err == nil {
		t.Fatal("expected mismatched Content-Range to fail")
	} else if businessErr := (*BusinessError)(nil); !errors.As(err, &businessErr) || businessErr.DomainCode != "PARSE_ERROR" {
		t.Fatalf("error = %v, want PARSE_ERROR", err)
	}
}

func TestHandleProxyRangeHeadRejectsMismatchedContentRange(t *testing.T) {
	responses := proxyCapabilityFunc(func(context.Context, HTTPRequest) (HTTPResponse, error) {
		return HTTPResponse{Status: 206, Headers: map[string]string{
			"Content-Range": "bytes 0-4/100",
		}}, nil
	})
	if _, err := HandleProxyRange(context.Background(), responses, "https://media.test/1", "HEAD", nil, "bytes=10-14", 0); err == nil {
		t.Fatal("expected mismatched HEAD Content-Range to fail")
	}
}

func TestHandleProxyRangeFallbackWindowBeyondBodyIsRetryable(t *testing.T) {
	responses := proxyCapabilityFunc(func(context.Context, HTTPRequest) (HTTPResponse, error) {
		return proxyHTTPResponse(200, []byte("0123456789"), map[string]string{
			"Content-Length": "1000",
		}), nil
	})
	_, err := HandleProxyRange(context.Background(), responses, "https://media.test/1", "GET", nil, "bytes=20-25", 0)
	var businessErr *BusinessError
	if !errors.As(err, &businessErr) {
		t.Fatalf("error = %v, want BusinessError", err)
	}
	if businessErr.DomainCode != "UPSTREAM_ERROR" || !businessErr.Retryable {
		t.Fatalf("got %+v, want retryable UPSTREAM_ERROR", businessErr)
	}
}

func proxyHTTPResponse(status int, body []byte, headers map[string]string) HTTPResponse {
	if headers == nil {
		headers = map[string]string{}
	}
	return HTTPResponse{
		Status:     status,
		Headers:    headers,
		BodyBase64: base64.StdEncoding.EncodeToString(body),
	}
}

func decodedProxyBody(t *testing.T, response ProxyResponse) []byte {
	t.Helper()
	body, err := base64.StdEncoding.DecodeString(response.BodyBase64)
	if err != nil {
		t.Fatalf("decode body: %v", err)
	}
	return body
}

func assertProxyResponseHeader(t *testing.T, response ProxyResponse, name, want string) {
	t.Helper()
	if got := proxyHeader(response.Headers, name); got != want {
		t.Fatalf("%s = %q, want %q", name, got, want)
	}
}
