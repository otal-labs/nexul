import { useLocalSearchParams } from "expo-router";
import { useHeaderHeight } from "expo-router/react-navigation";
import MessagesSquare from "lucide-react-native/icons/messages-square";
import { KeyboardAvoidingView, View } from "react-native";

import { isNotFound } from "@/api/errors";
import { ChatComposer } from "@/components/chat/ChatComposer";
import { ChatThreadTitle } from "@/components/chat/ChatThreadTitle";
import { HuddleRow } from "@/components/chat/HuddleRow";
import { MessageList } from "@/components/chat/MessageList";
import { ScheduledMessagesLine } from "@/components/chat/ScheduledMessagesLine";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { HandOff, useLoaderShown } from "@/components/HandOff";
import { EmptyState } from "@/components/EmptyState";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { useFetchMessages, useMarkThreadRead } from "@/hooks/ChatHooks";
import { useMessageEditStore } from "@/stores/messageEditStore";
import { useScheduleStore } from "@/stores/scheduleStore";

export const ChatThreadScreen = () => {
  const { id } = useLocalSearchParams<{ id: string }>();
  const { data, error, isPending } = useFetchMessages(id);
  const waited = useLoaderShown(isPending);
  // A refetch keeps the last messages; a thread that is gone (deleted, or a private channel the viewer left) drops them.
  const gone = isNotFound(error);
  const messages = gone ? undefined : data;
  const latest = messages?.at(-1);
  useMarkThreadRead(id, latest?.pending ? undefined : latest?.id);
  // Edge-to-edge Android never resizes the window for the keyboard, and this view's frame starts below the header.
  const headerHeight = useHeaderHeight();
  const editing = useMessageEditStore((s) => (s.editing?.conversationId === id ? s.editing : null));
  // Text handed to a schedule leaves the composer, which remounts empty.
  const handedOff = useScheduleStore((s) => s.handedOff[id] ?? 0);
  return (
    <KeyboardAvoidingView behavior="padding" keyboardVerticalOffset={headerHeight} className="flex-1 bg-background">
      <ChatThreadTitle conversationId={id}>
        {!gone && <HuddleRow conversationId={id} />}
        {isPending && <LoadingDisplay message="Loading messages" />}
        {error && (
          <View className="flex-1 px-4">
            <ErrorDisplay error={error} className="px-0" notFound="This conversation doesn't exist or was deleted." />
          </View>
        )}
        {messages && messages.length === 0 && (
          <View className="flex-1 justify-center">
            <EmptyState size="compact" icon={MessagesSquare} title="No messages yet" message="Say the first thing; everyone in here sees it." />
          </View>
        )}
        {messages && messages.length > 0 && (
          <HandOff after={waited}>
            <MessageList messages={messages} />
          </HandOff>
        )}
      </ChatThreadTitle>
      {!gone && <ScheduledMessagesLine conversationId={id} />}
      {!gone && <ChatComposer key={`${editing?.messageId ?? "new"}-${handedOff}`} conversationId={id} editing={editing} />}
    </KeyboardAvoidingView>
  );
};
