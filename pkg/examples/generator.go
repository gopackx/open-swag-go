package examples

import (
	"encoding"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Config for example generation
type Config struct {
	// TypeExamples maps a format name (e.g. "email", "uuid") to the example
	// value used for fields with that format. Nil means DefaultTypeExamples().
	TypeExamples map[string]interface{}
}

// Generator generates example values from Go types
type Generator struct {
	config Config
}

// New creates a new example generator
func New(config Config) *Generator {
	if config.TypeExamples == nil {
		config.TypeExamples = DefaultTypeExamples()
	}
	return &Generator{config: config}
}

// DefaultTypeExamples returns default examples for common formats
func DefaultTypeExamples() map[string]interface{} {
	return map[string]interface{}{
		"uuid":      "550e8400-e29b-41d4-a716-446655440000",
		"email":     "user@example.com",
		"uri":       "https://example.com",
		"url":       "https://example.com",
		"hostname":  "api.example.com",
		"ipv4":      "192.168.1.1",
		"ipv6":      "2001:0db8:85a3:0000:0000:8a2e:0370:7334",
		"date":      "2024-01-15",
		"date-time": "2024-01-15T10:30:00Z",
		"time":      "10:30:00",
		"password":  "********",
		"byte":      "U3dhZ2dlciByb2Nrcw==",
		"binary":    "<binary data>",
	}
}

// Generate creates an example from a Go type
func (g *Generator) Generate(t interface{}) interface{} {
	if t == nil {
		return nil
	}
	example, _ := g.generateFromType(reflect.TypeOf(t), map[reflect.Type]bool{})
	return example
}

// generateFromType generates an example for t. active holds the types being
// generated further up the call stack; when t is one of them, generation
// stops with a nil example and recursive set to true.
func (g *Generator) generateFromType(t reflect.Type, active map[reflect.Type]bool) (example interface{}, recursive bool) {
	if t == nil {
		return nil, false
	}

	switch t.Kind() {
	case reflect.Ptr, reflect.Slice, reflect.Array, reflect.Struct:
		if active[t] {
			return nil, true
		}
		active[t] = true
		defer delete(active, t)
	}

	switch t.Kind() {
	case reflect.Ptr:
		return g.generateFromType(t.Elem(), active)
	case reflect.String:
		return "string", false
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return 42, false
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return 42, false
	case reflect.Float32, reflect.Float64:
		return 3.14, false
	case reflect.Bool:
		return true, false
	case reflect.Slice, reflect.Array:
		elem, recursive := g.generateFromType(t.Elem(), active)
		if recursive {
			// End a recursive list with an empty one rather than [null].
			return []interface{}{}, false
		}
		return []interface{}{elem}, false
	case reflect.Map:
		return map[string]interface{}{"key": "value"}, false
	case reflect.Struct:
		// Handle time.Time specially
		if t == timeType {
			return "2024-01-15T10:30:00Z", false
		}
		return g.generateFromStruct(t, active), false
	default:
		return nil, false
	}
}

func (g *Generator) generateFromStruct(t reflect.Type, active map[reflect.Type]bool) map[string]interface{} {
	result := make(map[string]interface{})

	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)

		// Skip unexported fields
		if !field.IsExported() {
			continue
		}

		// Get field name from json tag
		name := g.getJSONFieldName(field)
		if name == "-" {
			continue
		}

		// Check for explicit example tag first, with type coercion
		if example := field.Tag.Get("example"); example != "" {
			result[name] = convertExampleToType(example, field.Type)
			continue
		}

		// Check format for type examples
		if format := field.Tag.Get("format"); format != "" {
			if example, ok := g.config.TypeExamples[format]; ok {
				result[name] = example
				continue
			}
		}

		// Check swagger tag for format
		if swagger := field.Tag.Get("swagger"); swagger != "" {
			if format := g.extractFormat(swagger); format != "" {
				if example, ok := g.config.TypeExamples[format]; ok {
					result[name] = example
					continue
				}
			}
		}

		// Generate based on field name heuristics
		if example := g.guessFromFieldName(name, field.Type); example != nil {
			result[name] = example
			continue
		}

		// Generate based on type
		result[name], _ = g.generateFromType(field.Type, active)
	}

	return result
}

func (g *Generator) getJSONFieldName(field reflect.StructField) string {
	tag := field.Tag.Get("json")
	if tag == "" {
		return field.Name
	}
	parts := strings.Split(tag, ",")
	if parts[0] == "" {
		return field.Name
	}
	return parts[0]
}

func (g *Generator) extractFormat(swagger string) string {
	parts := strings.Split(swagger, ",")
	for _, part := range parts {
		kv := strings.SplitN(part, "=", 2)
		if len(kv) == 2 && strings.TrimSpace(kv[0]) == "format" {
			return strings.TrimSpace(kv[1])
		}
	}
	return ""
}

var (
	timeType          = reflect.TypeOf(time.Time{})
	jsonMarshalerType = reflect.TypeOf((*json.Marshaler)(nil)).Elem()
	textMarshalerType = reflect.TypeOf((*encoding.TextMarshaler)(nil)).Elem()
)

// nameHeuristic maps words in a field name to example values, one per kind
// of field. A nil value means the heuristic does not apply to that kind.
type nameHeuristic struct {
	words    []string
	str      interface{}
	integer  interface{}
	floating interface{}
}

