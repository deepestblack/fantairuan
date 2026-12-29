// Package abi drives a plugin through the TVMax WASM ABI byte interface
// without any stdio transport: requests are the exact `{method,params}` payload
// the host module hands to the exported `invoke`, responses are the exact
// `{result|error}` payload it returns (framework.md §11.2).
//
// It is the transport-neutral foundation for the conformance harnesses. A real
// wasm module exercises the same payloads; the byte-level driver just skips
// module loading so tests stay fast.
package abi

import (
	"encoding/json"
	"fmt"

	"github.com/deepestblack/fantairuan/sdk/liveprovider"
	"github.com/deepestblack/fantairuan/sdk/spider"
)

// Error mirrors the ABI error object. Code keeps the JSON-RPC-style numeric
// codes the protocol still defines for method/param errors (-32601, -32602,
// -32000) even though no JSON-RPC envelope carries them any more.
type Error struct {
	Code         int            `json:"code,omitempty"`
	DomainCode   string         `json:"domain_code,omitempty"`
	Message      string         `json:"message"`
	Retryable    bool           `json:"retryable,omitempty"`
	RetryAfterMs int64          `json:"retry_after_ms,omitempty"`
	Details      map[string]any `json:"details,omitempty"`
}

// Response is one invoke result: exactly one of Result or Error is set.
type Response struct {
	Result json.RawMessage
	Error  *Error
}

// CapabilityRequest is the decoded capability payload the plugin sends to the
// host bridge.
type CapabilityRequest struct {
	Context spider.RequestContext    `json:"context"`
	Input   spider.CapabilityRequest `json:"input"`
	Raw     json.RawMessage          `json:"-"`
}

// CapabilityHandler answers one capability call. Returning a non-nil *Error
// makes the plugin see a domain error; returning nil output with nil error
// answers with an empty object.
type CapabilityHandler func(request CapabilityRequest) (map[string]any, *Error)

// Client invokes a registered plugin through the ABI bytes.
type Client struct {
	outCap     int
	capability CapabilityHandler
	restore    func()
}

// New installs the capability bridge and returns a client. Call Close when the
// caller is done so a previous bridge is restored.
func New(outCap int, handler CapabilityHandler) *Client {
	client := &Client{outCap: outCap, capability: handler}
	if outCap <= 0 {
		client.outCap = 24 << 20
	}
	previous := spider.SetHostCapabilityHandler(client.bridge)
	client.restore = func() { spider.SetHostCapabilityHandler(previous) }
	return client
}

// Close restores the previous capability bridge.
func (c *Client) Close() {
	if c.restore != nil {
		c.restore()
		c.restore = nil
	}
}

// Invoke sends one ABI request and returns the decoded response.
func (c *Client) Invoke(method string, requestContext map[string]any, input any) Response {
	payload, err := json.Marshal(map[string]any{
		"method": method,
		"params": map[string]any{
			"context": requestContext,
			"input":   input,
		},
	})
	if err != nil {
		return Response{Error: &Error{Code: -32602, Message: fmt.Sprintf("encode request: %v", err)}}
	}
	raw := spider.InvokeWASM(payload, c.outCap)
	if raw == nil {
		return Response{Error: &Error{Message: "plugin returned no response (missing registration or oversized response)"}}
	}
	var envelope struct {
		Result json.RawMessage `json:"result"`
		Error  *Error          `json:"error"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return Response{Error: &Error{Message: fmt.Sprintf("decode response: %v", err)}}
	}
	return Response{Result: envelope.Result, Error: envelope.Error}
}

// bridge answers one `tvmax.capability` call from the plugin.
func (c *Client) bridge(request []byte) []byte {
	response := c.answer(request)
	raw, err := json.Marshal(response)
	if err != nil {
		return nil
	}
	return raw
}

func (c *Client) answer(request []byte) map[string]any {
	var decoded CapabilityRequest
	if err := json.Unmarshal(request, &decoded); err != nil {
		return map[string]any{"error": Error{Message: "decode capability request: " + err.Error()}}
	}
	decoded.Raw = append(json.RawMessage(nil), request...)
	if c.capability == nil {
		return map[string]any{"error": Error{
			Code:       -32000,
			DomainCode: "UNSUPPORTED_CAPABILITY",
			Message:    "no capability handler installed",
		}}
	}
	output, failure := c.capability(decoded)
	if failure != nil {
		return map[string]any{"error": failure}
	}
	if output == nil {
		output = map[string]any{}
	}
	return map[string]any{"result": map[string]any{"output": output}}
}

// RegisterLive attaches the Live provider of the plugin under test.
func RegisterLive(provider liveprovider.Provider) error {
	return spider.RegisterLive(provider)
}

// Register installs the plugin under test. It must be called once per process
// before the first Invoke (the WASM ABI has a single registered plugin, exactly
// like one wasm module).
func Register(plugin spider.Spider, metadata spider.Metadata) error {
	return spider.Register(plugin, metadata)
}

// Registered reports whether a plugin is already registered in this process
// (a plugin's own init() registers itself, so test binaries must not register
// twice).
func Registered() (spider.Metadata, bool) {
	return spider.RegisteredMetadata()
}

// Reset forgets the runtime so the next Invoke performs a fresh handshake. The
// registered plugin and capability bridge are kept.
func Reset() {
	spider.ResetWASMRuntime()
}
