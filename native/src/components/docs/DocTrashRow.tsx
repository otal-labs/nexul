import { personLabel } from "@nexul/client-core/person";
import { useRouter } from "expo-router";
import FileText from "lucide-react-native/icons/file-text";
import { View } from "react-native";
import { useCSSVariable } from "uniwind";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { RelativeTime } from "@/components/RelativeTime";
import { Text } from "@/components/ui/text";
import { useRestoreDocFromTrash } from "@/hooks/DocTrashHooks";
import { usePersonLookup } from "@/hooks/PeopleHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { formatDayLabel } from "@/lib/time";
import type { TrashedDoc } from "@/models/Doc";
import { useClockStore } from "@/stores/clockStore";

// "today" and "tomorrow" read as words; any other day takes "on".
const purgeDay = (iso: string, now: number) => {
  const day = formatDayLabel(iso, now);
  return day === "Today" || day === "Tomorrow" ? day.toLowerCase() : `on ${day}`;
};

// One deleted doc: who deleted it and when, the day the sweep deletes it for good, and both ways out.
export const DocTrashRow = ({ doc }: { doc: TrashedDoc }) => {
  const router = useRouter();
  const [muted] = useCSSVariable(["--color-muted-foreground"]);
  const deleter = personLabel(usePersonLookup(useCurrentWorkspaceId())(doc.deleted_by));
  const now = useClockStore((s) => s.now);
  const restore = useRestoreDocFromTrash();
  return (
    <View className="min-h-14 flex-row gap-3.5 px-5 py-2.5">
      <View className="pt-0.5">
        <FileText size={18} color={String(muted)} />
      </View>
      <View className="min-w-0 flex-1 gap-0.5">
        <Text numberOfLines={2} className="text-body leading-5">
          {doc.title}
        </Text>
        <Text className="text-xs text-muted-foreground">
          {`Deleted by ${deleter} · `}
          <Text className="font-mono text-xs text-muted-foreground">
            <RelativeTime iso={doc.deleted_at} />
          </Text>
        </Text>
        <Text className="text-xs text-muted-foreground">{`Deleted for good ${purgeDay(doc.purge_at, now)}`}</Text>
        {restore.error && <ErrorDisplay error={restore.error} className="px-0" />}
        <View className="flex-row flex-wrap gap-2 pt-1.5">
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
    </View>
  );
};
