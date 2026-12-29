// Package contract 把 schemas/ 下的正式 Schema 编译为离线 Registry，
// 供 Host 在插件输入/输出进入业务层前执行 Draft 2020-12 校验
// （framework.md §22.18）。
package contract

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/deepestblack/fantairuan/internal/protocol"
	"github.com/deepestblack/fantairuan/internal/tvmaxerr"
)

const urnPrefix = "urn:tvmax:schema:"

// Registry 持有全部已编译 Schema 与方法映射。
type Registry struct {
	mu       sync.Mutex
	compiler *jsonschema.Compiler
	// schemas 以完整 URN（可带 fragment）为键。
	schemas map[string]*jsonschema.Schema
	// methods 以 "<domain>:<method>" 为键。
	methods map[string]methodEntry
	// capabilities 以 "<capability>:<operation>" 为键。
	capabilities map[string]capabilityEntry
}

type methodEntry struct {
	domain    protocol.Domain
	method    string
	inputUAL  string
	resultUAL string
}

type capabilityEntry struct {
	inputUAL  string
	outputUAL string
}

// Load 从 fsys 的 root 目录读取全部 *.schema.json 并编译。
// $id 必须为 urn:tvmax:schema:<目录>/<文件名去掉 .schema.json>。
func Load(fsys fs.FS, root string) (*Registry, error) {
	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	compiler.UseRegexpEngine(compileSchemaRegexp)

	docs := make(map[string]any)
	var ids []string
	err := fs.WalkDir(fsys, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".schema.json") {
			return nil
		}
		rel := strings.TrimPrefix(path.Clean(p), path.Clean(root)+"/")
		want := urnPrefix + strings.TrimSuffix(strings.TrimSuffix(rel, ".json"), ".schema")
		raw, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		doc, err := jsonschema.UnmarshalJSON(strings.NewReader(string(raw)))
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		obj, ok := doc.(map[string]any)
		if !ok {
			return fmt.Errorf("%s: Schema 根必须是 object", p)
		}
		id, _ := obj["$id"].(string)
		if id != want {
			return fmt.Errorf("%s: $id 应为 %q，实际为 %q", p, want, id)
		}
		if _, exists := docs[id]; exists {
			return fmt.Errorf("%s: 重复的 $id %q", p, id)
		}
		docs[id] = doc
		ids = append(ids, id)
		return compiler.AddResource(id, doc)
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(ids)

	reg := &Registry{
		compiler:     compiler,
		schemas:      make(map[string]*jsonschema.Schema, len(ids)),
		methods:      make(map[string]methodEntry),
		capabilities: make(map[string]capabilityEntry),
	}
	for _, id := range ids {
		schema, err := compiler.Compile(id)
		if err != nil {
			return nil, fmt.Errorf("编译 %s: %w", id, err)
		}
		reg.schemas[id] = schema
	}
	for _, id := range ids {
		obj := docs[id].(map[string]any)
		if id == capabilityModelsID {
			if err := reg.loadCapabilities(id, obj); err != nil {
				return nil, err
			}
		}
		domain, ok := domainForMethodsID(id)
		if !ok {
			continue
		}
		if err := reg.loadMethods(id, domain, obj); err != nil {
			return nil, err
		}
	}
	return reg, nil
}

const capabilityModelsID = "urn:tvmax:schema:host-capability/models"

func domainForMethodsID(id string) (protocol.Domain, bool) {
	switch id {
	case "urn:tvmax:schema:vod-spider-protocol/methods":
		return protocol.DomainVOD, true
	case "urn:tvmax:schema:live-provider-protocol/methods":
		return protocol.DomainLive, true
	case "urn:tvmax:schema:danmaku-provider-protocol/methods":
		return protocol.DomainDanmaku, true
	case "urn:tvmax:schema:subtitle-provider-protocol/methods":
		return protocol.DomainSubtitle, true
	case "urn:tvmax:schema:clouddrive-provider-protocol/methods":
		return protocol.DomainCloudDrive, true
	default:
		return "", false
	}
}

