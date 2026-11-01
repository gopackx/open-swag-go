package openswag

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/gopackx/open-swag-go/pkg/spec"
)

func extensionsDocs(cfg Config) *Docs {
	cfg.Info = Info{
		Title:      "t",
		Version:    "1",
		Extensions: map[string]any{"x-logo": map[string]any{"url": "/logo.png"}, "ignored": 1},
	}
	cfg.Tags = []Tag{
		{Name: "users", DisplayName: "User accounts", Extensions: map[string]any{"x-order": 1}},
		{Name: "admin"},
	}
	cfg.TagGroups = []TagGroup{{Name: "Accounts", Tags: []string{"users", "admin"}}}
	cfg.Extensions = map[string]any{"x-root": "yes", "root": "ignored"}
	docs := New(cfg)
	docs.Add(Endpoint{
		Method:     "GET",
		Path:       "/users",
		Tags:       []string{"users"},
		Responses:  Responses{200: Response("ok")},
		Extensions: map[string]any{"x-internal": true, "internal": true},
	})
	return docs
}

func specMap(t *testing.T, docs *Docs) map[string]any {
	t.Helper()
	js, err := docs.SpecJSON()
	if err != nil {
		t.Fatalf("SpecJSON error: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(js, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return m
}

func TestExtensionsAreWiredIntoSpec(t *testing.T) {
	m := specMap(t, extensionsDocs(Config{}))
	info := m["info"].(map[string]any)
	tags := m["tags"].([]any)
	op := m["paths"].(map[string]any)["/users"].(map[string]any)["get"].(map[string]any)

	cases := []struct {
		name string
		obj  map[string]any
		key  string
		want any
	}{
		{"root extension", m, "x-root", "yes"},
		{"root non-x key dropped", m, "root", nil},
		{"tag groups", m, "x-tagGroups", []any{
			map[string]any{"name": "Accounts", "tags": []any{"users", "admin"}},
		}},
		{"info extension", info, "x-logo", map[string]any{"url": "/logo.png"}},
		{"info non-x key dropped", info, "ignored", nil},
		{"tag display name", tags[0].(map[string]any), "x-displayName", "User accounts"},
		{"tag extension", tags[0].(map[string]any), "x-order", float64(1)},
		{"tag without display name", tags[1].(map[string]any), "x-displayName", nil},
		{"operation extension", op, "x-internal", true},
		{"operation non-x key dropped", op, "internal", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := tc.obj[tc.key]
			if tc.want == nil {
				if ok {
					t.Fatalf("%q should be absent, got %v", tc.key, got)
				}
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("%q = %#v, want %#v", tc.key, got, tc.want)
			}
		})
	}
}

func TestPostBuildHookMutatesSpecOnce(t *testing.T) {
	calls := 0
	docs := extensionsDocs(Config{PostBuild: func(o *spec.OpenAPI) {
		calls++
		o.Info.Summary = "added by hook"
		o.AddTag(spec.Tag{Name: "hooked"})
	}})

	for i := 0; i < 3; i++ {
		m := specMap(t, docs)
		if got := m["info"].(map[string]any)["summary"]; got != "added by hook" {
			t.Fatalf("hook mutation missing from SpecJSON, info.summary = %v", got)
		}
		if n := len(m["tags"].([]any)); n != 3 {
			t.Fatalf("got %d tags, want 3 (hook must not run again on a cached spec)", n)
		}
	}
	if calls != 1 {
		t.Fatalf("PostBuild ran %d times across repeated builds, want 1", calls)
	}

	// Adding an endpoint invalidates the cache, so the next build runs it again.
	docs.Add(Endpoint{Method: "GET", Path: "/more", Responses: Responses{200: Response("ok")}})
	docs.BuildSpec()
	if calls != 2 {
		t.Fatalf("PostBuild ran %d times after a rebuild, want 2", calls)
	}
}

func TestExtensionsAreCopiedFromConfig(t *testing.T) {
	nested := map[string]any{"url": "/logo.png"}
	group := []string{"users"}
	cfg := Config{
		Info:       Info{Title: "t", Version: "1", Extensions: map[string]any{"x-logo": nested}},
		Extensions: map[string]any{"x-root": "yes"},
		TagGroups:  []TagGroup{{Name: "G", Tags: group}},
	}
	opExt := map[string]any{"x-internal": true}
	docs := New(cfg)
	docs.Add(Endpoint{Method: "GET", Path: "/a", Responses: Responses{200: Response("ok")}, Extensions: opExt})
	before, err := docs.SpecJSON()
	if err != nil {
		t.Fatal(err)
	}

	nested["url"] = "/changed.png"
	cfg.Extensions["x-root"] = "changed"
	group[0] = "changed"
	opExt["x-internal"] = false
	opExt["x-new"] = 1

	after, err := docs.SpecJSON()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatalf("mutating caller maps changed the cached spec:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

func TestExtensionsOutputIsDeterministic(t *testing.T) {
	ext := map[string]any{}
	for _, k := range []string{"x-h", "x-c", "x-a", "x-f", "x-b", "x-g", "x-e", "x-d"} {
		ext[k] = k
	}
	var first []byte
	for i := 0; i < 10; i++ {
		// A fresh Docs each time, so the spec is rebuilt and re-marshalled.
		js, err := extensionsDocs(Config{Extensions: ext}).SpecJSON()
		if err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = js
		} else if !bytes.Equal(first, js) {
			t.Fatalf("output differs between builds:\n%s\n%s", first, js)
		}
	}
}
