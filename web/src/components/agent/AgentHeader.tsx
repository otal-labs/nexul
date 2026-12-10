import { ChevronRightIcon } from "lucide-react";
import { useSearchParams } from "react-router";

import { ActionButton } from "@/components/action/ActionButton";
import { PageHeader } from "@/components/PageHeader";
import { RunCapsButton } from "@/components/agent/RunCapsButton";
import { Button } from "@/components/ui/button";
import { useFetchPresence, useListComputers } from "@/hooks/PairingHooks";
import { usePlayDialogs } from "@/hooks/usePlayDialogs";
import { cn } from "@/lib/utils";
import { COMPUTERS_PARAM, type AgentTab } from "@/models/Agent";
import { computerReadiness } from "@/models/ComputerChecks";

// Opens the Computers dialog, which reads `?computers=`; the dot and "2 of 4 ready" say how many of the finished computers can take a run.
const ComputersButton = () => {
  const [, setParams] = useSearchParams();
  const { data } = useListComputers();
  const presence = useFetchPresence();
  const computers = data?.filter((c) => !c.unfinished);
  const ready = computers?.filter((c) => computerReadiness(c, presence.data?.[c.id]).state === "ready").length ?? 0;

  return (
    <Button
      type="button"
      variant="outline"
      onClick={() =>
        setParams((current) => {
          const next = new URLSearchParams(current);
          next.set(COMPUTERS_PARAM, "");
          return next;
        })
      }
    >
      <span aria-hidden className={cn("size-1.5 rounded-full", ready > 0 ? "bg-success" : "bg-muted-foreground/50")} />
      Computers
      {computers && (
        <span className="text-xs text-muted-foreground tabular-nums">
          {ready} of {computers.length} ready
        </span>
      )}
      <ChevronRightIcon aria-hidden className="size-3.5 text-muted-foreground" />
    </Button>
  );
};

// New ticket play, New doc play and so on: the create form with the tab's type already set.
export const NewPlayButton = ({ tab }: { tab: AgentTab }) => {
  const { create } = usePlayDialogs();
  return (
    <ActionButton permission="plays:write" verb="create plays" type="button" onClick={() => void create(tab)}>
      New {tab} play
    </ActionButton>
  );
};

export const AgentHeader = ({ tab }: { tab: AgentTab }) => (
  <PageHeader
    title="Agent"
    className="border-b-0 pb-4"
    actions={
      <>
        <RunCapsButton />
        <ComputersButton />
        <NewPlayButton tab={tab} />
      </>
    }
  />
);
