//go:build wasmexec

package vod_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

// TestWASMModuleABI is the build-tagged integration variant: it compiles the
// testdata plugin to a real wasip1 module and drives the exact same ABI bytes
// the byte-level harness uses, through wazero (module loading, memory, the
// tvmax.capability import). Run with:
//
//	go test -tags wasmexec ./internal/conformance/vod/ -run TestWASMModuleABI
func TestWASMModuleABI(t *testing.T) {
	module := buildPlugin(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rt := wazero.NewRuntime(ctx)
	defer func() { _ = rt.Close(ctx) }()
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		t.Fatalf("wasi: %v", err)
	}
	// The plugin must never need a capability in this test; answer refusals.
	if _, err := rt.NewHostModuleBuilder("tvmax").
		NewFunctionBuilder().
		WithFunc(func(context.Context, api.Module, uint32, uint32, uint32, uint32) uint32 { return 0 }).
		Export("capability").
		Instantiate(ctx); err != nil {
		t.Fatalf("host module: %v", err)
	}
	mod, err := rt.InstantiateWithConfig(ctx, module, wazero.NewModuleConfig().
		WithStartFunctions("_initialize").
		WithSysWalltime().WithSysNanotime().WithSysNanosleep())
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	alloc := mod.ExportedFunction("alloc")
	invoke := mod.ExportedFunction("invoke")
	if alloc == nil || invoke == nil {
		t.Fatal("module is missing alloc/invoke exports")
	}
	invokeABI := func(request map[string]any) map[string]json.RawMessage {
		payload, err := json.Marshal(request)
		if err != nil {
			t.Fatalf("encode request: %v", err)
		}
		in, err := alloc.Call(ctx, uint64(len(payload)))
		if err != nil || len(in) != 1 {
			t.Fatalf("alloc input: %v", err)
		}
		if !mod.Memory().Write(uint32(in[0]), payload) {
			t.Fatal("write input out of bounds")
		}
		out, err := alloc.Call(ctx, 1<<20)
		if err != nil || len(out) != 1 {
			t.Fatalf("alloc output: %v", err)
		}
		written, err := invoke.Call(ctx, in[0], uint64(len(payload)), out[0], 1<<20)
		if err != nil {
			t.Fatalf("invoke: %v", err)
		}
		if len(written) != 1 || written[0] == 0 {
			t.Fatalf("invoke wrote no response: %v", written)
		}
		raw, ok := mod.Memory().Read(uint32(out[0]), uint32(written[0]))
		if !ok {
			t.Fatal("read response out of bounds")
		}
		var envelope map[string]json.RawMessage
		if err := json.Unmarshal(raw, &envelope); err != nil {
			t.Fatalf("decode envelope %q: %v", raw, err)
		}
		return envelope
	}

	initialize := invokeABI(map[string]any{
		"method": "system.initialize",
		"params": map[string]any{
			"context": map[string]any{"trace_id": "t-wasm", "deadline_unix_ms": time.Now().Add(10 * time.Second).UnixMilli()},
			"input": map[string]any{
				"host_version":                "1.0.0",
				"plugin_config":               map[string]any{},
				"supported_protocol_versions": []string{"1.0.0"},
				"limits": map[string]any{
					"max_message_bytes":             24 << 20,
					"max_concurrent_requests":       8,
					"max_inflight_capability_calls": 16,
					"default_timeout_ms":            15000,
					"http_body_max_bytes":           16 << 20,
				},
			},
		},
	})
	if _, ok := initialize["error"]; ok {
		t.Fatalf("initialize error: %s", initialize["error"])
	}
	var initialized struct {
		PluginInfo struct {
			PluginID string `json:"plugin_id"`
		} `json:"plugin_info"`
	}
	if err := json.Unmarshal(initialize["result"], &initialized); err != nil {
		t.Fatalf("decode initialize: %v", err)
	}
	if initialized.PluginInfo.PluginID != "com.tvmax.conformance.wasm" {
		t.Fatalf("plugin_id = %q", initialized.PluginInfo.PluginID)
	}

	home := invokeABI(map[string]any{
		"method": "vod.home.get",
		"params": map[string]any{
			"context": map[string]any{
				"trace_id":         "t-wasm-home",
				"deadline_unix_ms": time.Now().Add(5 * time.Second).UnixMilli(),
				"source_id":        "src-wasm",
			},
			"input": map[string]any{},
		},
	})
	if _, ok := home["error"]; ok {
		t.Fatalf("home error: %s", home["error"])
	}
	var result struct {
		Sections []struct {
			ID string `json:"id"`
		} `json:"sections"`
	}
	if err := json.Unmarshal(home["result"], &result); err != nil {
		t.Fatalf("decode home: %v", err)
	}
	if len(result.Sections) != 1 || result.Sections[0].ID != "latest" {
		t.Fatalf("home sections = %+v", result.Sections)
	}
}

func buildPlugin(t *testing.T) []byte {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	source := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "testdata", "plugin"))
	target := filepath.Join(t.TempDir(), "plugin.wasm")
	cmd := exec.Command("go", "build", "-buildmode=c-shared", "-trimpath", "-buildvcs=false", "-o", target, ".")
	cmd.Dir = source
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm", "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build plugin: %v\n%s", err, out)
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read plugin: %v", err)
	}
	return raw
}
