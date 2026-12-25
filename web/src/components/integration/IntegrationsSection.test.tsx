import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ContextAwareConfirmation } from "react-confirm";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { IntegrationsSection } from "@/components/integration/IntegrationsSection";
import type { Integration } from "@/models/Integration";

vi.mock("@/hooks/useActionState", async () => (await import("@/test/liveActions")).liveActions);
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("@/api/client", () => ({ api: { get: vi.fn(), post: vi.fn(), patch: vi.fn(), delete: vi.fn() }, errorMessage: (e: Error) => e.message }));

const relay: Integration = {
  id: "i-1", name: "Status relay", webhook_url: "https://relay.example.com/nexul", scopes: ["tickets:read", "docs:read", "deploys:read"], created_at: "2026-12-01T09:00:00Z",
  topics: ["ticket.created", "doc.created"],
  last_delivery: { topic: "doc.created", status: "dead", created_at: "2026-12-01T10:00:00Z", last_error: "webhook returned 500" },
};

const answers = (installs: Integration[]) => {
  vi.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/integrations") return { data: { installs } };
    if (url === "/api/integrations/scopes") return { data: { scopes: [{ value: "events:read", label: "Read events", domain: "events", action: "read" }] } };
    return { data: { catalog: [
      { topic: "ticket.created", permission: "tickets:read" }, { topic: "ticket.created", permission: "tickets:read" }, { topic: "doc.created", permission: "docs:read" },
      { topic: "deploy.updated", permission: "deploys:read" }, { topic: "ticket.gone" },
    ] } };
  });
};

const renderSection = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <ContextAwareConfirmation.ConfirmationRoot />
      <IntegrationsSection />
    </QueryClientProvider>,
  );

