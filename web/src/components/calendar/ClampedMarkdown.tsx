import { useState } from "react";

import { DiscordMarkdown } from "@/components/chat/DiscordMarkdown";
import { markClamped } from "@/lib/markClamped";
import { cn } from "@/lib/utils";

// Notes held to eight lines by height until opened (line-clamp counts no lines through list rows), so the people stay in view.
export const ClampedMarkdown = ({ text }: { text: string }) => {
  const [open, setOpen] = useState(false);
  return (
    <div>
      <div ref={markClamped} className={cn("peer overflow-hidden", !open && "max-h-40")}>
        <DiscordMarkdown text={text} className="space-y-0.5 text-sm" />
      </div>
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className={cn(
          "mt-1 hidden text-xs text-muted-foreground transition-colors duration-150 ease-standard peer-data-clamped:inline-flex hover:text-foreground",
          open && "inline-flex",
        )}
      >
        {open ? "Show less" : "Show all"}
      </button>
    </div>
  );
};
