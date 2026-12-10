import { UserIcon } from "lucide-react";
import { useState } from "react";

import { personLabel } from "@nexul/client-core/person";
import { ticketDeveloper, ticketTester } from "@nexul/client-core/ticketPeople";

import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { PersonAvatar } from "@/components/PersonAvatar";
import { AgentPickerList } from "@/components/ticket/AgentPickerList";
import { PersonPickerList } from "@/components/ticket/PersonPickerList";
import { PropertyRowTrigger } from "@/components/ticket/PropertyRowTrigger";
import { rowIconClass, rowLabelClass, rowValueClass } from "@/components/ticket/ticketPropertyRowStyle";
import { useTicketPerson } from "@/hooks/PeopleHooks";
import { useSetTicketPerson } from "@/hooks/TicketHooks";
import { cn } from "@/lib/utils";
import { TicketRole, type Ticket } from "@/models/Ticket";

interface TicketPersonRowProps {
  ticket: Ticket;
  role: TicketRole;
}

const roleLabel = (role: TicketRole) => (role === TicketRole.Tester ? "Tester" : "Developer");

export const TicketPersonRow = ({ ticket, role }: TicketPersonRowProps) => {
  const [open, setOpen] = useState(false);
  const setPerson = useSetTicketPerson();
  const ref = role === TicketRole.Tester ? ticketTester(ticket) : ticketDeveloper(ticket);
  const login = ref.login;
  const person = useTicketPerson(ref);
  const name = login ? personLabel(person) : "";
  const label = roleLabel(role);

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <PropertyRowTrigger projectId={ticket.project_id} verb="assign tickets" label={`${label}: ${name || "no one"}`}>
          <span className={rowIconClass}>
            {login && <PersonAvatar login={login} name={name} src={person.avatar_url} className="size-4" />}
            {!login && <UserIcon className="size-3.5" aria-hidden />}
          </span>
          <span className={rowLabelClass}>{label}</span>
          <span className={cn(rowValueClass, !login && "text-muted-foreground")}>{name || "No one"}</span>
        </PropertyRowTrigger>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-56 p-1.5">
        <PersonPickerList
          projectId={ticket.project_id}
          selected={login}
          onSelect={(next) => {
            setOpen(false);
            setPerson.mutate({ id: ticket.id, role, login: next });
          }}
        />
        {role === TicketRole.Developer && <AgentPickerList ticket={ticket} onPicked={() => setOpen(false)} />}
      </PopoverContent>
    </Popover>
  );
};
