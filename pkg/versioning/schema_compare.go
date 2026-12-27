package versioning

import (
	"fmt"
	"reflect"
	"sort"
)

// schemaDirection says who sends the values a schema describes, which
// decides which schema changes break clients.
type schemaDirection int

const (
	requestSchema  schemaDirection = iota // sent by clients
	responseSchema                        // received by clients
)

// schemaChange is one breaking difference between two schemas. Field is the
// path to the property, "" for the schema itself: "a.b" is a nested
// property, "a[]" an array element and "a.*" a map value.
type schemaChange struct {
	kind    BreakingChangeType
	field   string
	oldType string
	newType string
}

// compareContent compares the schemas of two "content" maps (media type →
// media type object). Media types present on both sides are compared with
// each other; if there are none, the first of each side is compared.
func compareContent(oldSpec, newSpec, oldContent, newContent map[string]interface{}, dir schemaDirection) []schemaChange {
	oldTypes, newTypes := sortedKeys(oldContent), sortedKeys(newContent)
	if len(oldTypes) == 0 || len(newTypes) == 0 {
		return nil
	}

	pairs := [][2]string{}
	for _, mediaType := range oldTypes {
		if _, ok := newContent[mediaType]; ok {
			pairs = append(pairs, [2]string{mediaType, mediaType})
		}
	}
	if len(pairs) == 0 {
		pairs = append(pairs, [2]string{oldTypes[0], newTypes[0]})
	}

	var changes []schemaChange
	seen := map[schemaChange]bool{}
	for _, pair := range pairs {
		oldSchema := mediaTypeSchema(oldContent, pair[0])
		newSchema := mediaTypeSchema(newContent, pair[1])
		for _, change := range compareSchemas(oldSpec, newSpec, oldSchema, newSchema, dir) {
			// The same schema is usually shared by all media types.
			if !seen[change] {
				seen[change] = true
				changes = append(changes, change)
			}
		}
	}
	return changes
}

func mediaTypeSchema(content map[string]interface{}, mediaType string) map[string]interface{} {
	mt, _ := content[mediaType].(map[string]interface{})
	schema, _ := mt["schema"].(map[string]interface{})
	return schema
}

// compareSchemas returns the breaking differences between two schemas,
// following properties, array items and map values. In a request, new
// required fields and type changes are breaking; in a response, removed
// fields and type changes are.
//
// The walk is breadth first and compares each pair of schemas once. This
// ends the walk on recursive components, and reports a change in a component
// under the shortest path that leads to it.
func compareSchemas(oldSpec, newSpec, oldSchema, newSchema map[string]interface{}, dir schemaDirection) []schemaChange {
	type pair struct {
		field    string
		old, new map[string]interface{}
	}

	var changes []schemaChange
	seen := map[[2]uintptr]bool{}
	queue := []pair{{"", oldSchema, newSchema}}

	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		if p.old == nil || p.new == nil {
			continue
		}

		oldS, newS := effectiveSchema(oldSpec, p.old), effectiveSchema(newSpec, p.new)
		key := [2]uintptr{reflect.ValueOf(oldS).Pointer(), reflect.ValueOf(newS).Pointer()}
		if seen[key] {
			continue
		}
		seen[key] = true

		oldType, newType := resolvedTypeSignature(oldSpec, oldS), resolvedTypeSignature(newSpec, newS)

		if dir == requestSchema && (oldType == newType || oldType == "") {
			oldRequired := requiredFields(oldS)
			for _, name := range requiredFields(newS) {
				if !contains(oldRequired, name) {
					changes = append(changes, schemaChange{kind: BreakingRequiredAdded, field: joinField(p.field, name)})
				}
			}
		}

		if oldType != newType {
			// A response that was unconstrained and now has a type only
			// promises more than before.
			if dir == requestSchema || oldType != "" {
				changes = append(changes, schemaChange{
					kind:    BreakingTypeChanged,
					field:   p.field,
					oldType: typeLabel(oldType),
					newType: typeLabel(newType),
				})
			}
			continue
		}

		oldProps, _ := oldS["properties"].(map[string]interface{})
		newProps, _ := newS["properties"].(map[string]interface{})
		for _, name := range sortedKeys(oldProps) {
			field := joinField(p.field, name)
			if _, exists := newProps[name]; !exists {
				if dir == responseSchema {
					changes = append(changes, schemaChange{kind: BreakingResponseFieldRemoved, field: field})
				}
				continue
			}
			oldProp, _ := oldProps[name].(map[string]interface{})
			newProp, _ := newProps[name].(map[string]interface{})
			queue = append(queue, pair{field, oldProp, newProp})
		}

		oldItems, _ := oldS["items"].(map[string]interface{})
		newItems, _ := newS["items"].(map[string]interface{})
		queue = append(queue, pair{p.field + "[]", oldItems, newItems})

		oldValues, _ := oldS["additionalProperties"].(map[string]interface{})
		newValues, _ := newS["additionalProperties"].(map[string]interface{})
		queue = append(queue, pair{joinField(p.field, "*"), oldValues, newValues})
	}

	return changes
}

// describe renders a schema change; subject names the schema it belongs to
// ("Request body", "Response 200").
func (c schemaChange) describe(subject string, dir schemaDirection) string {
	field := fmt.Sprintf("Field '%s'", c.field)
	if dir == responseSchema {
		field = fmt.Sprintf("%s field '%s'", subject, c.field)
	}
	if c.field == "" {
		field = subject
	}

	switch c.kind {
	case BreakingRequiredAdded:
		return fmt.Sprintf("New required field: %s", c.field)
	case BreakingResponseFieldRemoved:
		return field + " removed"
	default:
		return fmt.Sprintf("%s type changed from %s to %s", field, c.oldType, c.newType)
	}
}

// requiredFields returns the sorted "required" names of a schema.
func requiredFields(schema map[string]interface{}) []string {
	var required []string
	names, _ := schema["required"].([]interface{})
	for _, n := range names {
		if name, ok := n.(string); ok {
			required = append(required, name)
		}
	}
	sort.Strings(required)
	return required
}

func joinField(parent, name string) string {
	if parent == "" {
		return name
	}
	return parent + "." + name
}

// typeLabel makes the signature of a schema without a type readable.
func typeLabel(signature string) string {
	if signature == "" {
		return "any"
	}
	return signature
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
