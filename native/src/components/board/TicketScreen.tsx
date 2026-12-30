import { useLocalSearchParams, useRouter } from "expo-router";

import { TicketFooter } from "@/components/board/TicketFooter";
import { TicketRecord } from "@/components/board/TicketRecord";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { ProjectRevokedGate } from "@/components/project/ProjectRevokedGate";
import { Screen, ScreenFill, ScreenScroll } from "@/components/screen/Screen";
import { RecordSkeleton } from "@/components/Skeleton";
import { CapsuleButton } from "@/components/ui/capsule";
import { Ellipsis, MessageSquare } from "@/components/ui/glyphs";
import { useFetchProject } from "@/hooks/ProjectHooks";
import { useFetchTicket, useOpenTicketThread } from "@/hooks/TicketHooks";
import { useActionState } from "@/hooks/useActionState";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { ticketKey } from "@/models/Ticket";

const GONE = "This ticket doesn't exist or was deleted.";

export const TicketScreen = () => {
  const router = useRouter();
  const { id, workspace } = useLocalSearchParams<{ id: string; workspace?: string }>();
  const { data: ticket, error, isPending, isPlaceholderData } = useFetchTicket(id, workspace);
  const { data: project } = useFetchProject(ticket?.project_id);
  const workspaceId = useCurrentWorkspaceId();
  const thread = useOpenTicketThread();
  // Every act in the … sheet writes the ticket, so a role that never could isn't offered it.
  const hasActions = useActionState({ permission: "tickets:write", projectId: ticket?.project_id }).state !== "hidden";

  const openThread = () => {
    if (!ticket || !workspaceId) return;
    thread.mutate({ id: ticket.id, workspaceId }, { onSuccess: (conversation) => router.push(`/chat/${conversation.id}`, { withAnchor: true }) });
  };
  const waiting = thread.isPending || !workspaceId;

  return (
    <ProjectRevokedGate projectId={ticket?.project_id}>
      <Screen
        title={ticket?.title ?? "Ticket"}
        eyebrow={ticket && project && ticketKey(ticket, project.prefix)}
        actions={
          ticket && (
            <>
              <CapsuleButton icon={MessageSquare} label="Open thread" disabled={waiting} onPress={openThread} />
              {hasActions && (
                <CapsuleButton
                  icon={Ellipsis}
                  label="More for this ticket"
                  onPress={() => router.push({ pathname: "/board/ticket-actions", params: { ticketId: ticket.id } })}
                />
              )}
            </>
          )
        }
        footer={ticket && <TicketFooter ticket={ticket} onOpenThread={openThread} opening={waiting} />}
      >
        {!ticket && (
          <ScreenFill>
            {isPending && <RecordSkeleton message="Loading the ticket" />}
            {error && <ErrorDisplay error={error} notFound={GONE} />}
          </ScreenFill>
        )}
        {ticket && (
          <ScreenScroll>
            {error && <ErrorDisplay error={error} notFound={GONE} />}
            {thread.error && <ErrorDisplay error={thread.error} />}
            <TicketRecord ticket={ticket} bodyPending={isPlaceholderData} />
          </ScreenScroll>
        )}
      </Screen>
    </ProjectRevokedGate>
  );
};
