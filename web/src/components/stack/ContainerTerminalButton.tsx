import { Suspense, useState } from "react";
import { SquareTerminalIcon } from "lucide-react";

import { machineAnswer } from "@nexul/client-core/actionState";

import { ActionButton } from "@/components/action/ActionButton";
import { LazyTerminalDialog } from "@/components/terminal/LazyTerminal";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { useOpenContainerTerminal } from "@/hooks/MachineCommandHooks";
import { terminalSocketPath, type ComputerCommand } from "@/models/ComputerCommand";
import type { Machine } from "@/models/Runner";
import type { Container } from "@/models/Stack";

interface ContainerTerminalButtonProps {
  container: Container;
  machine: Machine;
  // Whether the container runs: only then is there a shell to open. One already open keeps its window, which says why it ended.
  up: boolean;
}

// Opens a shell inside a service's container, for holders of Run commands on its machine; the machine's switch locks it.
export const ContainerTerminalButton = ({ container, machine, up }: ContainerTerminalButtonProps) => {
  const openTerminal = useOpenContainerTerminal(machine.id);
  const [terminal, setTerminal] = useState<ComputerCommand | null>(null);
  return (
    <>
      {up && (
        <Tooltip>
          <TooltipTrigger asChild>
            <span className="inline-flex">
              <ActionButton
                permission="machines:shell"
                answer={machineAnswer(machine, "machines:shell")}
                verb="open a terminal in this container"
                blocked={machine.shell_enabled ? undefined : `Commands from Nexul are off on ${machine.name}. Turn them on under Runners.`}
                type="button"
                variant="ghost"
                size="icon"
                className="size-7 text-muted-foreground"
                aria-label={`Terminal in ${container.name}`}
                loading={openTerminal.isPending}
                onClick={() => openTerminal.mutate({ stackId: container.stack_id, service: container.name }, { onSuccess: setTerminal })}
              >
                <SquareTerminalIcon aria-hidden />
              </ActionButton>
            </span>
          </TooltipTrigger>
          <TooltipContent>Terminal</TooltipContent>
        </Tooltip>
      )}
      {terminal && (
        <Suspense fallback={null}>
          <LazyTerminalDialog title={terminal.container ?? container.name} socketPath={terminalSocketPath(terminal)} onClose={() => setTerminal(null)} />
        </Suspense>
      )}
    </>
  );
};
