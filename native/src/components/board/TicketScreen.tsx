import { useQueryClient } from "@tanstack/react-query";
import { useLocalSearchParams, useNavigation, useRouter } from "expo-router";

import { TicketFooter } from "@/components/board/TicketFooter";
import { TicketRecord } from "@/components/board/TicketRecord";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { ProjectRevokedGate } from "@/components/project/ProjectRevokedGate";
import { Screen, ScreenFill, ScreenScroll } from "@/components/screen/Screen";
import { RecordSkeleton } from "@/components/Skeleton";
import { CapsuleButton } from "@/components/ui/capsule";
import { Ellipsis } from "@/components/ui/glyphs";
import { knownTicketThread, messagesQuery } from "@/hooks/ChatHooks";
import { useFetchProject } from "@/hooks/ProjectHooks";
import { useFetchTicket } from "@/hooks/TicketHooks";
import { useActionState } from "@/hooks/useActionState";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { useReadAhead } from "@/lib/readAhead";
import { NEW_THREAD } from "@/models/Chat";
import { ticketKey } from "@/models/Ticket";

const GONE = "This ticket doesn't exist or was deleted.";

export const TicketScreen = () => {
  const router = useRouter();
  const navigation = useNavigation();
  const { id, workspace } = useLocalSearchParams<{ id: string; workspace?: string }>();
  const { data: ticket, error, isPending, isPlaceholderData } = useFetchTicket(id, workspace);
  const { data: project } = useFetchProject(ticket?.project_id);
  const workspaceId = useCurrentWorkspaceId();
  const client = useQueryClient();
  const readAhead = useReadAhead();
  // Every act in the … sheet writes the ticket, so a role that never could isn't offered it.
  const hasActions = useActionState({ permission: "tickets:write", projectId: ticket?.project_id }).state !== "hidden";

  const openThread = () => {
    if (!ticket || !navigation.isFocused()) return;
    const known = knownTicketThread(client, workspaceId, ticket.id);
    if (known) readAhead(messagesQuery.options(known));
    router.push({ pathname: "/chat/[id]", params: known ? { id: known } : { id: NEW_THREAD, ticket: ticket.id } }, { withAnchor: true });
  };

  return (
    <ProjectRevokedGate projectId={ticket?.project_id}>
      <Screen
        title={ticket?.title ?? "Ticket"}
        eyebrow={ticket && project && ticketKey(ticket, project.prefix)}
        actions={
          ticket && (
            <>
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
        footer={ticket && <TicketFooter ticket={ticket} onOpenThread={openThread} />}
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
            <TicketRecord ticket={ticket} bodyPending={isPlaceholderData} />
          </ScreenScroll>
        )}
      </Screen>
    </ProjectRevokedGate>
  );
};
