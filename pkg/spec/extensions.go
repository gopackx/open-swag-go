package spec

import (
	"bytes"
	"encoding/json"
	"sort"
	"strings"
)

// Specification extensions: OpenAPI, Info, Tag and Operation each have an
// Extensions map whose "x-" keys are written inline, as top-level keys of the
// object, after its fixed fields and sorted by key. Keys that do not start
// with "x-" are ignored.

// TagGroup groups tags under a heading in the docs UI. Groups are emitted as
// the root-level x-tagGroups extension, which Scalar and Redoc render as
// sidebar sections.
type TagGroup struct {
	Name string   `json:"name"`
	Tags []string `json:"tags"`
}

// appendExtensions marshals base (a type without its own MarshalJSON, so it
// does not recurse) and appends every "x-" key of ext to the resulting
// object. With no such key the output is exactly json.Marshal(base).
func appendExtensions(base any, ext map[string]any) ([]byte, error) {
	data, err := json.Marshal(base)
	if err != nil {
		return nil, err
	}

	keys := make([]string, 0, len(ext))
	for k := range ext {
		if strings.HasPrefix(k, "x-") {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return data, nil
	}
	sort.Strings(keys)

	// data is a JSON object: drop its closing brace and append the keys.
	var buf bytes.Buffer
	buf.Grow(len(data) + 32*len(keys))
	buf.Write(data[:len(data)-1])
	needComma := len(bytes.TrimSpace(data)) > 2 // anything besides "{}"
	for _, k := range keys {
		key, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		val, err := json.Marshal(ext[k])
		if err != nil {
			return nil, err
		}
		if needComma {
			buf.WriteByte(',')
		}
		needComma = true
		buf.Write(key)
		buf.WriteByte(':')
		buf.Write(val)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// withExtension returns ext plus key=value, without modifying ext. It returns
// ext unchanged when omit is true.
func withExtension(ext map[string]any, key string, value any, omit bool) map[string]any {
	if omit {
		return ext
	}
	out := make(map[string]any, len(ext)+1)
	for k, v := range ext {
		out[k] = v
	}
	out[key] = value
	return out
}

// infoAlias, tagAlias, operationAlias and openAPIAlias have the fields of
// their namesakes but not their methods, so marshalling them does not recurse
// back into MarshalJSON.
type (
	infoAlias      Info
	tagAlias       Tag
	operationAlias Operation
	openAPIAlias   OpenAPI
)

// MarshalJSON emits the info object with its Extensions inline.
func (i Info) MarshalJSON() ([]byte, error) {
	return appendExtensions(infoAlias(i), i.Extensions)
}

// MarshalJSON emits the tag with its Extensions inline. A non-empty
// DisplayName is emitted as x-displayName and takes precedence over an
// x-displayName entry in Extensions.
func (t Tag) MarshalJSON() ([]byte, error) {
	ext := withExtension(t.Extensions, "x-displayName", t.DisplayName, t.DisplayName == "")
	return appendExtensions(tagAlias(t), ext)
}

// MarshalJSON emits the operation with its Extensions inline.
func (o Operation) MarshalJSON() ([]byte, error) {
	return appendExtensions(operationAlias(o), o.Extensions)
}

// MarshalJSON emits the document with its Extensions inline. Non-empty
// TagGroups are emitted as x-tagGroups and take precedence over an
// x-tagGroups entry in Extensions.
func (o OpenAPI) MarshalJSON() ([]byte, error) {
	ext := withExtension(o.Extensions, "x-tagGroups", o.TagGroups, len(o.TagGroups) == 0)
	return appendExtensions(openAPIAlias(o), ext)
}
