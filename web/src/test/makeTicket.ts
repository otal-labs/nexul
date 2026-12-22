import type { Ticket } from "@/models/Ticket";

// A ticket as the server returns it, open and with nobody on it; a test names the fields it is about.
export const makeTicket = (fields: Partial<Ticket> = {}): Ticket => ({
  id: "t-1",
  project_id: "p-1",
  category_id: "",
  type_id: "",
  title: "Login page",
  body: "",
  status: "open",
  position: 0,
  number: 1,
  doc_id: "",
  developer: "",
  developer_id: "",
  tester: "",
  tester_id: "",
  reporter: { kind: "user", login: "alice" },
  due_on: "",
  created_at: "2026-08-02T12:00:00Z",
  updated_at: "2026-08-02T12:00:00Z",
  labels: [],
  ...fields,
});
