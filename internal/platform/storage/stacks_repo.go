package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/redact"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ deploy.StackRepo = (*StacksRepo)(nil)

// StacksRepo persists stacks.
type StacksRepo struct {
	db     *sql.DB
	w      *Serializer
	q      *sqlcgen.Queries
	encKey []byte
	// hot runs the stack list every stack page, topology view and stack_list reads as a prepared statement.
	hot *sqlcgen.Queries
}

func (r *StacksRepo) Create(ctx context.Context, stack *deploy.Stack, evts ...eventbus.OutboxEvent) error {
	return r.CreateWith(ctx, stack, nil, evts...)
}

func (r *StacksRepo) CreateWith(ctx context.Context, stack *deploy.Stack, containers []deploy.Container, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := insertStack(ctx, q, r.encKey, stack); err != nil {
			return err
		}
		for i := range containers {
			if err := q.CreateContainer(ctx, toCreateContainerParams(&containers[i])); err != nil {
				return fmt.Errorf("insert service %s of stack %s: %w", containers[i].Name, stack.Name, classifyWriteErr(err))
			}
		}
		return enqueueServicesOutbox(ctx, tx, evts)
	})
}

func (r *StacksRepo) GetByID(ctx context.Context, id string) (*deploy.Stack, error) {
	row, err := r.q.GetStack(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get stack %s: %w", id, notFoundIfNoRows(err))
	}
	return toStack(r.encKey, row)
}

func (r *StacksRepo) ListByIDs(ctx context.Context, ids []string) ([]*deploy.Stack, error) {
	rows, err := r.q.ListStacksByIDs(ctx, idsJSON(ids))
	if err != nil {
		return nil, fmt.Errorf("list %d stacks: %w", len(ids), err)
	}
	return toStacks(r.encKey, rows)
}

func (r *StacksRepo) GetBySlugAndMachine(ctx context.Context, slug, machine string) (*deploy.Stack, error) {
	row, err := r.q.GetStackBySlugAndMachine(ctx, sqlcgen.GetStackBySlugAndMachineParams{Slug: slug, Machine: machine})
	if err != nil {
		return nil, fmt.Errorf("get stack %s on %s: %w", slug, machine, notFoundIfNoRows(err))
	}
	return toStack(r.encKey, row)
}

// ListByName lists every stack with this name, oldest first: a name repeats across machines.
func (r *StacksRepo) ListByName(ctx context.Context, name string) ([]*deploy.Stack, error) {
	rows, err := r.q.ListStacksByName(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("list stacks named %s: %w", name, err)
	}
	return toStacks(r.encKey, rows)
}

func (r *StacksRepo) ListByProject(ctx context.Context, projectID string) ([]*deploy.Stack, error) {
	rows, err := r.q.ListStacksByProject(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list stacks for project %s: %w", projectID, err)
	}
	return toStacks(r.encKey, rows)
}

// ListByWorkspace lists the stacks of a workspace's projects; the instance's own stacks belong to none.
func (r *StacksRepo) ListByWorkspace(ctx context.Context, workspaceID string) ([]*deploy.Stack, error) {
	rows, err := r.q.ListStacksByWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list stacks for workspace %s: %w", workspaceID, err)
	}
	return toStacks(r.encKey, rows)
}

// ListReached lists the base stacks of a project, a workspace, or every one, that scope keeps, filtered in SQL.
func (r *StacksRepo) ListReached(ctx context.Context, projectID, workspaceID string, scope deploy.DeployScope) ([]*deploy.Stack, error) {
	rows, err := r.hot.ListReachedStacks(ctx, sqlcgen.ListReachedStacksParams{
		ProjectID: projectID, WorkspaceID: workspaceID, AllStacks: boolToInt(scope.All), Anywhere: boolToInt(scope.Anywhere),
		ProjectIds: idsJSON(scope.ProjectIDs), Denied: idsJSON(scope.Denied), Allowed: idsJSON(scope.Allowed), Machines: idsJSON(scope.Machines), AllMachines: boolToInt(scope.AllMachines),
	})
	if err != nil {
		return nil, fmt.Errorf("list stacks: %w", err)
	}
	return toStacks(r.encKey, rows)
}

