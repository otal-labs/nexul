import { HammerIcon } from "lucide-react";

import { SettingsCard } from "@/components/settings/SettingsCard";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useFetchDeployTargets } from "@/hooks/MachineHooks";
import { useUpdateStack } from "@/hooks/StackHooks";
import type { Stack } from "@/models/Stack";

interface StackBuildMachineCardProps {
  stack: Stack;
}

// A select has no empty value, so "where it runs" needs one no machine can have: a machine's name is never blank.
const WHERE_IT_RUNS = " ";

export const StackBuildMachineCard = ({ stack }: StackBuildMachineCardProps) => {
  const { data: targets } = useFetchDeployTargets();
  const update = useUpdateStack();
  // The one chosen stays on the list for someone who may not deploy to it.
  const names = new Set([...(targets ?? []).map((t) => t.name), ...(stack.build_machine ? [stack.build_machine] : [])]);
  names.delete(stack.machine);
  return (
    <SettingsCard
      id="build-machine"
      title="Build machine"
      icon={HammerIcon}
      description={`Another machine can build the image and send it to ${stack.machine}, which then only runs it. Takes effect on the next deploy.`}
    >
      <Select
        value={stack.build_machine || WHERE_IT_RUNS}
        onValueChange={(name) => update.mutate({ ...stack, build_machine: name.trim() })}
        disabled={update.isPending}
      >
        <SelectTrigger aria-labelledby="build-machine-title" className="w-full max-w-xs pointer-coarse:h-11">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={WHERE_IT_RUNS}>{`${stack.machine}, where it runs`}</SelectItem>
          {[...names].sort().map((name) => (
            <SelectItem key={name} value={name}>
              {name}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </SettingsCard>
  );
};
