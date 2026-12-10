import { useState } from "react";
import { MessageSquarePlus } from "lucide-react";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { microheaderClass } from "@/components/Microheader";
import { DocCommentCard } from "@/components/doc/comments/DocCommentCard";
import { DocCommentComposer } from "@/components/doc/comments/DocCommentComposer";
import { useDocSelection } from "@/components/doc/comments/useDocSelection";
import { Button } from "@/components/ui/button";
import { useFetchDocComments, usePostDocComment } from "@/hooks/DocCommentHooks";
import type { Doc } from "@/models/Doc";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { cn } from "@/lib/utils";

interface DocCommentsSectionProps {
  doc: Doc;
  className?: string;
}

// The margin's comment threads: select text in the doc, press Comment, and the thread keeps that text as its anchor.
export const DocCommentsSection = ({ doc, className }: DocCommentsSectionProps) => {
  const { data, error } = useFetchDocComments(doc.id);
  const selected = useDocSelection();
  const [quote, setQuote] = useState("");
  const [showResolved, setShowResolved] = useState(false);
  const post = usePostDocComment(useWorkspaceStore((s) => s.selectedWorkspaceId), doc.id);

  const comments = data?.comments ?? [];
  const roots = comments.filter((c) => !!c.anchor && (showResolved || !c.resolved_at));
  const resolvedCount = comments.filter((c) => !!c.anchor && !!c.resolved_at).length;

  return (
    <section className={cn("space-y-2", className)} aria-label="Comments">
      <div className="flex items-center justify-between gap-2 px-2">
        <h2 className={microheaderClass}>Comments</h2>
        <Button
          variant="ghost"
          size="sm"
          className="h-7"
          disabled={selected === "" && quote === ""}
          title={selected === "" ? "Select text in the doc first" : undefined}
          // Keeps the doc's selection alive through the press.
          onPointerDown={(e) => e.preventDefault()}
          onClick={() => selected !== "" && setQuote(selected)}
        >
          <MessageSquarePlus />
          Comment
        </Button>
      </div>
      {error && <ErrorDisplay error={error} />}
      {quote !== "" && (
        <div className="space-y-1.5 rounded-md border bg-card p-2.5">
          <blockquote className="line-clamp-3 border-l-2 pl-2 text-xs text-muted-foreground">{quote}</blockquote>
          <DocCommentComposer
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
            <DocCommentCard key={c.id} docId={doc.id} docBody={doc.body} comment={c} replies={comments.filter((r) => r.reply_to === c.id)} />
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
