import { LegendList } from "@legendapp/list/react-native";
import { filterCatalog, SCORECARD_RULE_LABEL, SCORECARD_RULES, type CatalogEntry, type ScorecardRule } from "@nexul/client-core/catalog";
import { useRouter } from "expo-router";
import { useCallback, useState } from "react";
import { ScrollView } from "react-native";

import { CatalogRow } from "@/components/deploys/CatalogRow";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { RefreshList } from "@/components/RefreshList";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill, useScreenList } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { SwitchChip } from "@/components/SwitchChip";
import { CircleCheck, ClipboardCheck } from "@/components/ui/glyphs";
import { stackQuery, useFetchCatalog } from "@/hooks/StackHooks";
import { useReadAhead } from "@/lib/readAhead";

const NO_FILTER = { query: "", projectId: "", health: "" } as const;

interface CatalogFeedProps {
  entries: CatalogEntry[];
  refreshing: boolean;
  onRefresh: () => void;
}

const CatalogFeed = ({ entries, refreshing, onRefresh }: CatalogFeedProps) => {
  const router = useRouter();
  const readAhead = useReadAhead();
  const { progressViewOffset, ...list } = useScreenList();
  const [failing, setFailing] = useState<ScorecardRule | "">("");
  const full = entries.filter((e) => e.scorecard.failing.length === 0).length;
  const rules = SCORECARD_RULES.filter((rule) => rule === failing || entries.some((e) => e.scorecard.failing.includes(rule)));
  const open = useCallback(
    (id: string) => {
      readAhead(stackQuery.options(id));
      router.push(`/deploys/stack/${id}`);
    },
    [readAhead, router],
  );
  const renderItem = useCallback(({ item }: { item: CatalogEntry }) => <CatalogRow entry={item} onOpen={open} />, [open]);
  return (
    <LegendList
      {...list}
      className="flex-1"
      data={filterCatalog(entries, { ...NO_FILTER, failing })}
      keyExtractor={(entry) => entry.id}
      estimatedItemSize={56}
      ListHeaderComponent={
        <>
          <RecordTitle title="Catalog" meta={`${entries.length} ${entries.length === 1 ? "stack" : "stacks"} · ${full} pass every rule`} />
          {rules.length > 0 && (
            <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerClassName="gap-2 px-4 pb-2">
              {rules.map((rule) => (
                <SwitchChip
                  key={rule}
                  label={`No ${SCORECARD_RULE_LABEL[rule].toLowerCase()}`}
                  name={`Only stacks missing ${SCORECARD_RULE_LABEL[rule].toLowerCase()}`}
                  on={failing === rule}
                  onToggle={() => setFailing((v) => (v === rule ? "" : rule))}
                />
              ))}
            </ScrollView>
          )}
        </>
      }
      ListEmptyComponent={<EmptyState size="compact" icon={CircleCheck} title="No stack misses this rule now" />}
      renderItem={renderItem}
      refreshControl={<RefreshList refreshing={refreshing} onRefresh={onRefresh} progressViewOffset={progressViewOffset} />}
    />
  );
};

// Every stack the viewer reads with its health and score; a chip per rule some stack misses narrows the list to those stacks.
export const CatalogScreen = () => {
  const { data, error, isPending, isRefetching, refetch } = useFetchCatalog();
  const listed = !!data && data.length > 0;
  return (
    <Screen title="Catalog">
      {!listed && (
        <ScreenFill>
          <RecordTitle title="Catalog" />
          {isPending && <Skeleton message="Loading the catalog" mark={9} sub />}
          {error && <ErrorDisplay error={error} />}
          {data && !error && <EmptyState icon={ClipboardCheck} title="No stacks yet" message="Stacks you can read are scored here once they're set up on the web." />}
        </ScreenFill>
      )}
      {listed && <CatalogFeed entries={data} refreshing={isRefetching} onRefresh={() => void refetch()} />}
    </Screen>
  );
};
