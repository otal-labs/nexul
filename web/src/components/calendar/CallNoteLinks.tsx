import { XIcon } from "lucide-react";

import type { MentionRef } from "@nexul/client-core/mention";

import { MentionChip } from "@/components/doc/mention/MentionChip";
import { Button } from "@/components/ui/button";
import { useResolveMentions } from "@/hooks/MentionHooks";

interface CallNoteLinksProps {
  links: MentionRef[];
  // Set while editing, to take a link off.
  onRemove?: (link: MentionRef) => void;
}

// The tickets and docs a call's notes link, as the chips a doc shows them with, resolved in one request.
export const CallNoteLinks = ({ links, onRemove }: CallNoteLinksProps) => {
  const { data: chips } = useResolveMentions(links);
  return (
    <ul aria-label="Linked tickets and docs" className="flex flex-wrap items-center gap-x-3 gap-y-1.5 text-sm">
      {links.map((link) => (
        <li key={`${link.type}:${link.id}`} className="flex min-w-0 items-center gap-0.5">
          <MentionChip type={link.type} id={link.id} label={link.id} chip={chips?.find((c) => c.type === link.type && c.id === link.id)} />
          {onRemove && (
            <Button type="button" variant="ghost" size="icon" aria-label="Remove link" className="size-8 text-muted-foreground" onClick={() => onRemove(link)}>
              <XIcon aria-hidden className="size-3.5" />
            </Button>
          )}
        </li>
      ))}
    </ul>
  );
};
