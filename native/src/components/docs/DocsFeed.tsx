import { LegendList } from "@legendapp/list/react-native";
import { useCallback, useMemo, type ReactElement } from "react";

import { DocRow } from "@/components/docs/DocRow";
import { RefreshList } from "@/components/RefreshList";
import { useScreenList } from "@/components/screen/Screen";
import { SectionHead } from "@/components/SectionHead";
import type { DocListItem } from "@/models/Doc";
import { docListRows, type DocFolder, type DocListRow } from "@/models/DocFolder";

interface DocsFeedProps {
  docs: DocListItem[];
  folders: DocFolder[] | undefined;
  header: ReactElement;
  footer: ReactElement;
  refreshing: boolean;
  onRefresh: () => void;
  onSelect: (doc: DocListItem) => void;
}

export const DocsFeed = ({ docs, folders, header, footer, refreshing, onRefresh, onSelect }: DocsFeedProps) => {
  const { progressViewOffset, ...list } = useScreenList();
  const rows = useMemo(() => docListRows(docs, folders), [docs, folders]);
  const renderItem = useCallback(
    ({ item, index }: { item: DocListRow; index: number }) => (
      <>
        {item.kind === "folder" && <SectionHead ruled={index > 0} trailing={String(item.count)}>{item.name}</SectionHead>}
        {item.kind === "doc" && <DocRow doc={item.doc} onPress={onSelect} />}
      </>
    ),
    [onSelect],
  );
  return (
    <LegendList
      {...list}
      className="flex-1"
      data={rows}
      keyExtractor={(row) => row.key}
      getItemType={(row) => row.kind}
      estimatedItemSize={48}
      ListHeaderComponent={header}
      ListFooterComponent={footer}
      renderItem={renderItem}
      refreshControl={<RefreshList refreshing={refreshing} onRefresh={onRefresh} progressViewOffset={progressViewOffset} />}
    />
  );
};
