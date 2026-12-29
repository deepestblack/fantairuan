package protocol

import "strings"

// 协议名与基线版本（framework.md §22.3、§22.18）。
const (
	// PluginProtocolName 是唯一的插件协议名（含 Capability API）。
	PluginProtocolName = "tvmax-plugin"

	// ProtocolVersion 是当前 Host 实现的协议基线。
	ProtocolVersion = "2.0.0"
	// SchemaVersion 是当前契约包基线。
	SchemaVersion = "2.0.0"
	// CapabilityAPIVersion 是 host.capability.invoke 的基线。
	CapabilityAPIVersion = "1.0.0"
)

// Domain 表示插件业务域。
type Domain string

const (
	DomainVOD        Domain = "vod"
	DomainLive       Domain = "live"
	DomainDanmaku    Domain = "danmaku"
	DomainSubtitle   Domain = "subtitle"
	DomainCloudDrive Domain = "clouddrive"
)

// ProtocolName 返回唯一的插件协议名。
func (d Domain) ProtocolName() string {
	return PluginProtocolName
}

// SystemMethods 是握手与生命周期方法。
var SystemMethods = []string{
	"system.initialize",
	"system.health",
	"system.close",
}

// VODMethods 是 VOD 的 13 个业务方法（§22.3）。
var VODMethods = []string{
	"vod.source.configure",
	"vod.source.release",
	"vod.home.get",
	"vod.catalog.get_categories",
	"vod.catalog.get_content",
	"vod.catalog.get_filters",
	"vod.catalog.get_cache_policy",
	"vod.search",
	"vod.media.get_detail",
	"vod.playback.get_sources",
	"vod.playback.resolve",
	"vod.proxy.handle",
	"vod.extension.invoke",
}

// LiveMethods 是 Live 的 8 个业务方法（§22.3）。
var LiveMethods = []string{
	"live.source.configure",
	"live.source.release",
	"live.catalog.get_channels",
	"live.catalog.get_groups",
	"live.epg.get",
	"live.playback.resolve_channel",
	"live.playback.refresh_stream",
	"live.playback.resolve_catchup",
}

// DanmakuMethods 是弹幕 Provider 的 2 个业务方法。
var DanmakuMethods = []string{
	"danmaku.search",
	"danmaku.fetch",
}

// SubtitleMethods 是字幕 Provider 的 2 个业务方法。
var SubtitleMethods = []string{
	"subtitle.search",
	"subtitle.fetch",
}

// CloudDriveMethods 是插件实现的云盘 Provider 方法（framework.md §8）。
var CloudDriveMethods = []string{
	"clouddrive.share.parse",
	"clouddrive.files.list",
	"clouddrive.files.metadata",
	"clouddrive.files.playback",
	"clouddrive.files.download",
	"clouddrive.auth.start",
	"clouddrive.auth.poll",
	"clouddrive.auth.complete",
	"clouddrive.auth.refresh",
	"clouddrive.account.status",
	"clouddrive.account.revoke",
	"clouddrive.share.save",
	"clouddrive.transfer.clean",
	"clouddrive.subtitles.list",
}

var (
	systemSet     = makeSet(SystemMethods)
	vodSet        = makeSet(VODMethods)
	liveSet       = makeSet(LiveMethods)
	danmakuSet    = makeSet(DanmakuMethods)
	subtitleSet   = makeSet(SubtitleMethods)
	cloudDriveSet = makeSet(CloudDriveMethods)
)

func makeSet(names []string) map[string]struct{} {
	m := make(map[string]struct{}, len(names))
	for _, n := range names {
		m[n] = struct{}{}
	}
	return m
}

// Methods 返回业务域的完整业务方法列表。
func Methods(d Domain) []string {
	switch d {
	case DomainVOD:
		return append([]string(nil), VODMethods...)
	case DomainLive:
		return append([]string(nil), LiveMethods...)
	case DomainDanmaku:
		return append([]string(nil), DanmakuMethods...)
	case DomainSubtitle:
		return append([]string(nil), SubtitleMethods...)
	case DomainCloudDrive:
		return append([]string(nil), CloudDriveMethods...)
	default:
		return nil
	}
}

// IsMethod 判断方法是否属于该业务域（不含 system.*）。
func IsMethod(d Domain, method string) bool {
	switch d {
	case DomainVOD:
		_, ok := vodSet[method]
		return ok
	case DomainLive:
		_, ok := liveSet[method]
		return ok
	case DomainDanmaku:
		_, ok := danmakuSet[method]
		return ok
	case DomainSubtitle:
		_, ok := subtitleSet[method]
		return ok
	case DomainCloudDrive:
		_, ok := cloudDriveSet[method]
		return ok
	default:
		return false
	}
}

// DomainOfMethod 按方法前缀返回业务域；非业务方法返回空。
func DomainOfMethod(method string) Domain {
	switch {
	case strings.HasPrefix(method, "vod."):
		return DomainVOD
	case strings.HasPrefix(method, "live."):
		return DomainLive
	case strings.HasPrefix(method, "danmaku."):
		return DomainDanmaku
	case strings.HasPrefix(method, "subtitle."):
		return DomainSubtitle
	case strings.HasPrefix(method, "clouddrive."):
		return DomainCloudDrive
	default:
		return ""
	}
}

// IsSystemMethod 判断是否为握手/生命周期方法。
func IsSystemMethod(method string) bool {
	_, ok := systemSet[method]
	return ok
}

// AllowMethod 判断某个业务域是否允许该方法。
// system.* 对所有业务域开放；业务方法不得跨域混用。
func AllowMethod(d Domain, method string) bool {
	return IsSystemMethod(method) || IsMethod(d, method)
}

// RulesForMethod 返回方法对 params.context 的规则（§22.2 方向表）。
func RulesForMethod(method string) ContextRules {
	switch method {
	case "system.initialize":
		return HostInitializeRules
	case "system.health", "system.close":
		return HostSystemRules
	case "host.capability.invoke":
		return PluginCapabilityRules
	}
	switch {
	case strings.HasPrefix(method, "vod."):
		rules := HostBusinessRules
		rules.SourceScope = ScopeVOD
		return rules
	case strings.HasPrefix(method, "live."):
		rules := HostBusinessRules
		rules.SourceScope = ScopeLive
		return rules
	case strings.HasPrefix(method, "danmaku."):
		// 弹幕按媒体查询，不绑定 VOD/Live Source。
		rules := HostBusinessRules
		rules.SourceScope = ScopeNone
		return rules
	case strings.HasPrefix(method, "subtitle."):
		// 无源能力：不绑定任何 VOD/Live Source。
		rules := HostBusinessRules
		rules.SourceScope = ScopeNone
		return rules
	case strings.HasPrefix(method, "clouddrive."):
		// 云盘 Provider 按账号/分享调用，不绑定 VOD/Live Source。
		rules := HostBusinessRules
		rules.SourceScope = ScopeNone
		return rules
	default:
		return HostBusinessRules
	}
}
