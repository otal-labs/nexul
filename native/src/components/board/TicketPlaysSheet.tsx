import { useLocalSearchParams, useRouter } from "expo-router";
import { ScrollView, useWindowDimensions } from "react-native";

import type { StatusKind } from "@nexul/client-core/boardStage";

import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Row } from "@/components/Row";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Skeleton } from "@/components/Skeleton";
import { CirclePlay } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Well } from "@/components/Well";
import { useFetchApplicablePlays } from "@/hooks/PlayHooks";
import { runSheetRoute } from "@/models/Play";

// The plays this ticket offers at its stage that the viewer may run; a pick opens the sheet that asks for the run's inputs.
export const TicketPlaysSheet = () => {
  const router = useRouter();
  const { height } = useWindowDimensions();
  const { ticketId, projectId, stage } = useLocalSearchParams<{ ticketId: string; projectId: string; stage: StatusKind }>();
  const { data: plays, error, isPending } = useFetchApplicablePlays(projectId, "ticket", stage);
  const runnable = plays?.filter((play) => play.can_run);
  return (
    <SheetBody>
      <SheetTitle title="Run a play" />
      {isPending && <Skeleton message="Loading plays" rows={3} mark={20} />}
      {error && <ErrorDisplay error={error} />}
      {runnable?.length === 0 && <EmptyState size="compact" icon={CirclePlay} title="No play for this stage" message="Plays are set up on the web, each for the stages it fits." />}
      {runnable && runnable.length > 0 && (
        <ScrollView style={{ maxHeight: height * 0.6 }}>
          <Well className="mx-3 bg-popover-card">
            {runnable.map((play) => (
              <Row
                key={play.id}
                inset
                chevron
                leading={<Icon as={CirclePlay} className="size-5 text-soft-foreground" />}
                title={play.label}
                sub={play.description || undefined}
                onPress={() => {
                  router.back();
                  router.push(runSheetRoute("board", play, { type: "ticket", id: ticketId, projectId, stage }));
                }}
              />
            ))}
          </Well>
        </ScrollView>
      )}
    </SheetBody>
  );
};
