import { useEffect, useRef } from "react";
import { hashKey, matchQuery, type QueryClient, type QueryFilters, useQueryClient } from "@tanstack/react-query";
import { useLocation, useNavigate } from "react-router";

import { cancelBursts } from "@nexul/client-core/afterBurst";
import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";
import { createLiveReplay, type LiveReplay } from "@nexul/client-core/liveReplay";
import { LiveEventsClient, type LiveEventsClientOptions, type ServerFrame } from "@nexul/client-core/liveSocket";
import type { SocketAddress } from "@nexul/client-core/socketAddress";

import { accessReviewFollower } from "@/hooks/AccessReviewHooks";
import { accessGridFollower } from "@/hooks/AccessGridHooks";
import { attachmentFollower } from "@/hooks/AttachmentHooks";
import { authFollower, getMeKey } from "@/hooks/AuthHooks";
import { automationHostFollower } from "@/hooks/AutomationHostHooks";
import { automationFollower } from "@/hooks/AutomationVersionHooks";
import { backupFollower } from "@/hooks/BackupHooks";
import { searchIndexFollower } from "@/hooks/SearchIndexHooks";
import { bookingFollower } from "@/hooks/BookingHooks";
import { botwebhookFollower } from "@/hooks/BotwebhookHooks";
import { calendarFollower } from "@/hooks/CalendarHooks";
import { callNotesFollower } from "@/hooks/CallNotesHooks";
import { categoryFollower } from "@/hooks/CategoryHooks";
import { ciReportFollower } from "@/hooks/CIReportHooks";
import { issueSyncFollower } from "@/hooks/IssueSyncHooks";
import { reviewFollower } from "@/hooks/ReviewHooks";
import { chatFollower } from "@/hooks/ChatFollower";
import { computerCommandFollower } from "@/hooks/ComputerCommandHooks";
import { computerSetupFollower } from "@/hooks/ComputerSetupHooks";
import { connectorFollower } from "@/hooks/ConnectorsHooks";
import { deployFollower } from "@/hooks/DeployHooks";
import { dnsFollower } from "@/hooks/DnsHooks";
import { docFolderFollower } from "@/hooks/DocFolderHooks";
import { docShareLinkFollower } from "@/hooks/DocShareLinkHooks";
import { docsMirrorFollower } from "@/hooks/DocsMirrorHooks";
import { docFollower } from "@/hooks/DocHooks";
import { docTrashFollower } from "@/hooks/DocTrashHooks";
import { exportFollower } from "@/hooks/ExportHooks";
import { gitHubLinkFollower } from "@/hooks/GitHubLinkHooks";
import { passkeyFollower } from "@/hooks/PasskeyHooks";
import { importFollower } from "@/hooks/ImportHooks";
import { instanceUpgradeFollower } from "@/hooks/InstanceUpgradeHooks";
import { auditLogFollower } from "@/ee/hooks/AuditLogHooks";
import { brandingFollower } from "@/ee/hooks/BrandingHooks";
import { licenseFollower } from "@/ee/hooks/LicenseHooks";
import { signInMoveFollower } from "@/ee/hooks/SignInMoveHooks";
import { ssoFollower } from "@/ee/hooks/SsoHooks";
import { integrationFollower } from "@/hooks/IntegrationHooks";
import { interviewSourceFollower } from "@/hooks/InterviewSourceHooks";
import { labelFollower } from "@/hooks/LabelHooks";
import { machineCommandFollower } from "@/hooks/MachineCommandHooks";
import { machineFollower } from "@/hooks/MachineHooks";
import { memoryFollower } from "@/hooks/MemoryHooks";
import { memoryProposalFollower } from "@/hooks/MemoryProposalHooks";
import { releaseFollower } from "@/hooks/ReleaseHooks";
import { noteFollower } from "@/hooks/NoteHooks";
import { diffFollower } from "@/hooks/DiffHooks";
import { docCommentFollower } from "@/hooks/DocCommentHooks";
import { mcpServersFollower } from "@/hooks/McpServerHooks";
import { gitHostFollower } from "@/hooks/GitHostHooks";
import { notificationDestinationFollower } from "@/hooks/NotificationDestinationHooks";
import { notificationFollower } from "@/hooks/NotificationHooks";
import { pairingFollower } from "@/hooks/PairingHooks";
import { projectLinkFollower } from "@/hooks/PairingProjectHooks";
import { peopleFollower } from "@/hooks/PeopleHooks";
import { permissionRulesFollower } from "@/hooks/PermissionHooks";
import { playFollower } from "@/hooks/PlayHooks";
import { privateNetworkTargetsFollower } from "@/hooks/PrivateNetworkTargetsHooks";
import { projectFollower } from "@/hooks/ProjectHooks";
import { reactionFollower } from "@/hooks/ReactionHooks";
import { repositoryFollower } from "@/hooks/RepositoryHooks";
import { roleFollower } from "@/hooks/RoleHooks";
import { secretScanFollower } from "@/hooks/SecretScanHooks";
import { runnerFollower } from "@/hooks/RunnerHooks";
import { feedbackBoardFollower } from "@/hooks/FeedbackBoardHooks";
import { serviceFollower } from "@/hooks/ServiceHooks";
import { stackCheckFollower } from "@/hooks/StackCheckHooks";
import { stackDatabaseFollower } from "@/hooks/StackDatabaseHooks";
import { stackJobFollower } from "@/hooks/StackJobHooks";
import { newServiceFollower } from "@/hooks/NewServiceHooks";
import { stackScanFollower } from "@/hooks/StackScanHooks";
import { stackSyncFollower } from "@/hooks/StackSyncHooks";
import { stackFollower } from "@/hooks/StackHooks";
import { episodeFollower } from "@/hooks/EpisodeHooks";
import { intakeFormFollower } from "@/hooks/IntakeFormHooks";
import { invitationFollower } from "@/hooks/InvitationHooks";
import { emailFollower } from "@/hooks/EmailHooks";
import { playTracesFollower } from "@/hooks/PlayTracesHooks";
import { shippedDigestFollower, shippedFollower } from "@/hooks/ShippedHooks";
import { statusPageFollower } from "@/hooks/StatusPageHooks";
import { campaignFollower } from "@/hooks/CampaignHooks";
import { onCallFollower } from "@/hooks/OnCallHooks";
import { errorFollower } from "@/hooks/ErrorHooks";
import { failedEventFollower } from "@/hooks/FailedEventHooks";
import { statusFollower } from "@/hooks/StatusHooks";
import { sweepFollower } from "@/hooks/SweepHooks";
import { teamFollower } from "@/hooks/TeamHooks";
import { templateFollower } from "@/hooks/TemplateHooks";
import { ticketEvidenceFollower } from "@/hooks/TicketEvidenceHooks";
import { ticketFollower } from "@/hooks/TicketHooks";
import { ticketLaneFollower } from "@/hooks/TicketLaneHooks";
import { ticketLinkFollower } from "@/hooks/TicketLinkHooks";
import { ticketMergeFollower } from "@/hooks/TicketMergeHooks";
import { ticketTypeFollower } from "@/hooks/TicketTypeHooks";
import { ticketFieldFollower } from "@/hooks/TicketFieldHooks";
import { ticketViewFollower } from "@/hooks/TicketViewHooks";
import { topologyFollower } from "@/hooks/TopologyHooks";
import { attemptFollower } from "@/hooks/AttemptHooks";
import { goalRunFollower } from "@/hooks/GoalRunHooks";
import { pipelineFollower } from "@/hooks/PipelineHooks";
import { playCaseFollower } from "@/hooks/PlayCaseHooks";
import { playQueueFollower } from "@/hooks/PlayQueueHooks";
import { runCapsFollower } from "@/hooks/RunCapsHooks";
import { runRulesFollower } from "@/hooks/RunRuleHooks";
import { trailFollower } from "@/hooks/TrailHooks";
import { visualCheckFollower } from "@/hooks/VisualCheckHooks";
import { notifyIfServerUpdated, pollServerStart } from "@/hooks/VersionHooks";
import { voiceFollower } from "@/hooks/VoiceHooks";
import { welcomeFollower } from "@/hooks/WelcomeHooks";
import { getMyRoleKey, workspaceFollower } from "@/hooks/WorkspaceHooks";
import type { MeResponse } from "@/models/User";
import { followEach, type Live, type LiveFollower } from "@/lib/live";
import { onNetworkChange } from "@/lib/networkChange";
import { approvalFollower } from "@/hooks/ApprovalHooks";

