package spider

import (
	protocolgen "github.com/deepestblack/fantairuan/generated/go/protocol"
	"github.com/deepestblack/fantairuan/generated/go/voddomain"
)

func testMetadata() Metadata {
	return Metadata{
		PluginID:       "com.tvmax.maccms",
		Name:           "MacCMS",
		Version:        "1.0.0",
		RuntimeVersion: "go1.26",
		Descriptor: protocolgen.PluginDescriptor{
			PluginConfigSchema: protocolgen.PluginDescriptorPluginConfigSchema{"type": "object"},
			Vod: &protocolgen.PluginDescriptorVod{
				SourceDefinitions: []protocolgen.VodSourceDefinition{{
					Id:           "maccms",
					Name:         "MacCMS",
					ConfigSchema: protocolgen.VodSourceDefinitionConfigSchema{"type": "object"},
					Capabilities: []voddomain.VodCapabilityId{
						voddomain.VodCapabilityIdSearch,
						voddomain.VodCapabilityIdDetail,
					},
					Search: voddomain.SearchDeclaration{Supported: true},
				}},
			},
		},
	}
}
