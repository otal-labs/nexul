import { useRouter } from "expo-router";
import GitMerge from "lucide-react-native/icons/git-merge";
import { View } from "react-native";

import { linkedTicketKey } from "@nexul/client-core/ticketLinks";

import { ActionButton } from "@/components/action/ActionButton";
import { LinkedTicketRow } from "@/components/board/LinkedTicketRow";
import { SettingsCard } from "@/components/SettingsCard";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { ticketQuery } from "@/hooks/TicketHooks";
import { useFetchTicketLinkSet } from "@/hooks/TicketLinkHooks";
import { useReadAhead } from "@/lib/readAhead";

export type MergeAction = "merge" | "unmerge" | "dismiss";

// What the merge sheet acts on: the duplicate, the ticket it goes or went into, and the keys its wording names.
export interface MergeSheetParams {
  action: MergeAction;
  ticketId: string;
  projectId: string;
  intoId?: string;
  intoKey?: string;
  // The duplicate's key when the sheet opens from the ticket it was merged into; empty on the duplicate's own screen.
  key?: string;
}

interface TicketMergeSectionProps {
  ticketId: string;
  projectId: string;
}

// The merges a ticket takes part in (ADR 0265): where it went, what came into it, and a merge an agent proposed; each
// write asks first in the merge sheet. A ticket neither merged nor waiting on a proposal offers Merge into.
export const TicketMergeSection = ({ ticketId, projectId }: TicketMergeSectionProps) => {
  const router = useRouter();
  const { data: links } = useFetchTicketLinkSet(ticketId);
  const readAhead = useReadAhead();
  const open = (id: string) => {
    readAhead(ticketQuery.options(id, ""));
    router.push(`/board/ticket/${id}`);
  };
  const sheet = (params: MergeSheetParams) => router.push({ pathname: "/board/merge", params: { ...params } });
  if (!links) return null;
  const into = links.merged_into;
  const proposed = links.merge_proposed_into;
  const from = links.merged_from ?? [];
  const write = { permission: "tickets:write", projectId, verb: "merge tickets" } as const;

  return (
    <View className="gap-5">
      {into && (
        <SettingsCard title="Merged into">
          <LinkedTicketRow
            ticket={into}
            first
            onOpen={open}
            action={
              <ActionButton {...write} name="Un-merge" variant="outline" size="sm" className="min-h-11"
                aria-label={`Un-merge from ${linkedTicketKey(into)}`}
                onPress={() => sheet({ action: "unmerge", ticketId, projectId, intoId: into.id, intoKey: linkedTicketKey(into), key: "" })}
              >
                <Text>Un-merge</Text>
              </ActionButton>
            }
          />
        </SettingsCard>
      )}
      {from.length > 0 && (
        <SettingsCard title="Merged from">
          {from.map((t, i) => (
            <LinkedTicketRow
              key={t.id}
              ticket={t}
              first={i === 0}
              onOpen={open}
              action={
                <ActionButton {...write} name="Un-merge" variant="outline" size="sm" className="min-h-11"
                  aria-label={`Un-merge ${linkedTicketKey(t)}`}
                  onPress={() => sheet({ action: "unmerge", ticketId: t.id, projectId, intoId: ticketId, intoKey: "this ticket", key: linkedTicketKey(t) })}
                >
                  <Text>Un-merge</Text>
                </ActionButton>
              }
            />
          ))}
        </SettingsCard>
      )}
      {proposed && (
        <SettingsCard title="Merge proposed into">
          <LinkedTicketRow ticket={proposed} first onOpen={open} />
          <View className="flex-row flex-wrap gap-2 border-t border-border px-4 py-3">
            <ActionButton {...write} name={`Merge into ${linkedTicketKey(proposed)}`} variant="outline" className="grow"
              onPress={() => sheet({ action: "merge", ticketId, projectId, intoId: proposed.id, intoKey: linkedTicketKey(proposed) })}
            >
              <Icon as={GitMerge} className="size-4 text-muted-foreground" />
              <Text>Merge into {linkedTicketKey(proposed)}</Text>
            </ActionButton>
            <ActionButton {...write} name="Dismiss" variant="outline" className="grow"
              aria-label={`Dismiss the proposed merge into ${linkedTicketKey(proposed)}`}
              onPress={() => sheet({ action: "dismiss", ticketId, projectId, intoId: proposed.id, intoKey: linkedTicketKey(proposed) })}
            >
              <Text>Dismiss</Text>
            </ActionButton>
          </View>
        </SettingsCard>
      )}
      {!into && !proposed && (
        <ActionButton {...write} name="Merge into…" variant="outline" onPress={() => sheet({ action: "merge", ticketId, projectId })}>
          <Icon as={GitMerge} className="size-4 text-muted-foreground" />
          <Text>Merge into…</Text>
        </ActionButton>
      )}
    </View>
  );
};
