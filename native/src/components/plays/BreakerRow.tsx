import OctagonPause from "lucide-react-native/icons/octagon-pause";
import { View } from "react-native";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Button } from "@/components/ui/button";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useResetBreaker } from "@/hooks/PlayQueueHooks";
import { useActionState } from "@/hooks/useActionState";
import { cn } from "@/lib/utils";
import type { PlayBreaker } from "@/models/Play";

interface BreakerRowProps {
  breaker: PlayBreaker;
  // The ticket's developer, who may reset as an autoplays:write holder may.
  developerId: string | undefined;
  first: boolean;
}

// A tripped loop breaker: the play's automatic runs here wait for a person to reset it; runs people start still go.
export const BreakerRow = ({ breaker, developerId, first }: BreakerRowProps) => {
  const { data: me } = useFetchMe(true);
  const canWrite = useActionState({ permission: "autoplays:write", projectId: breaker.project_id }).state === "live";
  const canReset = canWrite || (!!developerId && me?.user.id === developerId);
  const reset = useResetBreaker();
  return (
    <View className={cn("gap-2 px-4 py-2.5", !first && "border-t border-border")}>
      <View className="min-h-8 flex-row items-center gap-3">
        <Icon as={OctagonPause} className="size-4 text-warning" aria-hidden />
        <View className="min-w-0 flex-1 gap-0.5">
          <Text className="text-body">{`${breaker.play_label} stopped by its loop breaker`}</Text>
          <Text className="text-row text-muted-foreground">{`${breaker.reason} · runs you start still go`}</Text>
        </View>
        {canReset && (
          <Button
            variant="ghost"
            size="sm"
            aria-label={`Reset ${breaker.play_label}'s loop breaker`}
            aria-busy={reset.isPending}
            disabled={reset.isPending}
            onPress={() => reset.mutate(breaker.id)}
          >
            <Text>{reset.isPending ? "Resetting…" : "Reset"}</Text>
          </Button>
        )}
      </View>
      {reset.error && <ErrorDisplay error={reset.error} className="px-0" />}
    </View>
  );
};
