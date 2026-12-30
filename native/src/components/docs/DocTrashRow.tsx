import { personLabel } from "@nexul/client-core/person";
import { useRouter } from "expo-router";
import { memo } from "react";
import { View } from "react-native";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { TimeAgo } from "@/components/RelativeTime";
import { Text } from "@/components/ui/text";
import { useRestoreDocFromTrash } from "@/hooks/DocTrashHooks";
import { usePersonLookup } from "@/hooks/PeopleHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { formatOnDay } from "@/lib/time";
import type { TrashedDoc } from "@/models/Doc";
import { useClockStore } from "@/stores/clockStore";

// One deleted doc: who deleted it and when, the day the sweep deletes it for good, and both ways out.
const DocTrashRowView = ({ doc }: { doc: TrashedDoc }) => {
  const router = useRouter();
  const deleter = personLabel(usePersonLookup(useCurrentWorkspaceId())(doc.deleted_by));
  const now = useClockStore((s) => s.now);
  const restore = useRestoreDocFromTrash();
  return (
    <View className="mx-4 mb-3.5 gap-0.5 rounded-xl bg-card px-4 py-3">
      <Text numberOfLines={2} className="text-body font-medium pr-0.5 tracking-[-0.2px]">
        {doc.title}
      </Text>
      <Text className="text-row text-muted-foreground">
        {`Deleted by ${deleter} · `}
        <TimeAgo iso={doc.deleted_at} />
      </Text>
      <Text className="text-row text-muted-foreground">{`Deleted for good ${formatOnDay(doc.purge_at, now)}`}</Text>
      {restore.error && <ErrorDisplay error={restore.error} className="px-0" />}
      <View className="flex-row flex-wrap gap-2 pt-2">
        <ActionButton
          permission="docs:delete"
          projectId={doc.project_id}
          verb="restore docs"
          name="Restore"
          variant="outline"
          size="sm"
          aria-label={`Restore ${doc.title}`}
          aria-busy={restore.isPending}
          onPress={() => restore.mutate(doc.id)}
        >
          <Text>{restore.isPending ? "Restoring…" : "Restore"}</Text>
        </ActionButton>
        <ActionButton
          permission="docs:delete"
          projectId={doc.project_id}
          verb="delete docs for good"
          name="Delete for good"
          variant="ghost"
          size="sm"
          aria-label={`Delete ${doc.title} for good`}
          onPress={() => router.push({ pathname: "/more/docs/purge", params: { docId: doc.id, projectId: doc.project_id } })}
        >
          <Text className="text-destructive">Delete for good</Text>
        </ActionButton>
      </View>
    </View>
  );
};

export const DocTrashRow = memo(DocTrashRowView);
