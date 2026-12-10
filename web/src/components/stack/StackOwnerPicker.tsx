import { useState } from "react";
import { ChevronDownIcon } from "lucide-react";

import { PersonPickerList } from "@/components/ticket/PersonPickerList";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";

interface StackOwnerPickerProps {
  id?: string;
  projectId: string;
  // A login, or empty for no one.
  value: string;
  onChange: (login: string) => void;
  disabled?: boolean;
  "aria-label": string;
}

// A member of the stack's project, as a ticket's developer is picked: only someone who may open it can own it.
export const StackOwnerPicker = ({ id, projectId, value, onChange, disabled, "aria-label": label }: StackOwnerPickerProps) => {
  const [open, setOpen] = useState(false);
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button id={id} variant="outline" size="sm" disabled={disabled} aria-label={label} className="min-w-32 justify-between">
          <span className="truncate">{value || "No one"}</span>
          <ChevronDownIcon aria-hidden className="text-muted-foreground" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-60 p-1.5">
        <PersonPickerList
          projectId={projectId}
          selected={value}
          onSelect={(login) => {
            setOpen(false);
            onChange(login);
          }}
        />
      </PopoverContent>
    </Popover>
  );
};
