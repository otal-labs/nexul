import { useLocalSearchParams, useRouter } from "expo-router";
import { useState } from "react";
import { FlatList, Pressable } from "react-native";

import { mergeConfirmText, unmergeConfirmText, type MergeConfirmText } from "@nexul/client-core/ticketMerge";

import { ActionButton } from "@/components/action/ActionButton";
import type { MergeSheetParams } from "@/components/board/TicketMergeSection";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Text } from "@/components/ui/text";
import { useFetchProject } from "@/hooks/ProjectHooks";
import { useFetchTicketsByProject } from "@/hooks/TicketHooks";
import { useDismissMerge, useMergeTicket, useUnmergeTicket } from "@/hooks/TicketLinkHooks";
import { ticketKey } from "@/models/Ticket";

const dismissText = (intoKey: string): MergeConfirmText => ({
  title: `Dismiss the merge into ${intoKey}?`,
  message: "The ticket stays open and keeps everything it holds.",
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
    <SheetBody className="gap-4 px-5">
      <SheetTitle title={text.title} className="px-0 pb-0" />
      <Text className="text-body leading-[22px] text-muted-foreground">{text.message}</Text>
      {mutation.error && <ErrorDisplay error={mutation.error} className="px-0" />}
      <ActionButton
        permission="tickets:write"
        projectId={projectId}
        verb="merge tickets"
        name={text.confirmLabel}
        variant={action === "merge" ? "default" : "outline"}
        aria-busy={mutation.isPending}
        onPress={run}
      >
        <Text>{mutation.isPending ? "Saving…" : text.confirmLabel}</Text>
      </ActionButton>
      <Button variant="outline" disabled={mutation.isPending} onPress={() => router.back()}>
        <Text>Cancel</Text>
      </Button>
    </SheetBody>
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
  const query = search.trim().toLowerCase();
  const options = (tickets ?? [])
    .filter((t) => t.id !== ticketId)
    .map((t) => ({ id: t.id, key: ticketKey(t, project?.prefix), title: t.title }))
    .filter((o) => `${o.key} ${o.title}`.toLowerCase().includes(query));

  return (
    <SheetBody>
      <SheetTitle title="Merge into" />
      <Input className="mx-5 mb-2 w-auto" accessibilityLabel="Search tickets" placeholder="Search tickets…" value={search} onChangeText={setSearch} />
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {tickets && (
        <FlatList
          data={options}
          keyExtractor={(o) => o.id}
          keyboardShouldPersistTaps="handled"
          ListEmptyComponent={<Text className="px-5 py-3 text-muted-foreground">No matches</Text>}
          renderItem={({ item }) => (
            <Pressable
              accessibilityRole="button"
              accessibilityLabel={`${item.key} ${item.title}`}
              className="min-h-12 flex-row items-center gap-3 px-5 py-2.5 active:bg-muted"
              onPress={() => onPick(item.id, item.key)}
            >
              <Text className="font-mono text-muted-foreground">{item.key}</Text>
              <Text className="flex-1" numberOfLines={2}>{item.title}</Text>
            </Pressable>
          )}
        />
      )}
    </SheetBody>
  );
};
