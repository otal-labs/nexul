import { CalendarIcon, CheckIcon, ListIcon, TextCursorInputIcon, XIcon } from "lucide-react";
import { useState, type KeyboardEvent } from "react";

import { ActionButton } from "@/components/action/ActionButton";
import { Input } from "@/components/ui/input";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { PropertyRowTrigger } from "@/components/ticket/PropertyRowTrigger";
import { menuItemClass } from "@/components/ticket/ticketFormPillStyles";
import { rowIconClass, rowLabelClass, rowValueClass } from "@/components/ticket/ticketPropertyRowStyle";
import { useSetTicketFieldValue } from "@/hooks/TicketFieldHooks";
import { isComposing } from "@/lib/composing";
import { cn } from "@/lib/utils";
import type { Ticket } from "@/models/Ticket";
import type { TicketField } from "@/models/TicketField";
import { formatDay } from "@/utils/TimeUtility";

const kindIcons = { text: TextCursorInputIcon, choice: ListIcon, date: CalendarIcon };

interface TicketFieldRowProps {
  ticket: Ticket;
  field: TicketField;
  value: string;
}

// A choice saves on its pick; a text or a date saves when the popover closes, as the due date does.
export const TicketFieldRow = ({ ticket, field, value }: TicketFieldRowProps) => {
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState(value);
  // What the draft started from: someone else's save while it is open is not this person's edit to undo.
  const [opened, setOpened] = useState(value);
  const setValue = useSetTicketFieldValue();
  const Icon = kindIcons[field.kind];
  const text = field.kind === "date" && value ? formatDay(value) : value;
  const verb = `set a ticket's ${field.name}`;

  const save = (next: string) => {
    if (next !== value) setValue.mutate({ ticketId: ticket.id, fieldId: field.id, value: next });
  };

  const onOpenChange = (next: boolean) => {
    setOpen(next);
    if (next) {
      setDraft(value);
      setOpened(value);
    }
    if (!next && field.kind !== "choice" && draft.trim() !== opened) save(draft.trim());
  };

  const pick = (next: string) => {
    setOpen(false);
    save(next);
  };

  // A half-typed date reads as empty; clearing has its own button, so a gap never saves.
  const type = (next: string) => {
    if (next !== "" || field.kind === "text") setDraft(next);
  };

  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === "Enter" && !isComposing(event)) onOpenChange(false);
  };

  return (
    <Popover open={open} onOpenChange={onOpenChange}>
      <PopoverTrigger asChild>
        <PropertyRowTrigger projectId={ticket.project_id} verb={verb} label={`${field.name}: ${text || "none"}`}>
          <span className={rowIconClass}>
            <Icon className="size-3.5" aria-hidden />
          </span>
          <span className={cn(rowLabelClass, "truncate")} title={field.name}>
            {field.name}
          </span>
          <span className={cn(rowValueClass, !value && "text-muted-foreground")} title={text}>
            {text || "None"}
          </span>
        </PropertyRowTrigger>
      </PopoverTrigger>
      {field.kind === "choice" && (
        <PopoverContent align="start" className="w-56 p-1">
          <div className="flex max-h-64 flex-col gap-0.5 overflow-y-auto">
            {field.options.map((option) => (
              <button key={option} type="button" className={menuItemClass} onClick={() => pick(option)}>
                <span className="min-w-0 flex-1 truncate">{option}</span>
                {option === value && <CheckIcon className="size-3.5 shrink-0 text-muted-foreground" aria-hidden />}
              </button>
            ))}
            <button type="button" className={cn(menuItemClass, "text-muted-foreground")} onClick={() => pick("")}>
              None
            </button>
          </div>
        </PopoverContent>
      )}
      {field.kind !== "choice" && (
        <PopoverContent align="start" className="flex w-64 items-center gap-1.5 p-1.5">
          <Input
            type={field.kind}
            aria-label={field.name}
            value={draft}
            maxLength={field.kind === "text" ? 200 : undefined}
            onChange={(event) => type(event.target.value)}
            onKeyDown={onKeyDown}
            className="h-8 min-w-0 flex-1 text-xs"
          />
          {value !== "" && (
            <ActionButton
              permission="tickets:write"
              projectId={ticket.project_id}
              verb={verb}
              variant="ghost"
              size="icon"
              icon={XIcon}
              aria-label={`Clear ${field.name}`}
              onClick={() => pick("")}
              className="size-8 shrink-0 text-muted-foreground"
            />
          )}
        </PopoverContent>
      )}
    </Popover>
  );
};
