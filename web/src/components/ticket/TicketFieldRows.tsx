import { ErrorDisplay } from "@/components/ErrorDisplay";
import { TicketFieldRow } from "@/components/ticket/TicketFieldRow";
import { useFetchProjectTicketFields, useFetchTicketFieldValues } from "@/hooks/TicketFieldHooks";
import type { Ticket } from "@/models/Ticket";

interface TicketFieldRowsProps {
  ticket: Ticket;
}

// A row per field the project added; a project without any draws nothing and reads no values.
export const TicketFieldRows = ({ ticket }: TicketFieldRowsProps) => {
  const { data: fields, error: fieldsError } = useFetchProjectTicketFields(ticket.project_id);
  const shown = fields?.filter((field) => !field.removed) ?? [];
  const { data: values, error: valuesError } = useFetchTicketFieldValues(ticket.id, shown.length > 0);
  const error = fieldsError ?? valuesError;
  if (error) return <ErrorDisplay error={error} title="Couldn't load the ticket fields." />;
  if (!values) return null;

  return shown.map((field) => (
    <TicketFieldRow key={field.id} ticket={ticket} field={field} value={values.find((v) => v.field_id === field.id)?.value ?? ""} />
  ));
};
