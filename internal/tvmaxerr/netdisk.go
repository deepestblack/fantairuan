package tvmaxerr

import "strings"

// NetdiskReauthAction is the error action kind that tells the UI to start the
// provider's login flow and resume playback afterwards.
const NetdiskReauthAction = "netdisk_reauth"

// NeedsNetdiskReauth reports whether a fresh login can fix this error.
func NeedsNetdiskReauth(code, accountHandle string) bool {
	switch code {
	case CodeAuthenticationRequired, CodeCredentialRefreshFailed:
		return true
	case CodePermissionDenied, CodeMediaExpired:
		return strings.TrimSpace(accountHandle) != ""
	}
	return false
}

// WithNetdiskReauth attaches the structured login recovery action. Callers
// decide when a fresh login can help; the action itself is unconditional so a
// stale account can also recover failures that surface as generic provider
// errors. Only identifiers are exported: this map crosses the plugin process
// and reaches the renderer. The hint stays provider-neutral because the Host
// does not know whether this provider supports QR login.
func (e *Error) WithNetdiskReauth(provider, accountHandle, pluginID string) *Error {
	if e == nil {
		return nil
	}
	e = e.Clone()
	if e.Details == nil {
		e.Details = map[string]any{}
	}
	if strings.TrimSpace(pluginID) == "" {
		pluginID = "host"
	}
	action := map[string]any{"kind": NetdiskReauthAction, "plugin_id": pluginID}
	if provider = strings.TrimSpace(provider); provider != "" {
		action["provider"] = provider
	}
	if accountHandle = strings.TrimSpace(accountHandle); accountHandle != "" {
		action["account_handle"] = accountHandle
	}
	e.Details["action"] = action
	if hint, _ := e.Details["hint"].(string); strings.TrimSpace(hint) == "" {
		switch e.Code {
		case CodePermissionDenied:
			e.Details["hint"] = "网盘拒绝了访问，可能是登录已过期或账号权限变化。重新登录后再试。"
		case CodeMediaExpired:
			e.Details["hint"] = "播放地址已过期，可能是登录失效。可先重试重新解析；若仍提示过期，请重新登录。"
		default:
			e.Details["hint"] = "网盘登录已过期。重新登录后会自动继续播放。"
		}
	}
	return e
}
