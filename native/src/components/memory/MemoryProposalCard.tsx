import { showInvisible } from "@nexul/client-core/visibleText";
import type { MemoryProposal } from "@nexul/client-core/memoryProposal";
import { useRouter } from "expo-router";
import { View } from "react-native";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { SectionHead } from "@/components/SectionHead";
import { TimeAgo } from "@/components/RelativeTime";
import { Text } from "@/components/ui/text";
import { useAcceptMemoryProposal, useDismissMemoryProposal } from "@/hooks/MemoryProposalHooks";
import { useAreaAccess } from "@/hooks/WorkspaceHooks";
import { formatOnDay } from "@/lib/time";
import { useClockStore } from "@/stores/clockStore";

// One lesson as it would become a memory, the failure's ticket and quoted evidence beside it, and the two decisions.
export const MemoryProposalCard = ({ proposal }: { proposal: MemoryProposal }) => {
  const router = useRouter();
  const now = useClockStore((s) => s.now);
  const canReadTickets = useAreaAccess(proposal.project_id)?.("tickets") === true;
  const accept = useAcceptMemoryProposal(proposal.project_id);
  const dismiss = useDismissMemoryProposal(proposal.project_id);
  const busy = accept.isPending || dismiss.isPending;
  const by = proposal.proposed_via === "mcp" ? "An agent run proposed this from" : "Proposed from";
  return (
    <View className="mx-4 mb-3.5 gap-3 rounded-xl bg-card p-4">
      <Text className="text-row text-muted-foreground">
        {`${by} `}
        <Text
          role={canReadTickets ? "link" : undefined}
          onPress={canReadTickets ? () => router.push(`/board/ticket/${proposal.ticket_id}`, { withAnchor: true }) : undefined}
          className={canReadTickets ? "text-row font-medium text-foreground underline" : "text-row font-medium text-foreground"}
        >
          {proposal.ticket_key}
        </Text>
        {" · "}
        <TimeAgo iso={proposal.proposed_at} />
        {` · expires ${formatOnDay(proposal.expires_at, now)}`}
      </Text>
      <View className="gap-1">
        <Text role="heading" className="text-body font-semibold">
          {proposal.title}
        </Text>
        {proposal.when_to_use !== "" && <Text className="text-label text-muted-foreground">{proposal.when_to_use}</Text>}
      </View>
      <Text className="text-body leading-[23px] text-soft-foreground">{proposal.body}</Text>
      {proposal.evidence !== "" && (
        <View className="gap-1.5">
          <SectionHead className="min-h-0 px-0">Evidence, quoted from the failure</SectionHead>
          <View className="rounded-lg bg-secondary px-3.5 py-2.5">
            <Text selectable className="font-mono text-micro">
              {showInvisible(proposal.evidence)}
            </Text>
          </View>
          <Text className="text-row text-muted-foreground">It stays here; the memory gets the lesson alone.</Text>
        </View>
      )}
      <Text className="text-row text-muted-foreground">
        The lesson and the evidence may come from text someone outside the team wrote, such as a log, an error message or a mailed ticket.
      </Text>
      {accept.error && <ErrorDisplay error={accept.error} className="px-0" />}
      {dismiss.error && <ErrorDisplay error={dismiss.error} className="px-0" />}
      <View className="flex-row flex-wrap gap-2">
        <ActionButton
          permission="memories:write"
          projectId={proposal.project_id}
          verb="dismiss memory proposals"
          name="Dismiss"
          variant="outline"
          size="sm"
          aria-label={`Dismiss ${proposal.title}`}
          aria-busy={dismiss.isPending}
          disabled={busy && !dismiss.isPending}
          onPress={() => dismiss.mutate(proposal.id)}
        >
          <Text>{dismiss.isPending ? "Dismissing…" : "Dismiss"}</Text>
        </ActionButton>
        <ActionButton
          permission="memories:write"
          projectId={proposal.project_id}
          verb="accept memory proposals"
          name="Accept"
          variant="outline"
          size="sm"
          aria-label={`Accept ${proposal.title}`}
          aria-busy={accept.isPending}
          disabled={busy && !accept.isPending}
          onPress={() => accept.mutate(proposal.id)}
        >
          <Text>{accept.isPending ? "Accepting…" : "Accept"}</Text>
        </ActionButton>
      </View>
    </View>
  );
};
