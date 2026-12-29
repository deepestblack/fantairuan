package liveprovider

import (
	"context"
	"encoding/json"
	"io"

	"github.com/deepestblack/fantairuan/generated/go/common"
)

// Invoke runs one Live method. It is used by the shared WASM reactor, which
// multiplexes vod/live/danmaku methods exactly like the VOD SDK does.
func Invoke(ctx context.Context, provider Provider, method string, rc RequestContext, input json.RawMessage, requestID string) (any, error) {
	if provider == nil {
		return nil, &BusinessError{
			DomainCode: common.DomainCodeUNSUPPORTEDCAPABILITY,
			Message:    "unsupported capability",
		}
	}
	return (&pluginRuntime{provider: provider, log: io.Discard}).callLive(ctx, businessRequest{
		ID:      requestID,
		Method:  method,
		Context: rc,
		Input:   input,
	})
}
