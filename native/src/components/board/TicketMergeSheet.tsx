import { useLocalSearchParams, useRouter } from "expo-router";
import { useState } from "react";
import { FlatList, useWindowDimensions } from "react-native";

import { StatusKind } from "@nexul/client-core/boardStage";
import { mergeConfirmText, unmergeConfirmText, type MergeConfirmText } from "@nexul/client-core/ticketMerge";

import { ConfirmSheet } from "@/components/ConfirmSheet";
import type { MergeSheetParams } from "@/components/board/TicketMergeSection";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Row } from "@/components/Row";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Skeleton } from "@/components/Skeleton";
import { StatusGlyph } from "@/components/StatusGlyph";
import { Input } from "@/components/ui/input";
import { Text } from "@/components/ui/text";
import { useFetchProject } from "@/hooks/ProjectHooks";
import { useFetchProjectStatuses } from "@/hooks/StatusHooks";
import { useFetchTicketsByProject } from "@/hooks/TicketHooks";
import { useDismissMerge, useMergeTicket, useUnmergeTicket } from "@/hooks/TicketLinkHooks";
import { ticketKey } from "@/models/Ticket";

const dismissText = (intoKey: string): MergeConfirmText => ({
  title: `Dismiss the proposed merge into ${intoKey}?`,
  message: "This ticket stays open and nothing moves.",
  confirmLabel: "Dismiss",
});

// Merge into… with no target picks one from the project first; every merge, un-merge and dismiss asks here before it writes.
export const TicketMergeSheet = () => {
  const router = useRouter();
  const params = useLocalSearchParams<Partial<Record<keyof MergeSheetParams, string>>>();
  const { action = "merge", ticketId = "", projectId, intoId, intoKey = "", key = "" } = params;
  const merge = useMergeTicket();
  const unmerge = useUnmergeTicket();
  const dismiss = useDismissMerge();

  if (!intoId) return <MergeTargetPicker ticketId={ticketId} projectId={projectId} onPick={(id, k) => router.setParams({ intoId: id, intoKey: k })} />;

  const text = action === "unmerge" ? unmergeConfirmText(key, intoKey) : action === "dismiss" ? dismissText(intoKey) : mergeConfirmText(intoKey);
  const mutation = action === "unmerge" ? unmerge : action === "dismiss" ? dismiss : merge;
  const run = () => {
    const done = { onSuccess: () => router.back() };
    if (action === "unmerge") unmerge.mutate({ id: ticketId, intoId }, done);
    if (action === "dismiss") dismiss.mutate({ id: ticketId }, done);
    if (action === "merge") merge.mutate({ id: ticketId, intoId }, done);
  };

  return (
    <ConfirmSheet
      title={text.title}
      message={text.message}
      mutation={mutation}
      permission="tickets:write"
      projectId={projectId}
      verb="merge tickets"
      name={text.confirmLabel}
      busyLabel="Saving…"
      variant={action === "merge" ? "default" : "outline"}
      onPress={run}
    />
  );
};

interface MergeTargetPickerProps {
  ticketId: string;
  projectId: string | undefined;
  onPick: (id: string, key: string) => void;
}

const MergeTargetPicker = ({ ticketId, projectId, onPick }: MergeTargetPickerProps) => {
  const [search, setSearch] = useState("");
  const { data: project } = useFetchProject(projectId);
  const { data: tickets, error, isPending } = useFetchTicketsByProject(projectId);
  const { data: statuses } = useFetchProjectStatuses(projectId);
  const { height } = useWindowDimensions();
  const query = search.trim().toLowerCase();
  const options = (tickets ?? [])
    .filter((t) => t.id !== ticketId)
    .map((t) => ({ id: t.id, key: ticketKey(t, project?.prefix), title: t.title, stage: statuses?.find((s) => s.id === t.status)?.kind ?? StatusKind.Backlog }))
    .filter((o) => `${o.key} ${o.title}`.toLowerCase().includes(query));

  return (
    <SheetBody>
      <SheetTitle title="Merge into" />
      <Input className="mx-5 mb-2 w-auto" accessibilityLabel="Search tickets" placeholder="Search tickets…" value={search} onChangeText={setSearch} />
      {isPending && <Skeleton message="Loading tickets" rows={6} />}
      {error && <ErrorDisplay error={error} />}
      {tickets && (
        <FlatList
          style={{ maxHeight: height * 0.5 }}
          data={options}
          keyExtractor={(o) => o.id}
          keyboardShouldPersistTaps="handled"
          ListEmptyComponent={<Text className="px-5 py-3 text-label text-muted-foreground">No matches</Text>}
          renderItem={({ item }) => (
            <Row
              aria-label={`${item.key} ${item.title}`}
              leading={<StatusGlyph kind={item.stage} />}
              title={item.title}
              sub={item.key}
              onPress={() => onPick(item.id, item.key)}
            />
          )}
        />
      )}
    </SheetBody>
  );
};
