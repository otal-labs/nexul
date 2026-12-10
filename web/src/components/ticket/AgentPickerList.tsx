import { Bot, CheckIcon } from "lucide-react";

import { Microheader } from "@/components/Microheader";
import { menuItemClass } from "@/components/ticket/ticketFormPillStyles";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useFetchAssignablePlays } from "@/hooks/PlayHooks";
import { useAssignPlay, useCancelQueuedRun, useFetchPlayQueue } from "@/hooks/PlayQueueHooks";
import type { Ticket } from "@/models/Ticket";
import { useWorkspaceStore } from "@/stores/workspaceStore";

interface AgentPickerListProps {
  ticket: Ticket;
  onPicked: () => void;
}

const selectedMark = <CheckIcon className="ml-auto size-3.5 shrink-0" aria-hidden />;

// The plays a ticket can be assigned to, under the people: picking one queues it on the picker's own computer.
export const AgentPickerList = ({ ticket, onPicked }: AgentPickerListProps) => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: plays } = useFetchAssignablePlays(workspaceId, ticket.project_id);
  // Read only while the picker is open: the picker marks and takes back only the viewer's own waiting assignment.
  const { data: queue } = useFetchPlayQueue("ticket", ticket.id);
  const { data: me } = useFetchMe();
  const assign = useAssignPlay();
  const cancel = useCancelQueuedRun();
  const mine = queue?.items.find((it) => it.status === "queued" && it.moment === "ticket.assigned" && it.person_id === me?.user.id);
  if (!plays || plays.length === 0) return null;

  return (
    <div className="mt-1.5 border-t border-border pt-1.5">
      <Microheader className="px-1 pb-1.5">Agent</Microheader>
      <div className="flex max-h-40 flex-col gap-0.5 overflow-y-auto">
        {mine && (
          <button
            type="button"
            className={menuItemClass}
            onClick={() => {
              cancel.mutate(mine.id);
              onPicked();
            }}
          >
            <Bot className="size-4 shrink-0 text-muted-foreground" aria-hidden />
            <span className="text-muted-foreground">No agent</span>
          </button>
        )}
        {plays.map((play) => (
          <button
            key={play.id}
            type="button"
            aria-pressed={mine?.play_id === play.id}
            title={`Queue ${play.label} on your computer`}
            className={menuItemClass}
            onClick={() => {
              assign.mutate({ playId: play.id, ticketId: ticket.id });
              onPicked();
            }}
          >
            <Bot className="size-4 shrink-0" aria-hidden />
            <span className="min-w-0 truncate">{play.label}</span>
            {mine?.play_id === play.id && selectedMark}
          </button>
        ))}
      </div>
    </div>
  );
};
