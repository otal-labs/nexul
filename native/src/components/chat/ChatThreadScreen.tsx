import { Stack, useLocalSearchParams, useRouter } from "expo-router";
import { useHeaderHeight } from "expo-router/react-navigation";
import Bot from "lucide-react-native/icons/bot";
import MessagesSquare from "lucide-react-native/icons/messages-square";
import { KeyboardAvoidingView, Pressable, View } from "react-native";
import { useCSSVariable } from "uniwind";

import { isNotFound } from "@/api/errors";
import { ChatComposer } from "@/components/chat/ChatComposer";
import { ChatThreadTitle } from "@/components/chat/ChatThreadTitle";
import { HuddleRow, HuddleStartButton } from "@/components/chat/HuddleRow";
import { MessageList } from "@/components/chat/MessageList";
import { ScheduledMessagesLine } from "@/components/chat/ScheduledMessagesLine";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { HandOff, useLoaderShown } from "@/components/HandOff";
import { EmptyState } from "@/components/EmptyState";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { messagesQuery, useFetchMessages, useMarkThreadRead } from "@/hooks/ChatHooks";
import { useAreaAccess } from "@/hooks/WorkspaceHooks";
import { useServerAnswered } from "@/lib/keptAnswers";
import { useMessageEditStore } from "@/stores/messageEditStore";

// Bots shows to anyone who may read them; creating and changing one is gated on its own screen.
const BotsButton = ({ conversationId }: { conversationId: string }) => {
  const router = useRouter();
  const can = useAreaAccess();
  const [foreground] = useCSSVariable(["--color-foreground"]);
  if (!can?.("bots")) return null;
  return (
    <Pressable
      role="button"
      aria-label="Bots"
      onPress={() => router.push({ pathname: "/chat/bots/[id]", params: { id: conversationId } })}
      className="h-11 w-11 items-center justify-center rounded-md active:bg-accent"
    >
      <Bot color={String(foreground)} size={20} />
    </Pressable>
  );
};

const headerActions = (conversationId: string) =>
  function ThreadHeaderActions() {
    return (
      <View className="flex-row">
        <HuddleStartButton conversationId={conversationId} />
        <BotsButton conversationId={conversationId} />
      </View>
    );
  };

export const ChatThreadScreen = () => {
  const { id } = useLocalSearchParams<{ id: string }>();
  const { data, error, isPending } = useFetchMessages(id);
  const answered = useServerAnswered(messagesQuery.options(id).queryKey);
  const waited = useLoaderShown(isPending);
  // A refetch keeps the last messages; a thread that is gone (deleted, or a private channel the viewer left) drops them.
  const gone = isNotFound(error);
  const messages = gone ? undefined : data;
  const latest = messages?.at(-1);
  // Messages kept from an earlier launch say nothing of what came since, so the thread is read once the server has answered.
  useMarkThreadRead(id, !answered || latest?.pending ? undefined : latest?.id);
  // Edge-to-edge Android never resizes the window for the keyboard, and this view's frame starts below the header.
  const headerHeight = useHeaderHeight();
  const editing = useMessageEditStore((s) => (s.editing?.conversationId === id ? s.editing : null));
  return (
    <KeyboardAvoidingView behavior="padding" keyboardVerticalOffset={headerHeight} className="flex-1 bg-background">
      <Stack.Screen options={{ headerRight: gone ? () => null : headerActions(id) }} />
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
      {!gone && <ChatComposer key={editing?.messageId ?? "new"} conversationId={id} editing={editing} />}
    </KeyboardAvoidingView>
  );
};
