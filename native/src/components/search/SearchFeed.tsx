import { LegendList } from "@legendapp/list/react-native";
import { useMemo } from "react";

import type { SearchGroup, SearchHit } from "@nexul/client-core/search";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { useScreenList } from "@/components/screen/Screen";
import { SearchRow } from "@/components/search/SearchRow";
import { SectionHead } from "@/components/SectionHead";
import { Text } from "@/components/ui/text";

interface SearchFeedProps {
  groups: SearchGroup[];
  cut: boolean;
  error: Error | null;
  onSelect: (hit: SearchHit) => void;
}

type FeedRow = { key: string; heading: string } | { key: string; hit: SearchHit };

// Each kind's heading, then its hits, as one flat list.
export const SearchFeed = ({ groups, cut, error, onSelect }: SearchFeedProps) => {
  const { progressViewOffset: _, ...list } = useScreenList();
  const rows = useMemo(
    () =>
      groups.flatMap((group): FeedRow[] => [
        { key: `head:${group.heading}`, heading: group.heading },
        ...group.hits.map((hit) => ({ key: `${group.heading}:${hit.type}:${hit.id}`, hit })),
      ]),
    [groups],
  );
  return (
    <LegendList
      {...list}
      className="flex-1"
      data={rows}
      keyExtractor={(row) => row.key}
      estimatedItemSize={48}
      keyboardShouldPersistTaps="handled"
      keyboardDismissMode="on-drag"
      ListHeaderComponent={error ? <ErrorDisplay error={error} /> : null}
      renderItem={({ item }) => ("hit" in item ? <SearchRow hit={item.hit} onPress={onSelect} /> : <SectionHead className="pt-2">{item.heading}</SectionHead>)}
      ListFooterComponent={cut ? <Text className="px-5 pt-3 text-row text-muted-foreground">More matches than shown. Add a word to narrow.</Text> : null}
    />
  );
};
