package storage

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"modernc.org/sqlite"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

type Store struct {
	db                    *sql.DB
	w                     *Serializer
	Docs                  *DocsRepo
	Memories              *MemoriesRepo
	Attachments           *AttachmentsRepo
	Tickets               *TicketsRepo
	CodeReviews           *CodeReviewsRepo
	IssueSync             *IssueSyncRepo
	SecretScans           *SecretScansRepo
	StackSyncs            *StackSyncsRepo
	NewServices           *NewServicesRepo
	RunRules              *RunRulesRepo
	Deploys               *DeploysRepo
	Stacks                *StacksRepo
	Services              *ServicesRepo
	Outages               *OutagesRepo
	ErrorRate             *ErrorRateRepo
	Degraded              *DegradedRepo
	StackChecks           *StackChecksRepo
	StackJobs             *StackJobsRepo
	StackDatabases        *StackDatabasesRepo
	StackSleep            *StackSleepRepo
	LeftCopies            *LeftCopiesRepo
	StackScans            *StackScansRepo
	PreviewSessions       *PreviewSessionsRepo
	Episodes              *EpisodesRepo
	StatusPages           *StatusPagesRepo
	FeedbackBoards        *FeedbackBoardsRepo
	RequestMinutes        *RequestMinutesRepo
	CrashTickets          *CrashTicketsRepo
	ErrorGroups           *ErrorGroupsRepo
	Imports               *ImportsRepo
	ProjectExports        *ProjectExportsRepo
	StackWatchers         *StackWatchersRepo
	StackRunbooks         *StackRunbooksRepo
	StackCredentials      *StackCredentialsRepo
	StackOwnership        *StackOwnershipRepo
	Campaigns             *CampaignsRepo
	OnCall                *OnCallRepo
	Topology              *TopologyRepo
	Runners               *RunnersRepo
	Machines              *MachinesRepo
	MachineMetrics        *MachineMetricsRepo
	ServiceStats          *ServiceStatsRepo
	InstanceUpgrades      *InstanceUpgradesRepo
	OldRunMasking         *OldRunMaskingRepo
	Teardowns             *TeardownsRepo
	Outbox                *OutboxRepo
	ProcessedEvents       *ProcessedEventsRepo
	DeadLetters           *DeadLettersRepo
	Users                 *UsersRepo
	Allowlist             *AllowlistRepo
	Settings              *SettingsRepo
	License               *LicenseRepo
	PlayTraces            *PlayTracesRepo
	PrivateNetwork        *PrivateNetworkRepo
	Email                 *EmailRepo
	SSO                   *SSORepo
	Branding              *BrandingRepo
	AuditSettings         *AuditSettingsRepo
	Backups               *BackupsRepo
	SearchIndex           *SearchIndexRepo
	CallTranscripts       *CallTranscriptsRepo
	GitHubManifests       *GitHubManifestsRepo
	SetupCodes            *SetupCodesRepo
	ConnectCodes          *ConnectCodesRepo
	OAuthClients          *OAuthClientsRepo
	Access                *AccessRepo
	PATs                  *PATsRepo
	ToolApprovals         *ToolApprovalsRepo
	Sessions              *SessionsRepo
	Passkeys              *PasskeysRepo
	Projects              *ProjectsRepo
	Categories            *CategoriesRepo
	TicketTypes           *TicketTypesRepo
	Statuses              *StatusesRepo
	Workspaces            *WorkspacesRepo
	WorkspaceMembers      *WorkspaceMembersRepo
	WorkspaceInvites      *WorkspaceInvitesRepo
	Invitations           *InvitationsRepo
	OAuthHandoffs         *OAuthHandoffsRepo
	Roles                 *RolesRepo
	Plays                 *PlaysRepo
	PlayTrails            *PlayTrailsRepo
	PlayQueue             *PlayQueueRepo
	Goals                 *GoalRunsRepo
	Pipelines             *PipelinesRepo
	Attempts              *PlayAttemptsRepo
	PlayCases             *PlayCasesRepo
	DNS                   *DNSRepo
	Automations           *AutomationsRepo
	AutomationHosts       *AutomationHostsRepo
	AutomationVersions    *AutomationVersionsRepo
	AutomationSecrets     *AutomationSecretsRepo
	AutomationRuns        *AutomationRunsRepo
	AutomationCursors     *AutomationCursorsRepo
	AutomationEventLog    *AutomationEventLogRepo
	EventWorkspaces       *EventWorkspacesRepo
	Notifications         *NotificationsRepo
	Shipped               *ShippedRepo
	Destinations          *NotificationDestinationsRepo
	MCPServers            *MCPServersRepo
	GitHosts              *GitHostsRepo
	GitHostDeliveries     *GitHostDeliveriesRepo
	Collab                *CollabRepo
	IntegrationInstalls   *IntegrationInstallsRepo
	IntegrationTokens     *IntegrationTokensRepo
	IntegrationSubs       *IntegrationSubscriptionsRepo
	IntegrationDeliveries *IntegrationDeliveriesRepo
	EventSchemas          *EventSchemasRepo
	Audit                 *AuditRepo
	EventRetention        *EventRetentionRepo
	Connectors            *ConnectorsRepo
	ConnectorAppConfig    *ConnectorAppConfigRepo
	GitHubInstallations   *GitHubInstallationsRepo
	GitHubUserLinks       *GitHubUserLinksRepo
	Chat                  *ChatRepo
	Botwebhooks           *BotwebhooksRepo
	Meetings              *MeetingsRepo
	Pairing               *PairingRepo
	ShellJobs             *ShellJobsRepo
	InstanceTemplates     *InstanceTemplatesRepo
	Welcome               *WelcomeRepo
	AuditStream           *AuditStreamRepo

	auditStream *auditStream
}

