package spider

import "sync"

// InvokeWASM drives the registered plugin through the WASM ABI byte interface.
//
// request is the exact `{"method":...,"params":{"context":...,"input":...}}`
// payload the host module sends to the exported `invoke`, and the return value
// is the exact `{"result":...}` / `{"error":...}` payload it produces.
// Conformance harnesses use it to exercise the ABI without a stdio transport or
// a wasm runtime; a nil return means the response did not fit outCap.
func InvokeWASM(request []byte, outCap int) []byte {
	return dispatchWASM(request, outCap)
}

// SetHostCapabilityHandler installs the host capability bridge that answers the
// plugin's `tvmax.capability` calls. In a wasm build the module import provides
// it; embedders that drive the plugin in-process install their own. It returns
// the previous handler so callers can restore it.
func SetHostCapabilityHandler(handler func(request []byte) []byte) func(request []byte) []byte {
	previous := hostCapabilityInvoke
	hostCapabilityInvoke = handler
	return previous
}

// RegisteredMetadata returns the metadata of the plugin registered through
// Register/RegisterLive/RegisterCloudDrive, and whether any registration exists. Embedders use it
// to avoid double registration in binaries whose plugin init() already ran.
func RegisteredMetadata() (Metadata, bool) {
	_, _, _, _, metadata, ok := registered()
	return metadata, ok
}

// ResetWASMRuntime drops the cached plugin runtime so an embedder can run the
// initialization handshake again (tests). Registration is kept.
func ResetWASMRuntime() {
	wasmRuntimeOnce = sync.Once{}
	wasmRuntimeValue = nil
}
