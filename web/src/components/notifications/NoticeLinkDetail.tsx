import {
  BellOffIcon,
  ClipboardListIcon,
  DatabaseBackupIcon,
  GaugeIcon,
  GitBranchIcon,
  HandIcon,
  HardDriveIcon,
  KeyRoundIcon,
  MailXIcon,
  MessageCircleQuestionIcon,
  RadarIcon,
  ServerIcon,
  SirenIcon,
  UserRoundCheckIcon,
  WorkflowIcon,
  type LucideIcon,
} from "lucide-react";
import { Link } from "react-router";

import { NotificationKind, SubjectType } from "@nexul/client-core/notifications";

import { EmptyState } from "@/components/EmptyState";
import { OnCallNoticeWeeks } from "@/components/notifications/OnCallNoticeWeeks";
import { Button } from "@/components/ui/button";
import { useCanOpen } from "@/hooks/AccessHooks";
import { useAcknowledgePage } from "@/hooks/OnCallHooks";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { agentTabPath } from "@/models/Agent";
import type { Notification } from "@/models/Notification";

interface NoticeLink {
  icon: LucideIcon;
  message: string;
  label: string;
  path: (subjectId: string, inWorkspace: (path: string) => string) => string;
}

const onCallLink: NoticeLink = {
  icon: SirenIcon,
  message: "When a service of this project crashes, whoever has the week is paged until they acknowledge it. If a week of yours doesn't suit you, ask someone else in the role to take it. It stays yours until they accept.",
  label: "Open on call",
  path: (id, inWorkspace) => inWorkspace(`/projects/${id.split(":")[0]}/settings/services#on-call`),
};

const noticeLinks: Partial<Record<SubjectType, NoticeLink>> = {
  // A stack notice opens on what happened and where to look; the stack's page carries the outage and error-rate lines and the logs.
  [SubjectType.Stack]: {
    icon: ServerIcon,
    message: "The stack's page shows what is down now, its 5xx share and, with the right to read logs, the crashed service's last output.",
    label: "Open stack",
    path: (id, inWorkspace) => inWorkspace(`/stacks/${id}`),
  },
  // The Interview's tabs live in the URL, so it opens on its own page rather than in the inbox pane.
  [SubjectType.Interview]: {
    icon: ClipboardListIcon,
    message: "The project's Interview has the questions waiting on you.",
    label: "Open interview",
    path: (id, inWorkspace) => inWorkspace(`/projects/${id}/interview`),
  },
  // A machine's disk notice opens on what happened; the Runners page charts the machine's last day.
  [SubjectType.Machine]: {
    icon: HardDriveIcon,
    message: "The machine's disk and memory over the last day are on the Runners page.",
    label: "Open runners",
    path: (_, inWorkspace) => inWorkspace("/runners"),
  },
  // A destination switched off after its sends kept failing opens where it can be fixed and switched back on.
  [SubjectType.Destination]: {
    icon: BellOffIcon,
    message: "Its last sends say why. Fix the URL, send a test, then switch it back on.",
    label: "Open notifications",
    path: (_, inWorkspace) => inWorkspace("/configuration/notifications"),
  },
  // The notice's title says what happened to a backup or a restore; the button opens the card that shows the rest.
  [SubjectType.Backups]: {
    icon: DatabaseBackupIcon,
    message: "The Backups card lists every backup with its state, and is where one is taken or restored, and a proposed change approved.",
    label: "Open backups",
    path: () => "/settings/instance#backups",
  },
  // The server's own way out is what an Owner can fix; no stack is at fault.
  [SubjectType.Instance]: {
    icon: RadarIcon,
    message: "Look at the server's DNS and its way out to the internet, or at the proxy in front of those hostnames. What still doesn't answer after 10 minutes is reported like any outage.",
    label: "Open instance settings",
    path: () => "/settings/instance",
  },
  // A cap notice opens on what happened; Limits on the Agent page raises or removes the cap.
  [SubjectType.RunCaps]: {
    icon: GaugeIcon,
    message: "Runs people start are never capped. Raise or remove the cap under Limits on the Agent page.",
    label: "Open Agent",
    path: (_, inWorkspace) => inWorkspace(agentTabPath("ticket")),
  },
  // The notice names the cap a project's mail reached; the Mail card counts what the hour dropped.
  [SubjectType.MailAddress]: {
    icon: MailXIcon,
    message: "Dropped mail is not kept. If a known sender is being drowned out, turn the address off and on for a new one.",
    label: "Open mail settings",
    path: (id, inWorkspace) => inWorkspace(`/projects/${id}/settings/general#mail`),
  },
  // The notice counts what a push added; the repository's findings name where, to who may see them.
  [SubjectType.SecretFindings]: {
    icon: KeyRoundIcon,
    message: "A pushed secret stays in git history after the line is removed. Revoke it where it was issued, then dismiss its finding.",
    label: "Open repositories",
    path: (id, inWorkspace) => inWorkspace(`/projects/${id}/settings/repositories`),
  },
  // A failed push may be the one that removes a doc restricted since, so the notice leads to the card that retries it.
  [SubjectType.DocsMirror]: {
    icon: GitBranchIcon,
    message: "Until a push lands, the repository keeps the docs it last received, including any restricted since. Fix the cause, then push again.",
    label: "Open Docs in git",
    path: (id, inWorkspace) => inWorkspace(`/projects/${id}/settings/repositories`),
  },
  // An agent's question opens on what waits; the conversation holds Let my Agent answer and Decline.
  [SubjectType.Conversation]: {
    icon: MessageCircleQuestionIcon,
    message: "Nothing runs until you agree. Your Agent answers on your computer, with your access.",
    label: "Open the conversation",
    path: (id, inWorkspace) => inWorkspace(`/chat/${id}`),
  },
  // Nobody declines a rotation in Nexul, so the notice says who to ask.
  [SubjectType.OnCall]: onCallLink,
  [SubjectType.OnCallWeek]: onCallLink,
  // One notice for a run of skipped events, so it leads to the runs that name each.
  [SubjectType.Automation]: {
    icon: WorkflowIcon,
    message: "It went on with the events after it. Each one it skipped is among its failed runs with the reason, and stays in the failed events, where it can be replayed once the cause is fixed.",
    label: "Open automation",
    path: (id, inWorkspace) => inWorkspace(`/automations/${id}`),
  },
  [SubjectType.AccessReview]: {
    icon: UserRoundCheckIcon,
    message: "Check who still needs what, then sign it off at the end of the page. The reminder is switched off there too.",
    label: "Open review",
    path: () => "/settings/team/review",
  },
};

