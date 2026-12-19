import MessageCircleQuestion from "lucide-react-native/icons/message-circle-question-mark";
import { View } from "react-native";

import { agentAskStatusText, type AgentAsk } from "@nexul/client-core/chat";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Button } from "@/components/ui/button";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useDecideAsk } from "@/hooks/ChatHooks";
import { usePersonNamer } from "@/hooks/PeopleHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";

// Under a question one member's agent asked another's: its status, and Let my Agent answer or Decline for the member asked.
export const AgentAskLine = ({ conversationId, messageId, ask }: { conversationId: string; messageId: string; ask: AgentAsk }) => {
  const { data: me } = useFetchMe(true);
  const nameOf = usePersonNamer(useCurrentWorkspaceId());
  const decide = useDecideAsk();
  const mine = me?.user.id === ask.target_id;
  const name = mine ? "you" : nameOf(ask.target_id);
  const status = `Agent question for ${mine ? "your" : `${name}'s`} Agent · ${agentAskStatusText(ask, name)}`;

  return (
    <View className="gap-2">
      <View className="flex-row items-start gap-1.5">
        <Icon as={MessageCircleQuestion} className="mt-0.5 size-3.5 text-muted-foreground" />
        <Text className="shrink text-row text-muted-foreground">{status}</Text>
      </View>
      {mine && ask.status === "asked" && (
        <View className="flex-row flex-wrap gap-2">
          <Button size="sm" disabled={decide.isPending} onPress={() => decide.mutate({ conversationId, messageId, accept: true })}>
            <Text>Let my Agent answer</Text>
          </Button>
          <Button size="sm" variant="outline" disabled={decide.isPending} onPress={() => decide.mutate({ conversationId, messageId, accept: false })}>
            <Text>Decline</Text>
          </Button>
        </View>
      )}
      {ask.status === "asked" && decide.error && <ErrorDisplay error={decide.error} className="px-0" />}
    </View>
  );
};