func (r *Registry) loadMethods(baseID string, domain protocol.Domain, doc map[string]any) error {
	raw, ok := doc["x-methods"].(map[string]any)
	if !ok {
		return fmt.Errorf("%s: 缺少 x-methods", baseID)
	}
	for name, v := range raw {
		entry, ok := v.(map[string]any)
		if !ok {
			return fmt.Errorf("%s: x-methods[%s] 必须是 object", baseID, name)
		}
		input, _ := entry["input"].(string)
		result, _ := entry["result"].(string)
		if input == "" || result == "" {
			return fmt.Errorf("%s: x-methods[%s] 缺少 input/result", baseID, name)
		}
		key := string(domain) + ":" + name
		r.methods[key] = methodEntry{
			domain:    domain,
			method:    name,
			inputUAL:  resolveFragment(baseID, input),
			resultUAL: resolveFragment(baseID, result),
		}
	}
	return nil
}

func (r *Registry) loadCapabilities(baseID string, doc map[string]any) error {
	raw, ok := doc["x-operations"].(map[string]any)
	if !ok {
		return fmt.Errorf("%s: 缺少 x-operations", baseID)
	}
	for capability, v := range raw {
		ops, ok := v.(map[string]any)
		if !ok {
			return fmt.Errorf("%s: x-operations[%s] 必须是 object", baseID, capability)
		}
		for operation, ov := range ops {
			entry, ok := ov.(map[string]any)
			if !ok {
				return fmt.Errorf("%s: x-operations[%s][%s] 必须是 object", baseID, capability, operation)
			}
			input, _ := entry["input"].(string)
			output, _ := entry["output"].(string)
			if input == "" || output == "" {
				return fmt.Errorf("%s: x-operations[%s][%s] 缺少 input/output", baseID, capability, operation)
			}
			r.capabilities[capability+":"+operation] = capabilityEntry{
				inputUAL:  resolveFragment(baseID, input),
				outputUAL: resolveFragment(baseID, output),
			}
		}
	}
	return nil
}

func resolveFragment(baseID, ref string) string {
	if strings.HasPrefix(ref, "#") {
		return baseID + ref
	}
	return ref
}

// Methods 返回该业务域在 Schema 中声明的全部方法名。
func (r *Registry) Methods(d protocol.Domain) []string {
	var out []string
	for _, m := range r.methods {
		if m.domain == d {
			out = append(out, m.method)
		}
	}
	sort.Strings(out)
	return out
}

// Validate 用 schemaID（可带 fragment）校验实例。
// ProxyResponse 正文超限返回 RESOURCE_LIMIT_EXCEEDED；其他失败返回
// tvmaxerr.INVALID_ARGUMENT，并在 Details 中给出首条错误。
func (r *Registry) Validate(schemaID string, instance any) error {
	if err := validateProxyResponseBodyLimit(schemaID, instance); err != nil {
		return err
	}
	normalized, err := normalizeJSONValue(instance)
	if err != nil {
		return tvmaxerr.Wrap(tvmaxerr.CodeInvalidArgument, "实例不是合法 JSON 值", err)
	}
	r.mu.Lock()
	schema, ok := r.schemas[schemaID]
	r.mu.Unlock()
	if !ok {
		compiled, err := r.compile(schemaID)
		if err != nil {
			return tvmaxerr.Wrap(tvmaxerr.CodeInternalError, "Schema 未找到: "+schemaID, err)
		}
		r.mu.Lock()
		if existing, loaded := r.schemas[schemaID]; loaded {
			compiled = existing
		} else {
			r.schemas[schemaID] = compiled
		}
		r.mu.Unlock()
		schema = compiled
	}
	if err := schema.Validate(normalized); err != nil {
		e := tvmaxerr.Wrap(tvmaxerr.CodeInvalidArgument, "Schema 校验失败: "+describe(err), err)
		e.Details = map[string]any{"schema": schemaID, "reason": describe(err)}
		return e
	}
	return nil
}