// RuleScope returns where a stack's rules are read, for access: its project and workspace, empty for an instance stack,
// and the base a branch deployment follows; ErrNotFound for an unknown stack.
func (r *StacksRepo) RuleScope(ctx context.Context, id string) (access.StackScope, error) {
	row, err := r.q.GetStackRuleScope(ctx, id)
	if err != nil {
		return access.StackScope{}, fmt.Errorf("scope of stack %s: %w", id, notFoundIfNoRows(err))
	}
	return access.StackScope{WorkspaceID: row.WorkspaceID, ProjectID: row.ProjectID, BaseID: row.DerivedFrom, Machine: row.Machine}, nil
}

// ListByBuildRepo returns every base stack of a live workspace whose build source references this repository, for the push
// consumer; none of another workspace than the one the repository is attached in now.
func (r *StacksRepo) ListByBuildRepo(ctx context.Context, owner, name string) ([]*deploy.Stack, error) {
	rows, err := r.q.ListStacksByBuildRepo(ctx, sqlcgen.ListStacksByBuildRepoParams{BuildRepoOwner: owner, BuildRepoName: name})
	if err != nil {
		return nil, fmt.Errorf("list stacks for repo %s/%s: %w", owner, name, err)
	}
	return toStacks(r.encKey, rows)
}

// ListWithErrorRate lists the stacks whose error-rate rule is switched on.
func (r *StacksRepo) ListWithErrorRate(ctx context.Context) ([]*deploy.Stack, error) {
	rows, err := r.q.ListStacksWithErrorRate(ctx)
	if err != nil {
		return nil, fmt.Errorf("list stacks with an error-rate rule: %w", err)
	}
	return toStacks(r.encKey, rows)
}

// ListByDerivedFrom returns a base stack's branch deployments, oldest first.
func (r *StacksRepo) ListByDerivedFrom(ctx context.Context, baseStackID string) ([]*deploy.Stack, error) {
	rows, err := r.q.ListStacksByDerivedFrom(ctx, baseStackID)
	if err != nil {
		return nil, fmt.Errorf("list branch deployments for %s: %w", baseStackID, err)
	}
	return toStacks(r.encKey, rows)
}

func (r *StacksRepo) Update(ctx context.Context, stack *deploy.Stack, evts ...eventbus.OutboxEvent) error {
	env, rules, err := sealStackSecrets(r.encKey, stack)
	if err != nil {
		return err
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := errors.Join(forgetTicketsOfMoved(ctx, r.q.WithTx(tx), stack), keepLost(ctx, r.q.WithTx(tx), stack, &env, &rules)); err != nil {
			return err
		}
		n, err := r.q.WithTx(tx).UpdateStack(ctx, sqlcgen.UpdateStackParams{
			ProjectID: nullStringOrNil(stack.ProjectID), Name: stack.Name, Slug: stack.Slug, Machine: stack.Machine,
			Strategy: string(stack.Strategy), ComposePath: stack.ComposePath,
			Env: env, DockerNetwork: stack.DockerNetwork, Ports: portsJSON(stack.Ports), Mounts: portsJSON(stack.Mounts), Command: portsJSON(stack.Command),
			BuildRepoOwner: buildOwner(stack), BuildRepoName: buildName(stack), BuildBranch: buildBranch(stack), BuildDockerfile: buildDockerfile(stack), BuildComposePath: buildComposePath(stack),
			BranchDeployRules: rules, DerivedFrom: stack.DerivedFrom, Branch: stack.Branch,
			Managed: boolToInt(stack.Managed), CrashTickets: boolToInt(stack.CrashTickets),
			ErrorRateEnabled: boolToInt(stack.ErrorRate.Enabled), ErrorRatePercent: stack.ErrorRate.Percent,
			ErrorRateMinutes: int64(stack.ErrorRate.Minutes), ErrorRateMinRequests: int64(stack.ErrorRate.MinRequests),
			CrashNoticeConversationID: stack.CrashNoticeConversationID, CrashNoticeBotID: stack.CrashNoticeBotID,
			Template: stack.Template, ComposeFile: stack.ComposeFile, BuildMachine: stack.BuildMachine, ContainersMachine: stack.ContainersMachine, BuildRailpack: buildRailpack(stack),
			UpdatedAt: stack.UpdatedAt.Unix(), ID: stack.ID,
		})
		if err != nil {
			return fmt.Errorf("update stack %s: %w", stack.ID, classifyWriteErr(err))
		}
		if n == 0 {
			return fmt.Errorf("update stack %s: %w", stack.ID, apperrs.ErrNotFound)
		}
		moved := sqlcgen.DeleteStackCredentialOfMovedParams{StackID: stack.ID, ProjectID: nullStringOrNil(stack.ProjectID)}
		if err := r.q.WithTx(tx).DeleteStackCredentialOfMoved(ctx, moved); err != nil {
			return fmt.Errorf("end the nexul access of moved stack %s: %w", stack.ID, err)
		}
		return enqueueServicesOutbox(ctx, tx, evts)
	})
}

