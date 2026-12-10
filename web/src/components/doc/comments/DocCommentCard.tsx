import { memo, useState } from "react";
import { Check, RotateCcw } from "lucide-react";

import { DocCommentComposer } from "@/components/doc/comments/DocCommentComposer";
import { DocCommentReply } from "@/components/doc/comments/DocCommentReply";
import { anchorLost } from "@/components/doc/comments/anchor";
import { Button } from "@/components/ui/button";
import { usePostDocComment, useResolveDocComment } from "@/hooks/DocCommentHooks";
import type { Message } from "@/models/Chat";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { cn } from "@/lib/utils";

interface DocCommentCardProps {
  docId: string;
  /** The doc's text from docBareText, parsed once by the section for every card, behind typing. */
  docText: string;
  comment: Message;
  replies: Message[];
}

// One comment thread in the margin: the quoted text, the comment and its replies, and resolve or reopen.
export const DocCommentCard = memo(({ docId, docText, comment, replies }: DocCommentCardProps) => {
  const [replying, setReplying] = useState(false);
  const post = usePostDocComment(useWorkspaceStore((s) => s.selectedWorkspaceId), docId);
  const resolve = useResolveDocComment();
  const resolved = !!comment.resolved_at;
  const lost = anchorLost(docText, comment.anchor ?? "");

  return (
    <li className={cn("space-y-2 rounded-md border bg-card p-2.5", resolved && "opacity-70")} data-comment-id={comment.id}>
      <blockquote className="line-clamp-3 border-l-2 pl-2 text-xs text-muted-foreground" title={comment.anchor}>
        {comment.anchor}
      </blockquote>
      {lost && <p className="text-xs text-warning">Text changed since this comment</p>}
      <ul className="space-y-2">
        {[comment, ...replies].map((m) => (
          <DocCommentReply key={m.id} message={m} />
        ))}
      </ul>
      {replying && (
        <DocCommentComposer
          placeholder="Reply"
          pending={post.isPending}
          onSubmit={(body) => post.mutateAsync({ body, replyTo: comment.id })}
          onCancel={() => setReplying(false)}
        />
      )}
      {!replying && (
        <div className="flex justify-end gap-1">
          {!resolved && (
            <Button variant="ghost" size="sm" onClick={() => setReplying(true)}>
              Reply
            </Button>
          )}
          <Button
            variant="ghost"
            size="sm"
            disabled={resolve.isPending}
            onClick={() => resolve.mutate({ id: comment.id, resolved: !resolved })}
          >
            {resolved && <RotateCcw />}
            {!resolved && <Check />}
            {resolved ? "Reopen" : "Resolve"}
          </Button>
        </div>
      )}
    </li>
  );
});