// normalizeJSONValue converts Go-native values (for example map[string]string
// produced by Host invokers) into the JSON value types the validator accepts.
func normalizeJSONValue(instance any) (any, error) {
	if instance == nil {
		return nil, nil
	}
	raw, err := json.Marshal(instance)
	if err != nil {
		return nil, err
	}
	var normalized any
	if err := json.Unmarshal(raw, &normalized); err != nil {
		return nil, err
	}
	return normalized, nil
}

// ValidateJSON 用 schemaID 校验原始 JSON。
func (r *Registry) ValidateJSON(schemaID string, raw []byte) error {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return tvmaxerr.Wrap(tvmaxerr.CodeInvalidArgument, "JSON 不合法", err)
	}
	return r.Validate(schemaID, v)
}

// ValidateMethodInput 校验某个业务方法的 params.input。
func (r *Registry) ValidateMethodInput(d protocol.Domain, method string, instance any) error {
	entry, ok := r.methods[string(d)+":"+method]
	if !ok {
		return tvmaxerr.New(tvmaxerr.CodeInvalidArgument, "未知方法: "+method)
	}
	return r.Validate(entry.inputUAL, instance)
}

// ValidateMethodResult 校验某个业务方法的 result。
func (r *Registry) ValidateMethodResult(d protocol.Domain, method string, instance any) error {
	entry, ok := r.methods[string(d)+":"+method]
	if !ok {
		return tvmaxerr.New(tvmaxerr.CodeInvalidArgument, "未知方法: "+method)
	}
	return r.Validate(entry.resultUAL, instance)
}

// ValidateCapabilityRequest 校验 host.capability.invoke 的 input 结构。
func (r *Registry) ValidateCapabilityRequest(instance any) error {
	return r.Validate(capabilityModelsID+"#/$defs/CapabilityRequest", instance)
}

// ValidateCapabilityInput 校验某个 Capability/operation 的 input。
func (r *Registry) ValidateCapabilityInput(capability, operation string, instance any) error {
	entry, ok := r.capabilities[capability+":"+operation]
	if !ok {
		return tvmaxerr.New(tvmaxerr.CodeUnsupportedCapability, "Capability 不支持该操作: "+capability+"/"+operation)
	}
	return r.Validate(entry.inputUAL, instance)
}

// ValidateCapabilityOutput 校验某个 Capability/operation 的 output。
func (r *Registry) ValidateCapabilityOutput(capability, operation string, instance any) error {
	entry, ok := r.capabilities[capability+":"+operation]
	if !ok {
		return tvmaxerr.New(tvmaxerr.CodeUnsupportedCapability, "Capability 不支持该操作: "+capability+"/"+operation)
	}
	return r.Validate(entry.outputUAL, instance)
}

// CapabilityOperations 返回某个 Capability 允许的操作集合。
func (r *Registry) CapabilityOperations(capability string) []string {
	var out []string
	prefix := capability + ":"
	for key := range r.capabilities {
		if strings.HasPrefix(key, prefix) {
			out = append(out, strings.TrimPrefix(key, prefix))
		}
	}
	sort.Strings(out)
	return out
}

// InputSchema 返回方法输入 Schema 的 URN，供审计与排错。
func (r *Registry) InputSchema(d protocol.Domain, method string) (string, bool) {
	entry, ok := r.methods[string(d)+":"+method]
	return entry.inputUAL, ok
}

// ResultSchema 返回方法结果 Schema 的 URN。
func (r *Registry) ResultSchema(d protocol.Domain, method string) (string, bool) {
	entry, ok := r.methods[string(d)+":"+method]
	return entry.resultUAL, ok
}

func (r *Registry) compile(schemaID string) (*jsonschema.Schema, error) {
	if r == nil {
		return nil, errors.New("registry 未初始化")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.compiler.Compile(schemaID)
}

func describe(err error) string {
	var ve *jsonschema.ValidationError
	if errors.As(err, &ve) {
		for len(ve.Causes) > 0 {
			ve = ve.Causes[0]
		}
		loc := "/" + strings.Join(ve.InstanceLocation, "/")
		return loc + ": " + ve.Error()
	}
	return err.Error()
}
