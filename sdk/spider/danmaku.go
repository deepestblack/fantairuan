package spider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/deepestblack/fantairuan/generated/go/danmakuproviderprotocol"
)

// DanmakuProvider is the minimal surface a package needs to answer danmaku.*.
type DanmakuProvider interface {
	DanmakuSearch(context.Context, danmakuproviderprotocol.SearchInput) (danmakuproviderprotocol.SearchResult, error)
	DanmakuFetch(context.Context, danmakuproviderprotocol.FetchInput) (danmakuproviderprotocol.FetchResult, error)
}

func callDanmaku(ctx context.Context, provider DanmakuProvider, method string, input json.RawMessage) (result any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = nil
			err = &BusinessError{DomainCode: "INTERNAL_ERROR", Message: "plugin internal error"}
		}
	}()

	switch method {
	case "danmaku.search":
		var request danmakuproviderprotocol.SearchInput
		if decodeErr := decodeStrict(input, &request); decodeErr != nil {
			return nil, invalidParams("invalid danmaku search input")
		}
		found, callErr := provider.DanmakuSearch(ctx, request)
		if callErr != nil {
			return nil, callErr
		}
		return validateDanmakuResult(found)
	case "danmaku.fetch":
		var request danmakuproviderprotocol.FetchInput
		if decodeErr := decodeStrict(input, &request); decodeErr != nil {
			return nil, invalidParams("invalid danmaku fetch input")
		}
		fetched, callErr := provider.DanmakuFetch(ctx, request)
		if callErr != nil {
			return nil, callErr
		}
		return validateDanmakuResult(fetched)
	default:
		return nil, &ProtocolError{Code: methodErrorCode, Message: "method not found"}
	}
}

// Round-trip through the generated UnmarshalJSON so provider output obeys the
// same limits the Host enforces.
func validateDanmakuResult[T any](value T) (T, error) {
	var validated T
	raw, err := json.Marshal(value)
	if err != nil {
		return validated, fmt.Errorf("marshal danmaku result: %w", err)
	}
	if err := decodeStrict(raw, &validated); err != nil {
		return validated, &BusinessError{
			DomainCode: "INTERNAL_ERROR",
			Message:    "provider returned an invalid danmaku response",
			Details:    map[string]any{"reason": err.Error()},
		}
	}
	return validated, nil
}
