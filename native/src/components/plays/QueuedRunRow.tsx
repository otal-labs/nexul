import { View } from "react-native";

import { waitingLines } from "@nexul/client-core/playQueue";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Row } from "@/components/Row";
import { Clock } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useCancelQueuedRun } from "@/hooks/PlayQueueHooks";
import type { PlayQueueItem } from "@/models/Play";

interface QueuedRunRowProps {
  item: PlayQueueItem;
  // Names the play on a ticket's list, where the ticket is already the screen.
  title: string;
  // Given where the row leads to the ticket it waits on.
  onOpen?: ((item: PlayQueueItem) => void) | undefined;
}

// A run that hasn't started, and why. Cancel is for the person it lands on or an autoplays:write holder, as the server
// checks, and only while it waits: one being handed to a computer is refused.
export const QueuedRunRow = ({ item, title, onOpen }: QueuedRunRowProps) => {
  const cancel = useCancelQueuedRun();
  const { data: me } = useFetchMe(true);
  const mine = me?.user.id === item.person_id;
  const why = waitingLines(item).join(", ");
  return (
    <View>
      <View className="flex-row items-center">
        <Row
          inset
          className="flex-1"
          leading={<Icon as={Clock} className="size-5 text-muted-foreground" />}
          title={title}
          sub={
            <Text numberOfLines={2} className="text-row text-muted-foreground">
              {why.charAt(0).toUpperCase() + why.slice(1)}
            </Text>
          }
          {...(onOpen && { "aria-label": `${title}, open its ticket`, accessibilityHint: why, onPress: () => onOpen(item) })}
        />
        {item.status === "queued" && (
          <ActionButton
            permission="autoplays:write"
            projectId={item.project_id}
            answer={mine ? { allowed: true, source: { sentence: "" } } : undefined}
            verb="cancel queued runs"
            name={`Cancel ${item.play_label}`}
            aria-label={`Cancel ${item.play_label}`}
            variant="outline"
            size="sm"
            hitSlop={4}
            className="mr-4"
            aria-busy={cancel.isPending}
            onPress={() => cancel.mutate(item.id)}
          >
            <Text>Cancel</Text>
          </ActionButton>
        )}
      </View>
      {cancel.error && <ErrorDisplay error={cancel.error} className="px-4" />}
    </View>
  );
};