// nameHeuristics is ordered: the first match that has a value for the
// field's kind wins.
var nameHeuristics = []nameHeuristic{
	{words: []string{"email"}, str: "user@example.com"},
	{words: []string{"phone", "telephone"}, str: "+1-555-123-4567"},
	{words: []string{"name", "username", "firstname", "lastname", "fullname", "nickname"}, str: "John Doe"},
	{words: []string{"url", "link"}, str: "https://example.com"},
	{words: []string{"password"}, str: "********"},
	{words: []string{"token"}, str: "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9..."},
	{words: []string{"created", "updated", "timestamp", "datetime"}, str: "2024-01-15T10:30:00Z"},
	{words: []string{"date"}, str: "2024-01-15"},
	{words: []string{"time"}, str: "10:30:00"},
	{words: []string{"age"}, integer: 25, floating: 25},
	{words: []string{"count", "total"}, integer: 100, floating: 100},
	{words: []string{"price", "amount"}, floating: 99.99},
	{words: []string{"description"}, str: "A sample description"},
	{words: []string{"title"}, str: "Sample Title"},
	{words: []string{"address"}, str: "123 Main St, City, Country"},
	{words: []string{"status"}, str: "active"},
	{words: []string{"type"}, str: "default"},
}

// idHeuristic applies when the last word of the name is "id".
var idHeuristic = nameHeuristic{str: "550e8400-e29b-41d4-a716-446655440000", integer: 1, floating: 1}

// guessFromFieldName tries to guess example based on common field names.
// Names are matched word by word, so "message" does not match "age", and
// only values that fit the field's type are used.
func (g *Generator) guessFromFieldName(name string, t reflect.Type) interface{} {
	words := splitWords(name)
	if len(words) == 0 {
		return nil
	}

	if words[len(words)-1] == "id" {
		if example := idHeuristic.valueFor(t); example != nil {
			return example
		}
	}
	for _, h := range nameHeuristics {
		if !h.matches(words) {
			continue
		}
		if example := h.valueFor(t); example != nil {
			return example
		}
	}

	return nil
}

func (h nameHeuristic) matches(words []string) bool {
	for _, word := range words {
		for _, w := range h.words {
			if word == w {
				return true
			}
		}
	}
	return false
}

// valueFor returns the example that fits a field of type t, or nil.
func (h nameHeuristic) valueFor(t reflect.Type) interface{} {
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}

	switch {
	case t == timeType:
		return nil
	case implements(t, jsonMarshalerType):
		// The Go kind says nothing about the JSON form (e.g. a decimal
		// struct), so the name is the best hint there is.
		return h.any()
	case implements(t, textMarshalerType):
		return h.str
	}

	switch t.Kind() {
	case reflect.String:
		return h.str
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return h.integer
	case reflect.Float32, reflect.Float64:
		return h.floating
	case reflect.Interface:
		return h.any()
	case reflect.Slice:
		// encoding/json writes []byte as a string.
		if t.Elem().Kind() == reflect.Uint8 {
			return h.str
		}
	}
	return nil
}

func (h nameHeuristic) any() interface{} {
	for _, example := range []interface{}{h.str, h.integer, h.floating} {
		if example != nil {
			return example
		}
	}
	return nil
}

func implements(t, iface reflect.Type) bool {
	return t.Kind() != reflect.Interface && (t.Implements(iface) || reflect.PointerTo(t).Implements(iface))
}

// splitWords splits a snake_case, kebab-case or camelCase name into
// lowercase words. Digits separate words too: "address2" gives "address".
func splitWords(name string) []string {
	var words []string
	var word []rune
	flush := func() {
		if len(word) > 0 {
			words = append(words, strings.ToLower(string(word)))
			word = nil
		}
	}

	runes := []rune(name)
	for i, r := range runes {
		if !unicode.IsLetter(r) {
			flush()
			continue
		}
		if unicode.IsUpper(r) && i > 0 {
			// A new word starts after a lowercase letter ("userID"), and at
			// the last capital of an acronym ("URLPath").
			nextIsLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if !unicode.IsUpper(runes[i-1]) || nextIsLower {
				flush()
			}
		}
		word = append(word, r)
	}
	flush()
	return words
}

// convertExampleToType converts a string example to the appropriate Go type
func convertExampleToType(example string, t reflect.Type) interface{} {
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}

	switch t.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if v, err := strconv.ParseInt(example, 10, 64); err == nil {
			return v
		}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if v, err := strconv.ParseUint(example, 10, 64); err == nil {
			return v
		}
	case reflect.Float32, reflect.Float64:
		if v, err := strconv.ParseFloat(example, 64); err == nil {
			return v
		}
	case reflect.Bool:
		if v, err := strconv.ParseBool(example); err == nil {
			return v
		}
	case reflect.Slice, reflect.Array:
		var arr []interface{}
		if err := json.Unmarshal([]byte(example), &arr); err == nil {
			return arr
		}
	case reflect.Map:
		var m map[string]interface{}
		if err := json.Unmarshal([]byte(example), &m); err == nil {
			return m
		}
	}

	return example
}

// GenerateJSON generates example and returns as map suitable for JSON
func (g *Generator) GenerateJSON(t interface{}) map[string]interface{} {
	result := g.Generate(t)
	if m, ok := result.(map[string]interface{}); ok {
		return m
	}
	return nil
}
