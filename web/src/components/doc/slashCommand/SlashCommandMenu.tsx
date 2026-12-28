import { forwardRef } from "react";
import type { SuggestionProps } from "@tiptap/suggestion";

import type { SlashCommandItem } from "@/components/doc/slashCommand/slashCommands";
import { useSuggestionKeys, type SuggestionListRef } from "@/components/doc/suggestionPopup";
import { cn, keepInView } from "@/lib/utils";

// PlusMenuExtension just types "/" at the cursor rather than duplicating this popup.
export const SlashCommandMenu = forwardRef<SuggestionListRef, SuggestionProps<SlashCommandItem>>(
  function SlashCommandMenu(props, ref) {
    const items = props.items;
    const { selectedIndex, selectItem } = useSuggestionKeys(props, ref);

    return (
      <div
        className="max-h-64 w-56 overflow-y-auto rounded-md border border-border bg-popover p-1 text-popover-foreground shadow-overlay"
        role="listbox"
        aria-label="Insert block"
        data-testid="slash-command-menu"
      >
        {items.length === 0 && (
          <div className="px-3 py-1.5 text-sm text-muted-foreground">No matches</div>
        )}
        {items.map((item, index) => {
          const Icon = item.icon;
          return (
            <button
              key={item.id}
              type="button"
              role="option"
              aria-selected={index === selectedIndex}
              ref={index === selectedIndex ? keepInView : undefined}
              className={cn(
                "flex w-full items-center gap-2 px-3 py-1.5 text-left text-sm",
                index === selectedIndex && "bg-accent text-accent-foreground",
              )}
              onMouseDown={(event) => event.preventDefault()}
              onClick={() => selectItem(index)}
            >
              <Icon className="h-4 w-4 shrink-0" />
              {item.label}
            </button>
          );
        })}
      </div>
    );
  },
);