// It opens where another channel is picked, rather than on the stack's page like its other notices.
const crashNoticesLostLink: NoticeLink = {
  icon: BellOffIcon,
  message: "Pick another channel, or turn crash notices off, and this notice goes away.",
  label: "Open alerts",
  path: (id, inWorkspace) => inWorkspace(`/stacks/${id}/settings/alerts`),
};

const AcknowledgePageButton = ({ stackId }: { stackId: string }) => {
  const ack = useAcknowledgePage(stackId);
  return (
    <Button size="sm" disabled={ack.isPending || ack.isSuccess} onClick={() => ack.mutate()}>
      <HandIcon />
      {ack.isSuccess ? "Acknowledged" : "Acknowledge"}
    </Button>
  );
};

// The project's settings, for whoever may open them; a role that only takes turns has the weeks in the notice.
const OnCallSettingsLink = ({ to, label }: { to: string; label: string }) => {
  const canOpen = useCanOpen();
  if (!canOpen("projects")) return null;
  return (
    <Button asChild size="sm" variant="outline">
      <Link to={to}>{label}</Link>
    </Button>
  );
};

// A notice that opens elsewhere: its title says what happened, the button leads to the page that shows the rest.
export const NoticeLinkDetail = ({ notification }: { notification: Notification }) => {
  const wsPath = useWorkspacePath();
  const link = notification.kind === NotificationKind.CrashNoticesLost ? crashNoticesLostLink : noticeLinks[notification.subject_type];
  if (!link) return null;
  const paged = notification.kind === NotificationKind.OnCallPaged;
  const onCall = notification.subject_type === SubjectType.OnCall || notification.subject_type === SubjectType.OnCallWeek;
  const projectId = notification.subject_id.split(":")[0] ?? "";
  return (
    <>
      <EmptyState
        icon={link.icon}
        title={notification.subject_title}
        message={paged ? "This page comes again every 5 minutes, for up to an hour, until you acknowledge it or the service is back." : link.message}
        action={
          <div className="flex flex-wrap justify-center gap-2">
            {paged && <AcknowledgePageButton key={notification.subject_id} stackId={notification.subject_id} />}
            {onCall && <OnCallSettingsLink to={link.path(notification.subject_id, wsPath)} label={link.label} />}
            {!onCall && (
              <Button asChild size="sm" variant={paged ? "outline" : "default"}>
                <Link to={link.path(notification.subject_id, wsPath)}>{link.label}</Link>
              </Button>
            )}
          </div>
        }
      />
      {onCall && <OnCallNoticeWeeks projectId={projectId} />}
    </>
  );
};
