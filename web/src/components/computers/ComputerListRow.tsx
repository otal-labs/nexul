import { useSortable } from "@dnd-kit/sortable";
import { UsersIcon } from "lucide-react";
import { useReducedMotion } from "motion/react";

import { stillPairing } from "@nexul/client-core/addComputer";

import { DrillChevron } from "@/components/computers/DrillChevron";
import { ListPaneRow } from "@/components/listpane/ListPaneRow";
import { SetupProviderMarks } from "@/components/settings/SetupProviderMarks";
import { statusDotFor } from "@/components/settings/SettingsStatus";
import { useFetchComputerSetup } from "@/hooks/ComputerSetupHooks";
import { useFetchPresence } from "@/hooks/PairingHooks";
import { EASE_OUT } from "@/lib/motion";
import { cn } from "@/lib/utils";
import { computerModelName } from "@/models/ModelPick";
import { computersSearch } from "@/models/Agent";
import { computerStateLine } from "@/models/ComputerChecks";
import { providerSetupLines, type Computer } from "@/models/Pairing";

interface ComputerListRowProps {
  computer: Computer;
  rank?: number;
  sortable: boolean;
  selected: boolean;
}

// One computer in your run order, yours or shared: its state as a dot, its name and place, one short state line and its
// set-up providers as marks; the row drags to a new place.
// The hostname its machine gave, as it enrolled or in its facts since, when the name says otherwise, so a machine the
// person doesn't know shows (ADR 0295).
const reportedHost = (computer: Computer) => {
  const host = computer.enrolled_hostname ?? computer.facts?.hostname ?? "";
  return host && host !== computer.name ? host : "";
};

export const ComputerListRow = ({ computer, rank, sortable, selected }: ComputerListRowProps) => {
  const presence = useFetchPresence();
  const reduced = useReducedMotion() ?? false;
  const own = !computer.shared && !!computer.runner && !stillPairing(computer);
  const { data: setup } = useFetchComputerSetup(own ? computer.id : "");
  const { setNodeRef, listeners, transform, transition, isDragging } = useSortable({
    id: computer.id,
    disabled: !sortable,
    transition: reduced ? null : { duration: 200, easing: EASE_OUT },
  });
  const state = computerStateLine(computer, presence.data?.[computer.id]);
  const confirmed = setup ? providerSetupLines(setup).filter((l) => l.state === "confirmed") : [];
  const host = reportedHost(computer);
  const name = computer.shared ? `${computer.shared.owner_name}'s ${computer.name}` : computer.name || "New computer";

  return (
    <ListPaneRow
      to={computersSearch(computer.id)}
      title={name}
      muted={!computer.name || !!computer.plays_off}
      titleClassName="min-w-0 flex-1 font-mono"
      titleIcon={
        <span className="flex items-center">
          {computer.shared && <UsersIcon role="img" aria-label="Shared with you" className="mr-2 size-3 text-muted-foreground" />}
          {/* A fixed column each, so every rank sits at one x whatever number of marks follows. */}
          {rank && (
            <span title="Run order" className="w-7 shrink-0 text-right font-mono text-micro text-muted-foreground tabular-nums">
              #{rank}
            </span>
          )}
          <span className="ml-2 inline-flex min-w-[3.75rem] items-center">
            {confirmed.length > 0 && (
              <SetupProviderMarks lines={confirmed} titleOf={(line) => (setup ? `${line.name} · ${computerModelName(computer, setup, line.provider)}` : line.name)} />
            )}
          </span>
        </span>
      }
      leading={<span aria-hidden className={cn("size-1.5 rounded-full", statusDotFor(state.tone, state.hollow))} />}
      trailing={<DrillChevron />}
      detail={
        <span className="block min-w-0 truncate whitespace-nowrap">
          {state.text}
          {state.seen && <span className={cn(state.tone === "warning" && "text-warning")}>{state.seen}</span>}
          {host && <span className="font-mono"> · {host}</span>}
        </span>
      }
      selected={selected}
      {...(sortable && {
        drag: {
          setNodeRef,
          listeners,
          isDragging,
          style: { transform: transform ? `translate3d(0, ${Math.round(transform.y)}px, 0)` : undefined, transition },
        },
      })}
    />
  );
};
