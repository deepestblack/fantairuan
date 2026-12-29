package spider

import (
	"encoding/json"
	"testing"
)

type strictSample struct {
	A string `json:"a"`
	B int    `json:"b,omitempty"`
}

func TestDecodeStrictRejectsMalformedJSON(t *testing.T) {
	cases := map[string]string{
		"duplicate key":   `{"a":"1","a":"2"}`,
		"trailing data":   `{"a":"1"} {}`,
		"invalid utf8":    "{\"a\":\"\xff\"}",
		"unknown field":   `{"a":"1","c":true}`,
		"array":           `[]`,
		"truncated":       `{"a":`,
		"invalid literal": `{"a":tru}`,
	}
	for name, input := range cases {
		t.Run(name, func(t *testing.T) {
			var out strictSample
			if err := decodeStrict([]byte(input), &out); err == nil {
				t.Fatalf("expected error for %q", input)
			}
		})
	}
}

func TestDecodeStrictAcceptsValidJSON(t *testing.T) {
	var out strictSample
	if err := decodeStrict([]byte(`{"a":"1","b":2}`), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.A != "1" || out.B != 2 {
		t.Fatalf("out = %+v", out)
	}
}

func TestTaggedUnions(t *testing.T) {
	mediaSection := NewMediaSection("m", "媒体", HomeSectionTypeMediaList, nil)
	mediaSection.CategoryExternalID = "cat-1"
	home := HomeResult{Sections: []HomeSection{
		mediaSection,
		NewCategorySection("c", "分类", nil),
	}}
	raw, err := json.Marshal(home)
	if err != nil {
		t.Fatalf("marshal home: %v", err)
	}
	var roundTrip HomeResult
	if err := decodeStrict(raw, &roundTrip); err != nil {
		t.Fatalf("unmarshal home: %v", err)
	}
	if len(roundTrip.Sections) != 2 || roundTrip.Sections[0].MediaItems == nil || roundTrip.Sections[1].Categories == nil {
		t.Fatalf("unexpected home round trip: %+v", roundTrip)
	}
	if roundTrip.Sections[0].CategoryExternalID != "cat-1" {
		t.Fatalf("category external id round trip = %q", roundTrip.Sections[0].CategoryExternalID)
	}

	candidates, err := json.Marshal(NewCandidatesResult(nil))
	if err != nil || string(candidates) != `{"kind":"candidates","candidates":[]}` {
		t.Fatalf("candidates = %s, err = %v", candidates, err)
	}
	refs, err := json.Marshal(NewResourceRefsResult(nil))
	if err != nil || string(refs) != `{"kind":"resource_refs","resource_refs":[]}` {
		t.Fatalf("refs = %s, err = %v", refs, err)
	}
	for _, input := range []string{
		`{"candidates":[],"resource_refs":[]}`,
		`{}`,
		`{"kind":"candidates","resource_refs":[]}`,
		`{"kind":"resource_refs","candidates":[]}`,
		`{"kind":"candidates","candidates":null}`,
		`{"kind":"other","candidates":[]}`,
	} {
		var result ResolveResult
		if err := decodeStrict([]byte(input), &result); err == nil {
			t.Fatalf("expected union error for %s", input)
		}
	}
}

func TestEmptyPageResultMarshalsArray(t *testing.T) {
	raw, err := json.Marshal(PageResult[MediaItem]{})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(raw) != `{"items":[],"has_more":false}` {
		t.Fatalf("raw = %s", raw)
	}
}

func FuzzDecodeStrict(f *testing.F) {
	f.Add([]byte(`{"a":"1"}`))
	f.Add([]byte(`{"a":"1","a":"2"}`))
	f.Add([]byte("\xff"))
	f.Fuzz(func(t *testing.T, data []byte) {
		var out map[string]any
		_ = decodeStrict(data, &out)
	})
}
