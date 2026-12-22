import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ContextAwareConfirmation } from "react-confirm";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { NotificationDestination } from "@nexul/client-core/notificationDestinations";

import { api } from "@/api/client";
import { DestinationRow } from "@/components/notifications/DestinationRow";

vi.mock("@/hooks/useActionState", async () => (await import("@/test/liveActions")).liveActions);
vi.mock("@/api/client", () => ({
  api: { get: vi.fn(async () => ({ data: [] })), post: vi.fn(), patch: vi.fn(async () => ({ data: {} })), delete: vi.fn() },
  errorMessage: (e: Error) => e.message,
}));

const destination: NotificationDestination = {
  id: "d-1", workspace_id: "ws-1", name: "#ops", kind: "slack", url_host: "hooks.example.com", events: ["service_down"], project_id: "",
  enabled: true, owner_id: "u-bob", owner_name: "Bob", failures: 0, created_at: "2026-10-01T09:00:00Z",
};

const openEdit = async () => {
  const user = userEvent.setup();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const row = (shown: NotificationDestination) => (
    <QueryClientProvider client={client}>
      <ContextAwareConfirmation.ConfirmationRoot />
      <DestinationRow destination={shown} onSecret={vi.fn()} />
    </QueryClientProvider>
  );
  const { rerender } = render(row(destination));
  await user.click(screen.getByRole("button", { name: "Actions for #ops" }));
  await user.click(screen.getByRole("button", { name: "Edit" }));
  await screen.findByLabelText("Name");
  return { user, changedBySomeoneElse: (change: Partial<NotificationDestination>) => rerender(row({ ...destination, ...change })) };
};

const sentPatch = async () => {
  await waitFor(() => expect(api.patch).toHaveBeenCalled());
  return vi.mocked(api.patch).mock.calls[0]?.[1];
};

describe("editing a notification destination", () => {
  beforeEach(() => vi.clearAllMocks());

  it("sends its events and project even untouched, since saving them is how someone takes it over", async () => {
    const { user } = await openEdit();
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(await sentPatch()).toEqual({ name: "#ops", events: ["service_down"], project_id: "" });
  });

  it("keeps the events someone else picked while it was open", async () => {
    const { user, changedBySomeoneElse } = await openEdit();
    changedBySomeoneElse({ events: ["service_down", "deploy_failed"] });
    await user.type(screen.getByLabelText("Name"), "-eu");
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(await sentPatch()).toEqual({ name: "#ops-eu", events: ["service_down", "deploy_failed"], project_id: "" });
  });
});
