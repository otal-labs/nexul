import { Stack, useLocalSearchParams, useRouter } from "expo-router";
import MessageSquare from "lucide-react-native/icons/message-square";
import { useState } from "react";
import { ScrollView, View } from "react-native";
import { useCSSVariable } from "uniwind";

import { namesAccount, ticketDeveloper, ticketTester, TicketRole } from "@nexul/client-core/ticketPeople";
import { reporterLabel } from "@nexul/client-core/ticketReporter";
import { reportedByMember, TICKET_PAGE_AUTHOR } from "@nexul/client-core/ticketText";
import { StatusKind } from "@nexul/client-core/boardStage";

import { ActionButton } from "@/components/action/ActionButton";
import { TicketClaimField } from "@/components/board/TicketClaim";
import { TestTargetSection } from "@/components/board/TestTargetSection";
import { TicketEvidenceSection } from "@/components/board/TicketEvidenceSection";
import { TicketMergeSection } from "@/components/board/TicketMergeSection";
import { TicketAgentField } from "@/components/board/TicketAgentField";
import { TicketPerson } from "@/components/board/TicketPeople";
import { TicketPriorityField } from "@/components/board/TicketPriorityField";
import { TicketSubTicketsSection } from "@/components/board/TicketSubTicketsSection";
import { TicketStatusField } from "@/components/board/TicketStatusField";
import { TicketTypeBadge } from "@/components/board/TicketTypeBadge";
import { CalendarTitleContext } from "@/components/chat/calendarTitle";
import { DocBody } from "@/components/docs/DocBody";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FactRow } from "@/components/FactRow";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Microheader } from "@/components/Microheader";
import { ActiveRunLine } from "@/components/plays/ActiveRunLine";
import { TargetPlaysSection } from "@/components/plays/TargetPlaysSection";
import { ProjectRevokedGate } from "@/components/project/ProjectRevokedGate";
import { TicketReleaseField } from "@/components/release/TicketReleaseField";
import { ScreenHeader } from "@/components/ScreenHeader";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { useFetchMe } from "@/hooks/AuthHooks";
import { usePersonNamer } from "@/hooks/PeopleHooks";
import { useFetchTicketAgents } from "@/hooks/PlayQueueHooks";
import { useFetchProject } from "@/hooks/ProjectHooks";
import { useFetchProjectStatuses } from "@/hooks/StatusHooks";
import { useActionState } from "@/hooks/useActionState";
import { useFetchTicket, useOpenTicketThread, useReleaseTicketClaim, useSetTicketPerson, useTickTicketTask } from "@/hooks/TicketHooks";
import { useFetchProjectTicketTypes } from "@/hooks/TicketTypeHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { toggleTask } from "@/models/TaskList";
import { ticketKey } from "@/models/Ticket";

// The record's mono id under its title, the web detail header's id chip.
const TicketKey = ({ label }: { label: string }) => <Text className="font-mono text-xs text-muted-foreground">{label}</Text>;

