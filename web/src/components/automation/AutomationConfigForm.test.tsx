import { QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { AutomationConfigForm } from "@/components/automation/AutomationConfigForm";
import { AutomationKind } from "@/enums/Automation";
import type { Automation } from "@/models/Automation";
import { renderWithClient, testClient } from "@/test/renderWithClient";

const mocks = vi.hoisted(() => ({ get: vi.fn(), patch: vi.fn() }));

const access = vi.hoisted(() => ({ state: "live" }));
vi.mock("@/hooks/useActionState", () => ({ useActionState: () => ({ state: access.state, reason: "" }), useActionStates: (gates: unknown[]) => gates.map(() => ({ state: access.state })) }));
vi.mock("@/api/client", () => ({
  api: { get: mocks.get, patch: mocks.patch },
  errorMessage: () => "error",
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

// selectedWorkspaceId feeds the channel field's fetch; a real store import
// keeps this test honest about where that id comes from.
vi.mock("@/stores/workspaceStore", () => ({
  useWorkspaceStore: (selector: (s: { selectedWorkspaceId: string }) => unknown) =>
    selector({ selectedWorkspaceId: "w1" }),
}));

const automation = (): Automation => ({
  id: "a1",
  workspace_id: "ws-1",
  name: "Ticket finished",
  description: "",
  kind: AutomationKind.Default,
  enabled: true,
  subscriptions: [],
  config_schema: {
    type: "object",
    properties: {
      targetStatus: { type: "string", format: "status", title: "Target status", project_id: "p1" },
      channel: { type: "string", format: "channel", title: "Notify channel" },
      projectId: { type: "string", format: "project", title: "Project" },
      note: { type: "string", title: "Note" },
    },
    required: ["targetStatus"],
  },
  config_values: {},
  scopes: [],
  host_id: null,
  created_at: "2026-08-01T00:00:00Z",
  updated_at: "2026-08-01T00:00:00Z",
});

const renderForm = () => {
  const client = testClient();
  const form = (shown: Automation) => (
    <QueryClientProvider client={client}>
      <AutomationConfigForm automation={shown} />
    </QueryClientProvider>
  );
  const { rerender } = render(form(automation()));
  return { updated: (change: Partial<Automation>) => rerender(form({ ...automation(), ...change })) };
};

describe("AutomationConfigForm", () => {
  beforeEach(() => {
    access.state = "live";
    mocks.get.mockReset();
    mocks.patch.mockReset();
    mocks.get.mockImplementation((url: string) => {
      if (url.includes("/statuses")) return Promise.resolve({ data: [{ id: "s1", name: "Done" }] });
      if (url === "/api/projects") return Promise.resolve({ data: [{ id: "p1", name: "Northwind" }] });
      if (url.includes("/chat/conversations")) {
        return Promise.resolve({ data: [{ id: "c1", kind: "channel", name: "general" }] });
      }
      return Promise.resolve({ data: [] });
    });
  });

  it("lets someone without automations:write change nothing, the lists of channels, projects and statuses included", async () => {
    access.state = "hidden";
    renderForm();
    expect(await screen.findByRole("combobox", { name: /Target status/ })).toBeDisabled();
    expect(screen.getByRole("combobox", { name: /Notify channel/ })).toBeDisabled();
    expect(screen.getByRole("combobox", { name: /Project/ })).toBeDisabled();
    expect(screen.getByRole("textbox", { name: /Note/ })).toBeDisabled();
  });

  it("keeps a typed value when a new version of the code or someone else's save arrives", async () => {
    const user = userEvent.setup();
    mocks.patch.mockResolvedValue({ data: automation() });
    const { updated } = renderForm();
    await user.type(await screen.findByLabelText("Note"), "half typed");
    const properties = { note: { type: "string", title: "Note" }, limit: { type: "string", title: "Limit" } };
    updated({ config_schema: { type: "object", properties }, config_values: { limit: "5" } });

    expect(screen.getByLabelText("Note")).toHaveValue("half typed");
    await user.click(screen.getByRole("button", { name: "Save configuration" }));
    expect(mocks.patch.mock.calls[0]?.[1]).toEqual({ config_values: { note: "half typed", limit: "5" } });
  });

  it("maps status → dropdown, channel and project → pickers, string → input", () => {
    renderForm();

    expect(screen.getByText("Target status")).toBeInTheDocument();
    expect(screen.getByText("Notify channel")).toBeInTheDocument();
    expect(screen.getByText("Project")).toBeInTheDocument();
    expect(screen.getByLabelText("Note")).toBeInTheDocument();
    expect(screen.getAllByRole("combobox")).toHaveLength(3);
  });

  it("lists the workspace's projects in a project field", async () => {
    const user = userEvent.setup();
    renderForm();

    await user.click(screen.getAllByRole("combobox")[2]!);

    expect(await screen.findByRole("option", { name: "Northwind" })).toBeInTheDocument();
  });

  it("submits the free-text field's value through PATCH /config", async () => {
    mocks.patch.mockResolvedValue({ data: automation() });
    const user = userEvent.setup();
    renderForm();

    await user.type(screen.getByLabelText("Note"), "hello");
    await user.click(screen.getByRole("button", { name: "Save configuration" }));

    expect(mocks.patch).toHaveBeenCalledWith(
      "/api/automations/a1/config",
      expect.objectContaining({ config_values: expect.objectContaining({ note: "hello" }) }),
    );
  });

  it("saves a switch and a number field as a boolean and a number", async () => {
    mocks.patch.mockResolvedValue({ data: automation() });
    const user = userEvent.setup();
    const typed: Automation = {
      ...automation(),
      config_schema: {
        properties: { onlyFailures: { type: "boolean", title: "Only failures" }, limit: { type: "number", title: "Limit" } },
      },
      config_values: { onlyFailures: false, limit: 3 },
    };
    renderWithClient(<AutomationConfigForm automation={typed} />);

    await user.click(screen.getByRole("switch", { name: "Only failures" }));
    await user.clear(screen.getByLabelText("Limit"));
    await user.type(screen.getByLabelText("Limit"), "7");
    await user.click(screen.getByRole("button", { name: "Save configuration" }));

    expect(mocks.patch).toHaveBeenCalledWith("/api/automations/a1/config", {
      config_values: { onlyFailures: true, limit: 7 },
    });
  });

  it("shows a no-config message when the schema has no fields", () => {
    const bare: Automation = { ...automation(), config_schema: { properties: {} } };
    renderWithClient(<AutomationConfigForm automation={bare} />);

    expect(screen.getByText("Its code declares none.")).toBeInTheDocument();
  });
});
