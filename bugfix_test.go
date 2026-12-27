package openswag

import (
	"fmt"
	"mime/multipart"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gopackx/open-swag-go/pkg/spec"
)

func newDocs(eps ...Endpoint) *Docs {
	docs := New(Config{Info: Info{Title: "t", Version: "1"}})
	docs.AddAll(eps...)
	return docs
}

// paramKeys lists an operation's parameters as "in:name", in order.
func paramKeys(op map[string]interface{}) []string {
	params, _ := op["parameters"].([]interface{})
	keys := []string{}
	for _, p := range params {
		pm := p.(map[string]interface{})
		keys = append(keys, fmt.Sprintf("%v:%v", pm["in"], pm["name"]))
	}
	return keys
}

func paramByName(t *testing.T, op map[string]interface{}, name string) map[string]interface{} {
	t.Helper()
	params, _ := op["parameters"].([]interface{})
	for _, p := range params {
		if pm := p.(map[string]interface{}); pm["name"] == name {
			return pm
		}
	}
	t.Fatalf("parameter %q not found in %v", name, params)
	return nil
}

func TestMultipleSecurityNamesAreAllEmitted(t *testing.T) {
	docs := newDocs(Endpoint{Method: "GET", Path: "/me", Security: []string{SecurityBearerAuth, SecurityCookieAuth}})
	got := operation(t, buildSpecMap(t, docs), "/me", "get")["security"]
	want := []interface{}{
		map[string]interface{}{"bearerAuth": []interface{}{}},
		map[string]interface{}{"cookieAuth": []interface{}{}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("security = %v, want %v", got, want)
	}
}

func TestValidateReportsUnknownSecurityNames(t *testing.T) {
	docs := New(Config{
		Info: Info{Title: "t", Version: "1"},
		Auth: AuthConfig{Schemes: []AuthScheme{APIKeyAuth("custom", "X-Key")}},
	})
	docs.Add(Endpoint{Method: "GET", Path: "/ok", Security: []string{"custom", SecurityOAuth2}})
	if err := docs.Validate(); err != nil {
		t.Fatalf("known schemes reported: %v", err)
	}
	docs.Add(Endpoint{Method: "GET", Path: "/typo", Security: []string{"bearrer"}})
	err := docs.Validate()
	if err == nil || !strings.Contains(err.Error(), `"bearrer"`) || !strings.Contains(err.Error(), "GET /typo") {
		t.Fatalf("unknown scheme not reported: %v", err)
	}
}

// PostBuild is the only way to declare schemes AuthScheme cannot express, so
// Validate must accept a scheme added there, and still catch typos.
func TestValidateAcceptsSchemesFromPostBuild(t *testing.T) {
	docs := New(Config{
		Info: Info{Title: "t", Version: "1"},
		PostBuild: func(s *spec.OpenAPI) {
			s.Components.SecuritySchemes["oidc"] = &spec.SecurityScheme{Type: "openIdConnect"}
		},
	})
	docs.Add(Endpoint{Method: "GET", Path: "/a", Security: []string{"oidc"}})
	if err := docs.Validate(); err != nil {
		t.Fatalf("scheme added by PostBuild reported: %v", err)
	}
	docs.Add(Endpoint{Method: "GET", Path: "/b", Security: []string{"oidcc"}})
	err := docs.Validate()
	if err == nil || !strings.Contains(err.Error(), `"oidcc"`) || strings.Contains(err.Error(), `"oidc"`) {
		t.Fatalf("want only oidcc reported, got %v", err)
	}
}

func TestPathParamKeptWhenNameUsedElsewhere(t *testing.T) {
	type query struct {
		ID string `query:"id"`
	}
	for name, ep := range map[string]Endpoint{
		"explicit": {Parameters: []Parameter{QueryParam("id", "")}},
		"struct":   {QueryParams: query{}},
	} {
		ep.Method, ep.Path = "GET", "/users/:id"
		got := paramKeys(operation(t, buildSpecMap(t, newDocs(ep)), "/users/{id}", "get"))
		if want := []string{"query:id", "path:id"}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: parameters = %v, want %v", name, got, want)
		}
	}
}

type paging struct {
	Page int    `query:"page" validate:"required"`
	Sort string `query:"sort" description:"embedded"`
}

type Cursor struct {
	*Cursor
	After string `query:"after"`
}

func TestQueryParamsEmbeddedStructs(t *testing.T) {
	type query struct {
		paging
		*Cursor
		time.Time
		Named paging `query:"named"`
		X     string `json:",omitempty"`
		Y     string `query:",omitempty" form:"why"`
		Sort  string `query:"sort" description:"outer"`
		Skip  string `query:"-"`
	}
	docs := newDocs(Endpoint{Method: "GET", Path: "/q", QueryParams: query{}})
	op := operation(t, buildSpecMap(t, docs), "/q", "get")
	want := []string{"query:page", "query:after", "query:time", "query:named", "query:x", "query:why", "query:sort"}
	if got := paramKeys(op); !reflect.DeepEqual(got, want) {
		t.Fatalf("parameters = %v, want %v", got, want)
	}
	if paramByName(t, op, "page")["required"] != true {
		t.Error("required lost on embedded field")
	}
	if d := paramByName(t, op, "sort")["description"]; d != "outer" {
		t.Errorf("outer field must win over embedded one, got %v", d)
	}
}

