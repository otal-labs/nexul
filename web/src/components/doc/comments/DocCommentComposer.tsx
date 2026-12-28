import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { useOneAtATime } from "@/hooks/useOneAtATime";
import { isSendShortcut } from "@/lib/composing";
import { useChatDraftStore } from "@/stores/chatDraftStore";

interface DocCommentComposerProps {
  // Names the draft, kept in the browser until it is posted or cancelled.
  draftKey: string;
  placeholder: string;
  pending: boolean;
  onSubmit: (body: string) => Promise<unknown>;
  onCancel: () => void;
}

export const DocCommentComposer = ({ draftKey, placeholder, pending, onSubmit, onCancel }: DocCommentComposerProps) => {
  const body = useChatDraftStore((s) => s.drafts[draftKey] ?? "");
  const setDraft = useChatDraftStore((s) => s.setDraft);
  const send = useOneAtATime(async () => {
    if (pending || body.trim() === "") return;
    await onSubmit(body);
    // Only what was posted goes; words typed since stay.
    if (useChatDraftStore.getState().drafts[draftKey] === body) setDraft(draftKey, "");
  });
  const cancel = () => {
    setDraft(draftKey, "");
    onCancel();
  };
  return (
    <form
      className="space-y-1.5"
      onSubmit={(e) => {
        e.preventDefault();
        void send();
      }}
    >
      <Textarea
        autoFocus
        rows={2}
        value={body}
        placeholder={placeholder}
        aria-label={placeholder}
        className="min-h-14 text-sm"
        onChange={(e) => setDraft(draftKey, e.target.value)}
        onKeyDown={(e) => {
          if (isSendShortcut(e)) void send();
          if (e.key === "Escape") cancel();
        }}
      />
      <div className="flex justify-end gap-1">
        <Button type="button" variant="ghost" size="sm" onClick={cancel}>
          Cancel
        </Button>
        <Button type="submit" size="sm" disabled={pending || body.trim() === ""}>
          Comment
        </Button>
      </div>
    </form>
  );
};
