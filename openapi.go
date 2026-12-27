package openswag

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/gopackx/open-swag-go/pkg/schema"
	"github.com/gopackx/open-swag-go/pkg/spec"
)

// Docs is the main documentation instance.
//
// Add never fails, so mistakes in endpoint definitions (a method+path
// registered twice, an unsupported HTTP method) do not surface on their own:
// BuildSpec keeps the last of duplicate endpoints and skips unsupported
// methods. Call Validate once at startup, after registering all endpoints,
// and treat a non-nil error as fatal:
//
//	if err := docs.Validate(); err != nil {
//		log.Fatal(err)
//	}
type Docs struct {
	config    Config
	endpoints []Endpoint
	openapi   *spec.OpenAPI
	mu        sync.RWMutex
}

// Endpoint represents an API endpoint definition
type Endpoint struct {
	Method string
	// Path may use OpenAPI style (/users/{id}) or router style (/users/:id,
	// /files/*path, /files/{path...}); router-style segments are normalised
	// to {name} in the generated spec, and an unnamed "*" to {wildcard}.
	Path string
	// OperationID overrides the generated operationId. When empty, one is
	// derived from the method and path, e.g. GET /users/{id} -> getUsersById.
	OperationID string
	Summary     string
	Description string
	Tags        []string
	Parameters  []Parameter
	QueryParams interface{} // Struct with query parameters (uses form/query tags)
	PathParams  interface{} // Struct with path parameters
	RequestBody *RequestBody
	Responses   Responses
	// Security lists security scheme names. A client must satisfy all of
	// them.
	Security   []string
	Deprecated bool
	// Extensions are operation-level specification extensions. Only keys
	// that start with "x-" are emitted.
	Extensions map[string]any
}

// Responses maps HTTP status codes to response definitions.
type Responses = map[int]ResponseSpec

// Parameter represents an API parameter
type Parameter struct {
	Name        string
	In          string // "path", "query", "header", "cookie"
	Description string
	Required    bool
	Schema      *spec.Schema
	Example     interface{}
}

// RequestBody represents a request body
type RequestBody struct {
	Description string
	Required    bool
	Schema      interface{}
	ContentType string
}

// ResponseSpec represents an API response.
// Use the Response() helper for the most concise form.
type ResponseSpec struct {
	Description string
	Schema      interface{}
}

// New creates a new documentation instance
func New(config Config) *Docs {
	if config.UI.Theme == "" {
		config.UI.Theme = "purple"
	}
	if config.UI.Layout == "" {
		config.UI.Layout = "modern"
	}

	return &Docs{
		config:    config,
		endpoints: make([]Endpoint, 0),
	}
}

// Add registers an endpoint
func (d *Docs) Add(endpoint Endpoint) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.endpoints = append(d.endpoints, endpoint)
	d.openapi = nil
}

// AddAll registers multiple endpoints
func (d *Docs) AddAll(endpoints ...Endpoint) {
	for _, ep := range endpoints {
		d.Add(ep)
	}
}

