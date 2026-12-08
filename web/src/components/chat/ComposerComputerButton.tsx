import { MonitorIcon } from "lucide-react";

import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { statusDotFor } from "@/components/settings/SettingsStatus";
import { useAgentComputer } from "@/hooks/useAgentComputer";
import { useFetchPresence } from "@/hooks/PairingHooks";
import { cn } from "@/lib/utils";
import { computerStateLine } from "@/models/ComputerChecks";
import type { Computer } from "@/models/Pairing";

interface ComposerComputerButtonProps {
  conversationId: string;
}

const RUN_ORDER = "run-order";

const nameOf = (computer: Computer) => (computer.shared ? `${computer.shared.owner_name}'s ${computer.name}` : computer.name);

// Picks the computer this conversation's @Agent turns run on; with one computer there is nothing to pick.
export const ComposerComputerButton = ({ conversationId }: ComposerComputerButtonProps) => {
  const { computers, computerId, pick } = useAgentComputer(conversationId);
  const presence = useFetchPresence();
  const picked = computers.find((c) => c.id === computerId);
  if (computers.length < 2) return null;
  const label = picked ? `@Agent runs on ${nameOf(picked)}` : "@Agent runs on your run order";

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          type="button"
          size={picked ? "sm" : "icon"}
          variant="ghost"
          aria-label={label}
          title={label}
          className={cn("text-muted-foreground hover:text-foreground", picked && "h-9 max-w-36 gap-1.5 px-2 text-foreground")}
        >
          <MonitorIcon className="size-4" aria-hidden />
          {picked && <span className="truncate font-mono text-xs">{nameOf(picked)}</span>}
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-64">
        <DropdownMenuLabel className="text-xs font-normal text-muted-foreground">@Agent runs on</DropdownMenuLabel>
        <DropdownMenuRadioGroup value={computerId || RUN_ORDER} onValueChange={(id) => pick(id === RUN_ORDER ? "" : id)}>
          <DropdownMenuRadioItem value={RUN_ORDER} className="items-start [&>span:first-child]:top-2">
            <span className="flex flex-col">
              <span>Run order</span>
              <span className="text-xs text-muted-foreground">The first ready computer, or the run's own</span>
            </span>
          </DropdownMenuRadioItem>
          <DropdownMenuSeparator />
          {computers.map((computer) => {
            const state = computerStateLine(computer, presence.data?.[computer.id]);
            return (
              <DropdownMenuRadioItem key={computer.id} value={computer.id} className="items-start [&>span:first-child]:top-2">
                <span className="flex min-w-0 flex-col">
                  <span className="flex items-center gap-2 font-mono">
                    <span aria-hidden className={cn("size-1.5 shrink-0 rounded-full", statusDotFor(state.tone, state.hollow))} />
                    <span className="truncate">{nameOf(computer)}</span>
                  </span>
                  <span className="truncate text-xs text-muted-foreground">
                    {state.text}
                    {state.seen}
                  </span>
                </span>
              </DropdownMenuRadioItem>
            );
          })}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
};
