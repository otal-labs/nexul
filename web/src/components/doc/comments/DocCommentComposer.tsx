import { useState } from "react";

import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { useOneAtATime } from "@/hooks/useOneAtATime";

interface DocCommentComposerProps {
  placeholder: string;
  pending: boolean;
  onSubmit: (body: string) => Promise<unknown>;
  onCancel: () => void;
}

export const DocCommentComposer = ({ placeholder, pending, onSubmit, onCancel }: DocCommentComposerProps) => {
  const [body, setBody] = useState("");
  const send = useOneAtATime(async () => {
    if (pending || body.trim() === "") return;
    await onSubmit(body);
    setBody("");
  });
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
        onChange={(e) => setBody(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) void send();
          if (e.key === "Escape") onCancel();
        }}
      />
      <div className="flex justify-end gap-1">
        <Button type="button" variant="ghost" size="sm" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" size="sm" disabled={pending || body.trim() === ""}>
          Comment
        </Button>
      </div>
    </form>
  );
};
