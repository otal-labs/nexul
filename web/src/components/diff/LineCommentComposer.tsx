import { SparklesIcon } from "lucide-react";
import { useRef, useState } from "react";

import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { useOneAtATime } from "@/hooks/useOneAtATime";
import { isSendShortcut } from "@/lib/composing";

interface LineCommentComposerProps {
  label: string;
  /** Resolves once posted; a refusal keeps the text for another try. */
  onSubmit: (body: string) => Promise<unknown>;
  onClose: () => void;
  /** Says when there comes to be text, and when there is none again, so a push never takes the diff away under it. */
  onDirty: (dirty: boolean) => void;
}

// Send to agent is the same comment with an @Agent mention, which is what starts or steers a turn in any thread.
export const LineCommentComposer = ({ label, onSubmit, onClose, onDirty }: LineCommentComposerProps) => {
  const [body, setBody] = useState("");
  const [sending, setSending] = useState(false);
  const form = useRef<HTMLFormElement>(null);
  // The line's button, read before the text box takes focus from it.
  const [opener] = useState(() => document.activeElement);
  const close = () => {
    const here = form.current?.contains(document.activeElement) || document.activeElement === document.body;
    if (here && opener instanceof HTMLElement) opener.focus();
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
      onSubmit={(event) => {
        event.preventDefault();
        void post(false);
      }}
    >
      <Textarea
        autoFocus
        rows={2}
        value={body}
        placeholder="Comment on this line"
        aria-label={label}
        className="min-h-14 text-sm"
        onChange={(event) => {
          const dirty = event.target.value.trim() !== "";
          if (dirty === empty) onDirty(dirty);
          setBody(event.target.value);
        }}
        onKeyDown={(event) => {
          if (isSendShortcut(event)) void post(false);
          if (event.key === "Escape") close();
        }}
      />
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