// New builds a Store over db; encKey is the AES-256 key repos use to encrypt secrets, derived once at startup.
func New(db *sql.DB, encKey []byte) *Store {
	w := newSerializer()
	q := sqlcgen.New(reads{db})
	hot := sqlcgen.New(newPreparedReads(db))
	stream := &auditStream{}
	shellJobs := &ShellJobsRepo{db: db, w: w, q: q}
	scans := make(vectorScans, maxVectorScans)
	return &Store{
		auditStream:           stream,
		AuditStream:           &AuditStreamRepo{db: db, w: w, q: q},
		db:                    db,
		w:                     w,
		Docs:                  &DocsRepo{db: db, w: w, q: q, scans: scans},
		Memories:              &MemoriesRepo{db: db, w: w, q: q},
		Attachments:           &AttachmentsRepo{db: db, w: w, q: q},
		Tickets:               &TicketsRepo{db: db, w: w, q: q, scans: scans},
		CodeReviews:           &CodeReviewsRepo{db: db, w: w, q: q},
		IssueSync:             &IssueSyncRepo{db: db, w: w, q: q},
		SecretScans:           &SecretScansRepo{db: db, w: w, q: q},
		StackSyncs:            &StackSyncsRepo{db: db, w: w, q: q},
		NewServices:           &NewServicesRepo{db: db, w: w, q: q},
		RunRules:              &RunRulesRepo{db: db, w: w, q: q},
		Deploys:               &DeploysRepo{db: db, w: w, q: q},
		Stacks:                &StacksRepo{db: db, w: w, q: q, encKey: encKey, hot: hot},
		Services:              &ServicesRepo{db: db, w: w, q: q},
		Outages:               &OutagesRepo{db: db, w: w, q: q},
		ErrorRate:             &ErrorRateRepo{db: db, w: w, q: q},
		Degraded:              &DegradedRepo{db: db, w: w, q: q},
		StackChecks:           &StackChecksRepo{db: db, w: w, q: q},
		StackJobs:             &StackJobsRepo{db: db, w: w, q: q},
		StackDatabases:        &StackDatabasesRepo{db: db, w: w, q: q},
		StackSleep:            &StackSleepRepo{db: db, w: w, q: q},
		LeftCopies:            &LeftCopiesRepo{db: db, w: w, q: q},
		StackScans:            &StackScansRepo{db: db, w: w, q: q},
		PreviewSessions:       &PreviewSessionsRepo{db: db, w: w, q: q},
		Episodes:              &EpisodesRepo{db: db, w: w, q: q},
		StatusPages:           &StatusPagesRepo{db: db, w: w, q: q},
		FeedbackBoards:        &FeedbackBoardsRepo{db: db, w: w},
		RequestMinutes:        &RequestMinutesRepo{db: db, w: w, q: q},
		CrashTickets:          &CrashTicketsRepo{db: db, w: w, q: q},
		ErrorGroups:           &ErrorGroupsRepo{db: db, w: w, q: q},
		Imports:               &ImportsRepo{db: db, w: w, q: q, encKey: encKey},
		ProjectExports:        &ProjectExportsRepo{db: db, w: w, q: q},
		StackWatchers:         &StackWatchersRepo{db: db, w: w, q: q},
		StackRunbooks:         &StackRunbooksRepo{db: db, w: w, q: q},
		StackCredentials:      &StackCredentialsRepo{db: db, w: w, q: q},
		StackOwnership:        &StackOwnershipRepo{db: db, w: w, q: q},
		Campaigns:             &CampaignsRepo{db: db, w: w, q: q},
		OnCall:                &OnCallRepo{db: db, w: w, q: q},
		Topology:              &TopologyRepo{db: db, w: w, q: q},
		Runners:               &RunnersRepo{db: db, w: w, q: q},
		Machines:              &MachinesRepo{db: db, w: w, q: q},
		MachineMetrics:        &MachineMetricsRepo{db: db, w: w, q: q},
		ServiceStats:          &ServiceStatsRepo{db: db, w: w, q: q},
		InstanceUpgrades:      &InstanceUpgradesRepo{db: db, w: w, q: q},
		OldRunMasking:         &OldRunMaskingRepo{db: db, w: w, q: q, encKey: encKey, connectors: &ConnectorsRepo{db: db, w: w, q: q, encKey: encKey}},
		Teardowns:             &TeardownsRepo{db: db, w: w, q: q},
		Outbox:                &OutboxRepo{db: db, w: w, q: q},
		ProcessedEvents:       &ProcessedEventsRepo{db: db, w: w, q: q},
		DeadLetters:           &DeadLettersRepo{db: db, w: w, q: q},
		Users:                 &UsersRepo{db: db, w: w, q: q, pictures: &pictureLinks{committed: q, users: w.watch([]TableWrite{Changes("users")}, true)}},
		Allowlist:             &AllowlistRepo{db: db, w: w, q: q},
		Settings:              &SettingsRepo{db: db, w: w, q: q, encKey: encKey},
		License:               &LicenseRepo{db: db, w: w, q: q},
		PlayTraces:            &PlayTracesRepo{db: db, w: w, q: q},
		PrivateNetwork:        &PrivateNetworkRepo{db: db, w: w, q: q},
		Email:                 &EmailRepo{db: db, w: w, q: q, encKey: encKey},
		SSO:                   &SSORepo{db: db, w: w, q: q, encKey: encKey},
		Branding:              &BrandingRepo{db: db, w: w, q: q},
		AuditSettings:         &AuditSettingsRepo{db: db, w: w, q: q, encKey: encKey},
		Backups:               &BackupsRepo{db: db, w: w, q: q, encKey: encKey},
		SearchIndex:           &SearchIndexRepo{db: db, w: w, q: q, encKey: encKey},
		CallTranscripts:       &CallTranscriptsRepo{db: db, w: w, q: q, encKey: encKey},
		GitHubManifests:       &GitHubManifestsRepo{db: db, w: w, q: q, encKey: encKey},
		SetupCodes:            &SetupCodesRepo{db: db, w: w, q: q},
		ConnectCodes:          &ConnectCodesRepo{db: db, w: w, q: q},
		Access:                &AccessRepo{db: db, w: w, q: q, hot: hot},
		PATs:                  &PATsRepo{db: db, w: w, q: q},
		ToolApprovals:         &ToolApprovalsRepo{db: db, w: w, q: q},
		OAuthClients:          &OAuthClientsRepo{db: db, w: w, q: q},
		Sessions:              &SessionsRepo{db: db, w: w, q: q},
		Passkeys:              &PasskeysRepo{db: db, w: w, q: q},
		Projects:              &ProjectsRepo{db: db, w: w, q: q},
		Categories:            &CategoriesRepo{db: db, w: w, q: q},
		TicketTypes:           &TicketTypesRepo{db: db, w: w, q: q},
		Statuses:              &StatusesRepo{db: db, w: w, q: q},
		Workspaces:            &WorkspacesRepo{db: db, w: w, q: q},
		WorkspaceMembers:      &WorkspaceMembersRepo{db: db, w: w, q: q},
		WorkspaceInvites:      &WorkspaceInvitesRepo{db: db, w: w, q: q},
		Invitations:           &InvitationsRepo{db: db, w: w, q: q},
		OAuthHandoffs:         &OAuthHandoffsRepo{db: db, w: w, q: q},
		Roles:                 &RolesRepo{db: db, w: w, q: q},
		Plays:                 &PlaysRepo{db: db, w: w, q: q},
		PlayTrails:            &PlayTrailsRepo{db: db, w: w, q: q},
		PlayQueue:             &PlayQueueRepo{db: db, w: w, q: q},
		Goals:                 &GoalRunsRepo{db: db, w: w, q: q},
		Pipelines:             &PipelinesRepo{db: db, w: w, q: q},
		Attempts:              &PlayAttemptsRepo{db: db, w: w, q: q},
		PlayCases:             &PlayCasesRepo{db: db, w: w, q: q},
		DNS:                   &DNSRepo{db: db, w: w, q: q, stream: stream},
		Automations:           &AutomationsRepo{db: db, w: w, q: q},
		AutomationHosts:       &AutomationHostsRepo{db: db, w: w, q: q},
		AutomationVersions:    &AutomationVersionsRepo{db: db, w: w, q: q},
		AutomationSecrets:     &AutomationSecretsRepo{db: db, w: w, q: q, encKey: encKey},
		AutomationRuns:        &AutomationRunsRepo{db: db, w: w, q: q},
		AutomationCursors:     &AutomationCursorsRepo{db: db, w: w, q: q},
		AutomationEventLog:    &AutomationEventLogRepo{db: db, q: q},
		EventWorkspaces:       &EventWorkspacesRepo{q: q},
		Notifications:         &NotificationsRepo{db: db, w: w, q: q},
		Shipped:               &ShippedRepo{db: db, w: w, q: q},
		GitHosts:              &GitHostsRepo{db: db, w: w, q: q, encKey: encKey},
		GitHostDeliveries:     &GitHostDeliveriesRepo{db: db, w: w, q: q},
		Destinations:          &NotificationDestinationsRepo{db: db, w: w, q: q, encKey: encKey},
		MCPServers:            &MCPServersRepo{db: db, w: w, q: q, encKey: encKey},
		Collab:                &CollabRepo{db: db, w: w, q: q},
		IntegrationInstalls:   &IntegrationInstallsRepo{db: db, w: w, q: q},
		IntegrationTokens:     &IntegrationTokensRepo{db: db, w: w, q: q},
		IntegrationSubs:       &IntegrationSubscriptionsRepo{db: db, w: w, q: q},
		IntegrationDeliveries: &IntegrationDeliveriesRepo{db: db, w: w, q: q},
		EventSchemas:          &EventSchemasRepo{db: db, w: w, q: q},
		Audit:                 &AuditRepo{db: db, w: w, q: q, stream: stream},
		EventRetention:        &EventRetentionRepo{db: db, w: w, q: q},
		Connectors:            &ConnectorsRepo{db: db, w: w, q: q, encKey: encKey},
		ConnectorAppConfig:    &ConnectorAppConfigRepo{db: db, w: w, q: q, encKey: encKey},
		GitHubInstallations:   &GitHubInstallationsRepo{db: db, w: w, q: q},
		GitHubUserLinks:       &GitHubUserLinksRepo{db: db, w: w, q: q, encKey: encKey},
		Chat:                  &ChatRepo{db: db, w: w, q: q, stream: stream},
		Botwebhooks:           &BotwebhooksRepo{db: db, w: w, q: q, encKey: encKey},
		Meetings:              &MeetingsRepo{db: db, w: w, q: q},
		Pairing:               &PairingRepo{db: db, w: w, q: q, ShellJobsRepo: shellJobs},
		ShellJobs:             shellJobs,
		InstanceTemplates:     &InstanceTemplatesRepo{db: db, w: w, q: q},
		Welcome:               &WelcomeRepo{db: db, w: w, q: q},
	}
}

