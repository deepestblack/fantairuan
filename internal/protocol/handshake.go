package protocol

import (
	"fmt"
	"sort"

	"github.com/Masterminds/semver/v3"

	"github.com/deepestblack/fantairuan/internal/tvmaxerr"
)

// HostSupportedVersions 返回 Host 仍可协商的全部插件协议版本。
// 协议保持向后兼容：新增版本时保留旧版本，并确保包含当前 ProtocolVersion。
func HostSupportedVersions() []string {
	return []string{"2.0.0"}
}

// CompatibleVersions 返回 hostVersions 中不低于 minimumProtocol 的版本。
func CompatibleVersions(minimumProtocol string, hostVersions []string) ([]string, error) {
	minimum, err := semver.StrictNewVersion(minimumProtocol)
	if err != nil {
		return nil, tvmaxerr.Wrap(tvmaxerr.CodeProtocolMismatch,
			"minimum_protocol_version 必须是严格 SemVer 版本号: "+minimumProtocol, err)
	}
	var out []string
	for _, raw := range hostVersions {
		v, err := semver.StrictNewVersion(raw)
		if err != nil || v.LessThan(minimum) {
			continue
		}
		out = append(out, raw)
	}
	sort.Slice(out, func(i, j int) bool {
		a, _ := semver.StrictNewVersion(out[i])
		b, _ := semver.StrictNewVersion(out[j])
		return a.LessThan(b)
	})
	return out, nil
}

// SupportedVersions 返回 Host 支持且不低于 Manifest minimum_protocol_version 的版本，
// 作为 system.initialize 的 supported_protocol_versions（§10.5、§22.3）。
func SupportedVersions(minimumProtocol string) ([]string, error) {
	offered, err := CompatibleVersions(minimumProtocol, HostSupportedVersions())
	if err != nil {
		return nil, err
	}
	if len(offered) == 0 {
		return nil, tvmaxerr.New(tvmaxerr.CodeUnsupportedProtocolVersion,
			fmt.Sprintf("Host 插件协议版本过低：插件最低要求 %s，Host 支持 %v",
				minimumProtocol, HostSupportedVersions()))
	}
	return offered, nil
}

// ValidateSelected 校验插件在 InitializeResult 中选定的协议版本。
func ValidateSelected(offered []string, selected string) error {
	for _, v := range offered {
		if v == selected {
			return nil
		}
	}
	return tvmaxerr.New(tvmaxerr.CodeUnsupportedProtocolVersion,
		fmt.Sprintf("插件选定的协议版本 %q 不在 Host 提供的列表 %v 中", selected, offered))
}
