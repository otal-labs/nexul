// Package eventcatalog aggregates every domain's published topics and serves their published schemas (ADR 0137).
package eventcatalog

import (
	"maps"
	"slices"

	"github.com/otal-labs/nexul/ee/auditlog"
	"github.com/otal-labs/nexul/ee/branding"
	"github.com/otal-labs/nexul/ee/license"
	"github.com/otal-labs/nexul/ee/sso"
	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/attachments"
	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/backups"
	"github.com/otal-labs/nexul/internal/botwebhook"
	"github.com/otal-labs/nexul/internal/calendar"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/codereview"
	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/crashintake"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/dns"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/email"
	"github.com/otal-labs/nexul/internal/exports"
	"github.com/otal-labs/nexul/internal/githosts"
	"github.com/otal-labs/nexul/internal/gitprovider"
	"github.com/otal-labs/nexul/internal/imports"
	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/issuesync"
	"github.com/otal-labs/nexul/internal/memories"
	"github.com/otal-labs/nexul/internal/newservice"
	"github.com/otal-labs/nexul/internal/pairing"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/platform/secretref"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/plays/traces"
	"github.com/otal-labs/nexul/internal/repository"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/runner"
	"github.com/otal-labs/nexul/internal/searchindex"
	"github.com/otal-labs/nexul/internal/secretscan"
	"github.com/otal-labs/nexul/internal/stacksync"
	"github.com/otal-labs/nexul/internal/templates"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/toolservers"
	"github.com/otal-labs/nexul/internal/topology"
	"github.com/otal-labs/nexul/internal/transcripts"
	"github.com/otal-labs/nexul/internal/voice"
	"github.com/otal-labs/nexul/internal/welcome"
	"github.com/otal-labs/nexul/internal/workspace"
)

// Schemas returns each published topic's JSON Schema text; make event-schemas generates them from the payload types.
func Schemas() map[string]string {
	return maps.Clone(published)
}

// AllTopics returns every published topic, deduplicated and sorted; some topics are declared by more than one domain.
func AllTopics() []string {
	var all []string
	for _, t := range declared() {
		all = append(all, t.Name)
	}
	slices.Sort(all)
	return slices.Compact(all)
}

// declared lists every domain's topic declarations in a fixed order, so a merged schema always comes out the same.
func declared() []eventbus.Topic {
	var all []eventbus.Topic
	for _, topics := range [][]eventbus.Topic{
		docs.Topics(),
		attachments.Topics(),
		auth.Topics(),
		memories.Topics(),
		toolservers.Topics(),
		tickets.Topics(),
		issuesync.Topics(),
		deploy.Topics(),
		crashintake.Topics(),
		runner.Topics(),
		license.Topics(),
		backups.Topics(),
		searchindex.Topics(),
		sso.Topics(),
		branding.Topics(),
		auditlog.Topics(),
		secretref.Topics(),
		codereview.Topics(),
		dns.Topics(),
		githosts.Topics(),
		gitprovider.Topics(),
		topology.Topics(),
		transcripts.Topics(),
		voice.Topics(),
		tenancy.Topics(),
		chat.Topics(),
		botwebhook.Topics(),
		imports.Topics(),
		exports.Topics(),
		calendar.Topics(),
		workspace.Topics(),
		plays.Topics(),
		pairing.Topics(),
		roles.Topics(),
		access.Topics(),
		templates.Topics(),
		repository.Topics(),
		welcome.Topics(),
		email.Topics(),
		secretscan.Topics(),
		stacksync.Topics(),
		automations.Topics(),
		newservice.Topics(),
		integrations.Topics(),
		connectors.Topics(),
		deadletter.Topics(),
		traces.Topics(),
	} {
		all = append(all, topics...)
	}
	return all
}
