import { View } from "react-native";

import { waitingLines } from "@nexul/client-core/playQueue";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Text } from "@/components/ui/text";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useCancelQueuedRun } from "@/hooks/PlayQueueHooks";
import { cn } from "@/lib/utils";
import type { PlayQueueItem } from "@/models/Play";

interface QueuedRunRowProps {
  item: PlayQueueItem;
  // Names the play on a ticket's list, where the ticket is already the screen.
  title: string;
  first: boolean;
}

// Queued, then why it waits in the web's words: "Queued · their computer is offline".
const waitingText = (item: PlayQueueItem) => `Queued · ${waitingLines(item).join(", ")}`;

// A run that hasn't started. Cancel is for the person it lands on or an autoplays:write holder, as the server checks, and
// only while it waits: one being handed to a computer is refused.
export const QueuedRunRow = ({ item, title, first }: QueuedRunRowProps) => {
  const cancel = useCancelQueuedRun();
  const { data: me } = useFetchMe(true);
  const mine = me?.user.id === item.person_id;
  return (
    <View className={cn("gap-2 px-4 py-2.5", !first && "border-t border-border")}>
      <View className="min-h-8 flex-row items-center gap-3">
        <View className="size-2 rounded-full border border-muted-foreground" />
        <View className="min-w-0 flex-1 gap-0.5">
          <Text numberOfLines={1} className="text-body">
            {title}
          </Text>
          <Text numberOfLines={2} className="text-row text-muted-foreground">
            {waitingText(item)}
          </Text>
        </View>
        {item.status === "queued" && (
          <ActionButton
            permission="autoplays:write"
            projectId={item.project_id}
            answer={mine ? { allowed: true, source: { sentence: "" } } : undefined}
            verb="cancel queued runs"
            name={`Cancel ${item.play_label}`}
            aria-label={`Cancel ${item.play_label}`}
            variant="ghost"
            size="sm"
            aria-busy={cancel.isPending}
            onPress={() => cancel.mutate(item.id)}
          >
            <Text>Cancel</Text>
          </ActionButton>
        )}
      </View>
      {cancel.error && <ErrorDisplay error={cancel.error} className="px-0" />}
    </View>
  );
};
