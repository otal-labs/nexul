package storage

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

// ownerRoles are the roles that may own a stack s: its own workspace's.
const ownerRoles = `(SELECT r.id, r.name FROM roles r JOIN projects pj ON pj.workspace_id = r.workspace_id WHERE pj.id = s.project_id)`

// passes is the condition a stack s meets to pass each scorecard rule, the same records ListStackCatalog reads; the
// runbook rule's placeholder binds the docs the caller may open, and its + keeps SQLite from trying each of them per stack.
var passes = map[deploy.ScorecardRule]string{
	deploy.RuleOwner: `EXISTS (SELECT 1 FROM stack_ownership o WHERE o.stack_id = s.id
		AND (o.owner_id <> '' OR o.owner_role_id IN (SELECT id FROM ` + ownerRoles + `)))`,
	deploy.RuleRunbook: `EXISTS (SELECT 1 FROM stack_runbooks r CROSS JOIN docs d ON d.id = r.doc_id WHERE r.stack_id = s.id
		AND d.project_id = s.project_id AND d.archived = 0 AND d.deleted_at IS NULL AND +r.doc_id IN (SELECT value FROM json_each(?)))`,
	deploy.RuleHealthCheck:  `EXISTS (SELECT 1 FROM stack_checks c WHERE c.stack_id = s.id AND c.enabled = 1)`,
	deploy.RuleCrashTickets: `s.crash_tickets = 1`,
	deploy.RuleErrorRate:    `s.error_rate_enabled = 1`,
	deploy.RuleBackups:      `EXISTS (SELECT 1 FROM backup_settings b WHERE b.enabled = 1)`,
	deploy.RuleStatusPage: `EXISTS (SELECT 1 FROM status_page_stacks p JOIN status_pages sp ON sp.project_id = p.project_id
		WHERE p.project_id = s.project_id AND p.stack_id = s.id AND sp.site <> '')`,
}

const (
	stackDown = `(EXISTS (SELECT 1 FROM service_outages so WHERE so.stack_id = s.id AND so.ended_at IS NULL)
		OR EXISTS (SELECT 1 FROM stack_checks c WHERE c.stack_id = s.id AND c.enabled = 1 AND c.failing_since IS NOT NULL))`
	stackDegraded = `(EXISTS (SELECT 1 FROM error_rate_episodes e WHERE e.stack_id = s.id AND e.ended_at IS NULL)
		OR EXISTS (SELECT 1 FROM degraded_episodes h WHERE h.stack_id = s.id AND h.ended_at IS NULL))`
)

var stackHealth = map[string]string{
	"down":     stackDown,
	"degraded": "NOT " + stackDown + " AND " + stackDegraded,
	"ok":       "NOT " + stackDown + " AND NOT " + stackDegraded,
}

func passClause(rule deploy.ScorecardRule, docs []string) (string, []any) {
	if rule == deploy.RuleRunbook {
		return passes[rule], []any{idsJSON(docs)}
	}
	return passes[rule], nil
}

// reachedStacks keeps the base stacks, or the branch copies whose base is gone, of f's project, else its workspace, else every one, that scope reaches.
func reachedStacks(f deploy.StackFilter, scope deploy.DeployScope) pageQuery {
	q := pageQuery{from: "stacks s", id: "s.id", order: "s.name, s.id"}
	kind := "s.derived_from = ''"
	if f.Orphaned {
		kind = "s.derived_from <> '' AND NOT EXISTS (SELECT 1 FROM stacks base WHERE base.id = s.derived_from)"
	}
	q.where(kind)
	if f.ProjectID != "" {
		q.where("s.project_id = ?", f.ProjectID)
	}
	if f.WorkspaceID != "" {
		q.where("s.project_id IN (SELECT id FROM projects WHERE workspace_id = ?)", f.WorkspaceID)
	}
	if !scope.All {
		cond, args := stackReachClause(scope)
		q.where(cond, args...)
	}
	return q
}

