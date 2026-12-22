import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { TicketPropertiesPanel } from "@/components/ticket/TicketPropertiesPanel";
import { ticketFieldFollower } from "@/hooks/TicketFieldHooks";
import { useEmptyPropertiesStore } from "@/stores/emptyPropertiesStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { followFrame } from "@/test/followFrame";
import { makeTicket } from "@/test/makeTicket";
import { renderWithClient, testClient } from "@/test/renderWithClient";
import { withOwner } from "@/test/viewer";

vi.mock("@/api/client", () => ({ api: { get: vi.fn(), patch: vi.fn() }, errorMessage: vi.fn() }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const field = (id: string, name: string, kind: string, extra = {}) => ({ id, project_id: "p-1", name, kind, options: [], removed: false, ...extra });
const area = field("f-1", "Area", "choice", { options: ["Web", "API"] });

const answer = (fields: unknown[], values: unknown[]) =>
  vi.mocked(api.get).mockImplementation(
    withOwner((url: string) => Promise.resolve({ data: { "/api/ticket-fields": fields, "/api/tickets/t-1/fields": values }[url] ?? [] })),
  );

const renderRows = (client = testClient()) => 
  renderWithClient(
    <TicketPropertiesPanel ticket={makeTicket({ id: "t-1", project_id: "p-1" })} onTransition={vi.fn()} onSetType={vi.fn()} onAddLabel={vi.fn()} onRemoveLabel={vi.fn()} />,
    client,
  );

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  useEmptyPropertiesStore.setState({ open: { "": true } });
  vi.mocked(api.get).mockReset();
  vi.mocked(api.patch).mockReset().mockResolvedValue({ data: {} });
});

describe("a project's own fields in the properties", () => {
  it("draws nothing and reads no values for a project whose fields are all removed", async () => {
    answer([{ ...area, removed: true }], []);
    renderRows();
    await vi.waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/ticket-fields", expect.anything()));
    expect(screen.queryByText("Area")).not.toBeInTheDocument();
    expect(vi.mocked(api.get).mock.calls.map(([url]) => url)).not.toContain("/api/tickets/t-1/fields");
  });

  it("saves a picked option at once, and nothing when it is the one already set", async () => {
    answer([area], [{ field_id: "f-1", name: "Area", kind: "choice", value: "Web" }]);
    const user = userEvent.setup();
    renderRows();

    await user.click(await screen.findByRole("button", { name: "Area: Web" }));
    await user.click(screen.getByRole("button", { name: "Web" }));
    expect(api.patch).not.toHaveBeenCalled();

    await user.click(screen.getByRole("button", { name: "Area: Web" }));
    await user.click(screen.getByRole("button", { name: "API" }));
    expect(api.patch).toHaveBeenCalledWith("/api/tickets/t-1/fields", { field: "f-1", value: "API" });
  });

  it("leaves alone a value someone else saved while the field was open", async () => {
    answer([field("f-2", "Customer", "text")], [{ field_id: "f-2", name: "Customer", kind: "text", value: "Acme" }]);
    const user = userEvent.setup();
    const client = testClient();
    renderRows(client);

    await user.click(await screen.findByRole("button", { name: "Customer: Acme" }));
    answer([field("f-2", "Customer", "text")], [{ field_id: "f-2", name: "Customer", kind: "text", value: "Globex" }]);
    await followFrame(ticketFieldFollower, "ticket.field_changed", { ticket: { id: "t-1" } }, client);
    await screen.findByText("Globex");
    await user.keyboard("{Escape}");

    expect(api.patch).not.toHaveBeenCalled();
  });

  it("saves a text once, when it is done", async () => {
    answer([field("f-2", "Customer", "text")], []);
    const user = userEvent.setup();
    renderRows();

    await user.click(await screen.findByRole("button", { name: "Customer: none" }));
    await user.type(await screen.findByLabelText("Customer"), "Acme");
    expect(api.patch).not.toHaveBeenCalled();
    await user.keyboard("{Enter}");
    expect(api.patch).toHaveBeenCalledTimes(1);
    expect(api.patch).toHaveBeenCalledWith("/api/tickets/t-1/fields", { field: "f-2", value: "Acme" });
  });
});
