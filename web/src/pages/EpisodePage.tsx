import { useParams } from "react-router";

import { Container } from "@/components/Container";
import { DetailErrorDisplay } from "@/components/DetailErrorDisplay";
import { EpisodeHeader } from "@/components/episode/EpisodeHeader";
import { EpisodeTimelineList } from "@/components/episode/EpisodeTimelineList";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { useFetchEpisode } from "@/hooks/EpisodeHooks";

// One outage or error-rate episode as one story: its state, its ticket and the deploy before it, then what happened.
export const EpisodePage = () => {
  const { stackId = "", episodeId = "" } = useParams();
  const { data, isPending, error, hasNextPage, isFetchingNextPage, fetchNextPage } = useFetchEpisode(stackId, episodeId);
  const first = data?.pages[0];

  return (
    <Container className="@container py-8">
      {isPending && <LoadingDisplay />}
      {error && <DetailErrorDisplay error={error} />}
      {first && <EpisodeHeader timeline={first} />}
      {first && data && <EpisodeTimelineList timeline={first} pages={data.pages} hasOlder={hasNextPage} loadingOlder={isFetchingNextPage} onOlder={() => void fetchNextPage()} />}
    </Container>
  );
};
