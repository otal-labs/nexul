import { View } from "react-native";

import { StatusKind } from "@nexul/client-core/boardStage";
import { reporterLabel } from "@nexul/client-core/ticketReporter";

import { TestTargetSection } from "@/components/board/TestTargetSection";
import { TicketChips } from "@/components/board/TicketChips";
import { TicketDescription, TicketDescriptionSkeleton } from "@/components/board/TicketDescription";
import { TicketEvidenceSection } from "@/components/board/TicketEvidenceSection";
import { TicketMergeSection } from "@/components/board/TicketMergeSection";
import { TicketPlaysSection } from "@/components/board/TicketPlaysSection";
import { TicketPullRequestSection } from "@/components/board/TicketPullRequestSection";
import { TicketSubTicketsSection } from "@/components/board/TicketSubTicketsSection";
import { TicketWorkSection } from "@/components/board/TicketWorkSection";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Text } from "@/components/ui/text";
import { usePersonNamer } from "@/hooks/PeopleHooks";
import { useFetchProject } from "@/hooks/ProjectHooks";
import { useFetchProjectStatuses } from "@/hooks/StatusHooks";
import { useTicketRefusal } from "@/hooks/TicketChangeHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { ticketKey, type Ticket } from "@/models/Ticket";

// What the ticket is, then its words, then a well for each thing that is going on; a section with nothing to say stays out.
export const TicketRecord = ({ ticket, bodyPending }: { ticket: Ticket; bodyPending: boolean }) => {
  const { data: project } = useFetchProject(ticket.project_id);
  const { data: statuses } = useFetchProjectStatuses(ticket.project_id);
  const refusal = useTicketRefusal(ticket.id);
  const nameOf = usePersonNamer(useCurrentWorkspaceId());
  const reporter = ticket.reporter ? reporterLabel(ticket.reporter, nameOf) : "";
  const status = statuses?.find((s) => s.id === ticket.status);
  return (
    <>
      <RecordTitle eyebrow={project ? ticketKey(ticket, project.prefix) : " "} title={ticket.title} className="pb-3.5" />
      <TicketChips ticket={ticket} status={status} />
      {refusal && <ErrorDisplay error={refusal} className="pt-3" />}
      <View className="pb-4 pt-4">
        {bodyPending && <TicketDescriptionSkeleton />}
        {!bodyPending && <TicketDescription ticket={ticket} />}
      </View>
      <View className="gap-3.5 px-2.5">
        <TicketWorkSection ticket={ticket} />
        <TicketSubTicketsSection ticketId={ticket.id} projectId={ticket.project_id} />
        <TicketMergeSection ticketId={ticket.id} projectId={ticket.project_id} />
        <TicketPullRequestSection ticketId={ticket.id} />
        {status?.kind === StatusKind.Testing && <TestTargetSection ticketId={ticket.id} />}
        <TicketEvidenceSection ticketId={ticket.id} projectId={ticket.project_id} />
        <TicketPlaysSection ticket={ticket} stage={status?.kind} />
      </View>
      {reporter !== "" && <Text className="px-5 pt-4 text-row text-muted-foreground">{`Filed by ${reporter}`}</Text>}
    </>
  );
};
