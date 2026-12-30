import { useLocalSearchParams } from "expo-router";

import { AreaGate } from "@/components/AreaGate";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { PlayAbout } from "@/components/plays/PlayAbout";
import { PlayRunsFeed } from "@/components/plays/PlayRunsFeed";
import { Screen, ScreenFill } from "@/components/screen/Screen";
import { RecordSkeleton } from "@/components/Skeleton";
import { Zap } from "@/components/ui/glyphs";
import { useFetchWorkspacePlays } from "@/hooks/PlayHooks";

// One play: what it is and its switch, then its runs, read from the plays list the screen came from.
export const PlayScreen = () => {
  const { id } = useLocalSearchParams<{ id: string }>();
  const { data, error, isPending } = useFetchWorkspacePlays();
  const play = data?.find((p) => p.id === id);
  return (
    <Screen title={play?.label ?? "Play"}>
      <AreaGate area="plays">
        {!play && (
          <ScreenFill>
            {isPending && <RecordSkeleton message="Loading the play" />}
            {error && <ErrorDisplay error={error} />}
            {data && <EmptyState icon={Zap} title="This play is gone" message="It was deleted, or your role no longer sees it." />}
          </ScreenFill>
        )}
        {play && (
          <PlayRunsFeed
            playId={play.id}
            header={
              <>
                {error && <ErrorDisplay error={error} />}
                <PlayAbout play={play} />
              </>
            }
          />
        )}
      </AreaGate>
    </Screen>
  );
};
