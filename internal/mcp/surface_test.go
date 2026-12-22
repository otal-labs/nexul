package mcp

import (
	"context"
	"encoding/json"
	"net/http/httptest"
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
// again, ADR 0189, ADR 0190, ADR 0191, ADR 0201, ADR 0207 and ADR 0209, which commands on machines raised again, ADR 0189 again for moving sign-ins, ADR 0217 for booking pages, ADR 0216 for the key auto-refresh switch, ADR 0220 for reviews, ADR 0221 for machine metrics, ADR 0224 for mail, and ADR 0226 for error tracking, ADR 0227 for notification destinations, and ADR 0228 for a play's toolset, ADR 0229 for the backups block, and ADR 0230 for runbooks, and ADR 0231 for sub-tickets, and ADR 0232 for shared notes on a meeting, and ADR 0233 for project exports, and ADR 0235 for doc feedback, and ADR 0238 for memory proposals, and ADR 0240 for stack checks, and ADR 0242 for caps on automatic runs, and ADR 0243 for inbound mail, and ADR 0247 for the what-shipped digest, and ADR 0252 for dry runs, and ADR 0254 for releases, and ADR 0255 for publishing doc folders, and ADR 0259 for the episode timeline, and ADR 0275 for cycles, and ADR 0276 for stack ownership, and ADR 0283 for secret scans, and ADR 0292 for scorecards, and ADR 0293 for play inputs, and ADR 0285 for trace steps, and ADR 0286 for doc comments, and ADR 0302 for an agent asking another member's agent, and ADR 0284 for failure labels and flakiness, and ADR 0299 for changes on trial, and ADR 0332 for automation code, and ADR 0356 for campaigns, and ADR 0391 for pipelines, 2,130, and ADR 0430 for visual checks, 335, and ADR 0410 for a play's cases, and ADR 0450 for the stacks file, 756).
const advertisedBudget = 227_748

var (
	toolName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,51}$`)
	verbs    = []string{
		"list", "get", "create", "update", "delete",
		"deploy", "cancel", "run", "upgrade", "scan", "discover", "import", "replay", "search", "post", "pair", "report", "sync",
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

// listedSize is what tools/list sends a caller held to toolset: its tools and their characters.
func listedSize(t *testing.T, toolset mcptool.Toolset) (tools, chars int) {
	t.Helper()
	h := server{tools: surface(), instructions: instructions}.handler(func(context.Context) (string, error) { return testInstanceURL, nil })
	srv := httptest.NewServer(asToolset(string(toolset), h))
	t.Cleanup(srv.Close)
	res, err := connect(t, srv.URL+"/mcp", revisions[0]).ListTools(t.Context(), nil)
	require.NoError(t, err)
	b, err := json.Marshal(res.Tools)
	require.NoError(t, err)
	return len(res.Tools), len(b)
}

// A narrowed play run pays for about a quarter of the tool list a full one does (read only 43 tools and 53,348
// characters, tickets and docs 29 and 49,456, against 121 and 210,653 when written); a toolset that widens, or a
// server that stops narrowing, fails here (ADR 0228).
func TestSurface_ANarrowedToolsetSendsAFractionOfTheToolList(t *testing.T) {
	fullTools, fullChars := listedSize(t, mcptool.ToolsetFull)
	for _, toolset := range []mcptool.Toolset{mcptool.ToolsetReadOnly, mcptool.ToolsetTicketsDocs} {
		tools, chars := listedSize(t, toolset)
		t.Logf("%s: %d tools, %d characters (full: %d tools, %d characters)", toolset, tools, chars, fullTools, fullChars)
		assert.Less(t, tools*100, fullTools*40, "%s lists at most 40%% of the tools", toolset)
		assert.Less(t, chars*100, fullChars*30, "%s sends at most 30%% of the characters", toolset)
	}
}

// Every run's prompt opens by telling the agent to call a tool and stop if it fails, so a toolset that leaves that tool
// out ends each of its runs at the first step: Triage did exactly that on its first run on a real computer.
func TestSurface_EveryToolsetServesTheToolsThePromptOpensWith(t *testing.T) {
	named := regexp.MustCompile(`[a-z]+(?:_[a-z]+)+`).FindAllString(agent.DefaultIntro, -1)
	byName := map[string]mcptool.Tool{}
	for _, tool := range surface() {
		byName[tool.Name] = tool
	}
	checked := 0
	for _, name := range named {
		tool, ok := byName[name]
		if !ok {
			continue
		}
		checked++
		for _, toolset := range mcptool.Toolsets {
			assert.True(t, toolset.Allows(tool), "%s does not serve %s, which the intro tells every run to call first", toolset, name)
		}
	}
	assert.Positive(t, checked, "the intro names no tool, so this test checks nothing")
	for name, tool := range byName {
		if strings.HasPrefix(name, "account_") && name != "account_get" {
			assert.False(t, mcptool.ToolsetTicketsDocs.Allows(tool), "%s stays out of Tickets and docs", name)
		}
	}
}

// A narrowed run never gets a tool that hands out a credential, such as a bot's webhook URL, which would outlive its own
// revoked token (ADR 0228).
func TestSurface_NoNarrowedToolsetServesACredential(t *testing.T) {
	for _, toolset := range mcptool.Toolsets {
		if !toolset.Narrowed() {
			continue
		}
		for _, tool := range surface() {
			assert.False(t, tool.Hints.MintsCredential && toolset.Allows(tool), "%s serves %s", toolset, tool.Name)
		}
	}
}