func forgetTicketsOfMoved(ctx context.Context, q *sqlcgen.Queries, stack *deploy.Stack) error {
	projectID := nullStringOrNil(stack.ProjectID)
	err := q.ForgetCrashTicketsOfMovedStack(ctx, sqlcgen.ForgetCrashTicketsOfMovedStackParams{StackID: stack.ID, ProjectID: projectID})
	if err == nil {
		err = q.ForgetCampaignTicketsOfMovedStack(ctx, sqlcgen.ForgetCampaignTicketsOfMovedStackParams{StackID: stack.ID, ProjectID: projectID})
	}
	if err == nil {
		err = q.ForgetErrorTicketsOfMovedStack(ctx, sqlcgen.ForgetErrorTicketsOfMovedStackParams{StackID: stack.ID, ProjectID: projectID})
	}
	if err != nil {
		return fmt.Errorf("forget the tickets of moved stack %s: %w", stack.ID, err)
	}
	return nil
}

func (r *StacksRepo) SetRequireLogin(ctx context.Context, ids []string, on bool) (changed []string, err error) {
	err = r.w.WithTx(ctx, r.db, func(tx *sql.Tx) (err error) {
		if changed, err = r.q.WithTx(tx).SetStacksRequireLogin(ctx, sqlcgen.SetStacksRequireLoginParams{RequireLogin: boolToInt(on), Ids: idsJSON(ids)}); err != nil {
			return fmt.Errorf("set the sign-in of %d stacks: %w", len(ids), classifyWriteErr(err))
		}
		return nil
	})
	return changed, err
}

// SetSecretsChanged keeps the notice apart from Update, so editing a stack never clears or brings one back.
func (r *StacksRepo) SetSecretsChanged(ctx context.Context, id string, names []string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).SetStackSecretsChanged(ctx, sqlcgen.SetStackSecretsChangedParams{SecretsChanged: portsJSON(names), ID: id})
		if err := affectedOne(n, err, "set secrets changed on stack %s", id); err != nil {
			return err
		}
		return enqueueServicesOutbox(ctx, tx, evts)
	})
}

func (r *StacksRepo) Delete(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.DeleteStack(ctx, id)
		if err := affectedOne(n, err, "delete stack %s", id); err != nil {
			return err
		}
		if err := q.DeleteStackRules(ctx, id); err != nil {
			return fmt.Errorf("delete the rules of stack %s: %w", id, err)
		}
		return enqueueServicesOutbox(ctx, tx, evts)
	})
}

