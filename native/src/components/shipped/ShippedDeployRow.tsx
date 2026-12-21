import { Pressable, View } from "react-native";

import type { ShippedDeploy } from "@nexul/client-core/shipped";

import { RelativeTime } from "@/components/RelativeTime";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

interface ShippedDeployRowProps {
  deploy: ShippedDeploy;
  first: boolean;
  onPress: (() => void) | undefined;
}

// A deploy that ended: its stack, how it ended in words beside the dot, and the commit it built.
export const ShippedDeployRow = ({ deploy, first, onPress }: ShippedDeployRowProps) => {
  const failed = deploy.status === "failed";
  return (
    <Pressable
      role="button"
      disabled={!onPress}
      onPress={onPress}
      className={cn("min-h-14 flex-row gap-3 px-4 py-3 active:bg-accent", !first && "border-t border-border")}
    >
      <View className="w-4 items-center pt-2">
        <View className={cn("size-2 rounded-full", failed ? "bg-destructive" : "bg-success")} />
      </View>
      <View className="min-w-0 flex-1 gap-1">
        <View className="flex-row items-baseline gap-2">
          <Text numberOfLines={1} className="min-w-0 flex-1 text-body">
            {deploy.stack_name}
          </Text>
          <Text className="font-mono text-xs text-muted-foreground">
            <RelativeTime iso={deploy.at} />
          </Text>
        </View>
        <Text numberOfLines={2} className="text-xs text-muted-foreground">
          {failed ? "Deploy failed" : "Deployed"}
          {deploy.commit_sha !== "" && <Text className="font-mono text-xs text-muted-foreground">{` · ${deploy.commit_sha.slice(0, 7)}`}</Text>}
          {deploy.ref !== "" && <Text className="font-mono text-xs text-muted-foreground">{` · ${deploy.ref}`}</Text>}
        </Text>
      </View>
    </Pressable>
  );
};
