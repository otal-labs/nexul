import { deployOutcome } from "@nexul/client-core/deployOutcome";
import { DeployStatus } from "@nexul/client-core/deployStates";
import { View } from "react-native";

import { Chip, ChipWell } from "@/components/Chip";
import { Dot } from "@/components/Dot";
import { CircleUser, GitBranch, Package, Server, type Glyph } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { deployTitle, stackRepository, type Deploy, type Stack } from "@/models/Stack";

const count = (n: number, one: string, many: string) => (n === 1 ? one : `${n} ${many}`);

// Everything wrong right now, each as one chip; a stack with nothing wrong claims nothing, since a failed read looks the same.
const troubles = (stack: Stack, latest: Deploy | undefined, failing: string[]): { label: string; dot: string }[] => {
  const { outages = [], degraded = [] } = stack;
  return [
    outages.length > 0 && { label: count(outages.length, `${outages[0]?.service} is down`, "services down"), dot: "bg-destructive" },
    degraded.length > 0 && { label: count(degraded.length, `${degraded[0]?.service} is unhealthy`, "services unhealthy"), dot: "bg-warning-mark" },
    failing.length > 0 && { label: count(failing.length, `${failing[0]} failing`, "checks failing"), dot: "bg-destructive" },
    latest?.status === DeployStatus.Failed && { label: "Last deploy failed", dot: "bg-destructive" },
    (latest?.status === DeployStatus.Pending || latest?.status === DeployStatus.Running) && { label: "Deploying", dot: "bg-info" },
  ].filter((t) => !!t);
};

const Mark = ({ icon }: { icon: Glyph }) => <Icon as={icon} className="size-4 text-muted-foreground" />;

interface StackChipsProps {
  stack: Stack;
  latest: Deploy | undefined;
  // Enabled checks in an open episode, by name.
  failing: string[];
  owner: string | undefined;
}

// The stack at a glance: what is wrong, then what runs, where, whose it is and what it is built from.
export const StackChips = ({ stack, latest, failing, owner }: StackChipsProps) => {
  const repository = stackRepository(stack);
  return (
    <View className="gap-2">
      <ChipWell>
        {troubles(stack, latest, failing).map((trouble) => (
          <Chip key={trouble.label} leading={<Dot className={trouble.dot} />} label={trouble.label} />
        ))}
        {latest && (
          <View accessible aria-label={`Last deploy ${deployOutcome(latest.status)}, ${deployTitle(latest)}`} className="max-w-full">
            <Chip leading={<Mark icon={Package} />} label={deployTitle(latest)} />
          </View>
        )}
        <Chip leading={<Mark icon={Server} />} label={stack.machine} />
        {!!owner && <Chip leading={<Mark icon={CircleUser} />} label={owner} />}
        {repository && <Chip leading={<Mark icon={GitBranch} />} label={repository} />}
      </ChipWell>
      {failing.length > 1 && <Text className="px-5 text-row text-muted-foreground">{failing.join(", ")}</Text>}
    </View>
  );
};
