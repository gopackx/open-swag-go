package gin

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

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
	gin.SetMode(gin.TestMode)
	r := gin.New()
	Mount(r, newDocs(), "/docs")
	MountGroup(r.Group("/api/d2"), newDocs())
	for _, base := range []string{"/docs", "/api/d2"} {
		check(t, r, base, 301, base+"/")
		check(t, r, base+"?key=k", 301, base+"/?key=k")
		check(t, r, base+"/?key=k", 200, "")
		check(t, r, base+"/openapi.json", 200, "")
	}
}

func TestRedirectStaysOnHost(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	MountGroup(r.Group("/:a/:b/docs"), newDocs())
	check(t, r, "//evil.example/docs", 301, "/evil.example/docs/")
	check(t, r, "/%5Cevil.example/x/docs", 301, "/%5Cevil.example/x/docs/")
}
