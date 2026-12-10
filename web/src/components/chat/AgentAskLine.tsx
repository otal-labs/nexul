import { Check, MessageCircleQuestion, X } from "lucide-react";

import type { AgentAsk } from "@nexul/client-core/chat";

import { Button } from "@/components/ui/button";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useDecideAsk } from "@/hooks/AskHooks";
import { usePersonNamer } from "@/hooks/usePersonNamer";

const statusText = (ask: AgentAsk, name: string) =>
  ({
    asked: `Waiting for ${name} to agree`,
    accepted: "Agreed, the Agent is answering",
    declined: "Declined",
    replied: "The Agent replied below",
    expired: "Expired after 15 minutes",
    failed: "The Agent couldn't answer",
  })[ask.status];

// Under a question one member's agent asked another's: its status, and Answer or Decline for the member asked.
export const AgentAskLine = ({ messageId, ask }: { messageId: string; ask: AgentAsk }) => {
  const { data: me } = useFetchMe();
  const nameOf = usePersonNamer();
  const decide = useDecideAsk();
  const mine = me?.user.id === ask.target_id;
  const name = mine ? "you" : nameOf(ask.target_id);

  return (
    <div data-slot="agent-ask" data-status={ask.status} className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
      <MessageCircleQuestion className="size-3.5 shrink-0" aria-hidden />
      <span>{`Agent question for ${mine ? "your" : `${name}'s`} Agent · ${statusText(ask, name)}`}</span>
      {mine && ask.status === "asked" && (
        <>
          <Button size="sm" className="h-7 px-2 text-xs pointer-coarse:h-9" loading={decide.isPending} onClick={() => decide.mutate({ messageId, accept: true })}>
            {!decide.isPending && <Check aria-hidden />}
            Let my Agent answer
          </Button>
          <Button variant="outline" size="sm" className="h-7 px-2 text-xs pointer-coarse:h-9" disabled={decide.isPending} onClick={() => decide.mutate({ messageId, accept: false })}>
            <X aria-hidden />
            Decline
          </Button>
        </>
      )}
    </div>
  );
};
