import { LegendList } from "@legendapp/list/react-native";
import { useRouter } from "expo-router";
import { memo, useCallback, type ReactElement } from "react";

import { releaseStateLabel } from "@nexul/client-core/releases";

import { ReleaseStateMark } from "@/components/release/ReleaseStateMark";
import { Row } from "@/components/Row";
import { useScreenList } from "@/components/screen/Screen";
import type { Release } from "@/models/Release";

const ReleaseRow = memo(({ release, onOpen }: { release: Release; onOpen: (id: string) => void }) => (
  <Row
    aria-label={[release.name, releaseStateLabel(release.state), release.date].filter(Boolean).join(", ")}
    leading={<ReleaseStateMark state={release.state} />}
    title={release.name}
    trailing={release.date}
    onPress={() => onOpen(release.id)}
  />
));
ReleaseRow.displayName = "ReleaseRow";

const releaseKey = (release: Release) => release.id;

export const ReleasesFeed = ({ releases, header }: { releases: Release[]; header: ReactElement }) => {
  const router = useRouter();
  const { progressViewOffset: _, ...list } = useScreenList();
  const open = useCallback((id: string) => router.push(`/board/release/${id}`), [router]);
  const renderItem = useCallback(({ item }: { item: Release }) => <ReleaseRow release={item} onOpen={open} />, [open]);
  return <LegendList {...list} className="flex-1" data={releases} keyExtractor={releaseKey} renderItem={renderItem} estimatedItemSize={48} ListHeaderComponent={header} />;
};
