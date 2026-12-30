import { useLocalSearchParams, useRouter } from "expo-router";

import { claimValue } from "@nexul/client-core/ticketClaim";
import { namesAccount, ticketDeveloper, TicketRole } from "@nexul/client-core/ticketPeople";

import { ActionRow } from "@/components/action/ActionRow";
import type { MergeSheetParams } from "@/components/board/TicketMergeSection";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Skeleton } from "@/components/Skeleton";
import { Bot, GitMerge, LockKeyholeOpen, PriorityHigh, UserCheck } from "@/components/ui/glyphs";
import { Well } from "@/components/Well";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useFetchProject } from "@/hooks/ProjectHooks";
import { useReleaseTicketClaim, useSetTicketPerson } from "@/hooks/TicketChangeHooks";
import { useFetchTicket } from "@/hooks/TicketHooks";
import { useFetchTicketLinkSet } from "@/hooks/TicketLinkHooks";
import { ticketKey } from "@/models/Ticket";

// A ticket's rarer acts. Each closes the sheet on the tap and shows on the ticket under it.
export const TicketActionsSheet = () => {
  const router = useRouter();
  const { ticketId } = useLocalSearchParams<{ ticketId: string }>();
  const { data: ticket, error, isPending } = useFetchTicket(ticketId);
  const { data: project } = useFetchProject(ticket?.project_id);
  const { data: links } = useFetchTicketLinkSet(ticketId);
  const { data: me } = useFetchMe(true);
  const setPerson = useSetTicketPerson();
  const releaseClaim = useReleaseTicketClaim();
  const write = { permission: "tickets:write", projectId: ticket?.project_id } as const;
  const canTake = !!ticket && !!me && !namesAccount(ticketDeveloper(ticket), me.user);
  const canMerge = !!links && !links.merged_into && !links.merge_proposed_into;

  const assignToMe = () => {
    if (me) setPerson.mutate({ id: ticketId, role: TicketRole.Developer, login: me.user.login });
    router.back();
  };
  const pick = (pathname: "/board/priority-picker" | "/board/agent-picker") => () => {
    router.back();
    router.push({ pathname, params: { ticketId } });
  };
  const merge = () => {
    const params: MergeSheetParams = { action: "merge", ticketId, projectId: ticket?.project_id ?? "" };
    router.back();
    router.push({ pathname: "/board/merge", params: { ...params } });
  };
  const release = () => {
    releaseClaim.mutate({ id: ticketId });
    router.back();
  };

  return (
    <SheetBody>
      <SheetTitle title={ticket && project ? `${ticketKey(ticket, project.prefix)} in ${project.name}` : "Ticket"} />
      {isPending && <Skeleton message="Loading the ticket" rows={3} />}
      {error && <ErrorDisplay error={error} />}
      {ticket && (
        <Well className="mx-3 bg-popover-card">
          {canTake && <ActionRow {...write} verb="assign tickets" icon={UserCheck} name="Assign to me" onPress={assignToMe} />}
          <ActionRow {...write} verb="set a ticket's priority" icon={PriorityHigh} name="Set priority" onPress={pick("/board/priority-picker")} />
          <ActionRow permission="plays:run" projectId={ticket.project_id} verb="assign a ticket to an agent" icon={Bot} name="Assign an agent" onPress={pick("/board/agent-picker")} />
          {canMerge && <ActionRow {...write} verb="merge tickets" icon={GitMerge} name="Merge into…" onPress={merge} />}
          {ticket.claim && (
            <ActionRow {...write} verb="release a ticket's claim" icon={LockKeyholeOpen} name="Release claim" sub={claimValue(ticket.claim)} onPress={release} />
          )}
        </Well>
      )}
    </SheetBody>
  );
};
