import { AreaGate } from "@/components/AreaGate";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { PlaysFeed } from "@/components/plays/PlaysFeed";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { Zap } from "@/components/ui/glyphs";
import { useFetchWorkspacePlays } from "@/hooks/PlayHooks";

// Every play the viewer sees, what runs and waits now across them, and each play's switch.
export const PlaysScreen = () => {
  const { data, error, isPending, isRefetching, refetch } = useFetchWorkspacePlays();
  const listed = !!data && data.length > 0;
  return (
    <Screen title="Plays">
      <AreaGate area="plays">
        {!listed && (
          <ScreenFill>
            <RecordTitle title="Plays" />
            {isPending && <Skeleton message="Loading plays" mark={32} />}
            {error && <ErrorDisplay error={error} />}
            {data && <EmptyState icon={Zap} title="No plays yet" message="Plays set up on the web show here with their runs." />}
          </ScreenFill>
        )}
        {listed && (
          <PlaysFeed
            plays={data}
            header={
              <>
                <RecordTitle title="Plays" className="pb-2" />
                {error && <ErrorDisplay error={error} />}
              </>
            }
            refreshing={isRefetching}
            onRefresh={() => void refetch()}
          />
        )}
      </AreaGate>
    </Screen>
  );
};
