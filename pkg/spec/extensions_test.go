package spec

import (
	"encoding/json"
	"testing"
)

func TestExtensionsMarshalInline(t *testing.T) {
	ext := map[string]any{
		"x-b":        []any{1, "two"},
		"x-a":        map[string]any{"k": true},
		"notAnX":     "dropped",
		"X-Upper":    "dropped",
		"x-logo-url": "https://example.com/logo.png",
	}
	const extJSON = `"x-a":{"k":true},"x-b":[1,"two"],"x-logo-url":"https://example.com/logo.png"`

	cases := []struct {
		name string
		v    any
		want string
	}{
		{
			name: "info",
			v:    Info{Title: "t", Version: "1", Extensions: ext},
			want: `{"title":"t","version":"1",` + extJSON + `}`,
		},
		{
			name: "tag",
			v:    Tag{Name: "users", Extensions: ext},
			want: `{"name":"users",` + extJSON + `}`,
		},
		{
			name: "operation",
			v:    &Operation{OperationID: "op", Responses: map[string]*Response{}, Extensions: ext},
			want: `{"operationId":"op","responses":{},` + extJSON + `}`,
		},
		{
			name: "root",
			v:    &OpenAPI{OpenAPI: "3.1.0", Info: Info{Title: "t", Version: "1"}, Extensions: ext},
			want: `{"openapi":"3.1.0","info":{"title":"t","version":"1"},"paths":null,` + extJSON + `}`,
		},
		{
			name: "only non-x keys",
			v:    Tag{Name: "users", Extensions: map[string]any{"foo": 1}},
			want: `{"name":"users"}`,
		},
		{
			name: "display name",
			v:    Tag{Name: "users", DisplayName: "User accounts"},
			want: `{"name":"users","x-displayName":"User accounts"}`,
		},
		{
			name: "display name wins over extension",
			v: Tag{Name: "users", DisplayName: "Typed",
				Extensions: map[string]any{"x-displayName": "Map"}},
			want: `{"name":"users","x-displayName":"Typed"}`,
		},
		{
			name: "display name extension without field",
			v:    Tag{Name: "users", Extensions: map[string]any{"x-displayName": "Map"}},
			want: `{"name":"users","x-displayName":"Map"}`,
		},
		{
			name: "tag groups",
			v: OpenAPI{OpenAPI: "3.1.0", Info: Info{Title: "t", Version: "1"},
				TagGroups: []TagGroup{{Name: "Accounts", Tags: []string{"users", "admin"}}}},
			want: `{"openapi":"3.1.0","info":{"title":"t","version":"1"},"paths":null,` +
				`"x-tagGroups":[{"name":"Accounts","tags":["users","admin"]}]}`,
		},
		{
			name: "tag groups win over extension",
			v: OpenAPI{OpenAPI: "3.1.0", Info: Info{Title: "t", Version: "1"},
				TagGroups:  []TagGroup{{Name: "Typed", Tags: []string{"a"}}},
				Extensions: map[string]any{"x-tagGroups": "map", "x-z": 1}},
			want: `{"openapi":"3.1.0","info":{"title":"t","version":"1"},"paths":null,` +
				`"x-tagGroups":[{"name":"Typed","tags":["a"]}],"x-z":1}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := json.Marshal(tc.v)
			if err != nil {
				t.Fatalf("Marshal error: %v", err)
			}
			if string(got) != tc.want {
				t.Fatalf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

func TestExtensionsDoNotMutateInput(t *testing.T) {
	ext := map[string]any{"x-a": 1}
	if _, err := json.Marshal(Tag{Name: "n", DisplayName: "d", Extensions: ext}); err != nil {
		t.Fatal(err)
	}
	if len(ext) != 1 {
		t.Fatalf("Extensions map was modified: %v", ext)
	}
}

func TestExtensionsMarshalDeterministic(t *testing.T) {
	ext := map[string]any{}
	for _, k := range []string{"x-e", "x-a", "x-d", "x-c", "x-b", "x-f", "x-g", "x-h"} {
		ext[k] = map[string]any{"z": 1, "a": 2, "m": 3}
	}
	o := NewOpenAPI(Info{Title: "t", Version: "1", Extensions: ext})
	o.Extensions = ext
	o.AddTag(Tag{Name: "a", Extensions: ext})
	first, err := o.ToJSON()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		again, _ := o.ToJSON()
		if string(again) != string(first) {
			t.Fatalf("output differs between runs:\n%s\n%s", first, again)
		}
	}
}

func TestExtensionUnsupportedValueErrors(t *testing.T) {
	_, err := json.Marshal(Tag{Name: "n", Extensions: map[string]any{"x-bad": func() {}}})
	if err == nil {
		t.Fatal("expected an error for an unmarshalable extension value")
	}
}

// Schema keeps its own MarshalJSON (nullable handling) when nested under an
// operation that has extensions.
func TestExtensionsKeepNestedSchemaMarshal(t *testing.T) {
	op := NewOperation("s")
	op.AddResponse("200", NewResponse("ok").WithContent("application/json",
		&Schema{Type: "string", Nullable: true}))
	op.Extensions = map[string]any{"x-internal": true}
	got, err := json.Marshal(op)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"summary":"s","responses":{"200":{"description":"ok","content":{"application/json":{"schema":{"type":["string","null"]}}}}},"x-internal":true}`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}
