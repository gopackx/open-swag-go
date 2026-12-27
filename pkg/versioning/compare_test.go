package versioning

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// opSpec builds a spec with a single POST /u operation from JSON fragments:
// the members of the operation object, and those of components.schemas.
func opSpec(t *testing.T, operation, schemas string) map[string]interface{} {
	t.Helper()
	src := fmt.Sprintf(`{"info":{"version":"1"},"paths":{"/u":{"post":{%s}}},"components":{"schemas":{%s}}}`, operation, schemas)
	var spec map[string]interface{}
	if err := json.Unmarshal([]byte(src), &spec); err != nil {
		t.Fatalf("bad test spec: %v\n%s", err, src)
	}
	return spec
}

func requestOf(schema string) string {
	return `"requestBody":{"content":{"application/json":{"schema":` + schema + `}}}`
}

func responseOf(schema string) string {
	return `"responses":{"200":{"description":"OK","content":{"application/json":{"schema":` + schema + `}}}}`
}

func descriptions(t *testing.T, oldSpec, newSpec map[string]interface{}) []string {
	t.Helper()
	diff, err := NewDiffer().Compare(oldSpec, newSpec)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, c := range diff.Changes {
		if !c.IsBreaking {
			t.Errorf("unexpected non-breaking change: %#v", c)
		}
		if !IsBreaking(c.BreakingType) {
			t.Errorf("breaking change without a known type: %#v", c)
		}
		got = append(got, c.Description)
	}
	if diff.HasBreakingChanges() != (len(got) > 0) || len(diff.Breaking) != len(got) {
		t.Errorf("summary and changes disagree: %#v", diff)
	}
	return got
}

