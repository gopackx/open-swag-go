package versioning

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

// ChangeType represents the type of change
type ChangeType string

const (
	ChangeAdded    ChangeType = "added"
	ChangeRemoved  ChangeType = "removed"
	ChangeModified ChangeType = "modified"
)

// Change represents a single change between specs
type Change struct {
	Type        ChangeType `json:"type"`
	Path        string     `json:"path"`
	Method      string     `json:"method,omitempty"`
	Description string     `json:"description"`
	IsBreaking  bool       `json:"isBreaking"`

	// BreakingType classifies a breaking change; empty for other changes.
	BreakingType BreakingChangeType `json:"breakingType,omitempty"`
}

// BreakingChange represents a breaking change with migration info
type BreakingChange struct {
	Path      string `json:"path"`
	Method    string `json:"method"`
	Reason    string `json:"reason"`
	Migration string `json:"migration"`

	// BreakingType classifies the change. Migration steps are chosen by it;
	// when it is empty they fall back to the wording of Reason.
	BreakingType BreakingChangeType `json:"breakingType,omitempty"`
}

// Summary of changes between specs
type Summary struct {
	AddedEndpoints    int `json:"addedEndpoints"`
	RemovedEndpoints  int `json:"removedEndpoints"`
	ModifiedEndpoints int `json:"modifiedEndpoints"`
	BreakingChanges   int `json:"breakingChanges"`
}

// Diff represents differences between two OpenAPI specs
type Diff struct {
	OldVersion string           `json:"oldVersion"`
	NewVersion string           `json:"newVersion"`
	Changes    []Change         `json:"changes"`
	Breaking   []BreakingChange `json:"breaking"`
	Summary    Summary          `json:"summary"`
}

// Differ compares OpenAPI specs
type Differ struct{}

// NewDiffer creates a new spec differ
func NewDiffer() *Differ {
	return &Differ{}
}

// CompareFiles compares two spec files
func (d *Differ) CompareFiles(oldPath, newPath string) (*Diff, error) {
	oldSpec, err := loadSpec(oldPath)
	if err != nil {
		return nil, fmt.Errorf("failed to load old spec: %w", err)
	}

	newSpec, err := loadSpec(newPath)
	if err != nil {
		return nil, fmt.Errorf("failed to load new spec: %w", err)
	}

	return d.Compare(oldSpec, newSpec)
}

// Compare compares two parsed specs
func (d *Differ) Compare(oldSpec, newSpec map[string]interface{}) (*Diff, error) {
	diff := &Diff{
		OldVersion: getVersion(oldSpec),
		NewVersion: getVersion(newSpec),
		Changes:    []Change{},
		Breaking:   []BreakingChange{},
	}

	oldPaths := getPaths(oldSpec)
	newPaths := getPaths(newSpec)

	// Find added endpoints
	for _, path := range sortedKeys(newPaths) {
		oldMethods, pathExists := oldPaths[path]
		for _, method := range sortedKeys(newPaths[path]) {
			if !pathExists || oldMethods[method] == nil {
				diff.Changes = append(diff.Changes, Change{
					Type:        ChangeAdded,
					Path:        path,
					Method:      method,
					Description: fmt.Sprintf("New endpoint: %s %s", method, path),
					IsBreaking:  false,
				})
				diff.Summary.AddedEndpoints++
			}
		}
	}

	// Find removed endpoints (breaking!)
	for _, path := range sortedKeys(oldPaths) {
		newMethods, pathExists := newPaths[path]
		for _, method := range sortedKeys(oldPaths[path]) {
			if !pathExists || newMethods[method] == nil {
				diff.Changes = append(diff.Changes, Change{
					Type:        ChangeRemoved,
					Path:        path,
					Method:      method,
					Description: fmt.Sprintf("Removed endpoint: %s %s", method, path),
					IsBreaking:  true,

					BreakingType: BreakingEndpointRemoved,
				})
				diff.Breaking = append(diff.Breaking, BreakingChange{
					Path:      path,
					Method:    method,
					Reason:    "Endpoint removed",
					Migration: "Update client code to use alternative endpoint or remove usage",

					BreakingType: BreakingEndpointRemoved,
				})
				diff.Summary.RemovedEndpoints++
				diff.Summary.BreakingChanges++
			}
		}
	}

	// Find modified endpoints
	for _, path := range sortedKeys(oldPaths) {
		oldMethods := oldPaths[path]
		if newMethods, exists := newPaths[path]; exists {
			for _, method := range sortedKeys(oldMethods) {
				oldOp := oldMethods[method]
				if newOp, methodExists := newMethods[method]; methodExists {
					changes := d.compareOperations(oldSpec, newSpec, path, method, oldOp, newOp)
					diff.Changes = append(diff.Changes, changes...)

					for _, change := range changes {
						if change.IsBreaking {
							diff.Summary.BreakingChanges++
							diff.Breaking = append(diff.Breaking, BreakingChange{
								Path:      path,
								Method:    method,
								Reason:    change.Description,
								Migration: getMigrationGuide(change),

								BreakingType: change.BreakingType,
							})
						}
					}

					if len(changes) > 0 {
						diff.Summary.ModifiedEndpoints++
					}
				}
			}
		}
	}

	return diff, nil
}

