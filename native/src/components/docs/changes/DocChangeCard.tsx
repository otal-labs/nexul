import type { DocChangeRequest } from "@nexul/client-core/docChanges";
import { personLabel } from "@nexul/client-core/person";
import { View } from "react-native";

import { ActionButton } from "@/components/action/ActionButton";
import { DocChangeDiff } from "@/components/docs/changes/DocChangeDiff";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { RelativeTime } from "@/components/RelativeTime";
import { Text } from "@/components/ui/text";
import { useDecideDocChange } from "@/hooks/DocChangeHooks";
import { usePersonLookup } from "@/hooks/PeopleHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";

interface DocChangeCardProps {
  docId: string;
  projectId: string;
  change: DocChangeRequest;
  // The doc's live markdown, which the change is shown against.
  current: string;
}

// One change request: who proposed it and through what, the diff or why it went stale, and Decline and Accept.
export const DocChangeCard = ({ docId, projectId, change, current }: DocChangeCardProps) => {
  const label = personLabel(usePersonLookup(useCurrentWorkspaceId())(change.proposed_by));
  const decide = useDecideDocChange(docId);
  const deciding = decide.isPending ? decide.variables?.accept : undefined;
  return (
    <View aria-label={`Change from ${label}`} className="gap-3 rounded-xl border border-border bg-card px-4 py-3">
      <View className="flex-row flex-wrap items-center gap-x-2 gap-y-0.5">
        <Text className="text-row font-semibold">{label}</Text>
        {!!change.proposed_via && <Text className="font-mono text-micro text-muted-foreground">via {change.proposed_via}</Text>}
        <Text className="font-mono text-micro text-muted-foreground">
          <RelativeTime iso={change.proposed_at} />
        </Text>
      </View>
      {change.stale ? (
        <View className="gap-0.5 rounded-md border border-warning/40 px-3 py-2">
          <Text className="text-row font-semibold text-warning">Stale: the doc changed under this request</Text>
          <Text className="text-row text-muted-foreground">{change.stale}. Decline it and ask for a new one.</Text>
        </View>
      ) : (
        <DocChangeDiff current={current} after={change.after ?? ""} />
      )}
      {decide.error && <ErrorDisplay error={decide.error} className="px-0" />}
      <View className="flex-row flex-wrap justify-end gap-2">
        <ActionButton
          permission="docs:write"
          projectId={projectId}
          verb="review doc changes"
          name="Decline"
          variant="outline"
          size="sm"
          aria-label={`Decline the change from ${label}`}
          aria-busy={deciding === false}
          disabled={decide.isPending}
          onPress={() => decide.mutate({ id: change.id, accept: false })}
        >
          <Text>Decline</Text>
        </ActionButton>
        <ActionButton
          permission="docs:write"
          projectId={projectId}
          verb="review doc changes"
          name="Accept"
          size="sm"
          aria-label={`Accept the change from ${label}`}
          aria-busy={deciding === true}
          disabled={decide.isPending || !!change.stale}
          onPress={() => decide.mutate({ id: change.id, accept: true })}
        >
          <Text>Accept</Text>
        </ActionButton>
      </View>
    </View>
  );
};
