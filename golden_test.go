package openswag

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/gopackx/open-swag-go/internal/testtypes"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata golden files")

// goldenDocs exercises most of the spec (info, servers, tags, parameters,
// bodies, components, security) using only fields that predate vendor
// extensions, so its output must not change when extensions are unused.
func goldenDocs() *Docs {
	docs := New(Config{
		Info: Info{
			Title:       "Golden API",
			Version:     "1.2.3",
			Description: "Spec used to detect <unintended> output changes.",
			Contact:     &Contact{Name: "Team", Email: "team@example.com"},
			License:     &License{Name: "MIT", URL: "https://opensource.org/licenses/MIT"},
		},
		Servers: []Server{{URL: "https://api.example.com", Description: "Production"}},
		Tags: []Tag{
			{Name: "users", Description: "User management"},
			{Name: "admin"},
		},
		Auth: AuthConfig{Schemes: []AuthScheme{APIKeyAuth("apiKey", "X-API-Key")}},
	})
	docs.AddAll(
		Endpoint{
			Method:      "GET",
			Path:        "/users/:id",
			Summary:     "Get user",
			Description: "Returns one user.",
			Tags:        []string{"users"},
			Parameters: []Parameter{
				{Name: "X-Trace", In: "header", Description: "Trace id", Example: "abc"},
			},
			Responses: Responses{
				200: Response("ok", testtypes.User{}),
				404: Response("not found"),
			},
			Security: []string{SecurityBearerAuth},
		},
		Endpoint{
			Method:      "POST",
			Path:        "/admin/users",
			Tags:        []string{"admin", "users"},
			RequestBody: &RequestBody{Schema: testtypes.User{}, Required: true},
			Responses:   Responses{201: Response("created", testtypes.User{})},
			Security:    []string{"apiKey"},
			Deprecated:  true,
		},
		Endpoint{Method: "DELETE", Path: "/", Responses: Responses{204: Response("gone")}},
	)
	return docs
}

// Output with no extension, tag group or display name set must stay
// byte-for-byte what it was before those features existed.
func TestSpecOutputUnchangedWithoutExtensions(t *testing.T) {
	got, err := goldenDocs().SpecJSON()
	if err != nil {
		t.Fatalf("SpecJSON error: %v", err)
	}
	path := filepath.Join("testdata", "no_extensions.golden.json")
	if *updateGolden {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	// Tolerate CRLF checkouts of the golden file.
	want = bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n"))
	if !bytes.Equal(got, want) {
		t.Fatalf("spec output changed.\ngot:\n%s\nwant:\n%s", got, want)
	}
}
