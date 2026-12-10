package mcp

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/agent"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/skills"
	"github.com/otal-labs/nexul/internal/plays"
)

// The rules below are practices/mcp.md sections 4 to 6, checked so they cannot drift.
// advertisedBudget caps the characters tools/list sends, which every session pays for; it sits just above today's
// size, so new text has to earn its place (ADR 0171, raised by ADR 0174, ADR 0179, ADR 0185, ADR 0186, which branding raised
// again, ADR 0189, ADR 0190, ADR 0191, ADR 0201, ADR 0207 and ADR 0209, which commands on machines raised again, ADR 0189 again for moving sign-ins, ADR 0217 for booking pages, ADR 0216 for the key auto-refresh switch, ADR 0220 for reviews, ADR 0221 for machine metrics, ADR 0224 for mail, and ADR 0226 for error tracking, and ADR 0227 for notification destinations).
const advertisedBudget = 210_500

var (
	toolName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,51}$`)
	verbs    = []string{
		"list", "get", "create", "update", "delete",
		"deploy", "cancel", "run", "upgrade", "scan", "discover", "import", "replay", "search", "post", "pair", "report",
	}
	// A snake_case word ending in a known verb reads as a tool name wherever it appears in text agents read.
	toolWord = regexp.MustCompile(`\b[a-z]+(?:_[a-z]+)*_(?:` + strings.Join(verbs, "|") + `)\b`)
)

func surface() []mcptool.Tool {
	return registryTools(RegistryOptions{})
}

func TestSurface_AdvertisedToolsStayInsideTheSizeBudget(t *testing.T) {
	size := 0
	for _, tool := range surface() {
		b, err := json.Marshal(sdkTool(tool))
		require.NoError(t, err)
		size += len(b)
	}
	assert.Less(t, size, advertisedBudget)
}

func TestSurface_NamesAreObjectVerbAndUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, tool := range surface() {
		assert.Regexp(t, toolName, tool.Name)
		assert.False(t, seen[tool.Name], "duplicate tool %s", tool.Name)
		seen[tool.Name] = true
		verb := tool.Name[strings.LastIndex(tool.Name, "_")+1:]
		assert.Contains(t, verbs, verb, "%s does not end in a known verb", tool.Name)
	}
}

func TestSurface_EveryToolIsDescribed(t *testing.T) {
	for _, tool := range surface() {
		t.Run(tool.Name, func(t *testing.T) {
			assert.NotEmpty(t, tool.Title)
			assert.GreaterOrEqual(t, sentences(tool.Description), 3, "a description is a contract of at least three sentences")
			require.NotNil(t, tool.InputSchema)
			assert.Equal(t, "object", tool.InputSchema.Type)
			for _, path := range undescribed(tool.InputSchema, "") {
				t.Errorf("parameter %s has no description", path)
			}
		})
	}
}

func TestSurface_ReadShapedToolsAreReadOnly(t *testing.T) {
	for _, tool := range surface() {
		if strings.HasSuffix(tool.Name, "_list") || strings.HasSuffix(tool.Name, "_get") || strings.HasSuffix(tool.Name, "_search") {
			assert.True(t, tool.Hints.ReadOnly, "%s reads, so it is ReadOnly", tool.Name)
		}
	}
}

func TestSurface_TextsAgentsReadNameOnlyRegisteredTools(t *testing.T) {
	registered := map[string]bool{}
	for _, tool := range surface() {
		registered[tool.Name] = true
	}
	texts := map[string]string{"server instructions": instructions, "nexul-memory skill": skills.NexulMemory.Content, "nexul-triage skill": skills.NexulTriage.Content}
	for _, p := range workflowPrompts() {
		args := map[string]string{}
		for _, a := range p.args {
			args[a.name] = "x"
		}
		texts["prompt "+p.name] = p.render(args)
	}
	for i, text := range plays.DefaultInstructions() {
		texts["built-in play text "+string(rune('a'+i))] = text
	}
	for i, text := range agent.PromptTexts() {
		texts["agent prompt text "+string(rune('a'+i))] = text
	}
	for _, tool := range surface() {
		texts["description of "+tool.Name] = tool.Description
	}
	for source, text := range texts {
		// The triage skill names its issue form's file, which ends in a tool verb.
		for _, name := range toolWord.FindAllString(strings.ReplaceAll(text, "triage_report.yml", ""), -1) {
			assert.True(t, registered[name], "%s names %s, which is not a tool", source, name)
		}
	}
}

func TestSurface_DocAndMemoryCreatePointAtEachOther(t *testing.T) {
	descriptions := map[string]string{}
	for _, tool := range surface() {
		descriptions[tool.Name] = tool.Description
	}
	assert.Contains(t, descriptions["doc_create"], "memory_create", "technical guidance goes to a memory")
	assert.Contains(t, descriptions["memory_create"], "doc_create", "requirements go to a doc")
	assert.Contains(t, skills.NexulMemory.Content, "doc_create", "the skill routes requirements to a doc")
	assert.Contains(t, skills.NexulMemory.Content, "memory_create")
}

func TestSurface_InstructionsAndSkillSayABrowserDoesNotShareTheSignIn(t *testing.T) {
	assert.Contains(t, instructions, "A browser does not share that sign-in")
	assert.Contains(t, skills.NexulMemory.Content, "a browser you drive does not share it")
}

func sentences(text string) int {
	n := strings.Count(text, ". ") + strings.Count(text, "? ")
	if strings.HasSuffix(strings.TrimSpace(text), ".") {
		n++
	}
	return n
}

// undescribed walks a schema's properties, array items included, and returns the paths with no description.
func undescribed(s *jsonschema.Schema, prefix string) []string {
	var out []string
	names := make([]string, 0, len(s.Properties))
	for name := range s.Properties {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		prop := s.Properties[name]
		path := prefix + name
		if prop.Description == "" {
			out = append(out, path)
		}
		out = append(out, undescribed(prop, path+".")...)
		if prop.Items != nil {
			out = append(out, undescribed(prop.Items, path+"[].")...)
		}
	}
	return out
}

func TestInstructions_StayUnderTheCap(t *testing.T) {
	assert.LessOrEqual(t, len(instructions), 2048, "practices/mcp.md section 9: clients show them at session start")
}
