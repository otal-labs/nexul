import { useLocalSearchParams } from "expo-router";

import { isNotFound } from "@/api/errors";
import { HandoffConversation } from "@/components/chat/HandoffConversation";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Screen, ScreenFill } from "@/components/screen/Screen";
import { RecordSkeleton } from "@/components/Skeleton";
import { useFetchMessages } from "@/hooks/ChatHooks";

type HandoffParams = { id: string; conversationId: string; messageId: string };

// Read from the thread's own messages, so a refetch that drops the reply's hand-offs (the reply was deleted) shows here too.
export const HandoffScreen = () => {
  const { id, conversationId, messageId } = useLocalSearchParams<HandoffParams>();
  const { data, error, isPending } = useFetchMessages(conversationId);
  const messages = isNotFound(error) ? undefined : data;
  const handoff = messages?.find((m) => m.id === messageId)?.handoffs?.find((h) => h.id === id);
  return (
    <Screen title={handoff?.title ?? "Hand-off"}>
      {!handoff && (
        <ScreenFill>
          {isPending && <RecordSkeleton message="Loading the hand-off" />}
          {error && <ErrorDisplay error={error} notFound="This conversation doesn't exist or was deleted." />}
          {messages && !error && <EmptyState title="This hand-off is gone" message="It is no longer on the reply that started it." />}
        </ScreenFill>
      )}
      {handoff && <HandoffConversation key={handoff.id} handoff={handoff} />}
    </Screen>
  );
};