describe("IntegrationsSection", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(api.post).mockResolvedValue({ data: {} });
    vi.mocked(api.patch).mockResolvedValue({ data: {} });
    vi.mocked(api.delete).mockResolvedValue({ data: {} });
  });

  it("refuses an address with a password in it, then shows the token and the secret until it is closed", async () => {
    answers([]);
    vi.mocked(api.post).mockResolvedValue({ data: { install: relay, token: "dit_token", webhook_secret: "whsec" } });
    const user = userEvent.setup();
    renderSection();
    expect(await screen.findByText(/No integrations yet/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Add integration" }));
    const dialog = within(screen.getByRole("dialog"));
    await user.type(dialog.getByLabelText("Name"), "Status relay");
    await user.type(dialog.getByLabelText("Webhook URL (optional)"), "https://bob:pw@relay.example.com");
    await user.click(within(await dialog.findByRole("radiogroup", { name: "Events access" })).getByRole("radio", { name: "Read" }));
    await user.click(dialog.getByRole("button", { name: "Add integration" }));
    expect(await dialog.findByText(/no user or password in it/)).toBeInTheDocument();
    expect(api.post).not.toHaveBeenCalled();

    await user.clear(dialog.getByLabelText("Webhook URL (optional)"));
    await user.type(dialog.getByLabelText("Webhook URL (optional)"), "https://relay.example.com/nexul");
    await user.click(dialog.getByRole("button", { name: "Add integration" }));
    expect(await dialog.findByText("dit_token")).toBeInTheDocument();
    expect(dialog.getByText("whsec")).toBeInTheDocument();
    expect(api.post).toHaveBeenCalledWith("/api/integrations", {
      name: "Status relay", webhook_url: "https://relay.example.com/nexul", scopes: ["events:read"], trust_tier: "community",
    });

    await user.click(dialog.getByRole("button", { name: "Done" }));
    await user.click(screen.getByRole("button", { name: "Add integration" }));
    expect(screen.queryByText("dit_token")).not.toBeInTheDocument();
    expect(screen.getByLabelText("Name")).toHaveValue("");
  });

  it("says how the last delivery went, and sends only the events that changed", async () => {
    answers([relay, { ...relay, id: "i-2", name: "Gone", revoked_at: "2026-12-02T09:00:00Z" }]);
    const user = userEvent.setup();
    renderSection();
    expect(await screen.findByText(/^failed /)).toBeInTheDocument();
    expect(screen.getByText("relay.example.com · 2 events")).toBeInTheDocument();
    expect(screen.queryByText("Gone")).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Actions for Status relay" }));
    await user.click(screen.getByRole("button", { name: "Events" }));
    expect(screen.getByText("webhook returned 500")).toBeInTheDocument();
    await user.click(await screen.findByRole("checkbox", { name: "deploy.updated" }));
    await user.click(screen.getByRole("checkbox", { name: "doc.created" }));
    await user.type(screen.getByRole("searchbox", { name: "Filter events" }), "ticket");
    expect(screen.getAllByRole("checkbox")).toHaveLength(1);
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(api.delete).toHaveBeenCalledWith("/api/integrations/i-1/subscriptions/doc.created"));
    expect(vi.mocked(api.post).mock.calls).toEqual([["/api/integrations/i-1/subscriptions", { topic: "deploy.updated" }]]);
  });

  it("names the events its permissions keep from it, offers no other such event, and saves new permissions", async () => {
    answers([{ ...relay, scopes: ["tickets:read"], unheard: [{ topic: "doc.created", needs: "docs:read" }] }]);
    const user = userEvent.setup();
    renderSection();
    expect(await screen.findByText("relay.example.com · 2 events · 1 not sent")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Actions for Status relay" }));
    await user.click(screen.getByRole("button", { name: "Events" }));
    expect(screen.getByText("1 of its events isn't sent")).toBeInTheDocument();
    expect(await screen.findByRole("checkbox", { name: /deploy.updated/ })).toBeDisabled();
    expect(screen.getByRole("checkbox", { name: /doc.created/ })).toBeEnabled();
    expect(screen.getAllByRole("checkbox")).toHaveLength(3);
    await user.click(screen.getByRole("button", { name: "Cancel" }));

    await user.click(screen.getByRole("button", { name: "Actions for Status relay" }));
    await user.click(screen.getByRole("button", { name: "Permissions" }));
    await user.click(within(await screen.findByRole("radiogroup", { name: "Events access" })).getByRole("radio", { name: "Read" }));
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(api.patch).toHaveBeenCalledWith("/api/integrations/i-1", { scopes: ["tickets:read", "events:read"] }));
  });

  it("says an older integration's permissions still do what they did, and saves without the mark", async () => {
    answers([{ ...relay, scopes: ["tickets:read", "as_before:0599"] }]);
    const user = userEvent.setup();
    renderSection();
    await user.click(await screen.findByRole("button", { name: "Actions for Status relay" }));
    await user.click(screen.getByRole("button", { name: "Permissions" }));
    expect(screen.getByText(/^Added before an update/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(api.patch).toHaveBeenCalledWith("/api/integrations/i-1", { scopes: ["tickets:read"] }));
  });

  it("sends the failed deliveries again, and offers it only while there are some and the integration is on", async () => {
    answers([{ ...relay, failed_deliveries: 3 }, { ...relay, id: "i-2", name: "Stopped relay", failed_deliveries: 1, installer_inactive: true }]);
    const user = userEvent.setup();
    renderSection();
    expect(await screen.findByText(/3 failed/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Actions for Stopped relay" }));
    expect(screen.queryByText("Retry failed")).not.toBeInTheDocument();
    await user.keyboard("{Escape}");
    await user.click(screen.getByRole("button", { name: "Actions for Status relay" }));
    answers([relay]);
    await user.click(screen.getByText("Retry failed"));
    expect(api.post).toHaveBeenCalledWith("/api/integrations/i-1/deliveries/retry");
    await waitFor(() => expect(screen.queryByText(/3 failed/)).not.toBeInTheDocument());
  });

  it("removes one only once it is confirmed", async () => {
    answers([{ ...relay, installer_inactive: true }]);
    const user = userEvent.setup();
    renderSection();
    expect(await screen.findByText("Stopped: the account that added it isn't active")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Actions for Status relay" }));
    await user.click(screen.getByRole("button", { name: "Remove" }));
    expect(api.delete).not.toHaveBeenCalled();
    await user.click(await screen.findByRole("button", { name: "Remove" }));
    await waitFor(() => expect(api.delete).toHaveBeenCalledWith("/api/integrations/i-1"));
  });
});
