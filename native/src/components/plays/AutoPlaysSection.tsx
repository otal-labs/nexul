import { subjectOf } from "@nexul/client-core/autoPlayText";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { AutoPlayRow } from "@/components/plays/AutoPlayRow";
import { Skeleton } from "@/components/Skeleton";
import { Text } from "@/components/ui/text";
import { useFetchAutoPlays } from "@/hooks/PlayHooks";
import type { Play } from "@/models/Play";

// What starts the play by itself, readable and switchable here; adding one or changing when it starts stays on the web.
export const AutoPlaysSection = ({ play }: { play: Play }) => {
  const { data: autoPlays, error, isPending } = useFetchAutoPlays(play.workspace_id, play.id, true);
  return (
    <>
      {isPending && <Skeleton message="Loading auto plays" rows={2} className="px-4" />}
      {error && <ErrorDisplay error={error} className="px-4" />}
      {autoPlays?.length === 0 && <Text className="px-4 pt-1 text-label text-muted-foreground">It never starts by itself</Text>}
      {autoPlays?.map((autoPlay) => (
        <AutoPlayRow key={autoPlay.id} autoPlay={autoPlay} subject={subjectOf(play.type)} />
      ))}
      {autoPlays && <Text className="px-4 pb-3 pt-1 text-row text-muted-foreground">Auto plays are added and edited on the web.</Text>}
    </>
  );
};
