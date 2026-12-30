import { useRouter } from "expo-router";
import { View } from "react-native";

import { linkedTicketKey } from "@nexul/client-core/ticketLinks";

import { ActionButton } from "@/components/action/ActionButton";
import { LinkedTicketRow } from "@/components/board/LinkedTicketRow";
import { Well } from "@/components/Well";
import { GitMerge } from "@/components/ui/glyphs";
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
// write asks first in the merge sheet. Merging it into another starts from the ticket's … sheet.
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
    <>
      {into && (
        <Well title="Merged into">
          <LinkedTicketRow
            ticket={into}
            showKey
            onOpen={open}
            action={
              <ActionButton {...write} name="Un-merge" variant="outline" size="sm" hitSlop={4}
                aria-label={`Un-merge from ${linkedTicketKey(into)}`}
                onPress={() => sheet({ action: "unmerge", ticketId, projectId, intoId: into.id, intoKey: linkedTicketKey(into), key: "" })}
              >
                <Text>Un-merge</Text>
              </ActionButton>
            }
          />
        </Well>
      )}
      {from.length > 0 && (
        <Well title="Merged from">
          {from.map((t) => (
            <LinkedTicketRow
              key={t.id}
              ticket={t}
              showKey
              onOpen={open}
              action={
                <ActionButton {...write} name="Un-merge" variant="outline" size="sm" hitSlop={4}
                  aria-label={`Un-merge ${linkedTicketKey(t)}`}
                  onPress={() => sheet({ action: "unmerge", ticketId: t.id, projectId, intoId: ticketId, intoKey: "this ticket", key: linkedTicketKey(t) })}
                >
                  <Text>Un-merge</Text>
                </ActionButton>
              }
            />
          ))}
        </Well>
      )}
      {proposed && (
        <Well title="Merge proposed into">
          <LinkedTicketRow ticket={proposed} showKey onOpen={open} />
          <View className="flex-row flex-wrap gap-2 px-4 pb-3 pt-1">
            <ActionButton {...write} name={`Merge into ${linkedTicketKey(proposed)}`} variant="outline" size="sm" hitSlop={4} className="grow"
              onPress={() => sheet({ action: "merge", ticketId, projectId, intoId: proposed.id, intoKey: linkedTicketKey(proposed) })}
            >
              <Icon as={GitMerge} className="size-4 text-muted-foreground" />
              <Text>Merge into {linkedTicketKey(proposed)}</Text>
            </ActionButton>
            <ActionButton {...write} name="Dismiss" variant="outline" size="sm" hitSlop={4} className="grow"
              aria-label={`Dismiss the proposed merge into ${linkedTicketKey(proposed)}`}
              onPress={() => sheet({ action: "dismiss", ticketId, projectId, intoId: proposed.id, intoKey: linkedTicketKey(proposed) })}
            >
              <Text>Dismiss</Text>
            </ActionButton>
          </View>
        </Well>
      )}
    </>
  );
};
