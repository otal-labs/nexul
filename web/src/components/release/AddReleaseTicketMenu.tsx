import { PlusIcon } from "lucide-react";
import { useState } from "react";

import { ActionButton } from "@/components/action/ActionButton";
import { TicketPickerList } from "@/components/ticket/TicketPickerList";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { useSetTicketRelease } from "@/hooks/ReleaseHooks";
import type { Release } from "@/models/Release";

interface AddReleaseTicketMenuProps {
  release: Release;
}

// Picks a ticket of the release's project, or of any project in the workspace once two characters are typed.
export const AddReleaseTicketMenu = ({ release }: AddReleaseTicketMenuProps) => {
  const [open, setOpen] = useState(false);
  const setRelease = useSetTicketRelease();
  const pick = (ticketId: string) => {
    setRelease.mutate({ ticketId, releaseId: release.id });
    setOpen(false);
  };
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <ActionButton
          permission="tickets:write"
          projectId={release.project_id}
          verb="change a release's tickets"
          variant="ghost"
          size="sm"
          icon={PlusIcon}
        >
          Add ticket
        </ActionButton>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-80 p-1.5">
        <TicketPickerList projectId={release.project_id} excludeId="" onSelect={pick} />
      </PopoverContent>
    </Popover>
  );
};
