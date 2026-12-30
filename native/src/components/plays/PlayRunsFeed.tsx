import { LegendList } from "@legendapp/list/react-native";
import { useCallback, useState, type ReactNode } from "react";
import { View } from "react-native";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { PlayQueuedSection } from "@/components/plays/PlayQueuedSection";
import { RunRow } from "@/components/plays/RunRow";
import { useScreenList } from "@/components/screen/Screen";
import { SectionHead } from "@/components/SectionHead";
import { Skeleton } from "@/components/Skeleton";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useFetchPlayRuns } from "@/hooks/TrailHooks";
import { useOpenRun } from "@/hooks/useOpenRun";
import type { PlayRun } from "@/models/Trail";

const WAITING_SHOWN = 5;
const RECENT_PAGE = 10;
// shortcut: the list grows its one page up to the server's 100-row cap; reading past it needs offset pages.
const RECENT_MAX = 100;

const PlayRunRow = ({ run, inset, onOpen }: { run: PlayRun; inset: boolean; onOpen: (run: PlayRun) => void }) => (
  <RunRow run={run} inset={inset} title={run.target_title || run.target_key || run.play_label} context={run.target_title ? run.target_key : undefined} onOpen={onOpen} />
);

// The runs waiting on an answer, oldest first, over every run newest first; a waiting run is in both, as on the web.
export const PlayRunsFeed = ({ playId, header }: { playId: string; header: ReactNode }) => {
  const { progressViewOffset: _, ...list } = useScreenList();
  const openRun = useOpenRun("more");
  const [limit, setLimit] = useState(RECENT_PAGE);
  const { data: waiting } = useFetchPlayRuns(playId, true, WAITING_SHOWN);
  const { data: recent, error, isPending, isPlaceholderData } = useFetchPlayRuns(playId, false, limit);
  const renderRun = useCallback(({ item }: { item: PlayRun }) => <PlayRunRow run={item} inset={false} onOpen={openRun} />, [openRun]);
  const more = !!recent && recent.total > recent.items.length && limit < RECENT_MAX;

  return (
    <LegendList
      {...list}
      className="flex-1"
      data={recent?.items ?? []}
      keyExtractor={(run) => run.id}
      renderItem={renderRun}
      estimatedItemSize={58}
      ListHeaderComponent={
        <>
          {header}
          <View className="gap-3.5 px-4">
            {waiting && waiting.total > 0 && (
              <Well title="Needs an answer" trailing={String(waiting.total)}>
                {waiting.items.map((run) => (
                  <PlayRunRow key={run.id} run={run} inset onOpen={openRun} />
                ))}
              </Well>
            )}
            <PlayQueuedSection playId={playId} />
          </View>
          <SectionHead trailing={recent && recent.total > 0 ? String(recent.total) : undefined}>Runs</SectionHead>
          {isPending && <Skeleton message="Loading runs" rows={4} mark={20} sub />}
          {error && <ErrorDisplay error={error} />}
          {recent?.total === 0 && <Text className="px-5 py-2 text-label text-muted-foreground">No runs yet</Text>}
        </>
      }
      ListFooterComponent={
        <>
          {more && (
            <Button variant="ghost" size="sm" className="ml-9 self-start" disabled={isPlaceholderData} onPress={() => setLimit(Math.min(limit + RECENT_PAGE, RECENT_MAX))}>
              <Text className="text-muted-foreground">Show more</Text>
            </Button>
          )}
        </>
      }
    />
  );
};
