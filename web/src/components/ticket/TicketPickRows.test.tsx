import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactElement } from "react";
import { expect, it, vi } from "vitest";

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
  },
  errorMessage: () => "error",
}));
vi.mock("@/hooks/useActionState", async () => (await import("@/test/liveActions")).liveActions);

const ticket = { id: "t-1", project_id: "p-1", status: "s-todo", type_id: "ty-task" } as Ticket;
const picked = vi.fn();

it.each<[string, ReactElement, RegExp, RegExp]>([
  ["status", <TicketStatusRow key="s" ticket={ticket} onTransition={picked} />, /^Status: To do/, /Done/],
  ["type", <TicketTypeRow key="t" ticket={ticket} onSetType={picked} />, /^Type: task/, /bug/],
])("the ticket's %s list closes on a pick, as the rows beside it do", async (_, row, trigger, option) => {
  picked.mockClear();
  renderWithClient(row);
  await userEvent.click(await screen.findByRole("button", { name: trigger }));
  await userEvent.click(await screen.findByRole("button", { name: option }));

  expect(picked).toHaveBeenCalledOnce();
  await waitFor(() => expect(screen.queryByRole("button", { name: option })).not.toBeInTheDocument());
});
