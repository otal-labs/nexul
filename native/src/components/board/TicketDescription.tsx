import { useState } from "react";
import { View } from "react-native";

import { reportedByMember, TICKET_PAGE_AUTHOR } from "@nexul/client-core/ticketText";

import { CalendarTitleContext } from "@/components/chat/calendarTitle";
import { DocBody } from "@/components/docs/DocBody";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { useActionState } from "@/hooks/useActionState";
import { useTickTicketTask } from "@/hooks/TicketHooks";
import { toggleTask } from "@/models/TaskList";
import type { Ticket } from "@/models/Ticket";

// The ticket's words, straight on the ground, with its boxes ticked in place.
export const TicketDescription = ({ ticket }: { ticket: Ticket }) => {
  const tick = useTickTicketTask();
  const canTick = useActionState({ permission: "tickets:write", projectId: ticket.project_id }).state === "live";
  // A refused tick remounts the body, so the box the renderer flipped on the tap goes back to what was saved.
  const [refusals, setRefusals] = useState(0);
  const [moved, setMoved] = useState(false);

  const tickTask = (index: number, text: string) => {
    const body = toggleTask(ticket.body, index, text);
    setMoved(!body);
    if (!body) return setRefusals((n) => n + 1);
    tick.mutate({ ticket, body }, { onError: () => setRefusals((n) => n + 1) });
  };

  return (
    <View className="px-5">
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
  );
};

// Its words are on their way; the title and the chips above came from the board.
export const TicketDescriptionSkeleton = () => (
  <View accessible role="progressbar" aria-label="Loading the description" className="gap-3 px-5 py-1">
    <View className="h-3 rounded-full bg-card" />
    <View className="h-3 w-11/12 rounded-full bg-card" />
    <View className="h-3 w-3/5 rounded-full bg-card" />
  </View>
);
