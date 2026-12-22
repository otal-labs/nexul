import { lazy, Suspense } from "react";

import { SubjectType } from "@nexul/client-core/notifications";

import { Container } from "@/components/Container";
import { DocSkeleton } from "@/components/doc/DocSkeleton";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ApprovalNoticeDetail } from "@/components/notifications/ApprovalNoticeDetail";
import { ComputerMoveDetail } from "@/components/notifications/ComputerMoveDetail";
import { MemoryProposalsNoticeDetail } from "@/components/notifications/MemoryProposalsNoticeDetail";
import { MeetingNoticeDetail } from "@/components/notifications/MeetingNoticeDetail";
import { SecretsManagerNoticeDetail } from "@/components/notifications/SecretsManagerNoticeDetail";
import { ShippedNoticeDetail } from "@/components/notifications/ShippedNoticeDetail";
import { NoticeLinkDetail } from "@/components/notifications/NoticeLinkDetail";
import { SweepNoticeDetail } from "@/components/notifications/SweepNoticeDetail";
import { ticketPageLayout } from "@/components/ticket/ticketPageLayout";
import { TicketSkeleton } from "@/components/ticket/TicketSkeleton";
import type { Notification } from "@/models/Notification";
import { DocPage, TicketPage } from "@/pageChunks";

// Lazy: MemoryPage pulls in the tiptap editor, which would otherwise bloat InboxPage's eager chunk.
const MemoryPage = lazy(() => import("@/pages/MemoryPage").then((m) => ({ default: m.MemoryPage })));

interface NotificationDetailPanelProps {
  selected: Notification | undefined;
}

// TicketPage and DocPage are the page chunks rather than a lazy() of their own, so once warm they render without a held fallback.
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
    {selected && selected.subject_type === SubjectType.Meeting && <MeetingNoticeDetail meetingId={selected.subject_id} />}
    {selected && selected.subject_type === SubjectType.Sweep && <SweepNoticeDetail sweepId={selected.subject_id} />}
    {selected && selected.subject_type === SubjectType.SecretsManager && <SecretsManagerNoticeDetail notification={selected} />}
    {selected && selected.subject_type === SubjectType.Approval && <ApprovalNoticeDetail tokenId={selected.subject_id} />}
    {selected && selected.subject_type === SubjectType.MemoryProposals && <MemoryProposalsNoticeDetail notification={selected} />}
    {selected && selected.subject_type === SubjectType.Shipped && <ShippedNoticeDetail notification={selected} />}
    {selected && <NoticeLinkDetail notification={selected} />}
  </div>
);
