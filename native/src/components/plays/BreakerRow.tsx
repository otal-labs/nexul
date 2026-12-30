import { View } from "react-native";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Row } from "@/components/Row";
import { Button } from "@/components/ui/button";
import { OctagonPause } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useResetBreaker } from "@/hooks/PlayQueueHooks";
import { useActionState } from "@/hooks/useActionState";
import type { PlayBreaker } from "@/models/Play";

interface BreakerRowProps {
  breaker: PlayBreaker;
  // The ticket's developer, who may reset as an autoplays:write holder may.
  developerId?: string | undefined;
}

// A tripped loop breaker: the play's automatic runs here wait for a person to reset it; runs people start still go.
export const BreakerRow = ({ breaker, developerId }: BreakerRowProps) => {
  const { data: me } = useFetchMe(true);
  const canWrite = useActionState({ permission: "autoplays:write", projectId: breaker.project_id }).state === "live";
  const canReset = canWrite || (!!developerId && me?.user.id === developerId);
  const reset = useResetBreaker();
  return (
    <View>
      <Row
        inset
        lines={2}
        leading={<Icon as={OctagonPause} className="size-5 text-warning" />}
        title={`${breaker.play_label} stopped by its loop breaker`}
        sub={
          <Text numberOfLines={3} className="text-row text-muted-foreground">
            {`${breaker.reason} · runs you start still go`}
          </Text>
        }
        trailing={
          canReset && (
            <Button
              variant="outline"
              size="sm"
              hitSlop={4}
              aria-label={`Reset ${breaker.play_label}'s loop breaker`}
              aria-busy={reset.isPending}
              disabled={reset.isPending}
              onPress={() => reset.mutate(breaker.id)}
            >
              <Text>{reset.isPending ? "Resetting…" : "Reset"}</Text>
            </Button>
          )
        }
      />
      {reset.error && <ErrorDisplay error={reset.error} className="px-4" />}
    </View>
  );
};
