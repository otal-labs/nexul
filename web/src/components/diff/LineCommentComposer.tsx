import { SparklesIcon } from "lucide-react";
import { useRef, useState } from "react";

import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { useOneAtATime } from "@/hooks/useOneAtATime";
import { isSendShortcut } from "@/lib/composing";
import { dropLineDraft, setLineDraft, useLineDraft, type LineAt } from "@/hooks/LineDraftHooks";

interface LineCommentComposerProps {
  /** Where the text waits until it is posted or cancelled. */
  draftKey: string;
  at: LineAt;
  /** The commit shown. */
  head: string;
  /** Opened just now, not found again with its text. */
  fresh: boolean;
  /** Resolves once posted; a refusal keeps the text for another try. */
  onSubmit: (body: string) => Promise<unknown>;
  /** Being typed in keeps it open, also while its text is erased. */
  onFocus: () => void;
  onClose: () => void;
}

// Send to agent is the same comment with an @Agent mention, which is what starts or steers a turn in any thread.
export const LineCommentComposer = ({ draftKey, at, head, fresh, onSubmit, onFocus, onClose }: LineCommentComposerProps) => {
  const draft = useLineDraft(draftKey);
  const body = draft?.text ?? "";
  const [sending, setSending] = useState(false);
  const form = useRef<HTMLFormElement>(null);
  // The line's button, read before the text box takes focus from it.
  const [opener] = useState(() => (fresh ? document.activeElement : null));
  const close = () => {
    const here = form.current?.contains(document.activeElement) || document.activeElement === document.body;
    if (here && opener instanceof HTMLElement) opener.focus();
    dropLineDraft(draftKey);
    onClose();
  };
  const empty = body.trim() === "";
  const post = useOneAtATime(async (toAgent: boolean) => {
    if (empty) return;
    setSending(true);
    try {
      await onSubmit(toAgent ? `@Agent ${body.trim()}` : body.trim());
      close();
    } catch {
      setSending(false);
    }
  });

  return (
    <form
      ref={form}
      className="space-y-1.5"
      onFocus={onFocus}
      onSubmit={(event) => {
        event.preventDefault();
        void post(false);
      }}
    >
      <Textarea
        autoFocus={fresh}
        rows={2}
        value={body}
        placeholder="Comment on this line"
        aria-label={`Your comment on line ${at.line}`}
        className="min-h-14 text-sm"
        onChange={(event) => setLineDraft(draftKey, { ...at, text: event.target.value, commit: draft?.commit ?? head })}
        onKeyDown={(event) => {
          if (isSendShortcut(event)) void post(false);
          if (event.key === "Escape") close();
        }}
      />
      {draft && draft.commit !== head && (
        <p className="text-xs text-muted-foreground">
          Written on older commit <span className="font-mono">{draft.commit.slice(0, 7)}</span>
        </p>
      )}
      <div className="flex justify-end gap-1">
        <Button type="button" variant="ghost" size="sm" onClick={close}>
          Cancel
        </Button>
        <Button type="button" variant="outline" size="sm" disabled={empty || sending} onClick={() => void post(true)}>
          <SparklesIcon aria-hidden />
          Send to agent
        </Button>
        <Button type="submit" size="sm" disabled={empty || sending}>
          Comment
        </Button>
      </div>
    </form>
  );
};
