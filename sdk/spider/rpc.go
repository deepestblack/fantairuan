package spider

import (
	"encoding/json"
	"fmt"
)

// Protocol error codes carried in the ABI error object. They are the only
// numeric codes left: business errors travel as domain_code (framework.md §11.2).
const (
	parseErrorCode    = -32700
	invalidParamsCode = -32602
	methodErrorCode   = -32601
)

// Params is the ABI call payload half: the host-scoped context plus the typed
// method input.
type Params[T any] struct {
	Context RequestContext `json:"context"`
	Input   T              `json:"input"`
}

// Request is the typed view a plugin method receives. The WASM ABI has no
// request id, notification or cancel frame, so the struct carries only what a
// handler can act on: the context and its input.
type Request[T any] struct {
	Params Params[T] `json:"params"`
}

func requestToTyped[T any](method string, rc RequestContext, input T) Request[T] {
	return Request[T]{Params: Params[T]{Context: rc, Input: input}}
}

// decodeInput decodes the raw ABI input into a typed method input.
func decodeInput[T any](raw json.RawMessage, input *T) error {
	if len(raw) == 0 || string(raw) == "null" {
		return fmt.Errorf("input is required")
	}
	return decodeStrict(raw, input)
}

// invalidParams is the protocol error a handler returns when the input fails
// the method's contract validation.
func invalidParams(message string) error {
	return &ProtocolError{Code: invalidParamsCode, Message: message}
}

// ProtocolError is a method-level protocol failure: unknown method or invalid
// params. It is the only error kind that carries a numeric code.
type ProtocolError struct {
	Code    int
	Message string
}

func (e *ProtocolError) Error() string { return e.Message }