// BuildSpec generates the OpenAPI spec
func (d *Docs) BuildSpec() *spec.OpenAPI {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.openapi != nil {
		return d.openapi
	}

	info := spec.NewInfo(d.config.Info.Title, d.config.Info.Version).
		WithDescription(d.config.Info.Description).
		WithTermsOfService(d.config.Info.TermsOfService)

	if d.config.Info.Contact != nil {
		info = info.WithContact(
			d.config.Info.Contact.Name,
			d.config.Info.Contact.URL,
			d.config.Info.Contact.Email,
		)
	}

	if d.config.Info.License != nil {
		info = info.WithLicense(d.config.Info.License.Name, d.config.Info.License.URL)
	}
	info.Extensions = copyExtensions(d.config.Info.Extensions)

	openapi := spec.NewOpenAPI(info)
	openapi.Extensions = copyExtensions(d.config.Extensions)

	// Add servers
	for _, srv := range d.config.Servers {
		openapi.AddServer(spec.NewServer(srv.URL).WithDescription(srv.Description))
	}

	// Add tags
	for _, tag := range d.config.Tags {
		openapi.AddTag(spec.Tag{
			Name:        tag.Name,
			Description: tag.Description,
			DisplayName: tag.DisplayName,
			Extensions:  copyExtensions(tag.Extensions),
		})
	}

	for _, g := range d.config.TagGroups {
		openapi.TagGroups = append(openapi.TagGroups, spec.TagGroup{
			Name: g.Name,
			Tags: append([]string(nil), g.Tags...),
		})
	}

	// One registry per build: named structs used in request and response
	// bodies become components.schemas entries referenced by $ref. A nil
	// registry inlines every struct.
	var reg *schema.Registry
	if !d.config.InlineSchemas {
		reg = schema.NewRegistry()
	}

	// Build paths from endpoints
	for _, ep := range d.endpoints {
		d.addEndpointToSpec(openapi, ep, reg)
	}

	if reg.Len() > 0 {
		if openapi.Components == nil {
			openapi.Components = &spec.Components{}
		}
		if openapi.Components.Schemas == nil {
			openapi.Components.Schemas = make(map[string]*spec.Schema, reg.Len())
		}
		for _, name := range reg.Names() {
			openapi.Components.Schemas[name] = convertSchema(reg.Schema(name))
		}
	}

	// Add predefined security schemes if any endpoint uses security
	d.addSecuritySchemes(openapi)

	if d.config.PostBuild != nil {
		d.config.PostBuild(openapi)
	}

	d.openapi = openapi
	return openapi
}

// addSecuritySchemes wires security schemes into the spec. Resolution order:
//  1. Schemes explicitly registered via Config.Auth.Schemes (always win).
//  2. The predefined constants (SecurityBearerAuth, SecurityBasicAuth, etc.)
//     when an endpoint references them by name.
//
// Unknown names that are neither registered nor predefined are skipped (and
// reported by Validate) — we no longer silently materialise them as
// http-bearer. This keeps the spec honest: the generated client will see
// exactly the schemes the user configured.
func (d *Docs) addSecuritySchemes(openapi *spec.OpenAPI) {
	usedSchemes := make(map[string]bool)
	for _, ep := range d.endpoints {
		for _, sec := range ep.Security {
			usedSchemes[sec] = true
		}
	}

	// Always register schemes the user declared — they may be referenced by
	// AuthConfig alone (e.g. for global Security requirements) without an
	// endpoint listing them.
	hasUserSchemes := len(d.config.Auth.Schemes) > 0
	if len(usedSchemes) == 0 && !hasUserSchemes {
		return
	}

	if openapi.Components == nil {
		openapi.Components = &spec.Components{}
	}
	if openapi.Components.SecuritySchemes == nil {
		openapi.Components.SecuritySchemes = make(map[string]*spec.SecurityScheme)
	}

	// 1. User-supplied schemes take priority.
	registered := make(map[string]bool)
	for _, s := range d.config.Auth.Schemes {
		if s.Name == "" {
			continue
		}
		openapi.Components.SecuritySchemes[s.Name] = s.toSpec()
		registered[s.Name] = true
	}

	// 2. Predefined fallbacks for endpoint-referenced names.
	for scheme := range usedSchemes {
		if registered[scheme] {
			continue
		}
		if predef := predefinedScheme(scheme); predef != nil {
			openapi.Components.SecuritySchemes[scheme] = predef
		}
		// else: unknown — caller must register it via Config.Auth.Schemes.
	}
}

