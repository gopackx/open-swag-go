package fiber

import (
	"net/url"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/adaptor"

	openswag "github.com/gopackx/open-swag-go"
	"github.com/gopackx/open-swag-go/adapters/internal/redirect"
)

// Mount mounts the documentation on a Fiber app
func Mount(app *fiber.App, docs *openswag.Docs, basePath string) {
	// Ensure basePath ends with /
	baseWithSlash := basePath
	if !strings.HasSuffix(baseWithSlash, "/") {
		baseWithSlash += "/"
	}
	baseWithoutSlash := strings.TrimSuffix(baseWithSlash, "/")

	// Redirect /docs to /docs/ to fix relative URL resolution
	app.Get(baseWithoutSlash, addSlash)
	app.Get(baseWithSlash, adaptor.HTTPHandlerFunc(docs.Handler()))
	app.Get(baseWithSlash+"openapi.json", adaptor.HTTPHandlerFunc(docs.SpecHandler()))
}

// MountGroup mounts the documentation on a Fiber router group
func MountGroup(g fiber.Router, docs *openswag.Docs) {
	g.Get("", addSlash)
	g.Get("/", adaptor.HTTPHandlerFunc(docs.Handler()))
	g.Get("/openapi.json", adaptor.HTTPHandlerFunc(docs.SpecHandler()))
}

// addSlash redirects /docs to /docs/. Unless StrictRouting is set, Fiber also
// routes /docs/ here, which must fall through to the UI handler instead.
func addSlash(c *fiber.Ctx) error {
	uri := c.Request().URI()
	raw := string(uri.PathOriginal())
	if strings.HasSuffix(raw, "/") {
		return c.Next()
	}
	path, err := url.PathUnescape(raw)
	if err != nil {
		path = raw
	}
	return c.Redirect(redirect.WithSlash(&url.URL{
		Path:     path,
		RawPath:  raw,
		RawQuery: string(uri.QueryString()),
	}), 301)
}
