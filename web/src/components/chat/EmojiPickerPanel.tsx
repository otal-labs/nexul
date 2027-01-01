import { Apple, Flag, Hand, Heart, Lightbulb, PawPrint, Plane, Smile, Trophy, type LucideIcon } from "lucide-react";
import { useRef, useState } from "react";

import { EmojiPicker, EmojiPickerContent, EmojiPickerSearch, emojiCellClass, emojiHeadingClass } from "@/components/ui/emoji-picker";
import { cn } from "@/lib/utils";
import { useRecentEmojiStore } from "@/stores/recentEmojiStore";

// The instance serves the emoji data itself (public/emojibase), so opening the picker never reaches a third party.
const emojibaseUrl = `${import.meta.env.BASE_URL}emojibase`;

// The labels are the data's own, in its order.
const categories: { label: string; icon: LucideIcon }[] = [
  { label: "Smileys & emotion", icon: Smile },
  { label: "People & body", icon: Hand },
  { label: "Animals & nature", icon: PawPrint },
  { label: "Food & drink", icon: Apple },
  { label: "Travel & places", icon: Plane },
  { label: "Activities", icon: Trophy },
  { label: "Objects", icon: Lightbulb },
  { label: "Symbols", icon: Heart },
  { label: "Flags", icon: Flag },
];

// The list draws every category's box at its full height, so a heading's box says where that category starts.
const categoryTop = (viewport: HTMLElement, label: string) =>
  viewport.querySelector<HTMLElement>(`[data-category="${label}"]`)?.parentElement?.offsetTop ?? Infinity;

const categoryAt = (viewport: HTMLElement) => {
  const atEnd = viewport.scrollTop + viewport.clientHeight >= viewport.scrollHeight - 1;
  const line = atEnd ? viewport.scrollHeight : viewport.scrollTop + 1;
  return categories.filter(({ label }) => categoryTop(viewport, label) <= line).at(-1)?.label;
};

const RecentEmoji = ({ onPick }: { onPick: (emoji: string) => void }) => {
  const recent = useRecentEmojiStore((s) => s.recent);
  if (recent.length === 0) return null;
  return (
    <div role="group" aria-label="Recent" className="pl-2">
      <div aria-hidden className={emojiHeadingClass}>Recent</div>
      <div className="flex">
        {recent.map((emoji) => (
          <button key={emoji} type="button" onClick={() => onPick(emoji)} className={cn(emojiCellClass, "hover:bg-accent")}>
            {emoji}
          </button>
        ))}
      </div>
    </div>
  );
};

// The whole emoji set: jump by category, search, or take one used lately.
export const EmojiPickerPanel = ({ onPick }: { onPick: (emoji: string) => void }) => {
  const viewport = useRef<HTMLDivElement>(null);
  const [search, setSearch] = useState("");
  const [current, setCurrent] = useState(categories[0]?.label);
  const searching = search.trim() !== "";
  const jumpTo = (label: string) => {
    if (!viewport.current) return;
    viewport.current.scrollTop = categoryTop(viewport.current, label);
  };
  return (
    <EmojiPicker
      className="h-[min(26rem,calc(var(--radix-popover-content-available-height)-0.5rem))]"
      emojibaseUrl={emojibaseUrl}
      onEmojiSelect={({ emoji }) => onPick(emoji)}
    >
      <div role="group" aria-label="Categories" className="flex border-b px-2">
        {categories.map(({ label, icon: Icon }) => (
          <button
            key={label}
            type="button"
            aria-label={label}
            aria-current={!searching && label === current}
            disabled={searching}
            onClick={() => jumpTo(label)}
            className="relative flex h-10 w-9 items-center justify-center text-muted-foreground transition-colors duration-150 ease-standard after:absolute after:inset-x-1.5 after:-bottom-px after:h-0.5 after:rounded-full enabled:hover:text-foreground disabled:opacity-50 aria-current:text-foreground aria-current:after:bg-brand pointer-coarse:size-11"
          >
            <Icon className="size-[1.125rem]" aria-hidden />
          </button>
        ))}
      </div>
      <div className="p-2 pb-1">
        <EmojiPickerSearch autoFocus placeholder="Search emoji" aria-label="Search emoji" value={search} onChange={(e) => setSearch(e.target.value)} />
      </div>
      {!searching && <RecentEmoji onPick={onPick} />}
      <EmojiPickerContent ref={viewport} className="pl-2" onScroll={(e) => setCurrent(categoryAt(e.currentTarget))} />
    </EmojiPicker>
  );
};
