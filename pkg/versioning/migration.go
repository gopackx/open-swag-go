package versioning

import (
	"fmt"
	"strings"
)

// MigrationGuide represents a migration guide
type MigrationGuide struct {
	FromVersion string
	ToVersion   string
	Steps       []MigrationStep
}

// MigrationStep represents a single migration step
type MigrationStep struct {
	Title       string
	Description string
	Before      string
	After       string
	Endpoint    string
	Method      string
}

// MigrationGenerator generates migration guides
type MigrationGenerator struct{}

// NewMigrationGenerator creates a new migration generator
func NewMigrationGenerator() *MigrationGenerator {
	return &MigrationGenerator{}
}

// Generate creates a migration guide from a diff
func (g *MigrationGenerator) Generate(diff *Diff) *MigrationGuide {
	guide := &MigrationGuide{
		FromVersion: diff.OldVersion,
		ToVersion:   diff.NewVersion,
		Steps:       []MigrationStep{},
	}

	for _, breaking := range diff.Breaking {
		step := g.createMigrationStep(breaking)
		guide.Steps = append(guide.Steps, step)
	}

	return guide
}

func (g *MigrationGenerator) createMigrationStep(breaking BreakingChange) MigrationStep {
	step := MigrationStep{
		Description: breaking.Migration,
		Endpoint:    breaking.Path,
		Method:      breaking.Method,
	}
	title := func(prefix string) string {
		return fmt.Sprintf("%s: %s %s", prefix, breaking.Method, breaking.Path)
	}

	kind := breaking.BreakingType
	if kind == "" {
		kind = breakingTypeFromReason(breaking.Reason)
	}

	switch kind {
	case BreakingEndpointRemoved:
		step.Title = title("Handle removed endpoint")
		step.Before = fmt.Sprintf("// Old code using %s %s", breaking.Method, breaking.Path)
		step.After = "// Remove or replace with alternative endpoint"

	case BreakingRequiredAdded:
		step.Title = title("Add required field for")
		step.Before = "// Request without the new required field"
		step.After = "// Add the new required field to your request"

	case BreakingRequestBodyRequired:
		step.Title = title("Add required request body for")
		step.Before = "// Request without a body"
		step.After = "// Send the required request body"

	case BreakingRequestBodyRemoved:
		step.Title = title("Handle removed request body")
		step.Before = "// Request with a body"
		step.After = "// Request without a body"

	case BreakingParameterRemoved, BreakingParameterRequired:
		step.Title = title("Update parameters for")
		step.Before = "// Old parameter usage"
		step.After = "// Updated parameter usage"

	case BreakingResponseRemoved:
		step.Title = title("Handle removed response")

	case BreakingResponseBodyRemoved:
		step.Title = title("Handle removed response body")

	case BreakingResponseFieldRemoved:
		step.Title = title("Handle removed response field")

	case BreakingTypeChanged:
		step.Title = title("Update types for")

	default:
		step.Title = title("Update")
	}

	return step
}

// breakingTypeFromReason classifies a BreakingChange that has no
// BreakingType, such as one built by hand or stored by an older version.
func breakingTypeFromReason(reason string) BreakingChangeType {
	lower := strings.ToLower(reason)
	isParameter := strings.HasPrefix(lower, "parameter") || strings.HasPrefix(lower, "new required parameter")

	switch {
	case strings.Contains(lower, "type changed"):
		return BreakingTypeChanged
	case isParameter && strings.HasSuffix(lower, "removed"):
		return BreakingParameterRemoved
	case isParameter:
		return BreakingParameterRequired
	case lower == "request body removed":
		return BreakingRequestBodyRemoved
	case lower == "required request body added":
		return BreakingRequestBodyRequired
	case strings.HasPrefix(lower, "response code"):
		return BreakingResponseRemoved
	case strings.Contains(lower, "removed"):
		return BreakingEndpointRemoved
	case strings.Contains(lower, "required"):
		return BreakingRequiredAdded
	case strings.Contains(lower, "parameter"):
		return BreakingParameterRequired
	default:
		return ""
	}
}

// ToMarkdown converts migration guide to markdown
func (g *MigrationGuide) ToMarkdown() string {
	var sb strings.Builder

	sb.WriteString(fmt.Sprintf("# Migration Guide: %s → %s\n\n", g.FromVersion, g.ToVersion))

	if len(g.Steps) == 0 {
		sb.WriteString("No breaking changes. No migration required.\n")
		return sb.String()
	}

	sb.WriteString(fmt.Sprintf("This guide covers %d breaking change(s) that require updates.\n\n", len(g.Steps)))

	for i, step := range g.Steps {
		sb.WriteString(fmt.Sprintf("## %d. %s\n\n", i+1, step.Title))
		sb.WriteString(fmt.Sprintf("**Endpoint:** `%s %s`\n\n", step.Method, step.Endpoint))
		sb.WriteString(fmt.Sprintf("%s\n\n", step.Description))

		if step.Before != "" {
			sb.WriteString("**Before:**\n```\n")
			sb.WriteString(step.Before)
			sb.WriteString("\n```\n\n")
		}

		if step.After != "" {
			sb.WriteString("**After:**\n```\n")
			sb.WriteString(step.After)
			sb.WriteString("\n```\n\n")
		}
	}

	return sb.String()
}