func TestPathParamsEmbeddedStruct(t *testing.T) {
	type ids struct {
		ID int `path:"id"`
	}
	type path struct{ ids }
	docs := newDocs(Endpoint{Method: "GET", Path: "/u/{id}", PathParams: path{}})
	op := operation(t, buildSpecMap(t, docs), "/u/{id}", "get")
	if got := paramKeys(op); !reflect.DeepEqual(got, []string{"path:id"}) {
		t.Fatalf("parameters = %v", got)
	}
	if s := paramByName(t, op, "id")["schema"].(map[string]interface{}); s["type"] != "integer" {
		t.Errorf("schema = %v", s)
	}
}

func TestWildcardPathParams(t *testing.T) {
	cases := []struct {
		in, path string
		params   []string
	}{
		{"/w/{path...}", "/w/{path}", []string{"path:path"}},
		{"/files/*", "/files/{wildcard}", []string{"path:wildcard"}},
		{"/a/*/b/*", "/a/{wildcard}/b/{wildcard2}", []string{"path:wildcard", "path:wildcard2"}},
		{"/files/*rest", "/files/{rest}", []string{"path:rest"}},
		{"/posts/{$}", "/posts/", []string{}},
		{"/d/{y}-{m:[0-9]{2}}.{ext}", "/d/{y}-{m}.{ext}", []string{"path:y", "path:m", "path:ext"}},
		{"/r/{p:[a-z]+/[a-z]+}/x", "/r/{p}/x", []string{"path:p"}},
	}
	for _, c := range cases {
		m := buildSpecMap(t, newDocs(Endpoint{Method: "GET", Path: c.in}))
		if got := paramKeys(operation(t, m, c.path, "get")); !reflect.DeepEqual(got, c.params) {
			t.Errorf("%s: parameters = %v, want %v", c.in, got, c.params)
		}
	}
}

// Parameters documented under the router's own wildcard name are matched to
// the normalised path segment instead of being emitted next to it.
func TestExplicitWildcardParamIsMatched(t *testing.T) {
	type path struct {
		Rest string `path:"*"`
	}
	for i, c := range []struct {
		ep   Endpoint
		path string
		want []string
	}{
		{Endpoint{Path: "/f/*", Parameters: []Parameter{PathParam("*", "rest")}}, "/f/{wildcard}", []string{"path:wildcard"}},
		{Endpoint{Path: "/f/*", PathParams: path{}}, "/f/{wildcard}", []string{"path:wildcard"}},
		{Endpoint{Path: "/f/{p...}", Parameters: []Parameter{PathParam("p...", "rest")}}, "/f/{p}", []string{"path:p"}},
	} {
		c.ep.Method = "GET"
		if got := paramKeys(operation(t, buildSpecMap(t, newDocs(c.ep)), c.path, "get")); !reflect.DeepEqual(got, c.want) {
			t.Errorf("case %d: parameters = %v, want %v", i, got, c.want)
		}
	}
}

func TestTermsOfServiceIsEmitted(t *testing.T) {
	docs := New(Config{Info: Info{Title: "t", Version: "1", TermsOfService: "https://example.com/tos"}})
	info := buildSpecMap(t, docs)["info"].(map[string]interface{})
	if info["termsOfService"] != "https://example.com/tos" {
		t.Errorf("info = %v", info)
	}
}

func TestFileUploadIsBinaryString(t *testing.T) {
	type upload struct {
		File  *multipart.FileHeader   `form:"file" binding:"required"`
		Files []*multipart.FileHeader `form:"files"`
	}
	docs := newDocs(Endpoint{Method: "POST", Path: "/up", RequestBody: FormBody(upload{})})
	schemas := componentSchemas(t, buildSpecMap(t, docs))
	if _, ok := schemas["FileHeader"]; ok {
		t.Error("FileHeader must not become a component")
	}
	binary := map[string]interface{}{"type": "string", "format": "binary"}
	want := map[string]interface{}{
		"file":  binary,
		"files": map[string]interface{}{"type": "array", "items": binary},
	}
	if got := schemas["upload"].(map[string]interface{})["properties"]; !reflect.DeepEqual(got, want) {
		t.Errorf("properties = %v, want %v", got, want)
	}
}

func TestExclusiveBoundsReachTheSpec(t *testing.T) {
	type body struct {
		Price float64 `json:"price" validate:"gt=0,lt=10"`
	}
	docs := newDocs(Endpoint{Method: "POST", Path: "/p", RequestBody: Body(body{})})
	props := componentSchemas(t, buildSpecMap(t, docs))["body"].(map[string]interface{})["properties"]
	want := map[string]interface{}{"price": map[string]interface{}{
		"type": "number", "format": "double", "exclusiveMinimum": 0.0, "exclusiveMaximum": 10.0,
	}}
	if !reflect.DeepEqual(props, want) {
		t.Errorf("properties = %v, want %v", props, want)
	}
}

// Durations in a URL are not JSON: decoders such as Gin's read "90s" there.
func TestDurationQueryParamStaysString(t *testing.T) {
	type query struct {
		Timeout *time.Duration  `query:"timeout" example:"30s"`
		Steps   []time.Duration `query:"steps"`
	}
	docs := newDocs(Endpoint{Method: "GET", Path: "/q", QueryParams: query{}})
	op := operation(t, buildSpecMap(t, docs), "/q", "get")
	str := map[string]interface{}{"type": "string", "format": "duration"}
	timeout := paramByName(t, op, "timeout")
	if !reflect.DeepEqual(timeout["schema"], str) || timeout["example"] != "30s" || timeout["description"] != nil {
		t.Errorf("timeout = %v", timeout)
	}
	if s := paramByName(t, op, "steps")["schema"].(map[string]interface{}); !reflect.DeepEqual(s["items"], str) {
		t.Errorf("steps = %v", s)
	}
}