// compareOperations compares one operation present in both specs. The full
// specs are passed so that $refs into components.schemas can be resolved.
func (d *Differ) compareOperations(oldSpec, newSpec map[string]interface{}, path, method string, oldOp, newOp map[string]interface{}) []Change {
	changes := []Change{}
	breaking := func(kind BreakingChangeType, description string) {
		changes = append(changes, Change{
			Type:         ChangeModified,
			Path:         path,
			Method:       method,
			Description:  description,
			IsBreaking:   true,
			BreakingType: kind,
		})
	}

	// Compare request body
	oldBody := getRequestBody(oldSpec, oldOp)
	newBody := getRequestBody(newSpec, newOp)

	switch {
	case oldBody != nil && newBody == nil:
		breaking(BreakingRequestBodyRemoved, "Request body removed")
	case oldBody == nil && newBody != nil:
		// Adding required body is breaking
		if isRequired(newBody) {
			breaking(BreakingRequestBodyRequired, "Required request body added")
		}
	case oldBody != nil && newBody != nil:
		if isRequired(newBody) && !isRequired(oldBody) {
			breaking(BreakingRequestBodyRequired, "Request body is now required")
		}
	}

	// Compare the request body schema. A missing old body counts as empty, so
	// that the required fields of a new body are listed.
	oldContent, newContent := getContent(oldBody), getContent(newBody)
	if oldBody == nil {
		for _, field := range addedBodyFields(newSpec, newContent) {
			breaking(BreakingRequiredAdded, fmt.Sprintf("New required field: %s", field))
		}
	}
	for _, change := range compareContent(oldSpec, newSpec, oldContent, newContent, requestSchema) {
		breaking(change.kind, change.describe("Request body", requestSchema))
	}

	// Compare parameters
	oldParams := getParameters(oldSpec, oldOp)
	newParams := getParameters(newSpec, newOp)
	label := paramLabeler(oldParams, newParams)

	// Changing a parameter type breaks clients for the same reason as
	// changing a body field.
	for _, key := range sortedParamKeys(oldParams) {
		newParam, exists := newParams[key]
		if !exists {
			continue
		}
		oldSchema, hadSchema := oldParams[key]["schema"].(map[string]interface{})
		newSchema, hasSchema := newParam["schema"].(map[string]interface{})
		if !hadSchema || !hasSchema {
			continue
		}
		oldType := resolvedTypeSignature(oldSpec, oldSchema)
		newType := resolvedTypeSignature(newSpec, newSchema)
		if oldType != newType {
			breaking(BreakingTypeChanged, fmt.Sprintf("Parameter %s type changed from %s to %s",
				label(key, "'"), typeLabel(oldType), typeLabel(newType)))
		}
	}

	// Compare responses
	oldResponses := getResponses(oldSpec, oldOp)
	newResponses := getResponses(newSpec, newOp)

	for _, code := range sortedKeys(oldResponses) {
		newResponse, exists := newResponses[code]
		if !exists {
			breaking(BreakingResponseRemoved, fmt.Sprintf("Response code %s removed", code))
			continue
		}

		subject := "Response " + code
		oldContent, newContent := getContent(oldResponses[code]), getContent(newResponse)
		if len(oldContent) > 0 && len(newContent) == 0 {
			breaking(BreakingResponseBodyRemoved, subject+" body removed")
			continue
		}
		for _, change := range compareContent(oldSpec, newSpec, oldContent, newContent, responseSchema) {
			breaking(change.kind, change.describe(subject, responseSchema))
		}
	}

	// Check for removed parameters
	for _, key := range sortedParamKeys(oldParams) {
		if _, exists := newParams[key]; !exists {
			breaking(BreakingParameterRemoved, fmt.Sprintf("Parameter %s removed", label(key, "'")))
		}
	}

	// Check for parameters that clients must now send
	for _, key := range sortedParamKeys(newParams) {
		if !isRequired(newParams[key]) {
			continue
		}
		if oldParam, exists := oldParams[key]; !exists {
			breaking(BreakingParameterRequired, fmt.Sprintf("New required parameter: %s", label(key, "")))
		} else if !isRequired(oldParam) {
			breaking(BreakingParameterRequired, fmt.Sprintf("Parameter %s is now required", label(key, "'")))
		}
	}

	return changes
}