const viewersOwnChange = ({ user_id: userID }: { user_id?: string }, { client }: Live) =>
  !!userID && userID === client.getQueryData<MeResponse>([getMeKey])?.user.id && client.invalidateQueries();

// What the server checks the viewer's reads against, so a role's new name or display setting is no reason to read again.
const reachOf = (info: MyWorkspaceInfo | undefined) =>
  info && [info.permissions, info.projects, info.new_project_actions, info.access_setup_finished, info.roles?.map((role) => role.id)];

// The viewer's permissions that myRole matches are refetched with /api/auth/me, and every open read only if they moved.
const refetchHeld = async ({ client, again }: Live, myRole: QueryFilters) => {
  // The first follow waited for the reads that were out, and refetched everything if they differ from what was held.
  if (again) return;
  const held = () => JSON.stringify([client.getQueriesData<MyWorkspaceInfo>(myRole).map(([key, info]) => [key, reachOf(info)]), client.getQueryData<MeResponse>([getMeKey])?.instance_permissions]);
  const before = held();
  await Promise.all([client.refetchQueries(myRole), client.refetchQueries({ queryKey: [getMeKey] })]);
  if (held() === before) return;
  await client.invalidateQueries();
};

// Every read is checked on the server, so once the viewer's permissions move, all open reads refetch through those checks.
const permissionFollower: LiveFollower = {
  ...followEach(["workspace.member.added", "workspace.member.removed", "workspace.member.updated"], viewersOwnChange),
  // A rule for a role names no person and reaches the role's holders, so they refetch their permissions as on role.updated.
  "access.grant.changed": (payload: { user_id?: string }, live) => {
    if (payload.user_id) return viewersOwnChange(payload, live);
    return refetchHeld(live, { queryKey: [getMyRoleKey] });
  },
  // A role frame names no holder, so the viewer's own permissions in that workspace are refetched and compared.
  "role.updated": ({ workspace_id: workspaceId }: { workspace_id: string }, live) =>
    refetchHeld(live, { queryKey: [getMyRoleKey, workspaceId], exact: true }),
};

