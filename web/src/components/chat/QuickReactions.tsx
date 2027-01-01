import { Plus } from "lucide-react";

import { cn } from "@/lib/utils";

// Spelled as the emoji data spells them, selector included: a plain 👍 would count apart from a picked one.
const quickEmoji = ["\u{1f44d}\u{fe0f}", "\u{2764}\u{fe0f}", "\u{1f602}", "\u{1f389}", "\u{1f440}", "\u{2705}\u{fe0f}"];

const cellClass = "flex size-10 items-center justify-center rounded-full transition-[background-color,scale] duration-150 ease-out pointer-coarse:size-11";

interface QuickReactionsProps {
  // mine are the emoji the viewer already reacted with; picking one takes it back.
  mine: string[];
  onPick: (emoji: string) => void;
  onMore: () => void;
}

export const QuickReactions = ({ mine, onPick, onMore }: QuickReactionsProps) => (
  <div role="group" aria-label="Quick reactions" className="flex gap-0.5 p-1">
    {quickEmoji.map((emoji) => (
      <button
        key={emoji}
        type="button"
        aria-pressed={mine.includes(emoji)}
        onClick={() => onPick(emoji)}
        className={cn(cellClass, "text-2xl leading-none hover:bg-accent aria-pressed:bg-brand-tint motion-safe:hover:scale-115 motion-safe:active:scale-95")}
      >
        {emoji}
      </button>
    ))}
    <button type="button" aria-label="More emoji" onClick={onMore} className={cn(cellClass, "bg-secondary text-muted-foreground hover:bg-accent hover:text-foreground")}>
      <Plus className="size-5" aria-hidden />
    </button>
  </div>
);
