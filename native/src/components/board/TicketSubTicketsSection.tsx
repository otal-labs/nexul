import { useRouter } from "expo-router";
import { useState } from "react";

import { LinkedTicketRow } from "@/components/board/LinkedTicketRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useFetchProjectStatuses } from "@/hooks/StatusHooks";
import { ticketQuery } from "@/hooks/TicketHooks";
import { useFetchTicketLinkSet } from "@/hooks/TicketLinkHooks";
import { useReadAhead } from "@/lib/readAhead";

const SHOWN = 8;

// The ticket this one is a sub-ticket of, and its own sub-tickets with how many are done; nothing when it has neither.
export const TicketSubTicketsSection = ({ ticketId, projectId }: { ticketId: string; projectId: string }) => {
  const router = useRouter();
  const { data: links, error } = useFetchTicketLinkSet(ticketId);
  const { data: statuses } = useFetchProjectStatuses(projectId);
  const readAhead = useReadAhead();
  const [all, setAll] = useState(false);
  const open = (id: string) => {
    readAhead(ticketQuery.options(id, ""));
    router.push(`/board/ticket/${id}`);
  };
  const stageOf = (statusId: string) => statuses?.find((s) => s.id === statusId)?.kind;
  const children = links?.children ?? [];
  const shown = all ? children : children.slice(0, SHOWN);
  const done = children.filter((t) => t.done).length;
  return (
    <>
      {error && <ErrorDisplay error={error} className="px-1" />}
      {links?.parent && (
        <Well title="Parent">
          <LinkedTicketRow ticket={links.parent} stage={stageOf(links.parent.status)} onOpen={open} />
        </Well>
      )}
      {children.length > 0 && (
        <Well title="Sub-tickets" trailing={`${done} of ${children.length} done`}>
          {shown.map((t) => (
            <LinkedTicketRow key={t.id} ticket={t} stage={stageOf(t.status)} onOpen={open} />
          ))}
          {shown.length < children.length && (
            <Button variant="ghost" size="sm" className="ml-7 self-start" onPress={() => setAll(true)}>
              <Text className="text-muted-foreground">{`${children.length - shown.length} more`}</Text>
            </Button>
          )}
        </Well>
      )}
    </>
  );
};
