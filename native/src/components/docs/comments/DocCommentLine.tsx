import { personLabel } from "@nexul/client-core/person";
import { View } from "react-native";

import { RelativeTime } from "@/components/RelativeTime";
import { Text } from "@/components/ui/text";
import { usePersonLookup } from "@/hooks/PeopleHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import type { Message } from "@/models/Chat";

// One line of a comment's thread: who, how long ago, and what they said.
export const DocCommentLine = ({ message }: { message: Message }) => {
  const person = usePersonLookup(useCurrentWorkspaceId())(message.author_id);
  const name = message.author_kind === "agent" ? "Agent" : personLabel(person);
  return (
    <View className="gap-0.5">
      <View className="flex-row items-center gap-2">
        <Text numberOfLines={1} className="shrink text-label font-semibold">
          {name}
        </Text>
        <Text className="text-row tabular-nums text-muted-foreground">
          <RelativeTime iso={message.created_at} />
        </Text>
      </View>
      <Text className="text-body leading-[23px] text-soft-foreground">{message.body}</Text>
    </View>
  );
};
