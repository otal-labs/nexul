import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactElement } from "react";
import { expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { TicketStatusRow } from "@/components/ticket/TicketStatusRow";
import { TicketTypeRow } from "@/components/ticket/TicketTypeRow";
import type { Ticket } from "@/models/Ticket";
import { renderWithClient } from "@/test/renderWithClient";

vi.mock("@/api/client", () => ({
  api: {
    get: async (url: string) => ({
      data: url.includes("status")
        ? [
            { id: "s-todo", project_id: "p-1", name: "To do", position: 0, kind: "backlog", icon: "" },
            { id: "s-done", project_id: "p-1", name: "Done", position: 1, kind: "done", icon: "" },
          ]
        : [
            { id: "ty-task", name: "task", position: 0 },
            { id: "ty-bug", name: "bug", position: 1 },
          ],
    }),
    patch: vi.fn(async () => ({ data: null })),
  },
  errorMessage: () => "error",
}));
vi.mock("@/hooks/useActionState", async () => (await import("@/test/liveActions")).liveActions);

const ticket = { id: "t-1", project_id: "p-1", status: "s-todo", type_id: "ty-task" } as Ticket;

it.each<[string, ReactElement, RegExp, RegExp, [string, object]]>([
  ["status", <TicketStatusRow key="s" ticket={ticket} />, /^Status: To do/, /Done/, ["/api/tickets/t-1/status", { status: "s-done" }]],
  ["type", <TicketTypeRow key="t" ticket={ticket} />, /^Type: task/, /bug/, ["/api/tickets/t-1/type", { type_id: "ty-bug" }]],
])("the ticket's %s list closes on a pick, as the rows beside it do", async (_, row, trigger, option, [url, body]) => {
  vi.mocked(api.patch).mockClear();
  renderWithClient(row);
  await userEvent.click(await screen.findByRole("button", { name: trigger }));
  await userEvent.click(await screen.findByRole("button", { name: option }));

  expect(vi.mocked(api.patch).mock.calls.map((call) => call.slice(0, 2))).toEqual([[url, body]]);
  await waitFor(() => expect(screen.queryByRole("button", { name: option })).not.toBeInTheDocument());
});
