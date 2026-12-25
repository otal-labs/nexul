package integrations

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// What a scope opened until ADR 0599, for the tokens made before it. It is fixed: a route changed or added later is judged
// here by its path and method alone, as every route then was.

// scopeBefore names the routes whose scope was not their path's domain and method.
var scopeBefore = map[string]Scope{
	"GET /api/stacks/{id}/services/{name}/logs":                           Scope(permissions.StacksLogs),
	"POST /api/stacks/{id}/services/{name}/terminals":                     Scope(permissions.MachinesShell),
	"GET /api/instance/logs":                                              Scope(permissions.LogsRead),
	"POST /api/chat/channels":                                             Scope(permissions.ChannelsWrite),
	"POST /api/chat/voice-channels":                                       Scope(permissions.ChannelsWrite),
	"PATCH /api/chat/conversations/{id}":                                  Scope(permissions.ChannelsWrite),
	"DELETE /api/chat/conversations/{id}":                                 Scope(permissions.ChannelsDelete),
	"POST /api/chat/conversations/{id}/messages":                          Scope(permissions.ChannelsPost),
	"GET /api/conversations/{id}/botwebhooks":                             Scope(permissions.BotwebhookRead),
	"POST /api/conversations/{id}/botwebhooks":                            Scope(permissions.BotwebhookWrite),
	"PUT /api/docs/{id}/watchers/me":                                      Scope(permissions.DocsRead),
	"DELETE /api/docs/{id}/watchers/me":                                   Scope(permissions.DocsRead),
	"PUT /api/stacks/{id}/watchers/me":                                    Scope(permissions.StacksRead),
	"DELETE /api/stacks/{id}/watchers/me":                                 Scope(permissions.StacksRead),
	"POST /api/docs/{id}/lock":                                            Scope(permissions.DocsLock),
	"DELETE /api/docs/{id}/clarification/questions/{questionId}":          Scope(permissions.DocsWrite),
	"POST /api/docs/{id}/unlock":                                          Scope(permissions.DocsLock),
	"PUT /api/docs/folders/{id}/publication":                              Scope(permissions.DocsPublish),
	"DELETE /api/docs/folders/{id}/publication":                           Scope(permissions.DocsPublish),
	"POST /api/docs/{id}/share-links":                                     Scope(permissions.DocsPublish),
	"POST /api/docs/{id}/share-links/{linkId}/revoke":                     Scope(permissions.DocsPublish),
	"PUT /api/projects/{id}/status-page":                                  Scope(permissions.StacksPublish),
	"PUT /api/projects/{id}/intake-form":                                  Scope(permissions.TicketsPublish),
	"PUT /api/projects/{id}/feedback-board":                               Scope(permissions.TicketsPublish),
	"PUT /api/projects/{id}/feedback-board/requests/{request_id}":         Scope(permissions.TicketsPublish),
	"POST /api/projects/{id}/feedback-board/requests/{request_id}/ticket": Scope(permissions.TicketsPublish),
	"PUT /api/projects/{id}/status-page/incidents/{incident_id}":          Scope(permissions.StacksPublish),
	"DELETE /api/memories/interview-sources/{id}":                         Scope(permissions.MemoriesWrite),
	"DELETE /api/memories/interview-drafts/{id}":                          Scope(permissions.MemoriesWrite),
	"POST /api/plays/{id}/run":                                            Scope(permissions.PlaysRun),
	"POST /api/plays/queue":                                               Scope(permissions.PlaysRun),
	"GET /api/workspaces/{workspaceID}/members":                           Scope(permissions.MembersRead),
	"GET /api/workspaces/{workspaceID}/roles":                             Scope(permissions.RolesRead),
	"GET /api/workspaces/{workspaceID}/roles/{roleID}":                    Scope(permissions.RolesRead),
	"GET /api/machines":                                                   Scope(permissions.MachinesDeploy),
	"GET /api/runners":                                                    Scope(permissions.MachinesDeploy),
	"GET /api/runners/queue":                                              Scope(permissions.MachinesDeploy),
	"GET /api/runners/latest-version":                                     Scope(permissions.MachinesDeploy),
	"DELETE /api/runners/{id}":                                            Scope(permissions.MachinesWrite),
	"POST /api/runners/{id}/commands":                                     Scope(permissions.MachinesShell),
	"POST /api/runners/{id}/terminals":                                    Scope(permissions.MachinesShell),
	"GET /api/runners/commands/{jobID}":                                   Scope(permissions.MachinesShell),
	"POST /api/runners/commands/{jobID}/cancel":                           Scope(permissions.MachinesShell),
	"GET /api/machines/{id}/commands":                                     Scope(permissions.MachinesShell),
	"PUT /api/machines/{id}/shell":                                        Scope(permissions.MachinesShell),
}

var routesBefore = func() *http.ServeMux {
	mux := http.NewServeMux()
	for pattern := range scopeBefore {
		mux.Handle(pattern, http.NotFoundHandler())
	}
	return mux
}()

// openedBefore is the one scope that opened a route before ADR 0599, none for a route closed to every token.
func openedBefore(method, path string) []Scope {
	path, err := url.PathUnescape(strings.TrimSuffix(path, "/"))
	if err != nil {
		return nil
	}
	domain := gatewayPrefix(path)
	if domain == "" || exactDenylist[method+" "+path] {
		return nil
	}
	_, pattern := routesBefore.Handler(&http.Request{Method: method, URL: &url.URL{Path: path}})
	required, named := scopeBefore[pattern]
	if !named {
		required = Scope(domain + ":" + string(requiredAction(method)))
	}
	if !allScopes[required] {
		return nil
	}
	return []Scope{required}
}
