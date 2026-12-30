import { filterCatalog, SCORECARD_RULE_LABEL, SCORECARD_RULES, type ScorecardRule } from "@nexul/client-core/catalog";
import { useRouter } from "expo-router";
import ClipboardCheck from "lucide-react-native/icons/clipboard-check";
import { useState } from "react";
import { FlatList, ScrollView, View } from "react-native";

import { CatalogRow } from "@/components/deploys/CatalogRow";
import { EmptyRow } from "@/components/EmptyRow";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { RefreshList } from "@/components/RefreshList";
import { ScreenHeader } from "@/components/ScreenHeader";
import { SwitchChip } from "@/components/SwitchChip";
import { stackQuery, useFetchCatalog } from "@/hooks/StackHooks";
import { useSelectedWorkspace } from "@/hooks/WorkspaceHooks";
import { useReadAhead } from "@/lib/readAhead";

const NO_FILTER = { query: "", projectId: "", health: "" } as const;

// Every stack the viewer reads with its health and score; a chip per rule some stack misses narrows the list to those stacks.
export const CatalogScreen = () => {
  const router = useRouter();
  const readAhead = useReadAhead();
  const open = (id: string) => {
    readAhead(stackQuery.options(id));
    router.push(`/deploys/stack/${id}`);
  };
  const workspace = useSelectedWorkspace();
  const { data, error, isPending, isRefetching, refetch } = useFetchCatalog();
  const [failing, setFailing] = useState<ScorecardRule | "">("");
  const entries = data ?? [];
  const shown = filterCatalog(entries, { ...NO_FILTER, failing });
  const full = entries.filter((e) => e.scorecard.failing.length === 0).length;
  const rules = SCORECARD_RULES.filter((rule) => rule === failing || entries.some((e) => e.scorecard.failing.includes(rule)));
  const meta = data && data.length > 0 ? `${data.length} ${data.length === 1 ? "stack" : "stacks"} · ${full} pass every rule` : undefined;

  const header = (
    <View className="pb-2">
      <ScreenHeader eyebrow={workspace?.name} title="Catalog" meta={meta} className="pt-2" />
      {rules.length > 0 && (
        <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerClassName="gap-2 px-5 pb-2">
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
    </View>
  );
  const listed = data && data.length > 0;

  return (
    <View className="flex-1 bg-background">
      {!listed && header}
      {isPending && <LoadingDisplay message="Loading the catalog" />}
      {error && <ErrorDisplay error={error} />}
      {data && data.length === 0 && (
        <EmptyState icon={ClipboardCheck} title="No stacks yet" message="Stacks you can read are scored here once they're set up on the web." />
      )}
      {listed && (
        <FlatList
          data={shown}
          keyExtractor={(entry) => entry.id}
          ListHeaderComponent={header}
          ListEmptyComponent={
            <View className="px-4">
              <EmptyRow message="No stack misses this rule now." />
            </View>
          }
          contentContainerClassName="pb-6"
          renderItem={({ item }) => <CatalogRow entry={item} onOpen={() => open(item.id)} />}
          refreshControl={<RefreshList refreshing={isRefetching} onRefresh={() => void refetch()} />}
        />
      )}
    </View>
  );
};
