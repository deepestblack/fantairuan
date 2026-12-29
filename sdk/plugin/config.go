package plugin

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"unicode/utf8"
)

// ResolveConfig applies the defaults declared in a config schema and validates
// the merged values. Config schemas are the single source of defaults, matching
// the host's restricted JSON Schema subset; plugins call this at their entry
// points instead of hard-coding "if missing, use X" branches.
//
// The input map is never mutated.
func ResolveConfig(schema map[string]any, config map[string]any) (map[string]any, error) {
	if len(schema) == 0 {
		if len(config) == 0 {
			return map[string]any{}, nil
		}
		return nil, fmt.Errorf("config: 未声明 config_schema，不能提交配置")
	}
	return resolveObject("config", schema, config)
}

func resolveObject(path string, schema map[string]any, config map[string]any) (map[string]any, error) {
	properties, _ := schema["properties"].(map[string]any)
	resolved := make(map[string]any, len(config)+len(properties))
	for key, value := range config {
		if _, ok := properties[key]; !ok {
			return nil, fmt.Errorf("%s.%s: 不是该数据源支持的配置字段", path, key)
		}
		resolved[key] = value
	}
	names := make([]string, 0, len(properties))
	for name := range properties {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		property, ok := properties[name].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s.%s: schema 必须是 object", path, name)
		}
		value, present := resolved[name]
		if !present {
			if defaultValue, hasDefault := property["default"]; hasDefault {
				resolved[name] = cloneJSONValue(defaultValue)
				value, present = resolved[name], true
			}
		}
		if !present {
			continue
		}
		validated, err := resolveValue(path+"."+name, property, value)
		if err != nil {
			return nil, err
		}
		resolved[name] = validated
	}
	if err := requireFields(path, schema, resolved); err != nil {
		return nil, err
	}
	return resolved, nil
}

func resolveValue(path string, schema map[string]any, value any) (any, error) {
	if err := validateConstEnum(path, schema, value); err != nil {
		return nil, err
	}
	expected, _ := schema["type"].(string)
	if expected == "" {
		return value, nil
	}
	if !schemaTypeMatches(expected, value) {
		return nil, fmt.Errorf("%s: 类型不正确（需要 %s）", path, expected)
	}
	switch expected {
	case "object":
		object, _ := value.(map[string]any)
		return resolveObject(path, schema, object)
	case "array":
		items, _ := schema["items"].(map[string]any)
		array, _ := value.([]any)
		if items == nil {
			return value, nil
		}
		out := make([]any, len(array))
		for index, item := range array {
			validated, err := resolveValue(fmt.Sprintf("%s[%d]", path, index), items, item)
			if err != nil {
				return nil, err
			}
			out[index] = validated
		}
		return out, nil
	case "string":
		return validateString(path, schema, value.(string))
	case "integer", "number":
		return validateNumber(path, schema, value)
	default:
		return value, nil
	}
}

func validateConstEnum(path string, schema map[string]any, value any) error {
	if expected, ok := schema["const"]; ok && !jsonEqual(expected, value) {
		return fmt.Errorf("%s: 必须为固定值", path)
	}
	enum, ok := schema["enum"].([]any)
	if !ok || len(enum) == 0 {
		return nil
	}
	for _, candidate := range enum {
		if jsonEqual(candidate, value) {
			return nil
		}
	}
	return fmt.Errorf("%s: 的值不在允许范围", path)
}

func validateString(path string, schema map[string]any, value string) (any, error) {
	length := utf8.RuneCountInString(value)
	if minimum, ok := numberValue(schema["minLength"]); ok && float64(length) < minimum {
		return nil, fmt.Errorf("%s: 长度必须 >= %d", path, int(minimum))
	}
	if maximum, ok := numberValue(schema["maxLength"]); ok && float64(length) > maximum {
		return nil, fmt.Errorf("%s: 长度必须 <= %d", path, int(maximum))
	}
	if pattern, ok := schema["pattern"].(string); ok && pattern != "" {
		compiled, err := regexp.Compile(pattern)
		if err != nil {
			return nil, fmt.Errorf("%s: schema.pattern 不合法: %w", path, err)
		}
		if !compiled.MatchString(value) {
			return nil, fmt.Errorf("%s: 格式不符合 pattern", path)
		}
	}
	return value, nil
}

func validateNumber(path string, schema map[string]any, value any) (any, error) {
	number, ok := numberValue(value)
	if !ok {
		return nil, fmt.Errorf("%s: 必须是数字", path)
	}
	if minimum, ok := numberValue(schema["minimum"]); ok && number < minimum {
		return nil, fmt.Errorf("%s: 必须 >= %v", path, minimum)
	}
	if maximum, ok := numberValue(schema["maximum"]); ok && number > maximum {
		return nil, fmt.Errorf("%s: 必须 <= %v", path, maximum)
	}
	return value, nil
}

func requireFields(path string, schema map[string]any, config map[string]any) error {
	required, _ := schema["required"].([]any)
	for _, item := range required {
		name, ok := item.(string)
		if !ok {
			continue
		}
		if _, present := config[name]; !present {
			return fmt.Errorf("%s.%s: 是必填项", path, name)
		}
	}
	return nil
}

func schemaTypeMatches(expected string, value any) bool {
	switch expected {
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	case "string":
		_, ok := value.(string)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "integer":
		number, ok := numberValue(value)
		return ok && number == float64(int64(number))
	case "number":
		_, ok := numberValue(value)
		return ok
	default:
		return true
	}
}

func numberValue(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case json.Number:
		number, err := typed.Float64()
		return number, err == nil
	default:
		return 0, false
	}
}

func jsonEqual(left, right any) bool {
	if leftNumber, ok := numberValue(left); ok {
		rightNumber, rightOK := numberValue(right)
		return rightOK && leftNumber == rightNumber
	}
	return reflect.DeepEqual(left, right)
}

func cloneJSONValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[key] = cloneJSONValue(item)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for index, item := range typed {
			out[index] = cloneJSONValue(item)
		}
		return out
	default:
		return value
	}
}
