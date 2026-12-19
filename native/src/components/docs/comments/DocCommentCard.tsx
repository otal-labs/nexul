import { anchorLost } from "@nexul/client-core/docComments";
import { useRouter } from "expo-router";
import { memo } from "react";
import { View } from "react-native";

import { ActionButton } from "@/components/action/ActionButton";
import { DocCommentLine } from "@/components/docs/comments/DocCommentLine";
import { DocCommentQuote } from "@/components/docs/comments/DocCommentQuote";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Text } from "@/components/ui/text";
import { useResolveDocComment } from "@/hooks/DocCommentHooks";
import type { Message } from "@/models/Chat";

interface DocCommentCardProps {
  docId: string;
  projectId: string;
  // The doc's text from docBareText, parsed once by the section for every card.
  docText: string;
  comment: Message;
  replies: Message[];
}

// One comment thread: the quoted text, the comment and its replies, and Reply, Resolve or Reopen.
export const DocCommentCard = memo(({ docId, projectId, docText, comment, replies }: DocCommentCardProps) => {
  const router = useRouter();
  const resolve = useResolveDocComment();
  const resolved = !!comment.resolved_at;
  const lost = anchorLost(docText, comment.anchor ?? "");
  return (
    <View className="gap-3 rounded-xl border border-border bg-card px-4 py-3">
      <DocCommentQuote text={comment.anchor ?? ""} />
      {lost && <Text className="text-xs text-warning">Text changed since this comment</Text>}
      {resolved && <Text className="font-mono text-xs text-muted-foreground">Resolved</Text>}
      {[comment, ...replies].map((m) => (
        <DocCommentLine key={m.id} message={m} />
      ))}
      {resolve.error && <ErrorDisplay error={resolve.error} className="px-0" />}
      <View className="flex-row flex-wrap justify-end gap-2">
        {!resolved && (
          <ActionButton
            permission="docs:thread"
            projectId={projectId}
            verb="comment on docs"
            name="Reply"
            variant="ghost"
            size="sm"
            aria-label={`Reply to ${comment.body}`}
            onPress={() => router.push({ pathname: "/more/docs/comment", params: { docId, replyTo: comment.id } })}
          >
            <Text>Reply</Text>
          </ActionButton>
        )}
        <ActionButton
          permission="docs:thread"
          projectId={projectId}
          verb="resolve doc comments"
          name={resolved ? "Reopen" : "Resolve"}
          variant="ghost"
          size="sm"
          aria-label={`${resolved ? "Reopen" : "Resolve"} ${comment.body}`}
          aria-busy={resolve.isPending}
          onPress={() => resolve.mutate({ id: comment.id, resolved: !resolved })}
        >
          <Text>{resolved ? "Reopen" : "Resolve"}</Text>
        </ActionButton>
      </View>
    </View>
  );
});
DocCommentCard.displayName = "DocCommentCard";
