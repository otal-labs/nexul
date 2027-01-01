import { useState, type ReactNode } from "react";

import { EmojiPickerPanel } from "@/components/chat/EmojiPickerPanel";
import { QuickReactions } from "@/components/chat/QuickReactions";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { cn } from "@/lib/utils";
import { useRecentEmojiStore } from "@/stores/recentEmojiStore";

interface EmojiPickerPopoverProps {
  onPick: (emoji: string) => void;
  // children is the trigger button the picker anchors to.
  children: ReactNode;
  // mine opens on the quick reactions, marking these as the viewer's own; without it the whole set opens at once.
  mine?: string[];
  // restoreFocus false leaves focus to onPick, so the composer keeps typing where the emoji landed.
  restoreFocus?: boolean;
}

export const EmojiPickerPopover = ({ onPick, children, mine, restoreFocus = true }: EmojiPickerPopoverProps) => {
  const [open, setOpen] = useState(false);
  const [more, setMore] = useState(false);
  const remember = useRecentEmojiStore((s) => s.remember);
  const quick = mine !== undefined && !more;
  const change = (next: boolean) => {
    // On opening, not closing: the picker would turn back into the quick row while it fades out.
    if (next) setMore(false);
    setOpen(next);
  };
  const pick = (emoji: string) => {
    onPick(emoji);
    remember(emoji);
    setOpen(false);
  };
  return (
    <Popover open={open} onOpenChange={change}>
      <PopoverTrigger asChild>{children}</PopoverTrigger>
      <PopoverContent side="top" align="end" className={cn("w-fit p-0", quick && "rounded-full")} onCloseAutoFocus={(e) => !restoreFocus && e.preventDefault()}>
        {quick && <QuickReactions mine={mine} onPick={pick} onMore={() => setMore(true)} />}
        {!quick && <EmojiPickerPanel onPick={pick} />}
      </PopoverContent>
    </Popover>
  );
};
