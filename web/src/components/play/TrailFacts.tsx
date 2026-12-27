import { useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";

import { tokenSplit, tokenTotal } from "@nexul/client-core/tokenUsage";
import { isTrailActive } from "@nexul/client-core/trail";
import { personLabel } from "@nexul/client-core/person";
import { groupOutsideCalls } from "@nexul/client-core/mcpServers";
import { OWN_TOKEN_LINE, PLAY_TOOLSET_LABELS } from "@nexul/client-core/plays";

import { microheaderClass } from "@/components/Microheader";
import { TrailFoundMemories } from "@/components/play/TrailFoundMemories";
import { TrailVersion } from "@/components/play/TrailVersion";
import { WaitingCheckoutFix } from "@/components/play/WaitingCheckoutFix";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { useFetchMemoriesByProject } from "@/hooks/MemoryHooks";
import { computersQuery, useFetchHarnessProviders } from "@/hooks/PairingHooks";
import { useLiveTrailState } from "@/hooks/TrailHooks";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useMemberNamer, usePersonLookup } from "@/hooks/PeopleHooks";
import { useIsViewingAs } from "@/stores/viewAsStore";
import { runnerPresence } from "@/models/ComputerChecks";
import { findModel, slugName } from "@/models/ModelPick";
import { checkoutPasses, passOverLines, type Computer } from "@/models/Pairing";
import { sharedComputerName } from "@/models/SharedComputer";
import type { Trail } from "@/models/Trail";
import { cn } from "@/lib/utils";

interface TrailSharedRunLineProps {
  trail: Trail;
  computer: Computer;
}

// Who ran it on whose computer, when they are two people: the run used a share of someone else's computer.
export const TrailSharedRunLine = ({ trail, computer }: TrailSharedRunLineProps) => {
  const { data: me } = useFetchMe();
  const lookup = usePersonLookup(trail.workspace_id);
  const memberName = useMemberNamer(trail.workspace_id);
  const myID = me?.user?.id;
  const ownComputerOthersRun = !computer.shared && !!myID && trail.starter_id !== myID;
  const owner = computer.shared?.owner_name ?? (ownComputerOthersRun && myID ? personLabel(lookup(myID)) : "");
  if (!owner) return null;
  return (
    <span className="text-xs text-muted-foreground">
      Run by {memberName(trail.starter_id)} using {owner}'s {computer.name}
    </span>
  );
};

interface TrailFactsProps {
  trail: Trail;
}

interface FactProps {
  label: string;
  className?: string;
  children: ReactNode;
}

const Fact = ({ label, className, children }: FactProps) => (
  <div className={cn("min-w-0 space-y-1.5", className)}>
    <dt className={microheaderClass}>{label}</dt>
    <dd className="text-sm text-foreground">{children}</dd>
  </div>
);

const Muted = ({ children }: { children: ReactNode }) => <span className="text-muted-foreground">{children}</span>;

