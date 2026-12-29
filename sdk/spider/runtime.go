package spider

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	protocolgen "github.com/deepestblack/fantairuan/generated/go/protocol"
	"github.com/deepestblack/fantairuan/sdk/plugin"
)

const (
	// MethodInitialize, MethodDescribe, MethodHealth and MethodClose are the
	// four system methods of the WASM ABI.
	MethodInitialize = "system.initialize"
	// MethodDescribe returns the plugin's build-time identity: its version and
	// descriptor. Packaging calls it directly after building the module, so the
	// manifest never has to duplicate what the plugin already knows.
	MethodDescribe = "system.describe"
	MethodHealth   = "system.health"
	MethodClose    = "system.close"

	maxHTTPBodyBytes = 16 << 20
	maxMessageBytes  = 24 << 20

	// DefaultMaxMessageBytes is the ABI response buffer the host hands to a
	// module's invoke when the manifest does not declare one (§10.6).
	DefaultMaxMessageBytes = maxMessageBytes
)

// Metadata identifies the plugin module to the host. It is passed to Register
// from the plugin's init(); there is no handshake envelope carrying it any more.
type Metadata struct {
	PluginID       string
	Name           string
	Version        string
	RuntimeVersion string
	Descriptor     protocolgen.PluginDescriptor
}

// HealthResult is the system.health payload.
type HealthResult struct {
	Status   string `json:"status"`
	UptimeMs int64  `json:"uptime_ms"`
	Message  string `json:"message,omitempty"`
}

// DescribeResult is the system.describe payload. The same struct is consumed
// by the packager to fill manifest.name, manifest.version and the descriptor
// sections, so display identity likewise has exactly one authored source.
type DescribeResult struct {
	Name       string                       `json:"name"`
	Version    string                       `json:"version"`
	Descriptor protocolgen.PluginDescriptor `json:"descriptor"`
}

// pluginRuntime is the transport-neutral state of one registered plugin.
//
// The WASM ABI is the only transport (framework.md §11.2): a module receives
// `{method,params:{context,input}}` bytes on its exported `invoke` and answers
// with `{result|error}` bytes, calling back into the host through the
// `tvmax.capability` import. There is no connection, framing, request table or
// cancel notification here — those belonged to the retired stdio transport.
type pluginRuntime struct {
	spider           Spider
	metadata         Metadata
	log              io.Writer
	capabilities     hostCapabilities
	pluginConfig     map[string]any
	httpBodyMaxBytes int
	startTime        time.Time
}

// validateHostRequestContext enforces the method ↔ scope rules the host relies
// on: system methods carry no source scope, vod methods exactly source_id, live
// methods exactly live_source_id, danmaku and clouddrive methods no scope.
// Every method needs a trace id and a deadline.
func (r *pluginRuntime) validateHostRequestContext(method string, rc RequestContext) error {
	if rc.TraceID == "" {
		return fmt.Errorf("trace_id is required")
	}
	if rc.SourceID != "" && rc.LiveSourceID != "" {
		return fmt.Errorf("source_id and live_source_id are mutually exclusive")
	}
	switch method {
	case MethodInitialize, MethodDescribe, MethodHealth, MethodClose:
		if rc.DeadlineUnixMs <= 0 || rc.SourceID != "" || rc.LiveSourceID != "" {
			return fmt.Errorf("invalid system context")
		}
	default:
		switch {
		case strings.HasPrefix(method, "vod."):
			if rc.DeadlineUnixMs <= 0 || rc.SourceID == "" || rc.LiveSourceID != "" {
				return fmt.Errorf("invalid vod context")
			}
		case strings.HasPrefix(method, "live."):
			if rc.DeadlineUnixMs <= 0 || rc.LiveSourceID == "" || rc.SourceID != "" {
				return fmt.Errorf("invalid live context")
			}
		case strings.HasPrefix(method, "danmaku."):
			if rc.DeadlineUnixMs <= 0 || rc.SourceID != "" || rc.LiveSourceID != "" {
				return fmt.Errorf("invalid danmaku context")
			}
		case strings.HasPrefix(method, "clouddrive."):
			if rc.DeadlineUnixMs <= 0 || rc.SourceID != "" || rc.LiveSourceID != "" {
				return fmt.Errorf("invalid clouddrive context")
			}
		}
	}
	return nil
}

func validInitializeInput(input InitializeInput) (string, bool) {
	if input.HostVersion == "" || input.PluginConfig == nil {
		return "", false
	}
	protocolVersion, ok := plugin.SelectProtocolVersion(input.SupportedProtocolVersions, ProtocolVersion)
	if !ok {
		return "", false
	}
	limits := input.Limits
	if limits.MaxMessageBytes < 1 {
		return "", false
	}
	if limits.MaxConcurrentRequests < 1 ||
		limits.MaxInflightCapabilityCalls < 1 ||
		limits.DefaultTimeoutMs < 1 ||
		limits.HTTPBodyMaxBytes < 1 {
		return "", false
	}
	return protocolVersion, true
}

var _ = json.Marshal
