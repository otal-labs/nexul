import { useRouter } from "expo-router";

import { ConversationsFeed } from "@/components/chat/ConversationsFeed";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { HandOff, useLoaderShown } from "@/components/HandOff";
import { Screen, ScreenFill } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { CapsuleButton } from "@/components/ui/capsule";
import { MessagesSquare, Search } from "@/components/ui/glyphs";
import { useFetchConversations } from "@/hooks/ChatHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";

export const ChatListScreen = () => {
  const router = useRouter();
  const workspaceId = useCurrentWorkspaceId();
  const { data: conversations, error, isPending } = useFetchConversations(workspaceId);
  const waited = useLoaderShown(isPending);
  return (
    <Screen root title="Chat" actions={<CapsuleButton icon={Search} label="Search" onPress={() => router.push("/more/search")} />}>
      {!conversations && (
        <ScreenFill>
          {isPending && <Skeleton message="Loading conversations" mark={32} />}
          {error && <ErrorDisplay error={error} />}
        </ScreenFill>
      )}
      {conversations && conversations.length === 0 && (
        <ScreenFill>
          <EmptyState icon={MessagesSquare} title="No conversations yet" message="Channels and direct messages started on the web show up here." />
        </ScreenFill>
      )}
      {conversations && conversations.length > 0 && (
        <HandOff after={waited}>
          <ConversationsFeed workspaceId={workspaceId} conversations={conversations} error={error} />
        </HandOff>
      )}
    </Screen>
  );
};
