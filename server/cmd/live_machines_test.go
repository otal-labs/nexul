package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/runner"
)

// TestLiveFrames_MachinesCodesAndHosts: a machine changed, a code made or revoked and an automations host come or gone
// each leave one event, holding no code, and it reaches exactly the people whose lists show the thing.
func TestLiveFrames_MachinesCodesAndHosts(t *testing.T) {
	t.Parallel()
	c, db := newPrivacyCast(t)
	seedEdgeAndCore(t, db)
	_, err := c.svc.authSvc.UpdateInstanceURL(identitytest.OwnDevice(signedIn("u-bob")), "u-bob", "https://nexul.example.com")
	require.NoError(t, err)
	a := liveAudienceOf(c.svc)
	var answer struct {
		ID   string `json:"id"`
		Code string `json:"code"`
	}
	const owner, onEdge, member = "u-bob", "u-carol", "u-alice"
	for _, step := range []struct {
		name, method, path, token, body, topic string
		hear                                   []string
	}{
		{"a machine is renamed", http.MethodPatch, "/api/machines/m-edge", c.owner, `{"name":"edge-one"}`, runner.TopicMachineUpdated, []string{owner, onEdge}},
		{"commands on a machine are switched", http.MethodPut, "/api/machines/m-core/shell", c.owner, `{"enabled":true}`, runner.TopicMachineUpdated, []string{owner}},
		{"a runner's code is made", http.MethodPost, "/api/runners/enrollments", c.owner, `{"name":"build","machine":"edge-one"}`, runner.TopicEnrollmentsChanged, []string{owner, onEdge}},
		{"it is revoked", http.MethodDelete, "/api/runners/enrollments/{id}", c.owner, "", runner.TopicEnrollmentsChanged, []string{owner, onEdge}},
		{"a computer's code is made", http.MethodPost, "/api/pairing/computers/enrollments", aliceSession(t, c), `{"name":"laptop"}`, runner.TopicEnrollmentsChanged, []string{member}},
		{"a host's code is made", http.MethodPost, "/api/automation-hosts/enrollments", c.owner, `{"name":"jobs","machine":"edge-one"}`, "", nil},
		{"the host enrolls", http.MethodPost, "/api/automation-hosts/enroll", "", `{"code":"{code}","name":"jobs","os":"linux","arch":"amd64"}`, automations.TopicHostChanged, []string{owner, onEdge}},
		{"it is removed", http.MethodDelete, "/api/automation-hosts/{id}", c.owner, "", automations.TopicHostChanged, []string{owner, onEdge}},
	} {
		_, err := db.Exec(`DELETE FROM outbox`)
		require.NoError(t, err)
		fill := strings.NewReplacer("{id}", answer.ID, "{code}", answer.Code)
		rec := callAPI(t, c.h, step.method, fill.Replace(step.path), step.token, fill.Replace(step.body))
		require.Less(t, rec.Code, http.StatusBadRequest, "%s: %s", step.name, rec.Body.String())
		if rec.Body.Len() > 0 {
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &answer), step.name)
		}

		var payloads []string
		rows, err := db.Query(`SELECT payload FROM outbox WHERE topic IN (?, ?, ?)`, runner.TopicMachineUpdated, runner.TopicEnrollmentsChanged, automations.TopicHostChanged)
		require.NoError(t, err)
		for rows.Next() {
			var payload string
			require.NoError(t, rows.Scan(&payload))
			payloads = append(payloads, payload)
		}
		require.NoError(t, rows.Err())
		if step.topic == "" {
			assert.Empty(t, payloads, step.name)
			continue
		}
		require.Len(t, payloads, 1, step.name)
		if answer.Code != "" {
			assert.NotContains(t, payloads[0], answer.Code, step.name)
		}
		var heard []string
		for _, person := range []string{owner, onEdge, member} {
			if a.allows(as(person), step.topic, json.RawMessage(payloads[0])) {
				heard = append(heard, person)
			}
		}
		assert.Equal(t, step.hear, heard, step.name)
	}
}
