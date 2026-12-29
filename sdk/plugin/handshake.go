// Package plugin contains the transport-independent pieces shared by the VOD
// Spider and Live Provider SDKs.
package plugin

import (
	"fmt"

	"github.com/Masterminds/semver/v3"

	"github.com/deepestblack/fantairuan/generated/go/livedomain"
	"github.com/deepestblack/fantairuan/generated/go/protocol"
	"github.com/deepestblack/fantairuan/generated/go/voddomain"
)

// SelectProtocolVersion picks the newest offered protocol version that is not
// newer than baseline, so a host on an older baseline can still be served.
func SelectProtocolVersion(offered []string, baseline string) (string, bool) {
	limit, err := semver.StrictNewVersion(baseline)
	if err != nil {
		return "", false
	}
	var best *semver.Version
	bestRaw := ""
	for _, raw := range offered {
		version, err := semver.StrictNewVersion(raw)
		if err != nil || version.GreaterThan(limit) {
			continue
		}
		if best == nil || version.GreaterThan(best) {
			best, bestRaw = version, raw
		}
	}
	return bestRaw, best != nil
}

// ValidateDescriptor enforces the cross-field rules that generated types
// cannot express. requireVOD/requireLive must match negotiated protocols.
func ValidateDescriptor(descriptor protocol.PluginDescriptor, requireVOD, requireLive bool) error {
	if descriptor.PluginConfigSchema == nil {
		return fmt.Errorf("plugin_config_schema is required")
	}
	if requireVOD {
		if descriptor.Vod == nil {
			return fmt.Errorf("vod descriptor is required")
		}
		if err := validateVODDefinitions(descriptor.Vod.SourceDefinitions); err != nil {
			return err
		}
	} else if descriptor.Vod != nil {
		return fmt.Errorf("vod descriptor is present but the vod protocol was not negotiated")
	}
	if requireLive {
		if descriptor.Live == nil {
			return fmt.Errorf("live descriptor is required")
		}
		if err := validateLiveDefinitions(descriptor.Live.SourceDefinitions); err != nil {
			return err
		}
	} else if descriptor.Live != nil {
		return fmt.Errorf("live descriptor is present but the live protocol was not negotiated")
	}
	if !requireVOD && !requireLive {
		return fmt.Errorf("descriptor must cover at least one negotiated protocol")
	}
	return nil
}

func validateVODDefinitions(definitions []protocol.VodSourceDefinition) error {
	if len(definitions) == 0 {
		return fmt.Errorf("vod.source_definitions must not be empty")
	}
	ids := make(map[string]struct{}, len(definitions))
	for _, definition := range definitions {
		if definition.Id == "" {
			return fmt.Errorf("vod source definition id is required")
		}
		if definition.Name == "" {
			return fmt.Errorf("vod source definition %q name is required", definition.Id)
		}
		if _, duplicate := ids[definition.Id]; duplicate {
			return fmt.Errorf("duplicate vod source definition %q", definition.Id)
		}
		ids[definition.Id] = struct{}{}
		if definition.ConfigSchema == nil {
			return fmt.Errorf("vod source definition %q config_schema is required", definition.Id)
		}
		capabilities := make(map[voddomain.VodCapabilityId]struct{}, len(definition.Capabilities))
		for _, capability := range definition.Capabilities {
			capabilities[capability] = struct{}{}
		}
		_, hasSearch := capabilities[voddomain.VodCapabilityId("search")]
		_, hasHome := capabilities[voddomain.VodCapabilityId("home")]
		_, hasCatalog := capabilities[voddomain.VodCapabilityId("catalog")]
		if !hasHome && !hasCatalog && !hasSearch {
			return fmt.Errorf("vod source definition %q must declare home, catalog, or search", definition.Id)
		}
		if definition.Search.Supported != hasSearch {
			return fmt.Errorf("vod source definition %q search declaration contradicts capabilities", definition.Id)
		}
		if definition.CoverOrientation != nil {
			switch *definition.CoverOrientation {
			case protocol.VodSourceDefinitionCoverOrientationPortrait, protocol.VodSourceDefinitionCoverOrientationLandscape:
			default:
				return fmt.Errorf("vod source definition %q cover_orientation must be portrait or landscape", definition.Id)
			}
		}
	}
	return nil
}

func validateLiveDefinitions(definitions []protocol.LiveSourceDefinition) error {
	if len(definitions) == 0 {
		return fmt.Errorf("live.source_definitions must not be empty")
	}
	ids := make(map[string]struct{}, len(definitions))
	for _, definition := range definitions {
		if definition.Id == "" {
			return fmt.Errorf("live source definition id is required")
		}
		if definition.Name == "" {
			return fmt.Errorf("live source definition %q name is required", definition.Id)
		}
		if _, duplicate := ids[definition.Id]; duplicate {
			return fmt.Errorf("duplicate live source definition %q", definition.Id)
		}
		ids[definition.Id] = struct{}{}
		if definition.ConfigSchema == nil {
			return fmt.Errorf("live source definition %q config_schema is required", definition.Id)
		}
		capabilities := make(map[livedomain.LiveCapabilityId]struct{}, len(definition.Capabilities))
		for _, capability := range definition.Capabilities {
			capabilities[capability] = struct{}{}
		}
		if _, ok := capabilities[livedomain.LiveCapabilityIdLiveCatalog]; !ok {
			return fmt.Errorf("live source definition %q must declare live_catalog", definition.Id)
		}
		if _, ok := capabilities[livedomain.LiveCapabilityIdLiveResolve]; !ok {
			return fmt.Errorf("live source definition %q must declare live_resolve", definition.Id)
		}
	}
	return nil
}