// Commits wakes every waiter after any write transaction commits, before any loop CommitsTo wakes; the access memo
// clears on it.
func (s *Store) Commits() *wake.Broadcast {
	return &s.w.committed
}

// CommitsTo wakes its waiters only after a commit that made one of writes, so a background loop sleeps through writes
// to tables its pass never reads. Take it once per loop, at wiring.
func (s *Store) CommitsTo(writes ...TableWrite) *wake.Broadcast {
	return s.w.watch(writes, false)
}

// FenceOn is CommitsTo for what an access check keeps or holds: it wakes before every loop, whichever was wired first,
// so a check a loop runs because of a commit never answers from before it.
func (s *Store) FenceOn(writes ...TableWrite) *wake.Broadcast {
	return s.w.watch(writes, true)
}

func (s *Store) Close() error {
	return s.db.Close()
}

const sqliteConstraint = 19

func classifyWriteErr(err error) error {
	var se *sqlite.Error
	if errors.As(err, &se) && se.Code()&0xff == sqliteConstraint {
		return apperrs.ErrConflict
	}
	return err
}

// notFoundIfNoRows maps the driver's empty-result error onto the domain sentinel every repo returns.
func notFoundIfNoRows(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return apperrs.ErrNotFound
	}
	return err
}

// affectedOne is the end of a write that names one row: err wrapped in what it was doing, or not found when no row was
// there to change.
func affectedOne(n int64, err error, format string, args ...any) error {
	if n == 0 && err == nil {
		err = apperrs.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("%s: %w", fmt.Sprintf(format, args...), err)
	}
	return nil
}

// optionalInt reads a nullable integer aggregate; sqlc types MAX(...) as any because an empty set yields NULL.
func optionalInt(v any) (int64, bool, error) {
	if v == nil {
		return 0, false, nil
	}
	n, ok := v.(int64)
	if !ok {
		return 0, false, fmt.Errorf("unexpected aggregate type %T", v)
	}
	return n, true, nil
}

// nextAt reads a MIN(...) of unix seconds as the time a relay's next row comes due, false when none waits.
func nextAt(v any, err error, what string) (time.Time, bool, error) {
	if err != nil {
		return time.Time{}, false, fmt.Errorf("%s: %w", what, err)
	}
	at, ok, err := optionalInt(v)
	if err != nil || !ok {
		return time.Time{}, false, err
	}
	return time.Unix(at, 0).UTC(), true, nil
}

// nullString wraps a required lookup key for a nullable column; sqlc types those params as sql.NullString.
func nullString(s string) sql.NullString {
	return sql.NullString{String: s, Valid: true}
}