// The computer by the name the viewer knows it by and, when a runner reaches it, whether that runner is connected now; an
// ended run says "now", so a computer back online doesn't read as contradicting the run's own error.
const ComputerName = ({ trail }: TrailFactsProps) => {
  const viewing = useIsViewingAs();
  const ended = !isTrailActive(useLiveTrailState(trail));
  const { data: computers, isError } = useQuery({ ...computersQuery, enabled: trail.computer_id !== "" && !viewing });
  const shown = trail.computer_id !== "" && !viewing;
  const computer = shown ? computers?.find((c) => c.id === trail.computer_id) : undefined;
  const presence = computer?.runner && runnerPresence(computer.runner);

  return (
    <>
      {trail.computer_id === "" && <Muted>No computer took it</Muted>}
      {trail.computer_id !== "" && viewing && <Muted>Not shown while viewing as another member</Muted>}
      {shown && !computers && isError && <Muted>Couldn't load the computer</Muted>}
      {shown && !computers && !isError && <Muted>Loading…</Muted>}
      {shown && computers && !computer && <Muted>A computer you can't see</Muted>}
      {computer && <span className="font-medium break-words">{sharedComputerName(computer)}</span>}
      {presence && <SettingsStatus tone={presence.tone}>{ended ? `${presence.text} now` : presence.text}</SettingsStatus>}
      {computer && <TrailSharedRunLine trail={trail} computer={computer} />}
    </>
  );
};

// The computer, then each one the run passed over before it and why, with the fix for a checkout on a computer of the viewer's own.
const TrailComputer = ({ trail }: TrailFactsProps) => {
  const passedOver = trail.passed_over ?? [];
  const fixes = checkoutPasses(passedOver);
  return (
    <span className="flex min-w-0 flex-col gap-0.5">
      <ComputerName trail={trail} />
      {passedOver.length > 0 && <span className="text-xs text-pretty break-words text-muted-foreground">Passed over: {passOverLines(passedOver)}</span>}
      {fixes.map((pass) => (
        <WaitingCheckoutFix key={pass.computer_id} projectId={trail.project_id} pass={pass} />
      ))}
    </span>
  );
};

// The model by the name its computer lists it under, its slug's words while the computer can't say, and the computer's default when none was picked.
const TrailModel = ({ trail }: TrailFactsProps) => {
  const viewing = useIsViewingAs();
  const { data: providers } = useFetchHarnessProviders(trail.model === "" || viewing ? "" : trail.computer_id);
  const provider = providers?.find((p) => p.id === trail.provider);
  const model = findModel(providers ?? [], { provider: trail.provider, model: trail.model });

  return (
    <span className="flex min-w-0 flex-col gap-0.5">
      {trail.model === "" && trail.computer_id === "" && <Muted>None</Muted>}
      {trail.model === "" && trail.computer_id !== "" && <Muted>The computer's default</Muted>}
      {model && <span className="font-medium break-words">{model.name}</span>}
      {trail.model !== "" && !model && <span className="font-medium break-words">{slugName(trail.model)}</span>}
      {trail.model !== "" && <span className="text-xs text-muted-foreground">{provider?.name ?? trail.provider}</span>}
    </span>
  );
};

// The play's Nexul tools the run was given; a narrowed run reached Nexul on a token of its own, revoked when it ended.
const TrailToolset = ({ trail }: TrailFactsProps) => {
  const toolset = trail.toolset ?? "full";
  return (
    <span className="flex min-w-0 flex-col gap-0.5">
      <span className="font-medium">{PLAY_TOOLSET_LABELS[toolset]}</span>
      {toolset !== "full" && <span className="text-xs text-muted-foreground">{OWN_TOKEN_LINE}</span>}
    </span>
  );
};

// The memories it was told to read, by their titles once the project's list answers; a deleted one keeps a placeholder, unlinked.
const PickedMemories = ({ trail }: TrailFactsProps) => {
  const { data: memories, isError } = useFetchMemoriesByProject(trail.selected_memory_ids.length > 0 ? trail.project_id : "");
  const picked = trail.selected_memory_ids.map((id) => {
    const memory = memories?.find((m) => m.id === id);
    return { id, title: memory?.title ?? "Deleted memory", deleted: !memory };
  });

  return (
    <>
      {picked.length === 0 && <Muted>None picked</Muted>}
      {picked.length > 0 && !memories && isError && <Muted>Couldn't load the memories</Muted>}
      {picked.length > 0 && !memories && !isError && <Muted>Loading…</Muted>}
      {picked.length > 0 && memories && <TrailFoundMemories projectId={trail.project_id} memories={picked} />}
    </>
  );
};

// Where the run went and what it was given, in one row whose places hold for every run, then the memories under it.
export const TrailFacts = ({ trail }: TrailFactsProps) => {
  const state = useLiveTrailState(trail);

  return (
    <dl className="grid grid-cols-3 gap-x-8 gap-y-5">
      <Fact label={isTrailActive(state) ? "Runs on" : "Ran on"}>
        <TrailComputer trail={trail} />
      </Fact>
      <Fact label="Model">
        <TrailModel trail={trail} />
      </Fact>
      <Fact label="Instructions">
        {trail.instructions_version !== undefined && <TrailVersion trail={trail} version={trail.instructions_version} />}
        {trail.instructions_version === undefined && <Muted>Version not recorded</Muted>}
      </Fact>
      <Fact label="Nexul tools">
        <TrailToolset trail={trail} />
      </Fact>
      {trail.usage && (
        <Fact label="Tokens">
          <span className="flex min-w-0 flex-col gap-0.5">
            <span className="font-medium">{tokenTotal(trail.usage)}</span>
            <span className="text-xs text-muted-foreground">{tokenSplit(trail.usage)}</span>
          </span>
        </Fact>
      )}
      {(trail.masked ?? 0) > 0 && (
        <Fact label="Masked">
          <span className="flex min-w-0 flex-col gap-0.5">
            <span className="font-medium">{trail.masked === 1 ? "1 secret" : `${trail.masked} secrets`}</span>
            <span className="text-xs text-muted-foreground">Hidden before the steps were saved</span>
          </span>
        </Fact>
      )}
      {trail.inputs && Object.keys(trail.inputs).length > 0 && (
        <Fact label="Inputs" className="col-span-full">
          <span className="technical flex flex-wrap gap-x-4 gap-y-1">
            {Object.entries(trail.inputs).map(([name, value]) => (
              <span key={name} className="min-w-0 break-all">
                <span className="text-muted-foreground">{name}</span> {value}
              </span>
            ))}
          </span>
        </Fact>
      )}
      <Fact label="Memories" className="col-span-full">
        <PickedMemories trail={trail} />
      </Fact>
      {trail.found_memories && trail.found_memories.length > 0 && (
        <Fact label="Read by itself" className="col-span-full">
          <TrailFoundMemories projectId={trail.project_id} memories={trail.found_memories} />
        </Fact>
      )}
      {trail.outside_calls && trail.outside_calls.length > 0 && (
        <Fact label="MCP server calls" className="col-span-full">
          <ul className="space-y-0.5">
            {groupOutsideCalls(trail.outside_calls).map((call) => (
              <li key={call.key} className="break-words">
                {call.server} <span className="technical">{call.tool}</span>
                <span className="text-xs text-muted-foreground">
                  {" "}
                  {call.times === 1 ? "once" : `${call.times} times`}
                  {call.failed > 0 && `, ${call.failed} did not work`}
                </span>
              </li>
            ))}
          </ul>
        </Fact>
      )}
    </dl>
  );
};
