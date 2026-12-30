import { useFetchDoc } from "@/hooks/DocHooks";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useFetchStack } from "@/hooks/StackHooks";
import { useFetchTicket } from "@/hooks/TicketHooks";
import type { PlayType } from "@/models/Play";
import { ticketKey } from "@/models/Ticket";
import type { Trail } from "@/models/Trail";

const KIND: Record<PlayType, string> = { ticket: "Ticket", doc: "Doc", interview: "Interview", stack: "Stack" };

// What a run runs on, by name: "WEB-12 · Fix the login". The run carries only its id, so until that is read, or where it can't be, its kind.
export const useRunTarget = ({ target_type: type, target_id: id }: Pick<Trail, "target_type" | "target_id">): string => {
  const { data: projects } = useFetchProjects();
  const { data: ticket } = useFetchTicket(type === "ticket" ? id : undefined);
  const { data: doc } = useFetchDoc(type === "doc" ? id : undefined);
  const { data: stack } = useFetchStack(type === "stack" ? id : undefined);
  const prefix = ticket && projects?.find((project) => project.id === ticket.project_id)?.prefix;
  if (ticket) return prefix ? `${ticketKey(ticket, prefix)} · ${ticket.title}` : ticket.title;
  return (doc?.title || stack?.name) ?? KIND[type];
};
