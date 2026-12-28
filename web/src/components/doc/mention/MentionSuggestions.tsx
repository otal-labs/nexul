import { forwardRef } from "react";
import { FileTextIcon, Loader2Icon, TicketIcon } from "lucide-react";
import type { SuggestionProps } from "@tiptap/suggestion";

import { useSuggestionKeys, type SuggestionListRef } from "@/components/doc/suggestionPopup";
import { PersonAvatar } from "@/components/PersonAvatar";
import { cn, keepInView } from "@/lib/utils";
import type { MentionSearchResult } from "@/models/Mention";
import { loginHandle } from "@/models/User";

interface MentionSuggestionRowProps {
  item: MentionSearchResult;
  selected: boolean;
  onSelect: () => void;
}

// One entry of the @ picker (F1: named row component, not an inline list body).
const MentionSuggestionRow = ({ item, selected, onSelect }: MentionSuggestionRowProps) => {
  const Icon = item.type === "ticket" ? TicketIcon : FileTextIcon;
  const isPerson = item.type === "person";
  return (
    <button
      type="button"
      role="option"
      aria-selected={selected}
      ref={selected ? keepInView : undefined}
      className={cn(
        "flex w-full items-center gap-2 px-3 py-1.5 text-left text-sm",
        selected && "bg-accent text-accent-foreground",
      )}
      onMouseDown={(event) => event.preventDefault()}
      onClick={onSelect}
    >
      {isPerson && <PersonAvatar login={item.login ?? item.title} name={item.title} src={item.avatar_url} className="size-4" />}
      {!isPerson && <Icon className="h-4 w-4 shrink-0" />}
      <span className="min-w-0 truncate">{item.title}</span>
      {isPerson && item.login && item.login !== item.title && (
        <span className="min-w-0 truncate font-mono text-xs text-muted-foreground">{loginHandle(item.login)}</span>
      )}
      {item.type === "ticket" && item.status_label && (
        <span className="shrink-0 rounded-full bg-secondary px-2 py-0.5 text-xs text-secondary-foreground">
          {item.status_label}
        </span>
      )}
      <span className="ml-auto shrink-0 text-xs text-muted-foreground">
        {item.type}
      </span>
    </button>
  );
};

// Own React root; items arrive pre-resolved from the suggestion plugin, not the app's query cache.
export const MentionSuggestions = forwardRef<
  SuggestionListRef,
  SuggestionProps<MentionSearchResult>
>(function MentionSuggestions(props, ref) {
  const items = props.items;
  const { selectedIndex, selectItem } = useSuggestionKeys(props, ref);

  return (
    <div
      className="max-h-64 w-72 overflow-y-auto rounded-md border border-border bg-popover p-1 text-popover-foreground shadow-overlay"
      role="listbox"
      aria-label="Mention suggestions"
      data-testid="mention-suggestions"
    >
      {props.loading && items.length === 0 && (
        <div className="flex items-center gap-2 px-3 py-1.5 text-sm text-muted-foreground">
          <Loader2Icon className="h-4 w-4 animate-spin motion-reduce:animate-none" />
          Searching…
        </div>
      )}
      {!props.loading && items.length === 0 && (
        <div className="px-3 py-1.5 text-sm text-muted-foreground">No matches</div>
      )}
      {items.map((item, index) => (
        <MentionSuggestionRow
          key={`${item.type}:${item.id}`}
          item={item}
          selected={index === selectedIndex}
          onSelect={() => selectItem(index)}
        />
      ))}
    </div>
  );
});
