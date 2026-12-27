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
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/skills"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/toolservers"
)

// The rules below are practices/mcp.md sections 4 to 6, checked so they cannot drift.
// advertisedBudget caps the characters tools/list sends, which every session pays for; it sits just above today's
// size, so new text has to earn its place (ADR 0171, raised by ADR 0174, ADR 0179, ADR 0185, ADR 0186, which branding raised
// again, ADR 0189, ADR 0190, ADR 0191, ADR 0201, ADR 0207 and ADR 0209, which commands on machines raised again, ADR 0189 again for moving sign-ins, ADR 0217 for booking pages, ADR 0216 for the key auto-refresh switch, ADR 0220 for reviews, ADR 0221 for machine metrics, ADR 0224 for mail, and ADR 0226 for error tracking, ADR 0227 for notification destinations, and ADR 0228 for a play's toolset, ADR 0229 for the backups block, and ADR 0230 for runbooks, and ADR 0231 for sub-tickets, and ADR 0232 for shared notes on a meeting, and ADR 0233 for project exports, and ADR 0235 for doc feedback, and ADR 0238 for memory proposals, and ADR 0240 for stack checks, and ADR 0242 for caps on automatic runs, and ADR 0243 for inbound mail, and ADR 0247 for the what-shipped digest, and ADR 0252 for dry runs, and ADR 0254 for releases, and ADR 0255 for publishing doc folders, and ADR 0259 for the episode timeline, and ADR 0275 for cycles, and ADR 0276 for stack ownership, and ADR 0283 for secret scans, and ADR 0292 for scorecards, and ADR 0293 for play inputs, and ADR 0285 for trace steps, and ADR 0286 for doc comments, and ADR 0302 for an agent asking another member's agent, and ADR 0284 for failure labels and flakiness, and ADR 0299 for changes on trial, and ADR 0332 for automation code, and ADR 0356 for campaigns, and ADR 0391 for pipelines, 2,130, and ADR 0430 for visual checks, 335, and ADR 0410 for a play's cases, and ADR 0450 for the stacks file, 756, and ADR 0485 for teammates' sessions, 55, and ADR 0550 for matches by meaning, 230, and ADR 0540 for builds without a Dockerfile, 479, and ADR 0546 for image scans, 37, and ADR 0608 for running an automation by hand, 808, and ADR 0609 for a play's model, 1,377).
const advertisedBudget = 230_734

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
		assert.False(t, strings.HasPrefix(tool.Name, toolservers.AgentPrefix), "%s would shadow, or be shadowed by, an outside server's tool", tool.Name)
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

// byHand are the arguments whose description ties them to another without a rule: the tool refuses the rest itself, or what
// goes with them hangs on a value, such as a gateway's kind, or the words only say what the argument changes.
var byHand = map[string][]string{
	"attachment_create":           {"doc_id"},
	"botwebhook_list":             {"deleted"},
	"computer_project_create":     {"name", "repository"},
	"computer_setup_run":          {"forget", "model", "models", "provider", "providers", "skills_only", "stop"},
	"computer_setup_update":       {"skills", "skills_version"},
	"conversation_create":         {"member_ids"},
	"conversation_update":         {"member_ids"},
	"doc_create":                  {"folder_id"},
	"doc_list":                    {"include_archived", "trash"},
	"doc_update":                  {"revert_to_version"},
	"gateway_create":              {"server_address"},
	"host_delete":                 {"id"},
	"import_run":                  {"from"},
	"meeting_list":                {"to"},
	"memory_create":               {"kind"},
	"memory_update":               {"update_sources"},
	"mention_search":              {"workspace_id"},
	"permission_overwrite_update": {"grant"},
	"pipeline_list":               {"ticket_id"},
	"play_list":                   {"project_id", "stage"},
	"play_update":                 {"add_auto_plays", "revert_to_version"},
	"role_update":                 {"workspace_id"},
	"stack_create":                {"strategy"},
	"stack_update":                {"build_machine"},
	"template_update":             {"key"},
	"ticket_create":               {"tickets"},
	"ticket_test_report":          {"actual"},
	"ticket_update":               {"expected_revision", "ids", "revert_to_version"},
	"trail_list":                  {"play_id"},
	"workspace_update":            {"export_id", "export_project_id"},
}

var tiedTo = regexp.MustCompile(`(?i)\b(?:with|without|needs|either|or)(?: an?| the)? ([a-z][a-z0-9_]*)`)

