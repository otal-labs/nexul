import { docBareText } from "@nexul/client-core/docComments";
import { useMemo } from "react";

import { useFetchDocComments } from "@/hooks/DocCommentHooks";
import type { Message } from "@/models/Chat";
import type { Doc } from "@/models/Doc";

const none: Message[] = [];

export interface CommentThread {
  root: Message;
  replies: Message[];
}

// The doc's comment threads, open ones and, when asked, resolved ones; the doc's text is parsed once for every card.
export const useDocCommentThreads = (doc: Doc, withResolved: boolean) => {
  const { data, error, isPending } = useFetchDocComments(doc.id);
  const docText = useMemo(() => docBareText(doc.body), [doc.body]);
  const comments = data?.comments ?? none;
  const threads = useMemo(() => {
    const byRoot = new Map<string, Message[]>();
    for (const c of comments) if (c.reply_to) byRoot.set(c.reply_to, [...(byRoot.get(c.reply_to) ?? []), c]);
    return comments.filter((c) => !!c.anchor && (withResolved || !c.resolved_at)).map((root): CommentThread => ({ root, replies: byRoot.get(root.id) ?? none }));
  }, [comments, withResolved]);
  const resolved = comments.filter((c) => !!c.anchor && !!c.resolved_at).length;
  return { threads, resolved, docText, error, isPending };
};
