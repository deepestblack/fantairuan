package liveprovider

import "io"

// pluginRuntime is the transport-neutral state a Live provider needs: the
// provider itself plus the log sink.
//
// The WASM ABI is the only transport (framework.md §11.2): the shared reactor
// decodes `{method,params:{context,input}}` from the module's `invoke` and calls
// callLive per request. There is no connection, framing, request table or
// cancel notification any more.
type pluginRuntime struct {
	provider Provider
	log      io.Writer
}
