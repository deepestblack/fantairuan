package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const manifestSchemaID = "urn:tvmax:schema:host-capability/manifest"

func validateManifestFile(t *testing.T, path string) {
	t.Helper()
	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	err := filepath.WalkDir("schemas", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".schema.json") {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			return err
		}
		obj, ok := doc.(map[string]any)
		if !ok {
			t.Fatalf("%s: Schema 根必须是 object", p)
		}
		id, _ := obj["$id"].(string)
		if id == "" {
			t.Fatalf("%s: 缺少 $id", p)
		}
		return compiler.AddResource(id, doc)
	})
	if err != nil {
		t.Fatalf("加载 Schema 失败: %v", err)
	}
	schema, err := compiler.Compile(manifestSchemaID)
	if err != nil {
		t.Fatalf("编译 manifest Schema 失败: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	if err := schema.Validate(instance); err != nil {
		t.Fatalf("manifest does not match schema: %v", err)
	}
}