// predefinedScheme returns the spec for a known SecurityXxx constant, or nil
// if the name is not one of the built-ins.
func predefinedScheme(name string) *spec.SecurityScheme {
	switch name {
	case SecurityBearerAuth:
		return &spec.SecurityScheme{
			Type:         "http",
			Scheme:       "bearer",
			BearerFormat: "JWT",
			Description:  "JWT Bearer token authentication",
		}
	case SecurityBasicAuth:
		return &spec.SecurityScheme{
			Type:        "http",
			Scheme:      "basic",
			Description: "HTTP Basic authentication",
		}
	case SecurityApiKey:
		return &spec.SecurityScheme{
			Type:        "apiKey",
			In:          "header",
			Name:        "X-API-Key",
			Description: "API key in X-API-Key header",
		}
	case SecurityApiKeyQuery:
		return &spec.SecurityScheme{
			Type:        "apiKey",
			In:          "query",
			Name:        "api_key",
			Description: "API key in query parameter",
		}
	case SecurityCookieAuth:
		return &spec.SecurityScheme{
			Type:        "apiKey",
			In:          "cookie",
			Name:        "session_id",
			Description: "Session cookie authentication",
		}
	case SecurityOAuth2:
		return &spec.SecurityScheme{
			Type:        "oauth2",
			Description: "OAuth2 authentication",
			Flows: &spec.OAuthFlows{
				AuthorizationCode: &spec.OAuthFlow{
					AuthorizationURL: "/oauth2/authorize",
					TokenURL:         "/oauth2/token",
					Scopes: map[string]string{
						"read":  "Read access",
						"write": "Write access",
					},
				},
			},
		}
	}
	return nil
}

// supportedMethods are the HTTP methods an OpenAPI 3.1 path item can hold.
var supportedMethods = map[string]bool{
	"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true,
	"HEAD": true, "OPTIONS": true, "TRACE": true,
}

func (d *Docs) addEndpointToSpec(openapi *spec.OpenAPI, ep Endpoint, reg *schema.Registry) {
	method := strings.ToUpper(strings.TrimSpace(ep.Method))
	if !supportedMethods[method] {
		// Reported by Validate; never emit an empty path item.
		return
	}
	ep.Method = method
	ep.Path = normalizePath(ep.Path)

	pathItem := openapi.Paths[ep.Path]
	if pathItem == nil {
		pathItem = spec.NewPathItem()
	}

	operation := d.buildOperation(ep, reg)

	switch method {
	case "GET":
		pathItem.SetGet(operation)
	case "POST":
		pathItem.SetPost(operation)
	case "PUT":
		pathItem.SetPut(operation)
	case "PATCH":
		pathItem.SetPatch(operation)
	case "DELETE":
		pathItem.SetDelete(operation)
	case "HEAD":
		pathItem.SetHead(operation)
	case "OPTIONS":
		pathItem.SetOptions(operation)
	case "TRACE":
		pathItem.SetTrace(operation)
	}

	openapi.AddPath(ep.Path, pathItem)
}

// Validate checks the registered endpoints for definitions that cannot be
// represented faithfully in the spec. It reports, in one joined error:
//   - every method+path pair registered more than once (compared after
//     upper-casing the method and normalising /users/:id to /users/{id});
//   - every endpoint whose method is not an OpenAPI method (GET, POST, PUT,
//     PATCH, DELETE, HEAD, OPTIONS, TRACE);
//   - every operationId (explicit or generated) used by more than one
//     operation, since OpenAPI requires operationIds to be unique;
//   - every Endpoint.Security name that is neither predefined nor registered
//     in Config.Auth.Schemes nor added to the spec by Config.PostBuild.
//
// It returns nil when all definitions are valid. Call it once at startup.
// When Config.PostBuild is set and a security name is otherwise unknown,
// Validate builds the spec, which runs PostBuild.
func (d *Docs) Validate() error {
	unknownSchemes := d.unknownSecuritySchemes()

	d.mu.RLock()
	defer d.mu.RUnlock()

	var errs []error
	routes := make(map[string]int)       // "METHOD path" -> first endpoint index
	operationIDs := make(map[string]int) // operationId -> first endpoint index

	for i, ep := range d.endpoints {
		method := strings.ToUpper(strings.TrimSpace(ep.Method))
		path := normalizePath(ep.Path)

		if !supportedMethods[method] {
			errs = append(errs, fmt.Errorf("openswag: endpoint #%d %q %s: unsupported HTTP method", i, ep.Method, path))
			continue
		}

		for _, name := range ep.Security {
			if unknownSchemes[name] {
				errs = append(errs, fmt.Errorf("openswag: endpoint #%d %s %s: unknown security scheme %q; register it in Config.Auth.Schemes", i, method, path, name))
			}
		}

		key := method + " " + path
		if first, dup := routes[key]; dup {
			errs = append(errs, fmt.Errorf("openswag: duplicate endpoint %s (endpoints #%d and #%d)", key, first, i))
			continue
		}
		routes[key] = i

		opID := ep.OperationID
		if opID == "" {
			opID = generateOperationID(method, path)
		}
		if first, dup := operationIDs[opID]; dup {
			errs = append(errs, fmt.Errorf("openswag: duplicate operationId %q (endpoints #%d and #%d); set Endpoint.OperationID to disambiguate", opID, first, i))
			continue
		}
		operationIDs[opID] = i
	}

	return errors.Join(errs...)
}

