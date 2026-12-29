package plugin

import (
	"strings"
	"testing"

	"github.com/deepestblack/fantairuan/generated/go/livedomain"
	"github.com/deepestblack/fantairuan/generated/go/protocol"
	"github.com/deepestblack/fantairuan/generated/go/voddomain"
)

func TestSelectProtocolVersion(t *testing.T) {
	tests := []struct {
		name    string
		offered []string
		want    string
		ok      bool
	}{
		{"exact", []string{"1.0.0"}, "1.0.0", true},
		{"older host", []string{"0.0.1"}, "0.0.1", true},
		{"newest within baseline", []string{"0.0.1", "1.0.0", "0.9.0"}, "1.0.0", true},
		{"newer than baseline", []string{"9.9.9"}, "", false},
		{"unparseable", []string{"latest"}, "", false},
	}
	for _, test := range tests {
		got, ok := SelectProtocolVersion(test.offered, "1.0.0")
		if got != test.want || ok != test.ok {
			t.Fatalf("%s: got (%q, %v), want (%q, %v)", test.name, got, ok, test.want, test.ok)
		}
	}
}

func TestValidateDescriptor(t *testing.T) {
	vodDescriptor := func() protocol.PluginDescriptor {
		return protocol.PluginDescriptor{
			PluginConfigSchema: protocol.PluginDescriptorPluginConfigSchema{"type": "object"},
			Vod: &protocol.PluginDescriptorVod{SourceDefinitions: []protocol.VodSourceDefinition{{
				Id:           "example",
				Name:         "Example",
				ConfigSchema: protocol.VodSourceDefinitionConfigSchema{"type": "object"},
				Capabilities: []voddomain.VodCapabilityId{
					voddomain.VodCapabilityIdHome,
					voddomain.VodCapabilityIdSearch,
				},
				Search: voddomain.SearchDeclaration{Supported: true},
			}}},
		}
	}
	liveDescriptor := protocol.PluginDescriptorLive{SourceDefinitions: []protocol.LiveSourceDefinition{{
		Id:           "example",
		Name:         "Example",
		ConfigSchema: protocol.LiveSourceDefinitionConfigSchema{"type": "object"},
		Capabilities: []livedomain.LiveCapabilityId{
			livedomain.LiveCapabilityIdLiveCatalog,
			livedomain.LiveCapabilityIdLiveResolve,
		},
	}}}

	valid := vodDescriptor()
	if err := ValidateDescriptor(valid, true, false); err != nil {
		t.Fatalf("ValidateDescriptor(valid) error = %v", err)
	}

	tests := []struct {
		name        string
		mutate      func(*protocol.PluginDescriptor)
		requireVOD  bool
		requireLive bool
		wantErr     string
	}{
		{name: "missing vod", mutate: func(d *protocol.PluginDescriptor) { d.Vod = nil }, requireVOD: true, wantErr: "vod descriptor is required"},
		{name: "extra live", mutate: func(d *protocol.PluginDescriptor) { d.Live = &liveDescriptor }, requireVOD: true, wantErr: "live descriptor is present"},
		{name: "missing live", mutate: func(d *protocol.PluginDescriptor) { d.Vod = nil }, requireLive: true, wantErr: "live descriptor is required"},
		{name: "extra vod", mutate: func(d *protocol.PluginDescriptor) { d.Live = &liveDescriptor }, requireLive: true, wantErr: "vod descriptor is present"},
		{name: "no domain", mutate: func(d *protocol.PluginDescriptor) { d.Vod = nil }, wantErr: "at least one"},
		{name: "missing definition id", mutate: func(d *protocol.PluginDescriptor) {
			d.Vod.SourceDefinitions[0].Id = ""
		}, requireVOD: true, wantErr: "id is required"},
		{name: "missing definition name", mutate: func(d *protocol.PluginDescriptor) {
			d.Vod.SourceDefinitions[0].Name = ""
		}, requireVOD: true, wantErr: "name is required"},
		{name: "duplicate definition", mutate: func(d *protocol.PluginDescriptor) {
			d.Vod.SourceDefinitions = append(d.Vod.SourceDefinitions, d.Vod.SourceDefinitions[0])
		}, requireVOD: true, wantErr: "duplicate"},
		{name: "no usable capability", mutate: func(d *protocol.PluginDescriptor) {
			d.Vod.SourceDefinitions[0].Capabilities = nil
			d.Vod.SourceDefinitions[0].Search = voddomain.SearchDeclaration{}
		}, requireVOD: true, wantErr: "must declare"},
		{name: "search contradiction", mutate: func(d *protocol.PluginDescriptor) {
			d.Vod.SourceDefinitions[0].Search = voddomain.SearchDeclaration{}
		}, requireVOD: true, wantErr: "search declaration"},
		{name: "invalid cover orientation", mutate: func(d *protocol.PluginDescriptor) {
			bad := protocol.VodSourceDefinitionCoverOrientation("square")
			d.Vod.SourceDefinitions[0].CoverOrientation = &bad
		}, requireVOD: true, wantErr: "cover_orientation"},
		{name: "landscape cover orientation", mutate: func(d *protocol.PluginDescriptor) {
			landscape := protocol.VodSourceDefinitionCoverOrientationLandscape
			d.Vod.SourceDefinitions[0].CoverOrientation = &landscape
		}, requireVOD: true},
		{name: "live only", mutate: func(d *protocol.PluginDescriptor) {
			d.Vod = nil
			d.Live = &liveDescriptor
		}, requireLive: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			descriptor := vodDescriptor()
			test.mutate(&descriptor)
			err := ValidateDescriptor(descriptor, test.requireVOD, test.requireLive)
			if test.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidateDescriptor() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("ValidateDescriptor() error = %v, want %q", err, test.wantErr)
			}
		})
	}
}