// Each domain follows its own topics next to its keys (ADR 0134); the socket only routes.
const followers: LiveFollower[] = [
  accessGridFollower,
  accessReviewFollower,
  approvalFollower,
  attachmentFollower,
  authFollower,
  passkeyFollower,
  gitHubLinkFollower,
  automationFollower,
  automationHostFollower,
  bookingFollower,
  botwebhookFollower,
  importFollower,
  integrationFollower,
  invitationFollower,
  exportFollower,
  calendarFollower,
  callNotesFollower,
  categoryFollower,
  chatFollower,
  reviewFollower,
  issueSyncFollower,
  ciReportFollower,
  computerCommandFollower,
  computerSetupFollower,
  connectorFollower,
  deployFollower,
  dnsFollower,
  docFolderFollower,
  docShareLinkFollower,
  docsMirrorFollower,
  docFollower,
  docTrashFollower,
  errorFollower,
  failedEventFollower,
  instanceUpgradeFollower,
  licenseFollower,
  ssoFollower,
  signInMoveFollower,
  brandingFollower,
  auditLogFollower,
  mcpServersFollower,
  gitHostFollower,
  notificationDestinationFollower,
  backupFollower,
  searchIndexFollower,
  interviewSourceFollower,
  labelFollower,
  machineCommandFollower,
  machineFollower,
  memoryFollower,
  memoryProposalFollower,
  noteFollower,
  diffFollower,
  docCommentFollower,
  notificationFollower,
  pairingFollower,
  projectLinkFollower,
  peopleFollower,
  permissionRulesFollower,
  permissionFollower,
  playFollower,
  privateNetworkTargetsFollower,
  projectFollower,
  reactionFollower,
  releaseFollower,
  repositoryFollower,
  roleFollower,
  secretScanFollower,
  runnerFollower,
  serviceFollower,
  stackFollower,
  stackCheckFollower,
  stackJobFollower,
  stackDatabaseFollower,
  stackScanFollower,
  stackSyncFollower,
  newServiceFollower,
  episodeFollower,
  statusPageFollower,
  campaignFollower,
  onCallFollower,
  feedbackBoardFollower,
  intakeFormFollower,
  emailFollower,
  playTracesFollower,
  shippedDigestFollower,
  shippedFollower,
  sweepFollower,
  statusFollower,
  teamFollower,
  templateFollower,
  ticketEvidenceFollower,
  ticketFollower,
  ticketLaneFollower,
  ticketLinkFollower,
  ticketMergeFollower,
  ticketTypeFollower,
  ticketFieldFollower,
  visualCheckFollower,
  ticketViewFollower,
  topologyFollower,
  trailFollower,
  playQueueFollower,
  goalRunFollower,
  pipelineFollower,
  attemptFollower,
  playCaseFollower,
  runCapsFollower,
  runRulesFollower,
  voiceFollower,
  welcomeFollower,
  workspaceFollower,
];