// unknownSecuritySchemes returns the names used in Endpoint.Security that have
// no definition in the generated spec.
func (d *Docs) unknownSecuritySchemes() map[string]bool {
	unknown := make(map[string]bool)

	d.mu.RLock()
	for _, ep := range d.endpoints {
		for _, name := range ep.Security {
			if name == "" || predefinedScheme(name) == nil {
				unknown[name] = true
			}
		}
	}
	for _, s := range d.config.Auth.Schemes {
		if s.Name != "" {
			delete(unknown, s.Name)
		}
	}
	d.mu.RUnlock()

	// PostBuild may define schemes AuthScheme cannot express (OpenID Connect,
	// custom OAuth2 flows); only the built spec tells.
	if len(unknown) > 0 && d.config.PostBuild != nil {
		if c := d.BuildSpec().Components; c != nil {
			for name := range c.SecuritySchemes {
				delete(unknown, name)
			}
		}
	}
	return unknown
}

// wildcardParam names the parameter for an unnamed "*" path segment.
const wildcardParam = "wildcard"

// normalizePath converts router-style path parameters to OpenAPI style:
//   - "/users/:id" -> "/users/{id}", "/files/*path" -> "/files/{path}";
//   - "/files/*" -> "/files/{wildcard}" (then {wildcard2}, ...);
//   - chi regex constraints: "/users/{id:[0-9]+}" -> "/users/{id}";
//   - net/http patterns: "/files/{path...}" -> "/files/{path}", and the
//     end-of-path marker "/posts/{$}" -> "/posts/".
func normalizePath(path string) string {
	var b strings.Builder
	wildcards := 0
	for i := 0; i < len(path); {
		if i == 0 || path[i-1] == '/' {
			segment, _, _ := strings.Cut(path[i:], "/")
			if segment == "*" {
				wildcards++
				name := wildcardParam
				if wildcards > 1 {
					name += strconv.Itoa(wildcards)
				}
				b.WriteString("{" + name + "}")
				i += len(segment)
				continue
			}
			if len(segment) > 1 && (segment[0] == ':' || segment[0] == '*') {
				b.WriteString("{" + segment[1:] + "}")
				i += len(segment)
				continue
			}
		}
		if end := closingBrace(path, i); end > 0 {
			name, _, _ := strings.Cut(path[i+1:end], ":")
			if name != "$" {
				b.WriteString("{" + strings.TrimSuffix(name, "...") + "}")
			}
			i = end + 1
			continue
		}
		b.WriteByte(path[i])
		i++
	}
	return b.String()
}

// closingBrace returns the index of the brace closing the one at path[i], or
// -1 if path[i] is not an opening brace or is never closed. Braces nest in
// regex constraints such as {year:[0-9]{4}}.
func closingBrace(path string, i int) int {
	if path[i] != '{' {
		return -1
	}
	depth := 0
	for j := i; j < len(path); j++ {
		switch path[j] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return -1
}

// normalizePathParamName maps a path parameter documented under the router's
// wildcard name ("*" or "path...") to the name normalizePath gives it.
func normalizePathParamName(name string) string {
	if name == "*" {
		return wildcardParam
	}
	return strings.TrimSuffix(name, "...")
}

// generateOperationID derives a lowerCamelCase operationId from a method and
// a normalised path: GET /users/{id}/orders -> getUsersByIdOrders.
// Non-alphanumeric characters act as word separators and are dropped.
func generateOperationID(method, path string) string {
	var b strings.Builder
	b.WriteString(strings.ToLower(method))

	wrote := false
	for _, seg := range strings.Split(path, "/") {
		if seg == "" {
			continue
		}
		if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
			b.WriteString("By")
			seg = seg[1 : len(seg)-1]
		}
		words := strings.FieldsFunc(seg, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		})
		for _, word := range words {
			r := []rune(word)
			r[0] = unicode.ToUpper(r[0])
			b.WriteString(string(r))
			wrote = true
		}
	}
	if !wrote {
		b.WriteString("Root")
	}
	return b.String()
}

