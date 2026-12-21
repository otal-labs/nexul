import { Navigate, useParams } from "react-router";

import { ChatPaneState } from "@/components/chat/ChatPaneState";
import { ChatTranscriptSkeleton } from "@/components/chat/ChatTranscriptSkeleton";
import { ConversationThread } from "@/components/chat/ConversationThread";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { NoDataDisplay } from "@/components/NoDataDisplay";
import { useFetchConversations, useFetchEveryConversation } from "@/hooks/ChatHooks";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { defaultConversation } from "@/models/Chat";
import { useWorkspaceStore } from "@/stores/workspaceStore";

// The open conversation at full width; the app sidebar is the list (ADR 0093).
export const ChatPage = () => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { conversationId } = useParams();
  const wsPath = useWorkspacePath();
  const { data: conversations, error: listError, isPending } = useFetchConversations(workspaceId);
  const listed = conversations?.find((c) => c.id === conversationId);
  const every = useFetchEveryConversation(workspaceId, !!conversations && !!conversationId && !listed);
  const selected = listed ?? every.data?.find((c) => c.id === conversationId);
  const error = listError ?? (selected ? null : every.error);
  const fallback = conversations && !conversationId ? defaultConversation(conversations) : undefined;

  return (
    <div className="flex h-full min-w-0 flex-col" data-canvas-page>
      {(isPending || (every.isLoading && !selected)) && <ChatTranscriptSkeleton header />}
      {error && (
        <ChatPaneState>
          <ErrorDisplay error={error} title="Couldn't load chat." />
        </ChatPaneState>
      )}
      {fallback && <Navigate replace to={wsPath(`/chat/${fallback.id}`)} />}
      {conversations && !conversationId && !fallback && (
        <ChatPaneState>
          <NoDataDisplay message="No conversations yet" size="compact" />
        </ChatPaneState>
      )}
      {conversations && conversationId && !selected && !every.isLoading && !error && (
        <ChatPaneState>
          <NoDataDisplay message="Conversation not found" size="compact" />
        </ChatPaneState>
      )}
      {selected && <ConversationThread workspaceId={workspaceId} conversation={selected} />}
    </div>
  );
};
