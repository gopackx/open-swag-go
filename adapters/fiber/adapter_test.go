package fiber

import (
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"

	openswag "github.com/gopackx/open-swag-go"
)

func newDocs() *openswag.Docs {
	return openswag.New(openswag.Config{Info: openswag.Info{Title: "t", Version: "1"}})
}

func check(t *testing.T, app *fiber.App, target string, status int, location string) {
	t.Helper()
	resp, err := app.Test(httptest.NewRequest("GET", target, nil))
	if err != nil {
		t.Fatalf("GET %s: %v", target, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != status || resp.Header.Get("Location") != location {
		t.Errorf("GET %s = %d %q, want %d %q", target, resp.StatusCode, resp.Header.Get("Location"), status, location)
	}
}

var configs = map[string]fiber.Config{
	"default":  {},
	"strict":   {StrictRouting: true},
	"unescape": {UnescapePath: true},
}

func TestMounts(t *testing.T) {
	for name, cfg := range configs {
		t.Run(name, func(t *testing.T) {
			app := fiber.New(cfg)
			Mount(app, newDocs(), "/docs")
			MountGroup(app.Group("/api/d2"), newDocs())
			sub := fiber.New(cfg)
			Mount(sub, newDocs(), "/docs")
			app.Mount("/sub", sub)
			for _, base := range []string{"/docs", "/api/d2", "/sub/docs"} {
				check(t, app, base, 301, base+"/")
				check(t, app, base+"?key=k&a=%26", 301, base+"/?key=k&a=%26")
				check(t, app, base+"/?key=k", 200, "")
				check(t, app, base+"/openapi.json", 200, "")
			}
		})
	}
}

func TestRedirectStaysOnHost(t *testing.T) {
	for name, cfg := range configs {
		t.Run(name, func(t *testing.T) {
			app := fiber.New(cfg)
			MountGroup(app.Group("/*/docs"), newDocs())
			check(t, app, "//evil.example/docs", 301, "/evil.example/docs/")
			check(t, app, "/%5Cevil.example/docs", 301, "/%5Cevil.example/docs/")
			check(t, app, "/%2Fevil.example/docs", 301, "/%2Fevil.example/docs/")
		})
	}
}