// buildOperation converts ep into an operation. Request and response body
// schemas use reg (nil inlines them); parameter schemas are always inline.
func (d *Docs) buildOperation(ep Endpoint, reg *schema.Registry) *spec.Operation {
	operationID := ep.OperationID
	if operationID == "" {
		operationID = generateOperationID(ep.Method, ep.Path)
	}

	op := spec.NewOperation(ep.Summary).
		WithOperationID(operationID).
		WithDescription(ep.Description).
		WithTags(ep.Tags...).
		SetDeprecated(ep.Deprecated)

	// Build explicit parameters
	for _, param := range ep.Parameters {
		name := param.Name
		if param.In == "path" {
			name = normalizePathParamName(name)
		}
		p := spec.NewParameter(name, param.In).
			WithDescription(param.Description).
			SetRequired(param.Required)

		if param.Schema != nil {
			p.WithSchema(param.Schema)
		} else {
			p.WithSchema(spec.NewSchema("string"))
		}
		if param.Example != nil {
			p.WithExample(param.Example)
		}

		op.AddParameter(p)
	}

	// Build query parameters from struct
	if ep.QueryParams != nil {
		params := d.buildParamsFromStruct(ep.QueryParams, "query")
		for _, p := range params {
			op.AddParameter(p)
		}
	}

	// Build path parameters from struct
	if ep.PathParams != nil {
		params := d.buildParamsFromStruct(ep.PathParams, "path")
		for _, p := range params {
			p.Name = normalizePathParamName(p.Name)
			p.SetRequired(true) // Path params are always required
			op.AddParameter(p)
		}
	}

	// Auto-extract path params from the normalised path
	pathParams := extractPathParams(ep.Path)
	for _, paramName := range pathParams {
		// Skip if already defined
		if !hasParam(op.Parameters, paramName, "path") {
			p := spec.NewParameter(paramName, "path").
				SetRequired(true).
				WithSchema(spec.NewSchema("string"))
			op.AddParameter(p)
		}
	}

	// Build request body
	if ep.RequestBody != nil {
		contentType := ep.RequestBody.ContentType
		if contentType == "" {
			contentType = "application/json"
		}

		var s *spec.Schema
		if ep.RequestBody.Schema != nil {
			schemaResult := schema.FromTypeWithRegistry(ep.RequestBody.Schema, reg)
			s = convertSchema(schemaResult)
		}

		rb := spec.NewRequestBody(ep.RequestBody.Description, ep.RequestBody.Required).
			WithContent(contentType, s)
		op.WithRequestBody(rb)
	}

	// Build responses in status-code order, so that component names (the
	// first type registered keeps the bare name) do not depend on map order.
	codes := make([]int, 0, len(ep.Responses))
	for code := range ep.Responses {
		codes = append(codes, code)
	}
	sort.Ints(codes)
	for _, code := range codes {
		resp := ep.Responses[code]
		r := spec.NewResponse(resp.Description)

		if resp.Schema != nil {
			schemaResult := schema.FromTypeWithRegistry(resp.Schema, reg)
			s := convertSchema(schemaResult)
			r.WithContent("application/json", s)
		}

		op.AddResponse(intToString(code), r)
	}

	// Build security: all names go into one requirement, which means that all
	// of them must be satisfied (separate requirements would be alternatives)
	if len(ep.Security) > 0 {
		requirement := make(spec.SecurityRequirement, len(ep.Security))
		for _, secName := range ep.Security {
			requirement[secName] = []string{}
		}
		op.WithSecurity(requirement)
	}

	op.Extensions = copyExtensions(ep.Extensions)

	return op
}

