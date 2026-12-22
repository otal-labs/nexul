import { z } from "zod";

export type TicketFieldKind = "text" | "choice" | "date";

// A property a project adds to its own tickets; a removed one keeps its values, hidden until it is restored.
export interface TicketField {
  id: string;
  project_id: string;
  name: string;
  kind: TicketFieldKind;
  options: string[];
  removed: boolean;
}

// A field a ticket holds a value in; one it holds none in is not listed.
export interface TicketFieldValue {
  field_id: string;
  name: string;
  kind: TicketFieldKind;
  value: string;
}

export const ticketFieldKindLabels: Record<TicketFieldKind, string> = { text: "Text", choice: "Choice", date: "Date" };

// One option per line, as the forms take them; the server refuses one that is there twice.
export const optionLines = (text: string): string[] => text.split("\n").map((line) => line.trim()).filter(Boolean);

export const SaveTicketFieldFormSchema = z
  .object({
    name: z.string().trim().min(1, "Field name is required").max(40, "At most 40 characters"),
    kind: z.enum(["text", "choice", "date"]),
    options: z.string(),
  })
  .refine((input) => input.kind !== "choice" || optionLines(input.options).length > 0, { path: ["options"], message: "Add at least one option" });

export type SaveTicketFieldFormData = z.infer<typeof SaveTicketFieldFormSchema>;
