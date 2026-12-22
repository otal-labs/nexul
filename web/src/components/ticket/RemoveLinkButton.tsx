import { XIcon } from "lucide-react";

import { ActionButton } from "@/components/action/ActionButton";

interface RemoveLinkButtonProps {
  // The project of the ticket whose link goes.
  projectId: string | undefined;
  label: string;
  onRemove: () => void;
  // Why this link can't go now, which locks the ×.
  blocked?: string | undefined;
}

// The × at the end of a link row in the ticket's rail, shown on the row's hover and focus, always on touch.
export const RemoveLinkButton = ({ projectId, label, onRemove, blocked }: RemoveLinkButtonProps) => (
  <ActionButton
    permission="tickets:write"
    projectId={projectId}
    verb="change links"
    blocked={blocked}
    variant="ghost"
    size="icon"
    icon={XIcon}
    aria-label={label}
    onClick={onRemove}
    className="size-7 shrink-0 text-muted-foreground opacity-0 transition-[color,background-color,opacity] duration-150 ease-standard group-focus-within:opacity-100 group-hover:opacity-100 pointer-coarse:opacity-100 [&_svg]:size-3.5"
  />
);