// copyExtensions returns a copy of ext, so that the caller changing the map
// (or nested map[string]any / []any values) after BuildSpec does not change
// the cached spec. Other reference types nested inside are shared. A nil or
// empty map yields nil.
func copyExtensions(ext map[string]any) map[string]any {
	if len(ext) == 0 {
		return nil
	}
	return copyExtensionValue(ext).(map[string]any)
}

func copyExtensionValue(v any) any {
	switch v := v.(type) {
	case map[string]any:
		if v == nil {
			return v
		}
		out := make(map[string]any, len(v))
		for k, e := range v {
			out[k] = copyExtensionValue(e)
		}
		return out
	case []any:
		if v == nil {
			return v
		}
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = copyExtensionValue(e)
		}
		return out
	case []string:
		if v == nil {
			return v
		}
		return append(make([]string, 0, len(v)), v...)
	}
	return v
}

// buildParamsFromStruct extracts parameters from a struct using reflection
func (d *Docs) buildParamsFromStruct(v interface{}, location string) []*spec.Parameter {
	t := reflect.TypeOf(v)
	if t == nil {
		return nil
	}

	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}

	if t.Kind() != reflect.Struct {
		return nil
	}

	return structParams(t, location, map[reflect.Type]bool{})
}

// structParams returns the parameters for t's fields in declaration order.
// Embedded structs are flattened as in pkg/schema: a field declared directly
// on t wins over a promoted one with the same name. visiting holds the structs
// being flattened, so that one embedding itself does not recurse forever.
func structParams(t reflect.Type, location string, visiting map[reflect.Type]bool) []*spec.Parameter {
	if visiting[t] {
		return nil
	}
	visiting[t] = true
	defer delete(visiting, t)

	var params []*spec.Parameter
	direct := make(map[string]bool)
	promoted := make(map[*spec.Parameter]bool)

	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		name := paramName(field, location)

		if name == "-" {
			continue
		}

		if field.Anonymous && name == "" {
			ft := field.Type
			if ft.Kind() == reflect.Ptr {
				ft = ft.Elem()
			}
			// Structs with a scalar schema, such as time.Time, are ordinary
			// parameters.
			if ft.Kind() == reflect.Struct && schema.FromReflectType(ft).Type == "object" {
				for _, p := range structParams(ft, location, visiting) {
					promoted[p] = true
					params = append(params, p)
				}
				continue
			}
		}

		if !field.IsExported() {
			continue
		}
		if name == "" {
			name = strings.ToLower(field.Name)
		}
		direct[name] = true

		// Build schema from field type, then apply the same tag rules used
		// for body schemas (description, format, example, swagger tag,
		// validator constraints, enum).
		fieldSchema := schema.FromReflectType(field.Type)
		// A pointer here means "optional", not "may be null": a query or path
		// parameter cannot carry a JSON null.
		fieldSchema.Nullable = false
		restoreDurationText(field.Type, fieldSchema)
		schema.ParseFieldTags(field, fieldSchema)

		// Description and example live on the parameter object rather than
		// being duplicated inside its schema.
		description := fieldSchema.Description
		if description == "" {
			description = field.Tag.Get("doc")
		}
		example := fieldSchema.Example
		fieldSchema.Description = ""
		fieldSchema.Example = nil

		p := spec.NewParameter(name, location).
			WithDescription(description).
			WithSchema(convertSchema(fieldSchema)).
			SetRequired(schema.IsRequired(field))

		if example != nil {
			p.WithExample(example)
		}

		params = append(params, p)
	}

	// Drop promoted parameters that are shadowed by a direct field or by an
	// earlier embedded struct.
	kept := params[:0]
	seen := make(map[string]bool)
	for _, p := range params {
		if promoted[p] {
			if direct[p.Name] || seen[p.Name] {
				continue
			}
			seen[p.Name] = true
		}
		kept = append(kept, p)
	}
	return kept
}

