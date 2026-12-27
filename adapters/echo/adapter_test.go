package echo

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"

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
	e := echo.New()
	Mount(e, newDocs(), "/docs")
	MountGroup(e.Group("/api/d2"), newDocs())
	for _, base := range []string{"/docs", "/api/d2"} {
		check(t, e, base, 301, base+"/")
		check(t, e, base+"?key=k", 301, base+"/?key=k")
		check(t, e, base+"/?key=k", 200, "")
		check(t, e, base+"/openapi.json", 200, "")
	}
}

func TestRedirectStaysOnHost(t *testing.T) {
	e := echo.New()
	MountGroup(e.Group("/:a/:b/docs"), newDocs())
	check(t, e, "//evil.example/docs", 301, "/evil.example/docs/")
	check(t, e, "/%5Cevil.example/x/docs", 301, "/%5Cevil.example/x/docs/")
}