func TestCompareRequiredTightened(t *testing.T) {
	param := func(required string) string {
		return `"parameters":[{"name":"q","in":"query",` + required + `"schema":{"type":"string"}}]`
	}
	body := func(required string) string {
		return `"requestBody":{` + required + `"content":{"application/json":{"schema":{"type":"object"}}}}`
	}
	cases := []struct {
		name     string
		old, new string
		want     []string
	}{
		{"parameter", param(``), param(`"required":true,`), []string{"Parameter 'q' is now required"}},
		{"parameter relaxed", param(`"required":true,`), param(``), []string{}},
		{"body", body(``), body(`"required":true,`), []string{"Request body is now required"}},
		{"body from false", body(`"required":false,`), body(`"required":true,`), []string{"Request body is now required"}},
		{"body relaxed", body(`"required":true,`), body(``), []string{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := descriptions(t, opSpec(t, c.old, ``), opSpec(t, c.new, ``))
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestCompareResponseSchemas(t *testing.T) {
	const ref = `{"$ref":"#/components/schemas/User"}`
	user := func(props string) string { return `"User":{"type":"object","properties":{` + props + `}}` }
	const id, name = `"id":{"type":"integer"}`, `"name":{"type":"string"}`

	cases := []struct {
		name                  string
		oldSchema, oldSchemas string
		newSchema, newSchemas string
		want                  []string
	}{
		{"type changed", ref, user(id), ref, user(`"id":{"type":"string"}`),
			[]string{"Response 200 field 'id' type changed from integer to string"}},
		{"field removed", ref, user(id + "," + name), ref, user(id),
			[]string{"Response 200 field 'name' removed"}},
		{"field added is safe", ref, user(id), ref, user(id + "," + name), []string{}},
		{"inlined component is unchanged", ref, user(id), `{"type":"object","properties":{` + id + `}}`, ``, []string{}},
		{"component renamed", ref, user(id), `{"$ref":"#/components/schemas/Account"}`,
			`"Account":{"type":"object","properties":{` + id + `}}`, []string{}},
		{"nested array element", `{"type":"array","items":` + ref + `}`, user(id), `{"type":"array","items":` + ref + `}`, user(name),
			[]string{"Response 200 field '[].id' removed"}},
		{"map value", `{"type":"object","additionalProperties":` + ref + `}`, user(id),
			`{"type":"object","additionalProperties":` + ref + `}`, user(name),
			[]string{"Response 200 field '*.id' removed"}},
		{"root type", ref, user(id), `{"type":"array","items":` + ref + `}`, user(id),
			[]string{"Response 200 type changed from object to array"}},
		{"type array", `{"type":"object","properties":{"id":{"type":["integer","null"]}}}`, ``,
			`{"type":"object","properties":{"id":{"type":["null","string"]}}}`, ``,
			[]string{"Response 200 field 'id' type changed from integer to string"}},
		{"type array order", `{"type":"object","properties":{"id":{"type":["integer","string"]}}}`, ``,
			`{"type":"object","properties":{"id":{"type":["string","integer"]}}}`, ``, []string{}},
		{"through nullable ref",
			`{"type":"object","properties":{"user":{"oneOf":[` + ref + `,{"type":"null"}]}}}`, user(id),
			`{"type":"object","properties":{"user":` + ref + `}}`, user(name),
			[]string{"Response 200 field 'user.id' removed"}},
		{"any narrowed is safe", `{"type":"object","properties":{"id":{}}}`, ``,
			`{"type":"object","properties":{` + id + `}}`, ``, []string{}},
		{"implicit object", `{"properties":{` + id + `}}`, ``,
			`{"type":"object","properties":{` + id + `}}`, ``, []string{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := descriptions(t, opSpec(t, responseOf(c.oldSchema), c.oldSchemas), opSpec(t, responseOf(c.newSchema), c.newSchemas))
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestCompareResponseBodyRemoved(t *testing.T) {
	with := opSpec(t, responseOf(`{"type":"object"}`), ``)
	without := opSpec(t, `"responses":{"200":{"description":"OK"}}`, ``)
	if got, want := descriptions(t, with, without), []string{"Response 200 body removed"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := descriptions(t, without, with); len(got) != 0 {
		t.Errorf("adding a response body is safe, got %q", got)
	}
}

func TestCompareNestedRequestFields(t *testing.T) {
	op := requestOf(`{"$ref":"#/components/schemas/Order"}`)
	schemas := func(address string) string {
		return `"Order":{"type":"object","properties":{"to":{"$ref":"#/components/schemas/Address"}}},"Address":` + address
	}
	got := descriptions(t,
		opSpec(t, op, schemas(`{"type":"object","properties":{"zip":{"type":"integer"},"old":{"type":"string"}}}`)),
		opSpec(t, op, schemas(`{"type":"object","properties":{"zip":{"type":"string"}},"required":["zip"]}`)))
	want := []string{"New required field: to.zip", "Field 'to.zip' type changed from integer to string"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Recursive components must terminate, still report changes inside the
// cycle, and report each of them once.
func TestCompareRecursiveSchemas(t *testing.T) {
	node := func(valueType string) string {
		return `"Node":{"type":"object","properties":{
			"value":{"type":"` + valueType + `"},
			"next":{"oneOf":[{"$ref":"#/components/schemas/Node"},{"type":"null"}]},
			"children":{"type":"array","items":{"$ref":"#/components/schemas/Node"}},
			"byName":{"type":"object","additionalProperties":{"$ref":"#/components/schemas/Node"}}}},
			"Loop":{"$ref":"#/components/schemas/Loop"}`
	}
	op := requestOf(`{"$ref":"#/components/schemas/Node"}`) + `,` + responseOf(`{"$ref":"#/components/schemas/Node"}`)
	got := descriptions(t, opSpec(t, op, node("string")), opSpec(t, op, node("integer")))
	want := []string{
		"Field 'value' type changed from string to integer",
		"Response 200 field 'value' type changed from string to integer",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}

	loop := responseOf(`{"$ref":"#/components/schemas/Loop"}`)
	if got := descriptions(t, opSpec(t, loop, node("string")), opSpec(t, loop, node("string"))); len(got) != 0 {
		t.Errorf("self-referencing $ref: got %q", got)
	}
}

// OpenAPI identifies a parameter by name and location together.
func TestCompareParametersKeyedByLocation(t *testing.T) {
	const (
		pathID  = `{"name":"id","in":"path","required":true,"schema":{"type":"integer"}}`
		queryID = `{"name":"id","in":"query","schema":{"type":"string"}}`
	)
	params := func(p ...string) map[string]interface{} {
		return opSpec(t, `"parameters":[`+strings.Join(p, ",")+`]`, ``)
	}
	cases := []struct {
		name     string
		old, new map[string]interface{}
		want     []string
	}{
		{"query removed", params(pathID, queryID), params(pathID), []string{"Parameter 'id' in query removed"}},
		{"path removed", params(pathID, queryID), params(queryID), []string{"Parameter 'id' in path removed"}},
		{"required added elsewhere", params(queryID), params(queryID, pathID), []string{"New required parameter: id in path"}},
		{"order", params(pathID, queryID), params(queryID, pathID), []string{}},
		{"unambiguous name", params(queryID), params(), []string{"Parameter 'id' removed"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := descriptions(t, c.old, c.new); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestCompareOrderIsDeterministic(t *testing.T) {
	build := func(version, typ, required, endpoint string) map[string]interface{} {
		var props, names, params, codes, paths []string
		for _, n := range []string{"a", "b", "c", "d", "e"} {
			props = append(props, fmt.Sprintf(`"%s":{"type":"%s"}`, n, typ))
			names = append(names, `"`+n+`"`)
			params = append(params, fmt.Sprintf(`{"name":"%s","in":"query","schema":{"type":"%s"}}`, n, typ))
			params = append(params, fmt.Sprintf(`{"name":"%s%s","in":"query","required":true}`, endpoint, n))
			codes = append(codes, fmt.Sprintf(`"%s%s":{}`, version, "0"+n))
			paths = append(paths, fmt.Sprintf(`"/%s%s":{"get":{},"put":{}}`, endpoint, n))
		}
		schema := `{"type":"object","properties":{` + strings.Join(props, ",") + `}`
		if required != "" {
			schema += `,"required":[` + strings.Join(names, ",") + `]`
		}
		schema += `}`
		op := `{"parameters":[` + strings.Join(params, ",") + `],"responses":{` + strings.Join(codes, ",") + `},` +
			`"requestBody":{"content":{"application/json":{"schema":` + schema + `},"text/x":{"schema":{"type":"` + typ + `"}}}}}`
		src := `{"paths":{"/p":{"post":` + op + `,"patch":` + op + `},"/q":{"post":` + op + `},` + strings.Join(paths, ",") + `}}`
		var spec map[string]interface{}
		if err := json.Unmarshal([]byte(src), &spec); err != nil {
			t.Fatal(err)
		}
		return spec
	}
	oldSpec, newSpec := build("1", "string", "", "old"), build("2", "integer", "yes", "new")
	first, _ := NewDiffer().Compare(oldSpec, newSpec)
	for i := 0; i < 100; i++ {
		again, _ := NewDiffer().Compare(oldSpec, newSpec)
		if !reflect.DeepEqual(first, again) {
			t.Fatalf("run %d differs from the first run", i+1)
		}
	}
}

func TestMigrationStepTitles(t *testing.T) {
	const param = `"parameters":[{"name":"q","in":"query","schema":{"type":"string"}}]`
	object := func(props string) string { return `{"type":"object","properties":{` + props + `}}` }
	cases := []struct {
		name     string
		old, new string
		want     string
	}{
		{"parameter removed", param, ``, "Update parameters for: post /u"},
		{"parameter required", param, strings.Replace(param, `"in"`, `"required":true,"in"`, 1), "Update parameters for: post /u"},
		{"new required parameter", ``, strings.Replace(param, `"in"`, `"required":true,"in"`, 1), "Update parameters for: post /u"},
		{"request body removed", requestOf(`{}`), ``, "Handle removed request body: post /u"},
		{"response code removed", `"responses":{"200":{},"404":{}}`, `"responses":{"200":{}}`, "Handle removed response: post /u"},
		{"response field removed", responseOf(object(`"id":{}`)), responseOf(object(``)), "Handle removed response field: post /u"},
		// Names in the description must not steer the classification.
		{"field named removed", requestOf(object(`"removed":{"type":"string"}`)), requestOf(object(`"removed":{"type":"integer"}`)), "Update types for: post /u"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			diff, _ := NewDiffer().Compare(opSpec(t, c.old, ``), opSpec(t, c.new, ``))
			steps := NewMigrationGenerator().Generate(diff).Steps
			if len(steps) != 1 {
				t.Fatalf("want 1 step, got %#v", steps)
			}
			if steps[0].Title != c.want {
				t.Errorf("title = %q, want %q", steps[0].Title, c.want)
			}
		})
	}
}

// A BreakingChange built by hand carries only a Reason.
func TestMigrationStepFromReasonOnly(t *testing.T) {
	cases := map[string]string{
		"Endpoint removed":          "Handle removed endpoint: get /x",
		"Parameter 'q' removed":     "Update parameters for: get /x",
		"Request body removed":      "Handle removed request body: get /x",
		"Response code 404 removed": "Handle removed response: get /x",
		"New required field: a":     "Add required field for: get /x",
		"New required parameter: a": "Update parameters for: get /x",
		"Something else":            "Update: get /x",
	}
	for reason, want := range cases {
		diff := &Diff{Breaking: []BreakingChange{{Path: "/x", Method: "get", Reason: reason}}}
		if got := NewMigrationGenerator().Generate(diff).Steps[0].Title; got != want {
			t.Errorf("%q: title = %q, want %q", reason, got, want)
		}
	}
}
