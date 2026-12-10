import type { MentionCandidate } from "@/models/Chat";
import { cn, keepInView } from "@/lib/utils";

interface ComposerMentionSuggestionsProps {
  matches: MentionCandidate[];
  selectedIndex: number;
  onPick: (candidate: MentionCandidate) => void;
}

export const ComposerMentionSuggestions = ({ matches, selectedIndex, onPick }: ComposerMentionSuggestionsProps) => (
  <div
    role="listbox"
    aria-label="Mention suggestions"
    className="absolute inset-x-3 bottom-full z-10 mb-1 max-h-48 overflow-y-auto rounded-md border border-border bg-popover p-1 shadow-overlay"
  >
    {matches.map((candidate, index) => (
      <button
        key={candidate.handle}
        type="button"
        role="option"
        aria-selected={index === selectedIndex}
        ref={index === selectedIndex ? keepInView : undefined}
        onMouseDown={(event) => event.preventDefault()}
        onClick={() => onPick(candidate)}
        className={cn(
          "flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm",
          index === selectedIndex && "bg-accent",
        )}
      >
        {candidate.kind === "play" ? candidate.label : `@${candidate.label}`}
        {candidate.kind === "agent" && <span className="ml-auto text-xs text-muted-foreground">Agent</span>}
        {candidate.kind === "play" && <span className="ml-auto text-xs text-muted-foreground">Play</span>}
      </button>
    ))}
  </div>
);
