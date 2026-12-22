import { useId, useState } from "react";

import { TicketThreadMenu } from "@/components/chat/TicketThreadMenu";
import { TicketThreadSection } from "@/components/chat/TicketThreadSection";
import { TicketNotesTab } from "@/components/note/TicketNotesTab";
import { PageTabs, PageTabsContent, type PageTab } from "@/components/PageTabs";
import { TicketPipelineSection } from "@/components/pipeline/TicketPipelineSection";
import { TicketChangesTab } from "@/components/diff/TicketChangesTab";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { AttemptsSection } from "@/components/ticket/AttemptsSection";
import { TicketDetail } from "@/components/ticket/TicketDetail";
import { TicketDetailsToggle } from "@/components/ticket/TicketDetailsToggle";
import { ticketBodyLayout, ticketPageLayout } from "@/components/ticket/ticketPageLayout";
import { TicketRail } from "@/components/ticket/TicketRail";
import { TicketSubTicketsSection } from "@/components/ticket/TicketSubTicketsSection";
import { TicketThreadPreview } from "@/components/ticket/TicketThreadPreview";
import { TicketVisualTab } from "@/components/visual/TicketVisualTab";
import { useFetchTicketNotes } from "@/hooks/NoteHooks";
import { useFetchTicketLinks } from "@/hooks/TicketHooks";
import { useFetchPipelineRun } from "@/hooks/PipelineHooks";
import { useTicketRunState } from "@/hooks/TrailHooks";
import { useFetchVisualCheck } from "@/hooks/VisualCheckHooks";
import { useActionState } from "@/hooks/useActionState";
import { useTabPath } from "@/hooks/useTabPath";
import type { Project } from "@/models/Project";
import type { Ticket } from "@/models/Ticket";
import { cn } from "@/lib/utils";

interface TicketPageBodyProps {
  ticket: Ticket;
  project: Project | undefined;
  workspaceId: string;
  onTransition: (statusId: string) => Promise<void>;
  onSetType: (ticketId: string, typeId: string) => Promise<void>;
  onAddLabel: (ticketId: string, label: string) => Promise<void>;
  onRemoveLabel: (ticketId: string, label: string) => Promise<void>;
  /** Rendered inside another page (the Inbox split view), whose detail pane is already the panel. */
  embedded: boolean;
}

export const TicketPageBody = ({ ticket, project, workspaceId, embedded, ...handlers }: TicketPageBodyProps) => {
  const layout = ticketPageLayout(embedded);
  const hasThread = workspaceId !== "";
  const projectProp = project ? { project } : {};
  const { data: notes, error: notesError } = useFetchTicketNotes(ticket.id);
  const hasNotes = !!notes && notes.notes.length > 0;
  const notesFailed = !notes && !!notesError;
  const { data: links } = useFetchTicketLinks(ticket.id);
  const prs = links?.prs ?? [];
  const waiting = useTicketRunState(ticket.project_id, ticket.id) === "waiting";
  const { data: pipeline } = useFetchPipelineRun(ticket.id);
  const { current, tabPath } = useTabPath();
  const onNotes = (hasNotes || notesFailed) && current === "notes";
  const showsChanges = useActionState({ permission: "repos:code", projectId: ticket.project_id }).state === "live" && prs.length > 0;
  const onChanges = showsChanges && current === "changes";
  const { data: visual, error: visualError } = useFetchVisualCheck(ticket.id);
  const hasVisual = !!visual && visual.pages.length > 0;
  const visualFailed = !visual && !!visualError;
  const onVisual = (hasVisual || visualFailed) && current === "visual";
  const unapproved = visual?.shots.some((shot) => shot.state !== "same") ?? false;
  const wide = onNotes || onChanges || onVisual;
  const onThread = hasThread && current === "thread";
  const onTicket = !wide && !onThread;
  const body = ticketBodyLayout(onThread);
  const [detailsOpen, setDetailsOpen] = useState(false);
  const detailsId = useId();

  const tabs: PageTab[] = [
    { value: "ticket", label: "Ticket", dot: pipeline?.can_decide ? "a gate waits for your decision" : undefined },
    { value: "thread", label: "Thread", hidden: !hasThread, dot: waiting ? "needs your answer" : undefined },
    { value: "changes", label: "Changes", hidden: !showsChanges },
    { value: "visual", label: "Visual", hidden: !hasVisual && !visualFailed, dot: unapproved ? "pictures to approve" : undefined },
    { value: "notes", label: "Notes", hidden: !hasNotes && !notesFailed },
  ];
  return (
    <div className={layout.page} data-pane-layout={embedded ? undefined : ""}>
      <TicketDetail
        key={ticket.id}
        ticket={ticket}
        workspaceId={workspaceId}
        layout={layout}
        {...projectProp}
        frameBody={(article) => (
          <div className={body.body}>
            {!wide && <TicketDetailsToggle open={detailsOpen} onOpenChange={setDetailsOpen} controls={detailsId} className={layout.detailsToggle} />}
            {!wide && (
              <div id={detailsId} className={cn(body.rail, detailsOpen && layout.railOpen)}>
                <div className={body.railScroll}>
                  <TicketRail ticket={ticket} workspaceId={workspaceId} {...handlers} />
                </div>
              </div>
            )}
            <PageTabs
              label="Ticket sections"
              tabs={tabs}
              className={cn(body.tabs, wide && layout.tabsWide)}
              trailing={onThread && <TicketThreadMenu workspaceId={workspaceId} ticketId={ticket.id} />}
            >
              {/* The body stays mounted behind the other tabs: the page is still in its live room, which may pick it to load the
                  body, and a rename there commits the body as its editor holds it. */}
              <PageTabsContent value="ticket" behind={!onTicket} className={layout.ticketTab}>
                {article}
                {onTicket && <TicketSubTicketsSection ticket={ticket} />}
                {onTicket && <TicketPipelineSection ticket={ticket} />}
                {onTicket && <AttemptsSection ticketId={ticket.id} workspaceId={workspaceId} />}
                {onTicket && hasThread && <TicketThreadPreview workspaceId={workspaceId} ticketId={ticket.id} threadPath={tabPath("thread")} />}
              </PageTabsContent>
              {hasThread && (
                <PageTabsContent value="thread" className={layout.thread}>
                  <TicketThreadSection workspaceId={workspaceId} ticketId={ticket.id} pane />
                </PageTabsContent>
              )}
              {showsChanges && (
                <PageTabsContent value="changes" className={layout.ticketTab}>
                  <TicketChangesTab ticket={ticket} workspaceId={workspaceId} prs={prs} />
                </PageTabsContent>
              )}
              {visual && hasVisual && (
                <PageTabsContent value="visual" className={layout.ticketTab}>
                  <TicketVisualTab ticket={ticket} check={visual} />
                </PageTabsContent>
              )}
              {visualFailed && (
                <PageTabsContent value="visual" className={layout.ticketTab}>
                  <ErrorDisplay error={visualError} title="Couldn't load the pictures." />
                </PageTabsContent>
              )}
              {notes && hasNotes && (
                <PageTabsContent value="notes" className={layout.ticketTab}>
                  <TicketNotesTab ticketId={ticket.id} notes={notes} gridClassName={layout.notesGrid} railClassName={layout.notesRail} />
                </PageTabsContent>
              )}
              {notesFailed && (
                <PageTabsContent value="notes" className={layout.ticketTab}>
                  <ErrorDisplay error={notesError} title="Couldn't load the notes." />
                </PageTabsContent>
              )}
            </PageTabs>
          </div>
        )}
      />
    </div>
  );
};
