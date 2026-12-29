package plugin

import (
	"reflect"
	"strings"
	"testing"
)

func testConfigSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"config_url": map[string]any{"type": "string", "format": "uri", "default": "https://default.example/tv"},
			"timeout_ms": map[string]any{"type": "integer", "minimum": float64(1000), "maximum": float64(60000), "default": float64(18000)},
			"user_agent": map[string]any{"type": "string", "maxLength": float64(8)},
			"mode":       map[string]any{"type": "string", "enum": []any{"fast", "safe"}, "default": "safe"},
		},
	}
}

func TestResolveConfigAppliesDefaultsWithoutMutatingInput(t *testing.T) {
	input := map[string]any{"user_agent": "tvmax"}
	resolved, err := ResolveConfig(testConfigSchema(), input)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"config_url": "https://default.example/tv",
		"timeout_ms": float64(18000),
		"user_agent": "tvmax",
		"mode":       "safe",
	}
	if !reflect.DeepEqual(resolved, want) {
		t.Fatalf("resolved = %#v, want %#v", resolved, want)
	}
	if len(input) != 1 {
		t.Fatalf("input mutated: %#v", input)
	}
}

func TestResolveConfigRejectsInvalidValues(t *testing.T) {
	cases := []struct {
		name   string
		config map[string]any
		want   string
	}{
		{name: "type", config: map[string]any{"timeout_ms": "fast"}, want: "类型不正确"},
		{name: "minimum", config: map[string]any{"timeout_ms": float64(10)}, want: "必须 >= 1000"},
		{name: "maximum", config: map[string]any{"timeout_ms": float64(70000)}, want: "必须 <= 60000"},
		{name: "enum", config: map[string]any{"mode": "turbo"}, want: "不在允许范围"},
		{name: "maxLength", config: map[string]any{"user_agent": "123456789"}, want: "长度必须 <= 8"},
		{name: "unknown", config: map[string]any{"nope": true}, want: "不是该数据源支持的配置字段"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			_, err := ResolveConfig(testConfigSchema(), test.config)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("err = %v, want contains %q", err, test.want)
			}
		})
	}
}

func TestResolveConfigNestedObject(t *testing.T) {
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"headers": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"User-Agent": map[string]any{"type": "string", "default": "tvmax"},
				},
			},
		},
	}
	resolved, err := ResolveConfig(schema, map[string]any{"headers": map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	headers := resolved["headers"].(map[string]any)
	if headers["User-Agent"] != "tvmax" {
		t.Fatalf("nested default not applied: %#v", resolved)
	}
}