func filteredStacks(f deploy.StackFilter, scope deploy.DeployScope) pageQuery {
	q := reachedStacks(f, scope)
	if f.Query != "" {
		q.where(`(instr(lower(s.name), lower(?)) > 0 OR instr(lower(s.build_repo_owner || '/' || s.build_repo_name), lower(?)) > 0
			OR EXISTS (SELECT 1 FROM stack_ownership o LEFT JOIN users u ON u.id = o.owner_id LEFT JOIN `+ownerRoles+` ro ON ro.id = o.owner_role_id
				WHERE o.stack_id = s.id AND instr(lower(COALESCE(u.login, ro.name, '')), lower(?)) > 0))`, f.Query, f.Query, f.Query)
	}
	if f.Health != "" {
		q.where(stackHealth[f.Health])
	}
	if f.Failing != "" {
		cond, args := passClause(f.Failing, f.OpenDocs)
		q.where("NOT "+cond, args...)
	}
	return q
}

// Page reads one window of the base stacks f and scope keep, by name, and how many they keep in all.
func (r *StacksRepo) Page(ctx context.Context, f deploy.StackFilter, scope deploy.DeployScope, w paging.Window) ([]*deploy.Stack, int, error) {
	q := filteredStacks(f, scope)
	ids, total, err := q.page(ctx, r.db, w)
	if err != nil {
		return nil, 0, fmt.Errorf("page stacks: %w", err)
	}
	if len(ids) == 0 {
		return []*deploy.Stack{}, total, nil
	}
	rows, err := r.q.ListStacksByIDs(ctx, idsJSON(ids))
	if err != nil {
		return nil, 0, fmt.Errorf("page stacks: %w", err)
	}
	stacks, err := toStacks(r.encKey, rows)
	if err != nil {
		return nil, 0, err
	}
	return inOrder(ids, stacks, func(s *deploy.Stack) string { return s.ID }), total, nil
}

// CountPassing counts the stacks f and scope keep that pass every one of rules.
func (r *StacksRepo) CountPassing(ctx context.Context, f deploy.StackFilter, scope deploy.DeployScope, rules []deploy.ScorecardRule) (int, error) {
	q := filteredStacks(f, scope)
	for _, rule := range rules {
		cond, args := passClause(rule, f.OpenDocs)
		q.where(cond, args...)
	}
	n, err := q.count(ctx, r.db)
	if err != nil {
		return 0, fmt.Errorf("count stacks passing every rule: %w", err)
	}
	return n, nil
}

// linkedRunbooks starts from the links: a CROSS JOIN keeps SQLite from reading every doc of the project for each stack.
const linkedRunbooks = `stack_runbooks rb CROSS JOIN stacks s ON s.id = rb.stack_id CROSS JOIN docs d ON d.id = rb.doc_id`

// ReachedRunbooks is the live runbook docs linked to the stacks f and scope reach, by project; one row a project.
func (r *StacksRepo) ReachedRunbooks(ctx context.Context, f deploy.StackFilter, scope deploy.DeployScope) (map[string][]string, error) {
	q := reachedStacks(f, scope)
	q.where("d.project_id = s.project_id AND d.archived = 0 AND d.deleted_at IS NULL")
	rows, err := r.db.QueryContext(ctx, `SELECT s.project_id, json_group_array(DISTINCT rb.doc_id)
		FROM `+linkedRunbooks+q.clause()+` GROUP BY s.project_id`, q.args...)
	if err != nil {
		return nil, fmt.Errorf("read the runbooks of the stacks in reach: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err reports what a close would
	out := map[string][]string{}
	for rows.Next() {
		var project, docs string
		if err := rows.Scan(&project, &docs); err != nil {
			return nil, err
		}
		var ids []string
		if err := json.Unmarshal([]byte(docs), &ids); err != nil {
			return nil, fmt.Errorf("read the runbooks of project %s: %w", project, err)
		}
		out[project] = ids
	}
	return out, rows.Err()
}
