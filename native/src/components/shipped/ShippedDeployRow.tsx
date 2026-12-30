import { memo } from "react";

import type { ShippedDeploy } from "@nexul/client-core/shipped";

import { RelativeTime } from "@/components/RelativeTime";
import { Row } from "@/components/Row";
import { CircleCheck, CircleX } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

interface ShippedDeployRowProps {
  deploy: ShippedDeploy;
  // Left out for someone who can't open stacks.
  onOpen: ((id: string) => void) | undefined;
}

// A deploy that ended: its stack, how it ended in words beside its mark, and the commit it built.
export const ShippedDeployRow = memo(({ deploy, onOpen }: ShippedDeployRowProps) => {
  const failed = deploy.status === "failed";
  const commit = [deploy.commit_sha.slice(0, 7), deploy.ref].filter(Boolean).join(" · ");
  return (
    <Row
      leading={<Icon as={failed ? CircleX : CircleCheck} className={cn("size-[18px]", failed ? "text-destructive" : "text-success")} />}
      title={deploy.stack_name}
      sub={
        <Text numberOfLines={1} className="text-row text-muted-foreground">
          {failed ? "Deploy failed" : "Deployed"}
          {commit !== "" && " · "}
          <Text className="font-mono text-micro text-muted-foreground">{commit}</Text>
        </Text>
      }
      trailing={
        <Text className="text-row tabular-nums text-muted-foreground">
          <RelativeTime iso={deploy.at} />
        </Text>
      }
      onPress={onOpen && (() => onOpen(deploy.id))}
    />
  );
});
ShippedDeployRow.displayName = "ShippedDeployRow";
