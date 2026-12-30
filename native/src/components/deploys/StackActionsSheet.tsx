import { useLocalSearchParams, useRouter } from "expo-router";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Row } from "@/components/Row";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Skeleton } from "@/components/Skeleton";
import { Zap } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useFetchApplicablePlays } from "@/hooks/PlayHooks";
import { useFetchStack } from "@/hooks/StackHooks";

// The plays the viewer may run on this stack, read only when the sheet opens; each asks for its instructions before it starts.
export const StackActionsSheet = () => {
  const router = useRouter();
  const { stackId } = useLocalSearchParams<{ stackId: string }>();
  const { data: stack } = useFetchStack(stackId);
  const projectId = stack?.project_id ?? "";
  const { data, error, isPending } = useFetchApplicablePlays(projectId, "stack", undefined);
  const plays = data?.filter((play) => play.can_run) ?? [];
  return (
    <SheetBody>
      <SheetTitle title={stack ? `Run a play on ${stack.name}` : "Run a play"} />
      {isPending && <Skeleton message="Loading plays" rows={2} />}
      {error && <ErrorDisplay error={error} />}
      {data && plays.length === 0 && <Text className="px-5 pb-3 text-label text-muted-foreground">No play you may run works on a stack. Plays are made on the web.</Text>}
      {plays.length > 0 && (
        <Well className="mx-3 bg-popover-card">
          {plays.map((play) => (
            <Row
              key={play.id}
              inset
              chevron
              leading={<Icon as={Zap} className="size-5 text-soft-foreground" />}
              title={play.label}
              onPress={() =>
                router.replace({ pathname: "/deploys/run-play", params: { playId: play.id, label: play.label, targetType: "stack", targetId: stackId, projectId, stage: "" } })
              }
            />
          ))}
        </Well>
      )}
    </SheetBody>
  );
};