// TestSurface_ATiedArgumentIsHeldToWhatItSays: a description that says an argument goes alone, instead of or with another
// is a promise, and a tool that takes the call anyway leaves one of the two out without saying so.
func TestSurface_ATiedArgumentIsHeldToWhatItSays(t *testing.T) {
	for _, tool := range surface() {
		ruled := map[string]bool{}
		for _, r := range tool.Rules {
			for _, name := range slices.Concat([]string{r.Arg}, r.Only, r.Needs) {
				ruled[name] = true
			}
		}
		for name, p := range tool.InputSchema.Properties {
			text := strings.ReplaceAll(p.Description, "instead of", "")
			tied := regexp.MustCompile(`(?i)\b(instead|alone)\b`).MatchString(text)
			for _, m := range tiedTo.FindAllStringSubmatch(text, -1) {
				tied = tied || m[1] != name && tool.InputSchema.Properties[m[1]] != nil
			}
			listed := slices.Contains(byHand[tool.Name], name)
			assert.False(t, tied && !ruled[name] && !listed, "%s: %s is described as going alone or with another argument: say so with "+
				"mcptool.Only or mcptool.Needs in its With, or list it in byHand once the tool refuses the rest itself", tool.Name, name)
			assert.False(t, listed && (!tied || ruled[name]), "%s: %s no longer belongs in byHand", tool.Name, name)
		}
	}
}

// TestTools_RefuseACallTheyWouldDoOnlyPartOf: each of these calls once answered as if the argument it left out had never
// been sent. The rules refuse them before any use-case runs, so no service stands behind the tools here.
func TestTools_RefuseACallTheyWouldDoOnlyPartOf(t *testing.T) {
	byName := map[string]mcptool.Tool{}
	for _, tool := range surface() {
		byName[tool.Name] = tool
	}
	for _, tt := range []struct{ tool, args, says string }{
		{"meeting_update", `{"id":"m","scope":"this","title":"x"}`, "scope needs slot"},
		{"computer_pair", `{"id":"c","restart":true,"plays_off":false}`, "Leave out plays_off"},
		{"error_group_update", `{"id":"g","status":"resolved","stack_id":"s","tracking":false}`, "goes only with"},
		{"doc_update", `{"id":"d","no_gaps":true,"body":"x","locked":false}`, "Leave out locked"},
		{"memory_update", `{"id":"m","revert_to_version":1,"expected_version":3}`, "Leave out expected_version"},
		{"memory_create", `{"project_id":"p","title":"t","evidence":"a log line"}`, "evidence needs proposed_from_ticket"},
		{"ticket_create", `{"project_id":"p","message_id":"m","priority":"high"}`, "Leave out priority"},
		{"ticket_create", `{"project_id":"p","title":"t","quote":"q"}`, "quote needs feedback"},
		{"message_post", `{"ticket_id":"t","body":"x","ask":"u","file":{"markdown":"y"}}`, "Leave out file"},
		{"message_post", `{"ticket_id":"t","body":"x","ask":"u","diff_line":"acme/app#7@abc1234:12:a.ts"}`, "Leave out diff_line"},
		{"play_run", `{"play_id":"p","target_type":"ticket","target_id":"t","attempts":2,"decisions_check":true}`, "decisions_check goes alone"},
		{"stack_create", `{"machine":"m","template":"adminer","name":"db","deploy":true,"ref":"main"}`, "Leave out ref"},
		{"stack_deploy", `{"id":"s","ref":"main","image":"x:1"}`, "ref goes alone"},
		{"stack_sync", `{"project_id":"p","export":true,"apply":"d"}`, "export goes alone"},
		{"gateway_create", `{"kind":"proxy","machine":"m","instance_domain":"nexul.example.com","stack_name":"edge"}`, "Leave out stack_name"},
		{"release_update", `{"id":"r","project_id":"p","name":"2.4"}`, "Leave out id"},
		{"stack_list", `{"templates":true,"failing":"runbook"}`, "Leave out failing"},
		{"trail_list", `{"queue":true,"target_type":"ticket","target_id":"t","play_id":"p"}`, "Leave out play_id"},
		{"machine_list", `{"metrics":{}}`, "metrics needs id"},
		{"dns_tunnel_list", `{"verify":true}`, "verify needs id"},
		{"notification_list", `{"workspace_id":"w","destinations":true,"unread_only":true}`, "Leave out unread_only"},
	} {
		_, err := byName[tt.tool].Call(t.Context(), json.RawMessage(tt.args))
		require.ErrorIs(t, err, apperrs.ErrInvalid, "%s %s", tt.tool, tt.args)
		assert.ErrorContains(t, err, tt.says, tt.tool)
	}
}