func insertStack(ctx context.Context, q *sqlcgen.Queries, encKey []byte, stack *deploy.Stack) error {
	env, rules, err := sealStackSecrets(encKey, stack)
	if err != nil {
		return err
	}
	err = q.CreateStack(ctx, sqlcgen.CreateStackParams{
		ID: stack.ID, ProjectID: nullStringOrNil(stack.ProjectID), Name: stack.Name, Slug: stack.Slug, Machine: stack.Machine,
		Strategy: string(stack.Strategy), ComposePath: stack.ComposePath,
		Env: env, DockerNetwork: stack.DockerNetwork, Ports: portsJSON(stack.Ports), Mounts: portsJSON(stack.Mounts), Command: portsJSON(stack.Command),
		BuildRepoOwner: buildOwner(stack), BuildRepoName: buildName(stack), BuildBranch: buildBranch(stack), BuildDockerfile: buildDockerfile(stack), BuildComposePath: buildComposePath(stack),
		BranchDeployRules: rules, DerivedFrom: stack.DerivedFrom, Branch: stack.Branch,
		Managed: boolToInt(stack.Managed), CrashTickets: boolToInt(stack.CrashTickets),
		ErrorRateEnabled: boolToInt(stack.ErrorRate.Enabled), ErrorRatePercent: stack.ErrorRate.Percent,
		ErrorRateMinutes: int64(stack.ErrorRate.Minutes), ErrorRateMinRequests: int64(stack.ErrorRate.MinRequests),
		CrashNoticeConversationID: stack.CrashNoticeConversationID, CrashNoticeBotID: stack.CrashNoticeBotID,
		Template: stack.Template, ComposeFile: stack.ComposeFile, BuildMachine: stack.BuildMachine, ContainersMachine: stack.ContainersMachine, BuildRailpack: buildRailpack(stack), RequireLogin: boolToInt(stack.RequireLogin),
		CreatedAt: stack.CreatedAt.Unix(), UpdatedAt: stack.UpdatedAt.Unix(),
	})
	if err != nil {
		return fmt.Errorf("insert stack %s: %w", stack.Name, classifyWriteErr(err))
	}
	return nil
}

func toStack(encKey []byte, row sqlcgen.Stack) (*deploy.Stack, error) {
	stack := &deploy.Stack{
		ID:                        row.ID,
		ProjectID:                 row.ProjectID.String,
		Name:                      row.Name,
		Slug:                      row.Slug,
		Machine:                   row.Machine,
		Strategy:                  deploy.Strategy(row.Strategy),
		ComposePath:               row.ComposePath,
		DockerNetwork:             row.DockerNetwork,
		DerivedFrom:               row.DerivedFrom,
		Branch:                    row.Branch,
		Managed:                   row.Managed != 0,
		CrashTickets:              row.CrashTickets != 0,
		CrashNoticeConversationID: row.CrashNoticeConversationID,
		CrashNoticeBotID:          row.CrashNoticeBotID,
		Template:                  row.Template,
		ComposeFile:               row.ComposeFile,
		BuildMachine:              row.BuildMachine,
		ContainersMachine:         row.ContainersMachine,
		RequireLogin:              row.RequireLogin != 0,
		ErrorRate: deploy.ErrorRateRule{
			Enabled: row.ErrorRateEnabled != 0, Percent: row.ErrorRatePercent, Minutes: int(row.ErrorRateMinutes), MinRequests: int(row.ErrorRateMinRequests),
		}.WithDefaults(),
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
		UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}
	env, envLost, err := openSealed(encKey, row.Env, "null", "the environment of stack "+stack.ID)
	if err != nil {
		return nil, fmt.Errorf("open env for stack %s: %w", stack.ID, err)
	}
	if err := json.Unmarshal([]byte(env), &stack.Env); err != nil {
		return nil, fmt.Errorf("unmarshal env for stack %s: %w", stack.ID, err)
	}
	if err := json.Unmarshal([]byte(row.SecretsChanged), &stack.SecretsChanged); err != nil {
		return nil, fmt.Errorf("unmarshal secrets changed for stack %s: %w", stack.ID, err)
	}
	if len(stack.SecretsChanged) == 0 {
		stack.SecretsChanged = nil
	}
	if err := json.Unmarshal([]byte(row.Ports), &stack.Ports); err != nil {
		return nil, fmt.Errorf("unmarshal ports for stack %s: %w", stack.ID, err)
	}
	if err := json.Unmarshal([]byte(row.Mounts), &stack.Mounts); err != nil {
		return nil, fmt.Errorf("unmarshal mounts for stack %s: %w", stack.ID, err)
	}
	if err := json.Unmarshal([]byte(row.Command), &stack.Command); err != nil {
		return nil, fmt.Errorf("unmarshal command for stack %s: %w", stack.ID, err)
	}
	rules, rulesLost, err := openSealed(encKey, row.BranchDeployRules, "[]", "the branch deploy rules of stack "+stack.ID)
	if err != nil {
		return nil, fmt.Errorf("open branch deploy rules for stack %s: %w", stack.ID, err)
	}
	stack.EnvLost, stack.RulesLost = envLost, rulesLost
	if err := json.Unmarshal([]byte(rules), &stack.BranchDeployRules); err != nil {
		return nil, fmt.Errorf("unmarshal branch deploy rules for stack %s: %w", stack.ID, err)
	}
	redact.LearnEnv(stack.Env)
	for _, r := range stack.BranchDeployRules {
		redact.LearnEnv(r.Overrides)
	}
	if row.BuildRepoOwner != "" || row.BuildRepoName != "" {
		stack.BuildSource = &deploy.BuildSource{
			RepoOwner: row.BuildRepoOwner, RepoName: row.BuildRepoName, Branch: row.BuildBranch,
			Dockerfile: row.BuildDockerfile, ComposePath: row.BuildComposePath,
		}
		if row.BuildRailpack != "" {
			if err := json.Unmarshal([]byte(row.BuildRailpack), &stack.BuildSource.Railpack); err != nil {
				return nil, fmt.Errorf("unmarshal how stack %s builds: %w", stack.ID, err)
			}
		}
	}
	return stack, nil
}

