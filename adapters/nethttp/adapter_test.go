package nethttp

import (
	"net/http"
	"net/http/httptest"
	"testing"

	openswag "github.com/gopackx/open-swag-go"
)

func newDocs() *openswag.Docs {
	return openswag.New(openswag.Config{Info: openswag.Info{Title: "t", Version: "1"}})
}

func check(t *testing.T, h http.Handler, target string, status int, location string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	if rec.Code != status || rec.Header().Get("Location") != location {
		t.Errorf("GET %s = %d %q, want %d %q", target, rec.Code, rec.Header().Get("Location"), status, location)
	}
}

func TestMounts(t *testing.T) {
	for name, mount := range map[string]func(*http.ServeMux, *openswag.Docs, string){
		"Mount": Mount, "MountWithPrefix": MountWithPrefix,
	} {
		t.Run(name, func(t *testing.T) {
			mux := http.NewServeMux()
			mount(mux, newDocs(), "/docs")
			// The status is not pinned: ServeMux picks its own for Mount.
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/docs?key=k", nil))
			if rec.Code/100 != 3 || rec.Header().Get("Location") != "/docs/?key=k" {
				t.Errorf("GET /docs?key=k = %d %q", rec.Code, rec.Header().Get("Location"))
			}
			check(t, mux, "/docs/?key=k", 200, "")
			check(t, mux, "/docs/openapi.json", 200, "")
		})
	}
}
