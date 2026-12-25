import { useDeferredValue, useMemo, useState } from "react";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { microheaderClass } from "@/components/Microheader";
import { DocCommentCard } from "@/components/doc/comments/DocCommentCard";
import { DocCommentComposer } from "@/components/doc/comments/DocCommentComposer";
import { DocCommentButton } from "@/components/doc/comments/DocCommentButton";
import { commentDraftKey, quoteDraftKey, replyDraftKey } from "@/components/doc/comments/draftKeys";
import { docBareText } from "@nexul/client-core/docComments";
import { Button } from "@/components/ui/button";
import { useFetchDocComments, usePostDocComment } from "@/hooks/DocCommentHooks";
import type { Message } from "@/models/Chat";
import type { Doc } from "@/models/Doc";
import { useChatDraftStore } from "@/stores/chatDraftStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { cn } from "@/lib/utils";

const noReplies: Message[] = [];

interface DocCommentsSectionProps {
  doc: Doc;
  className?: string;
}

// The margin's comment threads: select text in the doc, press Comment, and the thread keeps that text as its anchor.
export const DocCommentsSection = ({ doc, className }: DocCommentsSectionProps) => {
  const { data, error } = useFetchDocComments(doc.id);
  // The quote waits beside its half-typed comment, so both are there again after a reload or another page.
  const drafts = useChatDraftStore((s) => s.drafts);
  const setDraft = useChatDraftStore((s) => s.setDraft);
  const quoteKey = quoteDraftKey(doc.id);
  const quote = drafts[quoteKey] ?? "";
  const setQuote = (next: string) => setDraft(quoteKey, next);
  const [showResolved, setShowResolved] = useState(false);
  const post = usePostDocComment(useWorkspaceStore((s) => s.selectedWorkspaceId), doc.id);
  // Deferred, so re-matching every quote after a collaborator's save yields to typing.
  const body = useDeferredValue(doc.body);
  const docText = useMemo(() => docBareText(body), [body]);

  const comments = useMemo(() => data?.comments ?? [], [data]);
  const repliesOf = useMemo(() => {
    const byRoot = new Map<string, Message[]>();
    for (const c of comments) if (c.reply_to) byRoot.set(c.reply_to, [...(byRoot.get(c.reply_to) ?? []), c]);
    return byRoot;
  }, [comments]);
  // A thread someone resolves stays while this person has a reply half typed in it.
  const roots = comments.filter((c) => !!c.anchor && (showResolved || !c.resolved_at || !!drafts[replyDraftKey(c.id)]));
  const resolvedCount = comments.filter((c) => !!c.anchor && !!c.resolved_at).length;

  return (
    <section className={cn("space-y-2", className)} aria-label="Comments">
      <div className="flex items-center justify-between gap-2 px-2">
        <h2 className={microheaderClass}>Comments</h2>
        <DocCommentButton onQuote={setQuote} />
      </div>
      {error && <ErrorDisplay error={error} />}
      {quote !== "" && (
        <div className="space-y-1.5 rounded-md border bg-card p-2.5">
          <blockquote dir="auto" className="line-clamp-3 border-s-2 ps-2 text-xs text-muted-foreground">{quote}</blockquote>
          <DocCommentComposer
            draftKey={commentDraftKey(doc.id)}
            placeholder="Comment on this text"
            pending={post.isPending}
            onSubmit={async (body) => {
              await post.mutateAsync({ body, anchor: quote });
              setQuote("");
              document.getSelection()?.removeAllRanges();
            }}
            onCancel={() => setQuote("")}
          />
        </div>
      )}
      {data && roots.length === 0 && quote === "" && (
        <p className="px-2 text-xs text-muted-foreground">Select text and press Comment.</p>
      )}
      {roots.length > 0 && (
        <ul className="space-y-2">
          {roots.map((c) => (
            <DocCommentCard key={c.id} docId={doc.id} docText={docText} comment={c} replies={repliesOf.get(c.id) ?? noReplies} />
          ))}
        </ul>
      )}
      {resolvedCount > 0 && (
        <Button variant="link" size="sm" className="h-6 px-2 text-xs" onClick={() => setShowResolved(!showResolved)}>
          {showResolved ? "Hide resolved" : `Show resolved (${resolvedCount})`}
        </Button>
      )}
    </section>
  );
};