func toStacks(encKey []byte, rows []sqlcgen.Stack) ([]*deploy.Stack, error) {
	var out []*deploy.Stack
	for _, row := range rows {
		stack, err := toStack(encKey, row)
		if err != nil {
			return nil, err
		}
		out = append(out, stack)
	}
	return out, nil
}

// sealedPrefix marks a sealed column; plain JSON starts with { or [, so a stored value is never ambiguous.
const sealedPrefix = "enc1:"

// sealStackSecrets returns the env and branch deploy rules columns as stored: sealed unless empty, so a stack
// without secrets stays readable as "{}" and "[]".
func sealStackSecrets(encKey []byte, stack *deploy.Stack) (env, rules string, err error) {
	if env, err = sealJSON(encKey, envJSON(stack.Env)); err != nil {
		return "", "", fmt.Errorf("seal env for stack %s: %w", stack.ID, err)
	}
	if rules, err = sealJSON(encKey, branchDeployRulesJSON(stack.BranchDeployRules)); err != nil {
		return "", "", fmt.Errorf("seal branch deploy rules for stack %s: %w", stack.ID, err)
	}
	return env, rules, nil
}

func sealJSON(encKey []byte, plain string) (string, error) {
	if plain == "{}" || plain == "[]" || strings.HasPrefix(plain, sealedPrefix) {
		return plain, nil
	}
	sealed, err := crypto.Encrypt(encKey, []byte(plain))
	if err != nil {
		return "", err
	}
	return sealedPrefix + sealed, nil
}

// openSealed reads a column sealed or not: a row written before sealing existed is plain until SealStackSecrets runs. One
// sealed under another auth secret, as after a restore without the old one, is lost and reads as empty, so that one stack
// never takes the whole list down with it.
func openSealed(encKey []byte, stored, empty, what string) (plain string, lost bool, err error) {
	body, ok := strings.CutPrefix(stored, sealedPrefix)
	if !ok {
		return stored, false, nil
	}
	b, err := crypto.Decrypt(encKey, body)
	if errors.Is(err, crypto.ErrDecrypt) {
		warnLost(context.Background(), body, what)
		return empty, true, nil
	}
	return string(b), false, err
}

// keepLost puts back what is stored where the stack's own value is lost, so a save of anything else leaves it to be read
// again with the old auth secret.
func keepLost(ctx context.Context, q *sqlcgen.Queries, stack *deploy.Stack, env, rules *string) error {
	if !stack.EnvLost && !stack.RulesLost {
		return nil
	}
	row, err := q.GetStack(ctx, stack.ID)
	if err != nil {
		return fmt.Errorf("get stack %s: %w", stack.ID, notFoundIfNoRows(err))
	}
	if stack.EnvLost {
		*env = row.Env
	}
	if stack.RulesLost {
		*rules = row.BranchDeployRules
	}
	return nil
}

