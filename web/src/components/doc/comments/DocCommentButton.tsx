import { MessageSquarePlus } from "lucide-react";

import { useDocSelection } from "@/components/doc/comments/useDocSelection";
import { Button } from "@/components/ui/button";

interface DocCommentButtonProps {
  onQuote: (quote: string) => void;
}

// Alone in following the selection, so a selection step re-renders this button and not the threads.
export const DocCommentButton = ({ onQuote }: DocCommentButtonProps) => {
  const selected = useDocSelection();
  return (
    <Button
      variant="ghost"
      size="sm"
      className="h-7"
      disabled={selected === ""}
      title={selected === "" ? "Select text in the doc first" : undefined}
      // Keeps the doc's selection alive through the press.
      onPointerDown={(e) => e.preventDefault()}
      onClick={() => selected !== "" && onQuote(selected)}
    >
      <MessageSquarePlus />
      Comment
    </Button>
  );
};
