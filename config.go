package openswag

import "github.com/gopackx/open-swag-go/pkg/spec"

// Config is the main configuration for the documentation
type Config struct {
	Info     Info       `json:"info"`
	Servers  []Server   `json:"servers,omitempty"`
	Tags     []Tag      `json:"tags,omitempty"`
	UI       UIConfig   `json:"ui"`
	Auth     AuthConfig `json:"auth"`
	DocsAuth *DocsAuth  `json:"docsAuth,omitempty"`
	// InlineSchemas disables schema components. By default every named
	// struct used in a request or response body is emitted once under
	// components.schemas and referenced with $ref; set InlineSchemas to
	// inline every struct at each use instead (the pre-components output).
	InlineSchemas bool `json:"inlineSchemas,omitempty"`
	// TagGroups groups tags into sidebar sections, emitted as the root-level
	// x-tagGroups extension (rendered by Scalar). Each group lists tag names.
	TagGroups []TagGroup `json:"tagGroups,omitempty"`
	// Extensions are root-level specification extensions. Only keys that
	// start with "x-" are emitted. A non-empty TagGroups replaces an
	// "x-tagGroups" entry here.
	Extensions map[string]any `json:"extensions,omitempty"`
	// PostBuild, when set, is called with each freshly built spec before
	// BuildSpec caches and returns it, so it runs once per build (again only
	// after Add or AddAll invalidates the cache). Use it for changes the
	// Config cannot express. It runs while the Docs lock is held, so it must
	// not call methods on the Docs.
	PostBuild func(*spec.OpenAPI) `json:"-"`
}

// TagGroup is a named group of tags, rendered as a sidebar section.
type TagGroup struct {
	Name string   `json:"name"`
	Tags []string `json:"tags"`
}

// AuthConfig configures the security schemes exposed by the generated spec.
type AuthConfig struct {
	// PersistCredentials keeps tokens/keys entered in the try-it UI between
	// page reloads. Stored client-side; do not enable for production docs
	// served to untrusted users.
	PersistCredentials bool `json:"persistCredentials,omitempty"`
	// Schemes is the list of security schemes that will be advertised under
	// components.securitySchemes. Names used here can be referenced from
	// Endpoint.Security. If a name overlaps with one of the Security* constants
	// the user-supplied scheme wins.
	Schemes []AuthScheme `json:"schemes,omitempty"`
}

// AuthScheme is a single security scheme entry. Use BearerAuth, APIKeyAuth,
// BasicAuth, or CookieAuth to build one without remembering the OpenAPI
// keywords.
type AuthScheme struct {
	Name         string `json:"name"`
	Type         string `json:"type"`
	Scheme       string `json:"scheme,omitempty"`
	BearerFormat string `json:"bearerFormat,omitempty"`
	In           string `json:"in,omitempty"`
	ParamName    string `json:"paramName,omitempty"`
	Description  string `json:"description,omitempty"`
}

func (a AuthScheme) toSpec() *spec.SecurityScheme {
	return &spec.SecurityScheme{
		Type:         a.Type,
		Scheme:       a.Scheme,
		BearerFormat: a.BearerFormat,
		In:           a.In,
		Name:         a.ParamName,
		Description:  a.Description,
	}
}

// Predefined security scheme names for use in Endpoint.Security
const (
	SecurityBearerAuth  = "bearerAuth"  // JWT Bearer token
	SecurityBasicAuth   = "basicAuth"   // HTTP Basic auth
	SecurityApiKey      = "apiKeyAuth"  // API Key in header (X-API-Key)
	SecurityApiKeyQuery = "apiKeyQuery" // API Key in query param (?api_key=)
	SecurityCookieAuth  = "cookieAuth"  // Session cookie
	SecurityOAuth2      = "oauth2"      // OAuth2
)

// DocsAuth configures basic auth protection for the docs UI
type DocsAuth struct {
	Enabled  bool   `json:"enabled"`
	Username string `json:"username"`
	Password string `json:"password"`
	Realm    string `json:"realm,omitempty"`
	// Alternative: use API key in query param (?key=xxx)
	APIKey string `json:"apiKey,omitempty"`
}

// Info represents OpenAPI info object
type Info struct {
	Title          string   `json:"title"`
	Version        string   `json:"version"`
	Description    string   `json:"description,omitempty"`
	TermsOfService string   `json:"termsOfService,omitempty"`
	Contact        *Contact `json:"contact,omitempty"`
	License        *License `json:"license,omitempty"`
	// Extensions are info-level specification extensions. Only keys that
	// start with "x-" are emitted.
	Extensions map[string]any `json:"extensions,omitempty"`
}

// Contact represents contact information
type Contact struct {
	Name  string `json:"name,omitempty"`
	URL   string `json:"url,omitempty"`
	Email string `json:"email,omitempty"`
}

// License represents license information
type License struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

// Server represents an API server
type Server struct {
	URL         string `json:"url"`
	Description string `json:"description,omitempty"`
}

// Tag represents a tag for grouping operations
type Tag struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// DisplayName is the label shown in the docs UI instead of Name, emitted
	// as x-displayName. Endpoints still reference the tag by Name.
	DisplayName string `json:"displayName,omitempty"`
	// Extensions are tag-level specification extensions. Only keys that
	// start with "x-" are emitted. A non-empty DisplayName replaces an
	// "x-displayName" entry here.
	Extensions map[string]any `json:"extensions,omitempty"`
}

// UIConfig configures the documentation UI
type UIConfig struct {
	Theme       string `json:"theme"`
	DarkMode    bool   `json:"darkMode"`
	Layout      string `json:"layout"`
	ShowSidebar bool   `json:"showSidebar"`
	// SidebarSearch is not passed to Scalar. Scalar always shows the sidebar
	// search unless its hideSearch option is set.
	//
	// Deprecated: has no effect; kept for compatibility.
	SidebarSearch bool `json:"sidebarSearch"`
	// TagGrouping is not passed to Scalar. Scalar always groups operations by
	// tag.
	//
	// Deprecated: has no effect; kept for compatibility.
	TagGrouping bool `json:"tagGrouping"`
	// CollapsibleSchemas is not passed to Scalar. Scalar always renders model
	// sections collapsed unless its expandAllModelSections option is set.
	//
	// Deprecated: has no effect; kept for compatibility.
	CollapsibleSchemas bool   `json:"collapsibleSchemas"`
	CustomCSS          string `json:"customCss,omitempty"`
	// ScalarVersion pins the @scalar/api-reference version loaded from the
	// CDN. Empty means ui.DefaultScalarVersion.
	ScalarVersion string `json:"scalarVersion,omitempty"`
	// SpecCORSOrigin controls the Access-Control-Allow-Origin header sent by
	// SpecHandler. Empty keeps the historical default "*" for backward
	// compatibility; the literal value "-" disables the header; any other
	// value is sent as-is (e.g. "https://app.example.com").
	SpecCORSOrigin string `json:"specCorsOrigin,omitempty"`
}
