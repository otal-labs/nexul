import { lazy, Suspense } from "react";

import { SubjectType } from "@nexul/client-core/notifications";

import { Container } from "@/components/Container";
import { DocSkeleton } from "@/components/doc/DocSkeleton";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ApprovalNoticeDetail } from "@/components/notifications/ApprovalNoticeDetail";
import { ComputerMoveDetail } from "@/components/notifications/ComputerMoveDetail";
import { InterviewNoticeDetail } from "@/components/notifications/InterviewNoticeDetail";
import { DestinationNoticeDetail } from "@/components/notifications/DestinationNoticeDetail";
import { MemoryProposalsNoticeDetail } from "@/components/notifications/MemoryProposalsNoticeDetail";
import { MachineNoticeDetail } from "@/components/notifications/MachineNoticeDetail";
import { MailNoticeDetail } from "@/components/notifications/MailNoticeDetail";
import { MeetingNoticeDetail } from "@/components/notifications/MeetingNoticeDetail";
import { BackupsNoticeDetail } from "@/components/notifications/BackupsNoticeDetail";
import { RunCapsNoticeDetail } from "@/components/notifications/RunCapsNoticeDetail";
import { ConversationNoticeDetail } from "@/components/notifications/ConversationNoticeDetail";
import { SecretFindingsNoticeDetail } from "@/components/notifications/SecretFindingsNoticeDetail";
import { DocsMirrorNoticeDetail } from "@/components/notifications/DocsMirrorNoticeDetail";
import { SecretsManagerNoticeDetail } from "@/components/notifications/SecretsManagerNoticeDetail";
import { ShippedNoticeDetail } from "@/components/notifications/ShippedNoticeDetail";
import { StackNoticeDetail } from "@/components/notifications/StackNoticeDetail";
import { SweepNoticeDetail } from "@/components/notifications/SweepNoticeDetail";
import { ticketPageLayout } from "@/components/ticket/ticketPageLayout";
import { TicketSkeleton } from "@/components/ticket/TicketSkeleton";
import type { Notification } from "@/models/Notification";
import { TicketPage } from "@/pageChunks";

// Lazy: DocPage pulls in @tiptap/* and yjs, which would otherwise bloat InboxPage's eager chunk.
const DocPage = lazy(() => import("@/pages/DocPage").then((m) => ({ default: m.DocPage })));
// MemoryPage shares DocPage's tiptap editor, so it stays out of the eager chunk for the same reason.
const MemoryPage = lazy(() => import("@/pages/MemoryPage").then((m) => ({ default: m.MemoryPage })));

interface NotificationDetailPanelProps {
  selected: Notification | undefined;
}

// TicketPage is the page chunk rather than a lazy() of its own, so once warm it renders without a held fallback.
export const NotificationDetailPanel = ({ selected }: NotificationDetailPanelProps) => (
  <div className="h-full">
    {selected && selected.subject_type === SubjectType.Ticket && (
      <Suspense
        fallback={
          <Container className={ticketPageLayout(true).container}>
            <TicketSkeleton embedded />
          </Container>
        }
      >
        <TicketPage ticketId={selected.subject_id} />
      </Suspense>
    )}
    {selected && selected.subject_type === SubjectType.Doc && (
      <Suspense
        fallback={
          <Container className="py-8">
            <DocSkeleton />
          </Container>
        }
      >
        <DocPage docId={selected.subject_id} />
      </Suspense>
    )}
    {selected && selected.subject_type === SubjectType.Memory && (
      <Suspense fallback={<LoadingDisplay />}>
        <MemoryPage memoryId={selected.subject_id} />
      </Suspense>
    )}
    {selected && selected.subject_type === SubjectType.Computer && <ComputerMoveDetail />}
    {selected && selected.subject_type === SubjectType.Stack && <StackNoticeDetail notification={selected} />}
    {selected && selected.subject_type === SubjectType.Meeting && <MeetingNoticeDetail meetingId={selected.subject_id} />}
    {selected && selected.subject_type === SubjectType.Interview && <InterviewNoticeDetail notification={selected} />}
    {selected && selected.subject_type === SubjectType.Sweep && <SweepNoticeDetail sweepId={selected.subject_id} />}
    {selected && selected.subject_type === SubjectType.SecretsManager && <SecretsManagerNoticeDetail notification={selected} />}
    {selected && selected.subject_type === SubjectType.Machine && <MachineNoticeDetail notification={selected} />}
    {selected && selected.subject_type === SubjectType.Destination && <DestinationNoticeDetail notification={selected} />}
    {selected && selected.subject_type === SubjectType.Backups && <BackupsNoticeDetail notification={selected} />}
    {selected && selected.subject_type === SubjectType.Approval && <ApprovalNoticeDetail tokenId={selected.subject_id} />}
    {selected && selected.subject_type === SubjectType.MemoryProposals && <MemoryProposalsNoticeDetail notification={selected} />}
    {selected && selected.subject_type === SubjectType.RunCaps && <RunCapsNoticeDetail notification={selected} />}
    {selected && selected.subject_type === SubjectType.MailAddress && <MailNoticeDetail notification={selected} />}
    {selected && selected.subject_type === SubjectType.Shipped && <ShippedNoticeDetail notification={selected} />}
    {selected && selected.subject_type === SubjectType.SecretFindings && <SecretFindingsNoticeDetail notification={selected} />}
    {selected && selected.subject_type === SubjectType.DocsMirror && <DocsMirrorNoticeDetail notification={selected} />}
    {selected && selected.subject_type === SubjectType.Conversation && <ConversationNoticeDetail notification={selected} />}
  </div>
);
