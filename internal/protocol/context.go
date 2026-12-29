// Package protocol 定义 VOD Spider Protocol 与 Live Provider Protocol 的
// 公共常量、方法注册表、握手协商与上下文校验（framework.md §22.2、§22.3）。
package protocol

import (
	"time"

	"github.com/deepestblack/fantairuan/internal/tvmaxerr"
)

// RequestContext 对应 Schema 中的 RequestContext；在线路上位于 params.context。
// Host 与插件都只信任本进程绑定的会话字段，不信任对端回传的主体信息。
type RequestContext struct {
	TraceID        string `json:"trace_id,omitempty"`
	DeadlineUnixMs int64  `json:"deadline_unix_ms,omitempty"`
	SourceID       string `json:"source_id,omitempty"`
	LiveSourceID   string `json:"live_source_id,omitempty"`
	Locale         string `json:"locale,omitempty"`
}

// Scope 表示本次调用的 Source 作用域。
type Scope int

const (
	ScopeNone Scope = iota
	ScopeVOD
	ScopeLive
	// ScopeAny 表示必须二选一（source_id 或 live_source_id）。
	ScopeAny
	// ScopeOptionalAny 表示可以二选一，也可以都不带（插件后台能力调用）。
	ScopeOptionalAny
)

// ContextRules 描述某个方向/方法对 params.context 的字段要求。
// 零值表示业务方法（Host → 插件）的严格规则。
type ContextRules struct {
	// RequireTrace 要求必须带 trace_id。
	RequireTrace bool
	// RequireDeadline 要求必须带 deadline_unix_ms。
	RequireDeadline bool
	// AllowDeadline 允许带 deadline_unix_ms（不强制）。
	AllowDeadline bool
	// SourceScope 要求的作用域：ScopeNone 表示不得出现 source_id/live_source_id。
	SourceScope Scope
	// MaxDeadline 若大于零，deadline 不得晚于 now+MaxDeadline。
	MaxDeadline time.Duration
	// Now 用于确定性测试；零值取 time.Now。
	Now func() time.Time
}

// HostBusinessRules 是 Host → 插件业务方法的 context 规则。
var HostBusinessRules = ContextRules{
	RequireTrace:    true,
	RequireDeadline: true,
	SourceScope:     ScopeAny,
}

// HostSystemRules 是 Host → 插件 system.* 方法的规则。
var HostSystemRules = ContextRules{
	RequireTrace:    true,
	RequireDeadline: true,
}

// HostInitializeRules 是 system.initialize 的规则。
var HostInitializeRules = ContextRules{
	RequireTrace:    true,
	RequireDeadline: true,
}

// PluginCapabilityRules 是 host.capability.invoke 的 context 规则。
var PluginCapabilityRules = ContextRules{
	AllowDeadline: true,
	MaxDeadline:   60 * time.Second,
	SourceScope:   ScopeOptionalAny,
}

// ValidateContext 校验 params.context 的作用域互斥与方向相关字段。
func ValidateContext(rules ContextRules, rc RequestContext) error {
	if rc.SourceID != "" && rc.LiveSourceID != "" {
		return tvmaxerr.New(tvmaxerr.CodeInvalidArgument, "source_id 与 live_source_id 互斥")
	}
	if rules.RequireTrace && rc.TraceID == "" {
		return tvmaxerr.New(tvmaxerr.CodeInvalidArgument, "context.trace_id 必填")
	}
	switch rules.SourceScope {
	case ScopeNone:
		if rc.SourceID != "" || rc.LiveSourceID != "" {
			return tvmaxerr.New(tvmaxerr.CodeInvalidArgument, "该方法的 context 不得携带 Source 作用域")
		}
	case ScopeVOD:
		if rc.SourceID == "" || rc.LiveSourceID != "" {
			return tvmaxerr.New(tvmaxerr.CodeInvalidArgument, "该方法的 context 必须且只能携带 source_id")
		}
	case ScopeLive:
		if rc.LiveSourceID == "" || rc.SourceID != "" {
			return tvmaxerr.New(tvmaxerr.CodeInvalidArgument, "该方法的 context 必须且只能携带 live_source_id")
		}
	case ScopeAny:
		if rc.SourceID == "" && rc.LiveSourceID == "" {
			return tvmaxerr.New(tvmaxerr.CodeInvalidArgument, "该方法的 context 必须携带 source_id 或 live_source_id")
		}
	case ScopeOptionalAny:
		// 允许带任一作用域，也允许都不带；互斥已在前面校验。
	}
	if rules.RequireDeadline && rc.DeadlineUnixMs <= 0 {
		return tvmaxerr.New(tvmaxerr.CodeInvalidArgument, "context.deadline_unix_ms 必填")
	}
	if !rules.AllowDeadline && !rules.RequireDeadline && rc.DeadlineUnixMs != 0 {
		return tvmaxerr.New(tvmaxerr.CodeInvalidArgument, "该方法的 context 不得携带 deadline_unix_ms")
	}
	if rules.AllowDeadline && rules.MaxDeadline > 0 && rc.DeadlineUnixMs > 0 {
		now := time.Now
		if rules.Now != nil {
			now = rules.Now
		}
		max := now().Add(rules.MaxDeadline).UnixMilli()
		if rc.DeadlineUnixMs > max {
			return tvmaxerr.New(tvmaxerr.CodeInvalidArgument, "deadline 超过允许的最大值")
		}
	}
	return nil
}