// paramName returns the parameter name from field's tags, or "" if no tag
// names it. The location-specific tag is preferred.
func paramName(field reflect.StructField, location string) string {
	var tags []string
	switch location {
	case "query":
		tags = []string{"query", "form", "param", "json"}
	case "path":
		tags = []string{"path", "param", "json"}
	default:
		tags = []string{"form", "query", "param", "json"}
	}
	for _, tag := range tags {
		// Options come after the name: `json:",omitempty"` names nothing.
		if name, _, _ := strings.Cut(field.Tag.Get(tag), ","); name != "" {
			return name
		}
	}
	return ""
}

// restoreDurationText describes time.Duration parameters (or slices of them)
// as text. Only JSON bodies carry nanoseconds; in a URL, decoders such as
// Gin's read "1m30s".
func restoreDurationText(t reflect.Type, s *schema.Schema) {
	for t.Kind() == reflect.Ptr || t.Kind() == reflect.Slice || t.Kind() == reflect.Array {
		if t.Kind() != reflect.Ptr && s.Items != nil {
			s = s.Items
		}
		t = t.Elem()
	}
	if t == reflect.TypeOf(time.Duration(0)) {
		s.Type, s.Format, s.Description = "string", "duration", ""
	}
}

// extractPathParams extracts the {name} parameters from a normalised path
func extractPathParams(path string) []string {
	var params []string
	for i := 0; i < len(path); i++ {
		if end := closingBrace(path, i); end > 0 {
			params = append(params, path[i+1:end])
			i = end
		}
	}
	return params
}

// hasParam checks if a parameter with the given name and location already
// exists. The same name may be used in several locations.
func hasParam(params []*spec.Parameter, name, in string) bool {
	for _, p := range params {
		if p.Name == name && p.In == in {
			return true
		}
	}
	return false
}

func convertSchema(s *schema.Schema) *spec.Schema {
	if s == nil {
		return nil
	}

	result := &spec.Schema{
		Type:        s.Type,
		Format:      s.Format,
		Description: s.Description,
		Example:     s.Example,
		Default:     s.Default,
		Enum:        s.Enum,
		Required:    s.Required,
		Pattern:     s.Pattern,
		Minimum:     s.Minimum,
		Maximum:     s.Maximum,
		MinLength:   s.MinLength,
		MaxLength:   s.MaxLength,
		Ref:         s.Ref,
		Nullable:    s.Nullable,
		ReadOnly:    s.ReadOnly,
		WriteOnly:   s.WriteOnly,
		Deprecated:  s.Deprecated,
		MinItems:    s.MinItems,
		MaxItems:    s.MaxItems,
		UniqueItems: s.UniqueItems,
	}
	result.ExclusiveMinimum = s.ExclusiveMinimum
	result.ExclusiveMaximum = s.ExclusiveMaximum

	// AdditionalProperties
	if s.AdditionalProperties != nil {
		result.AdditionalProperties = convertSchema(s.AdditionalProperties)
	}

	// Items (array)
	if s.Items != nil {
		result.Items = convertSchema(s.Items)
	}

	// Properties (object)
	if len(s.Properties) > 0 {
		result.Properties = make(map[string]*spec.Schema)
		for k, v := range s.Properties {
			result.Properties[k] = convertSchema(v)
		}
	}

	// Composition
	for _, sub := range s.AllOf {
		result.AllOf = append(result.AllOf, convertSchema(sub))
	}
	for _, sub := range s.OneOf {
		result.OneOf = append(result.OneOf, convertSchema(sub))
	}
	for _, sub := range s.AnyOf {
		result.AnyOf = append(result.AnyOf, convertSchema(sub))
	}

	return result
}

func intToString(n int) string {
	return strconv.Itoa(n)
}

// SpecJSON returns the OpenAPI spec as JSON
func (d *Docs) SpecJSON() ([]byte, error) {
	openapi := d.BuildSpec()
	return json.MarshalIndent(openapi, "", "  ")
}
