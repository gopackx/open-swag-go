package chi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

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

func TestMount(t *testing.T) {
	r := chi.NewRouter()
	Mount(r, newDocs(), "/docs")
	check(t, r, "/docs", 301, "/docs/")
	check(t, r, "/docs?key=k&a=%26", 301, "/docs/?key=k&a=%26")
	check(t, r, "/docs/?key=k", 200, "")
	check(t, r, "/docs/openapi.json", 200, "")
}

func TestMountInSubrouter(t *testing.T) {
	r := chi.NewRouter()
	r.Route("/api", func(r chi.Router) { Mount(r, newDocs(), "/docs") })
	check(t, r, "/api/docs?key=k", 301, "/api/docs/?key=k")
	check(t, r, "/api/docs/?key=k", 200, "")
}

func TestRedirectStaysOnHost(t *testing.T) {
	r := chi.NewRouter()
	r.Route("/{a}/{b}", func(r chi.Router) { Mount(r, newDocs(), "/docs") })
	check(t, r, "//evil.example/docs", 301, "/evil.example/docs/")
	check(t, r, "/%5Cevil.example/x/docs", 301, "/%5Cevil.example/x/docs/")
}