const routes = new Map<string, LiveFollower[string][]>();
for (const follower of followers) {
  for (const [topic, follow] of Object.entries(follower)) routes.set(topic, [...(routes.get(topic) ?? []), follow]);
}

export const followedTopics: ReadonlySet<string> = new Set(routes.keys());

type Router = Pick<Live, "navigate" | "location">;

const dispatch = (replay: LiveReplay<QueryClient>, router: () => Router) => (frame: ServerFrame) => {
  const follows = routes.get(frame.topic);
  if (!follows) return;
  replay.follow((client, again) => {
    const live = { client, again, ...router() };
    for (const follow of follows) void follow(frame.payload as never, live);
  });
};

export const useLiveEvents = (url: string | SocketAddress | null, opts: LiveEventsClientOptions = {}) => {
  const client = useQueryClient();
  const optsRef = useRef(opts);
  const navigate = useNavigate();
  const location = useLocation();
  // The socket outlives every render, so a follower reads the router's latest state from here.
  const routerRef = useRef({ navigate, location });
  useEffect(() => {
    routerRef.current = { navigate, location };
  });

  useEffect(() => {
    if (!url) return;
    const replay = createLiveReplay(client, { hashKey, matchQuery });
    const events = new LiveEventsClient(url, {
      ...optsRef.current,
      // Frames sent while the socket was down are lost, so every open read refetches, as after an access change.
      onReconnect: () => {
        optsRef.current.onReconnect?.();
        void notifyIfServerUpdated(client);
        replay.follow((live) => live.invalidateQueries());
      },
      // A restart drops the socket first, so an open tab shows the start's progress before any read of its fails.
      onDrop: () => void pollServerStart(client),
    });
    const unsubscribe = events.subscribe(dispatch(replay, () => routerRef.current));
    events.connect();
    const stopWatching = onNetworkChange(() => events.reopen());
    return () => {
      stopWatching();
      unsubscribe();
      replay.stop();
      cancelBursts();
      events.close();
    };
  }, [url, client]);
};
