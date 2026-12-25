import { InlineNotice } from "@/components/InlineNotice";
import { DeployStrategy } from "@nexul/client-core/deployStates";
import type { Stack } from "@/models/Stack";

interface StrategyClashProps {
  stack: Pick<Stack, "name" | "strategy">;
}

// The server refuses it too (internal/deploy keepStrategy).
export const StrategyClash = ({ stack }: StrategyClashProps) => {
  const compose = stack.strategy === DeployStrategy.Compose;
  return (
    <InlineNotice tone="warning" title={`${stack.name} has deployed as ${compose ? "a compose stack" : "a single container"}`}>
      It can't change to {compose ? "a single container" : "a compose stack"}: its old containers would run on beside the new ones. Make a new stack from this
      repository, move the hostnames to it, then delete {stack.name}.
    </InlineNotice>
  );
};