// HasBreakingChanges returns true if there are any breaking changes
func (d *Diff) HasBreakingChanges() bool {
	return d.Summary.BreakingChanges > 0
}

// Helper functions
func loadSpec(path string) (map[string]interface{}, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var spec map[string]interface{}
	if err := json.Unmarshal(data, &spec); err != nil {
		return nil, err
	}

	return spec, nil
}

func getVersion(spec map[string]interface{}) string {
	if info, ok := spec["info"].(map[string]interface{}); ok {
		if version, ok := info["version"].(string); ok {
			return version
		}
	}
	return "unknown"
}

func getPaths(spec map[string]interface{}) map[string]map[string]map[string]interface{} {
	result := make(map[string]map[string]map[string]interface{})

	if paths, ok := spec["paths"].(map[string]interface{}); ok {
		for path, methods := range paths {
			result[path] = make(map[string]map[string]interface{})
			if methodMap, ok := methods.(map[string]interface{}); ok {
				for method, op := range methodMap {
					if opMap, ok := op.(map[string]interface{}); ok {
						result[path][method] = opMap
					}
				}
			}
		}
	}

	return result
}

func getRequestBody(spec, op map[string]interface{}) map[string]interface{} {
	if body, ok := op["requestBody"].(map[string]interface{}); ok {
		return resolveComponent(spec, "requestBodies", body)
	}
	return nil
}

// getContent returns the media types of a request body or response.
func getContent(body map[string]interface{}) map[string]interface{} {
	content, _ := body["content"].(map[string]interface{})
	return content
}

// addedBodyFields returns the required top-level fields of a body that did
// not exist before, over all its media types.
func addedBodyFields(spec, content map[string]interface{}) []string {
	fields := map[string]bool{}
	for mediaType := range content {
		schema := effectiveSchema(spec, mediaTypeSchema(content, mediaType))
		for _, name := range requiredFields(schema) {
			fields[name] = true
		}
	}
	return sortedKeys(fields)
}

func getResponses(spec, op map[string]interface{}) map[string]map[string]interface{} {
	result := make(map[string]map[string]interface{})

	if responses, ok := op["responses"].(map[string]interface{}); ok {
		for code, r := range responses {
			response, _ := r.(map[string]interface{})
			result[code] = resolveComponent(spec, "responses", response)
		}
	}

	return result
}

// paramKey identifies a parameter. OpenAPI allows the same name in several
// locations, e.g. an "id" in both path and query.
type paramKey struct {
	name string
	in   string
}

func getParameters(spec, op map[string]interface{}) map[paramKey]map[string]interface{} {
	result := make(map[paramKey]map[string]interface{})

	if params, ok := op["parameters"].([]interface{}); ok {
		for _, p := range params {
			if param, ok := p.(map[string]interface{}); ok {
				param = resolveComponent(spec, "parameters", param)
				if name, ok := param["name"].(string); ok && name != "" {
					in, _ := param["in"].(string)
					result[paramKey{name, in}] = param
				}
			}
		}
	}

	return result
}

func sortedParamKeys(params map[paramKey]map[string]interface{}) []paramKey {
	keys := make([]paramKey, 0, len(params))
	for key := range params {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].name != keys[j].name {
			return keys[i].name < keys[j].name
		}
		return keys[i].in < keys[j].in
	})
	return keys
}

// paramLabeler returns a function that names a parameter in a description,
// with quote around the name. The location is added only when the name alone
// is ambiguous.
func paramLabeler(oldParams, newParams map[paramKey]map[string]interface{}) func(key paramKey, quote string) string {
	locations := map[string]map[string]bool{}
	for _, params := range []map[paramKey]map[string]interface{}{oldParams, newParams} {
		for key := range params {
			if locations[key.name] == nil {
				locations[key.name] = map[string]bool{}
			}
			locations[key.name][key.in] = true
		}
	}
	return func(key paramKey, quote string) string {
		name := quote + key.name + quote
		if len(locations[key.name]) > 1 && key.in != "" {
			return name + " in " + key.in
		}
		return name
	}
}

// schemaTypeSignature returns "type[/format]" for a schema. OpenAPI 3.1
// may express a nullable field as a type array such as ["string", "null"];
// the "null" member is ignored so that merely allowing null (a loosening of
// the request contract) is not reported as a type change. A schema without a
// type but with properties or items counts as an object or array.
func schemaTypeSignature(schema map[string]interface{}) string {
	var t string
	switch v := schema["type"].(type) {
	case string:
		t = v
	case []interface{}:
		var types []string
		for _, item := range v {
			if s, ok := item.(string); ok && s != "null" {
				types = append(types, s)
			}
		}
		sort.Strings(types)
		t = strings.Join(types, "|")
	case nil:
		if _, ok := schema["properties"]; ok {
			t = "object"
		} else if _, ok := schema["items"]; ok {
			t = "array"
		}
	}
	f, _ := schema["format"].(string)
	if f != "" {
		return t + "/" + f
	}
	return t
}