// SealStackSecrets seals every stack row whose env or branch deploy rules are still plain JSON, in one transaction.
// It runs at every boot after the migrations and does nothing once every row is sealed.
func (r *StacksRepo) SealStackSecrets(ctx context.Context) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		rows, err := q.ListUnsealedStackSecrets(ctx)
		if err != nil {
			return fmt.Errorf("find unsealed stacks: %w", err)
		}
		for _, row := range rows {
			env, err := sealJSON(r.encKey, row.Env)
			if err != nil {
				return fmt.Errorf("seal env of stack %s: %w", row.ID, err)
			}
			rules, err := sealJSON(r.encKey, row.BranchDeployRules)
			if err != nil {
				return fmt.Errorf("seal rules of stack %s: %w", row.ID, err)
			}
			if err := q.SetStackSecrets(ctx, sqlcgen.SetStackSecretsParams{Env: env, BranchDeployRules: rules, ID: row.ID}); err != nil {
				return fmt.Errorf("store sealed stack %s: %w", row.ID, err)
			}
		}
		return nil
	})
}

func envJSON(env map[string]string) string {
	b, err := json.Marshal(env)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func branchDeployRulesJSON(rules []deploy.BranchDeployRule) string {
	if len(rules) == 0 {
		return "[]"
	}
	b, err := json.Marshal(rules)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func portsJSON(ports []string) string {
	if len(ports) == 0 {
		return "[]"
	}
	b, err := json.Marshal(ports)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func buildOwner(stack *deploy.Stack) string {
	if stack.BuildSource != nil {
		return stack.BuildSource.RepoOwner
	}
	return ""
}

func buildName(stack *deploy.Stack) string {
	if stack.BuildSource != nil {
		return stack.BuildSource.RepoName
	}
	return ""
}

func buildBranch(stack *deploy.Stack) string {
	if stack.BuildSource != nil {
		return stack.BuildSource.Branch
	}
	return ""
}

func buildRailpack(stack *deploy.Stack) string {
	if stack.BuildSource == nil || stack.BuildSource.Railpack == nil {
		return ""
	}
	raw, _ := json.Marshal(stack.BuildSource.Railpack) //nolint:errcheck // strings and numbers always marshal
	return string(raw)
}

func buildDockerfile(stack *deploy.Stack) string {
	if stack.BuildSource != nil {
		return stack.BuildSource.Dockerfile
	}
	return ""
}

func buildComposePath(stack *deploy.Stack) string {
	if stack.BuildSource != nil {
		return stack.BuildSource.ComposePath
	}
	return ""
}

// boolToInt stores a Go bool in a SQLite INTEGER column (0/1); there is no native boolean type.
func boolToInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// enqueueServicesOutbox writes the mutation's outbox rows in the same transaction.
func enqueueServicesOutbox(ctx context.Context, tx *sql.Tx, evts []eventbus.OutboxEvent) error {
	for _, evt := range evts {
		if err := insertOutboxRow(ctx, tx, evt.ID, evt.Topic, evt.Payload); err != nil {
			return err
		}
	}
	return nil
}

// Catalog derives the given stacks' scorecard and catalog facts in one statement (ADR 0292).
func (r *StacksRepo) Catalog(ctx context.Context, stackIDs []string) ([]deploy.CatalogFacts, error) {
	rows, err := r.q.ListStackCatalog(ctx, idsJSON(stackIDs))
	if err != nil {
		return nil, fmt.Errorf("read the stack catalog: %w", err)
	}
	out := make([]deploy.CatalogFacts, 0, len(rows))
	for _, row := range rows {
		f := deploy.CatalogFacts{
			StackID: row.ID, OwnerLogin: row.OwnerLogin, HasOwner: row.HasOwner == 1,
			HasCheck: row.HasCheck == 1, CrashTickets: row.CrashTickets == 1, ErrorRate: row.ErrorRateEnabled == 1,
			BackupsOn: row.BackupsOn == 1, OnStatusPage: row.OnStatusPage == 1, OpenTickets: int(row.OpenTickets),
			Down: row.Down == 1, Degraded: row.Degraded == 1, LastDeployStatus: row.LastDeployStatus,
		}
		if err := json.Unmarshal([]byte(row.RunbookDocIds), &f.RunbookDocIDs); err != nil {
			return nil, fmt.Errorf("read the runbooks of stack %s: %w", row.ID, err)
		}
		if row.LastDeployAt > 0 {
			f.LastDeployAt = time.Unix(row.LastDeployAt, 0).UTC()
		}
		out = append(out, f)
	}
	return out, nil
}
