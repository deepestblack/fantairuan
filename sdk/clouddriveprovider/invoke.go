package clouddriveprovider

import (
	"context"
	"encoding/json"

	"github.com/deepestblack/fantairuan/generated/go/common"
)

type businessRequest struct {
	ID      string
	Method  string
	Context RequestContext
	Input   json.RawMessage
}

type pluginRuntime struct {
	provider Provider
}

// Invoke runs one CloudDrive method. The shared WASM reactor calls it after
// routing a `clouddrive.*` request to this plugin.
func Invoke(ctx context.Context, provider Provider, method string, rc RequestContext, input json.RawMessage, requestID string) (any, error) {
	if provider == nil {
		return nil, &BusinessError{
			DomainCode: common.DomainCodeUNSUPPORTEDCAPABILITY,
			Message:    "unsupported capability",
		}
	}
	return (&pluginRuntime{provider: provider}).call(ctx, businessRequest{
		ID:      requestID,
		Method:  method,
		Context: rc,
		Input:   input,
	})
}