// componentsRefPrefix is the only $ref form the differ resolves: a local
// pointer to a component.
const componentsRefPrefix = "#/components/"

// maxRefDepth bounds how many chained $refs are followed, so a malformed
// spec with a ref cycle cannot loop forever.
const maxRefDepth = 8

// resolveComponent follows "#/components/<kind>/<Name>" $refs in spec until
// it reaches an object without one. A $ref that cannot be resolved
// (external, unknown name, too deep) is returned as is.
func resolveComponent(spec map[string]interface{}, kind string, obj map[string]interface{}) map[string]interface{} {
	for i := 0; i < maxRefDepth; i++ {
		ref, ok := obj["$ref"].(string)
		if !ok {
			return obj
		}
		target := lookupComponent(spec, kind, ref)
		if target == nil {
			return obj
		}
		obj = target
	}
	return obj
}

// lookupComponent returns the components.<kind> entry a local $ref points
// to, or nil.
func lookupComponent(spec map[string]interface{}, kind, ref string) map[string]interface{} {
	name, ok := strings.CutPrefix(ref, componentsRefPrefix+kind+"/")
	if !ok || name == "" {
		return nil
	}
	components, _ := spec["components"].(map[string]interface{})
	entries, _ := components[kind].(map[string]interface{})
	target, _ := entries[name].(map[string]interface{})
	return target
}

// effectiveSchema returns the schema that describes the non-null values of
// schema: it unwraps a nullable union and then follows $refs.
func effectiveSchema(spec, schema map[string]interface{}) map[string]interface{} {
	if branch := nonNullBranch(schema); branch != nil {
		schema = branch
	}
	return resolveComponent(spec, "schemas", schema)
}

// resolvedTypeSignature is schemaTypeSignature for a schema that may be a
// $ref or a nullable $ref ({"oneOf": [{"$ref": ...}, {"type": "null"}]}).
// The $ref is resolved so that moving a struct into components, or making
// it nullable, is not reported as a type change: a nullable ref to an object
// component and an inline ["object", "null"] both give "object". A $ref
// that cannot be resolved yields "$ref:<ref>".
func resolvedTypeSignature(spec, schema map[string]interface{}) string {
	schema = effectiveSchema(spec, schema)
	if ref, ok := schema["$ref"].(string); ok {
		return "$ref:" + ref
	}
	return schemaTypeSignature(schema)
}

// nonNullBranch returns X for an untyped {"oneOf"|"anyOf": [X, {"type":
// "null"}]} union (the OpenAPI 3.1 form of a nullable $ref), or nil.
func nonNullBranch(schema map[string]interface{}) map[string]interface{} {
	if _, typed := schema["type"]; typed {
		return nil
	}
	for _, key := range []string{"oneOf", "anyOf"} {
		branches, ok := schema[key].([]interface{})
		if !ok {
			continue
		}
		var found map[string]interface{}
		for _, b := range branches {
			bm, ok := b.(map[string]interface{})
			if !ok {
				return nil
			}
			if t, _ := bm["type"].(string); t == "null" && len(bm) == 1 {
				continue
			}
			if found != nil {
				return nil // more than one non-null branch
			}
			found = bm
		}
		return found
	}
	return nil
}

// isRequired reads the "required" flag of a parameter or request body.
func isRequired(obj map[string]interface{}) bool {
	required, _ := obj["required"].(bool)
	return required
}

func contains(slice []string, item string) bool {
	for _, s := range slice {
		if s == item {
			return true
		}
	}
	return false
}

func getMigrationGuide(change Change) string {
	switch change.BreakingType {
	case BreakingRequestBodyRemoved:
		return "Remove request body from client calls"
	case BreakingRequestBodyRequired:
		return "Add required request body to client calls"
	case BreakingRequiredAdded:
		return "Add the new required field to request payload"
	case BreakingResponseRemoved:
		return "Update client to handle the removed response code"
	case BreakingResponseBodyRemoved:
		return "Update client to stop reading the response body"
	case BreakingResponseFieldRemoved:
		return "Update client to stop reading the removed response field"
	case BreakingParameterRequired:
		return "Add the new required parameter to client calls"
	case BreakingParameterRemoved:
		return "Update client to remove usage of the deleted parameter"
	case BreakingTypeChanged:
		return "Update client field type to match the new schema (regenerate types if you use code generation)"
	default:
		return "Review the change and update client code accordingly"
	}
}