export const TicketScreen = () => {
  const router = useRouter();
  const { id, workspace } = useLocalSearchParams<{ id: string; workspace?: string }>();
  const { data: ticket, error, isPending } = useFetchTicket(id, workspace);
  const { data: project } = useFetchProject(ticket?.project_id);
  const { data: statuses } = useFetchProjectStatuses(ticket?.project_id);
  const { data: ticketTypes } = useFetchProjectTicketTypes(ticket?.project_id);
  const { data: me } = useFetchMe(true);
  const workspaceId = useCurrentWorkspaceId();
  const nameOf = usePersonNamer(workspaceId);
  const { data: agents } = useFetchTicketAgents(ticket?.project_id);
  const setPerson = useSetTicketPerson();
  const openThread = useOpenTicketThread();
  const releaseClaim = useReleaseTicketClaim();
  const [muted] = useCSSVariable(["--color-muted-foreground"]);
  const tick = useTickTicketTask();
  const canTick = useActionState({ permission: "tickets:write", projectId: ticket?.project_id }).state === "live";
  // A refused tick remounts the body, so the box the renderer flipped on the tap goes back to what was saved.
  const [refusals, setRefusals] = useState(0);
  const [moved, setMoved] = useState(false);

  const status = statuses?.find((s) => s.id === ticket?.status);
  const type = ticketTypes?.find((t) => t.id === ticket?.type_id);
  const reporter = ticket?.reporter ? reporterLabel(ticket.reporter, nameOf) : "";

  const assignToMe = () => {
    if (!ticket || !me) return;
    setPerson.mutate({ id: ticket.id, role: TicketRole.Developer, login: me.user.login });
  };

  const tickTask = (index: number, text: string) => {
    if (!ticket) return;
    const body = toggleTask(ticket.body, index, text);
    setMoved(!body);
    if (!body) return setRefusals((n) => n + 1);
    tick.mutate({ ticket, body }, { onError: () => setRefusals((n) => n + 1) });
  };

  const openInChat = () => {
    if (!ticket || !workspaceId) return;
    openThread.mutate(
      { id: ticket.id, workspaceId },
      { onSuccess: (conversation) => router.push(`/chat/${conversation.id}`, { withAnchor: true }) },
    );
  };

  return (
    <ProjectRevokedGate projectId={ticket?.project_id}>
      <ScrollView className="flex-1 bg-background" contentContainerClassName="pb-8">
        <Stack.Screen options={{ title: ticket && project ? ticketKey(ticket, project.prefix) : "" }} />
        {isPending && <LoadingDisplay message="Loading the ticket" />}
        {error && <ErrorDisplay error={error} notFound="This ticket doesn't exist or was deleted." />}
        {ticket && <ScreenHeader eyebrow={project?.name} title={ticket.title} meta={<TicketKey label={ticketKey(ticket, project?.prefix)} />} className="pt-2" />}
        {ticket && (
          <View className="gap-5 px-4">
            <View className="overflow-hidden rounded-xl border border-border bg-card">
              <FactRow label="Status" first>
                <TicketStatusField ticket={ticket} status={status} />
              </FactRow>
              <FactRow label="Priority">
                <TicketPriorityField ticket={ticket} />
              </FactRow>
              <FactRow label="Type">
                {type && <TicketTypeBadge name={type.name} color={type.color} />}
                {!type && <Text className="text-sm text-muted-foreground">None</Text>}
              </FactRow>
              <FactRow label="Developer">
                <TicketPerson holder={ticketDeveloper(ticket)} />
              </FactRow>
              <FactRow label="Agent">
                <TicketAgentField ticket={ticket} agent={agents?.[ticket.id]} />
              </FactRow>
              <FactRow label="Tester">
                <TicketPerson holder={ticketTester(ticket)} />
              </FactRow>
              {reporter !== "" && (
                <FactRow label="Filed by">
                  <Text className="shrink text-right text-row">{reporter}</Text>
                </FactRow>
              )}
              {ticket.claim && (
                <FactRow label="Claimed">
                  <TicketClaimField
                    projectId={ticket.project_id}
                    claim={ticket.claim}
                    releasing={releaseClaim.isPending}
                    onRelease={() => releaseClaim.mutate({ id: ticket.id })}
                  />
                </FactRow>
              )}
              <FactRow label="Release">
                <TicketReleaseField ticketId={ticket.id} />
              </FactRow>
            </View>

            {setPerson.error && <ErrorDisplay error={setPerson.error} className="px-0" />}
            {openThread.error && <ErrorDisplay error={openThread.error} className="px-0" />}
            {releaseClaim.error && <ErrorDisplay error={releaseClaim.error} className="px-0" />}
            <View className="flex-row gap-2">
              {!(me && namesAccount(ticketDeveloper(ticket), me.user)) && (
                <ActionButton
                  permission="tickets:write"
                  projectId={ticket.project_id}
                  verb="assign tickets"
                  name="Assign to me"
                  variant="outline"
                  className="flex-1"
                  onPress={assignToMe}
                  aria-busy={setPerson.isPending}
                >
                  <Text>Assign to me</Text>
                </ActionButton>
              )}
              <Button variant="outline" className="flex-1" onPress={openInChat} disabled={openThread.isPending || !workspaceId}>
                <MessageSquare size={16} color={String(muted)} />
                <Text>Open thread</Text>
              </Button>
            </View>

            <TicketSubTicketsSection ticketId={ticket.id} />
            <TicketMergeSection ticketId={ticket.id} projectId={ticket.project_id} />

            <ActiveRunLine targetType="ticket" targetId={ticket.id} tab="board" />

            {status?.kind === StatusKind.Testing && <TestTargetSection ticketId={ticket.id} />}

            <TicketEvidenceSection ticketId={ticket.id} projectId={ticket.project_id} />

            <TargetPlaysSection targetType="ticket" targetId={ticket.id} projectId={ticket.project_id} stage={status?.kind} tab="board" developerId={ticket.developer_id} />

            <View className="gap-2">
              <Microheader>Description</Microheader>
              {moved && <ErrorDisplay error={new Error("That line changed before the tap reached it. Check it and tap again.")} className="px-0" />}
              {tick.error && <ErrorDisplay error={tick.error} className="px-0" />}
              <CalendarTitleContext value={ticket.title}>
                <DocBody
                  key={refusals}
                  body={ticket.body}
                  pageAuthor={TICKET_PAGE_AUTHOR}
                  holdOutsideImages={!reportedByMember(ticket.reporter)}
                  onTaskPress={canTick && !tick.isPending ? tickTask : undefined}
                />
              </CalendarTitleContext>
            </View>
          </View>
        )}
      </ScrollView>
    </ProjectRevokedGate>
  );
};
