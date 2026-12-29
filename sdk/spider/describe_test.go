package spider

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/deepestblack/fantairuan/generated/go/protocol"
)

// TestDescribeBeforeInitialize 锁定打包期契约：system.describe 在
// system.initialize 之前即可调用，返回插件代码里声明的 name、version 与 descriptor。
func TestDescribeBeforeInitialize(t *testing.T) {
	metadata := Metadata{
		PluginID: "com.example.demo",
		Name:     "Demo",
		Version:  "9.9.9",
		Descriptor: protocol.PluginDescriptor{
			PluginConfigSchema: protocol.PluginDescriptorPluginConfigSchema{"type": "object"},
		},
	}
	runtime := newWASMRuntime(&fakeSpider{}, nil, nil, nil, metadata)
	if runtime.ready {
		t.Fatal("precondition: runtime must start uninitialized")
	}
	request, err := json.Marshal(map[string]any{
		"method": MethodDescribe,
		"params": map[string]any{
			"context": map[string]any{
				"trace_id":         "pack-probe",
				"deadline_unix_ms": time.Now().Add(time.Minute).UnixMilli(),
			},
			"input": nil,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	response := runtime.invoke(request)
	var envelope struct {
		Result *DescribeResult `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(response, &envelope); err != nil {
		t.Fatalf("decode response %s: %v", response, err)
	}
	if envelope.Error != nil {
		t.Fatalf("describe before initialize failed: %s", envelope.Error.Message)
	}
	if envelope.Result == nil || envelope.Result.Name != "Demo" || envelope.Result.Version != "9.9.9" {
		t.Fatalf("unexpected describe result: %+v", envelope.Result)
	}
	if len(envelope.Result.Descriptor.PluginConfigSchema) == 0 {
		t.Fatalf("descriptor missing plugin_config_schema: %+v", envelope.Result.Descriptor)
	}
}
