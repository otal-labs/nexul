import { useLocalSearchParams, useRouter } from "expo-router";
import { View } from "react-native";

import { isNotFound } from "@/api/errors";
import { CalendarTitleContext } from "@/components/chat/calendarTitle";
import { ChatComposer } from "@/components/chat/ChatComposer";
import { HuddleRow, HuddleStartButton } from "@/components/chat/HuddleRow";
import { MessageList } from "@/components/chat/MessageList";
import { ScheduledMessagesLine } from "@/components/chat/ScheduledMessagesLine";
import { ThreadName, useThreadName } from "@/components/chat/ThreadName";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { HandOff, useLoaderShown } from "@/components/HandOff";
import { KeyboardRoom } from "@/components/screen/KeyboardRoom";
import { Screen, ScreenFill } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { CapsuleButton, FLOAT } from "@/components/ui/capsule";
import { Ellipsis, MessagesSquare } from "@/components/ui/glyphs";
import { messagesQuery, useFetchMessages, useMarkThreadRead } from "@/hooks/ChatHooks";
import { useServerAnswered } from "@/lib/keptAnswers";
import { cn } from "@/lib/utils";
import { useMessageEditStore } from "@/stores/messageEditStore";

interface ThreadFootProps {
  conversationId: string;
  name: string;
  // A refresh that failed while older messages stay up.
  error: Error | null;
}

// What floats over the thread's end, within a thumb's reach: the huddle, your scheduled messages, then the composer.
const ThreadFoot = ({ conversationId, name, error }: ThreadFootProps) => {
  const editing = useMessageEditStore((s) => (s.editing?.conversationId === conversationId ? s.editing : null));
  return (
    <View pointerEvents="box-none" className="-mx-1.5 flex-1 gap-2">
      {error && <ErrorDisplay error={error} className={cn("rounded-2xl px-4 py-2.5", FLOAT)} />}
      <HuddleRow conversationId={conversationId} />
      <ScheduledMessagesLine conversationId={conversationId} />
      <ChatComposer key={editing?.messageId ?? "new"} conversationId={conversationId} name={name} editing={editing} />
    </View>
  );
};

export const ChatThreadScreen = () => {
  const { id } = useLocalSearchParams<{ id: string }>();
  const router = useRouter();
  const { data, error, isPending } = useFetchMessages(id);
  const answered = useServerAnswered(messagesQuery.options(id).queryKey);
  const waited = useLoaderShown(isPending);
  // A refetch keeps the last messages; a thread that is gone (deleted, or a private channel the viewer left) drops them.
  const gone = isNotFound(error);
  const messages = gone ? undefined : data;
  const latest = messages?.at(-1);
  // Messages kept from an earlier launch say nothing of what came since, so the thread is read once the server has answered.
  useMarkThreadRead(id, !answered || latest?.pending ? undefined : latest?.id);
  const { name, kind } = useThreadName(id);
  return (
    <KeyboardRoom>
      <Screen
        title={name || "Chat"}
        center={<ThreadName name={name} kind={kind} />}
        actions={
          !gone && (
            <>
              <HuddleStartButton conversationId={id} />
              <CapsuleButton icon={Ellipsis} label="More" onPress={() => router.push({ pathname: "/chat/thread-menu", params: { conversationId: id } })} />
            </>
          )
        }
        footer={!gone && <ThreadFoot conversationId={id} name={name} error={messages ? error : null} />}
      >
        <CalendarTitleContext value={name || "Nexul"}>
          {!messages && (
            <ScreenFill>
              {isPending && <Skeleton message="Loading messages" mark={30} sub />}
              {error && <ErrorDisplay error={error} notFound="This conversation doesn't exist or was deleted." />}
            </ScreenFill>
          )}
          {messages && messages.length === 0 && (
            <ScreenFill>
              <EmptyState icon={MessagesSquare} title="No messages yet" message="Say the first thing; everyone in here sees it." />
            </ScreenFill>
          )}
          {messages && messages.length > 0 && (
            <HandOff after={waited}>
              <MessageList messages={messages} answered={answered} />
            </HandOff>
          )}
        </CalendarTitleContext>
      </Screen>
    </KeyboardRoom>
  );
};
