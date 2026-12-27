import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { AutomationRunDialog } from "@/components/automation/AutomationRunDialog";
import { AutomationKind } from "@/enums/Automation";
import type { Automation } from "@/models/Automation";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { renderWithClient } from "@/test/renderWithClient";
import { asOwner, asViewer, memberWho } from "@/test/viewer";

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock("@/api/client", () => ({ api: { get: mocks.get, post: mocks.post }, errorMessage: (e: Error) => e.message }));

const automation: Automation = {
  id: "a1",
  workspace_id: "ws-1",
  name: "Review pull requests",
  description: "",
  kind: AutomationKind.Custom,
  enabled: true,
  subscriptions: [],
  config_schema: {},
  config_values: {},
  run_inputs: {
    type: "object",
    required: ["pr"],
    properties: {
      pr: { type: "string", title: "Pull request link" },
      depth: { type: "number", title: "Depth", default: 2 },
      level: { type: "string", title: "Level", enum: ["low", "high"] },
      notify: { type: "boolean", title: "Notify" },
    },
  },
  scopes: [],
  host_id: null,
  created_at: "",
  updated_at: "",
};

const run = { id: "r1", automation_id: "a1", event_topic: "manual", event_id: "r1", outcome: "success", started_by: "u-viewer", inputs: { pr: "https://example.com/1" }, logs: '{"message":"review queued"}\n' };

describe("AutomationRunDialog", () => {
  beforeEach(() => {
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
    mocks.get.mockReset().mockImplementation(asOwner());
    mocks.post.mockReset();
  });

  it("has no button for code that takes no run by hand", () => {
    renderWithClient(<AutomationRunDialog automation={{ ...automation, run_inputs: undefined }} />);

    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });

  it("locks the button while the automation is off, and for someone whose role may only edit it", async () => {
    const { unmount } = renderWithClient(<AutomationRunDialog automation={{ ...automation, enabled: false }} />);
    expect(await screen.findByRole("button", { name: /Run/ })).toHaveAttribute("aria-disabled", "true");
    unmount();

    mocks.get.mockImplementation(asViewer(memberWho(["automations:read", "automations:write"], true)));
    renderWithClient(<AutomationRunDialog automation={automation} />);
    expect(await screen.findByRole("button", { name: /Run/ })).toHaveAttribute("aria-disabled", "true");
  });

  it("waits for the required value, sends each as its type, and shows how the run ended", async () => {
    mocks.post.mockResolvedValue({ data: run });
    renderWithClient(<AutomationRunDialog automation={automation} />);
    await userEvent.click(await screen.findByRole("button", { name: "Run" }));
    const dialog = within(await screen.findByRole("dialog"));
    expect(dialog.getByRole("button", { name: "Run" })).toBeDisabled();

    await userEvent.type(dialog.getByRole("textbox", { name: /Pull request link/ }), "https://example.com/1");
    await userEvent.click(dialog.getByRole("switch"));
    await userEvent.click(dialog.getByRole("button", { name: "Run" }));

    const result = within(await dialog.findByRole("region", { name: "Run result" }));
    expect(mocks.post).toHaveBeenCalledWith("/api/automations/a1/run", { inputs: { pr: "https://example.com/1", depth: 2, level: "", notify: true } }, expect.anything());
    expect(result.getByText("Success")).toBeInTheDocument();
    expect(result.getByText("review queued")).toBeInTheDocument();
  });

  it("says a long run goes on instead of how it ended", async () => {
    mocks.post.mockResolvedValue({ data: { ...run, outcome: "running", logs: "" } });
    renderWithClient(<AutomationRunDialog automation={{ ...automation, run_inputs: { type: "object", properties: {} } }} />);
    await userEvent.click(await screen.findByRole("button", { name: "Run" }));
    await userEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Run" }));

    expect(await screen.findByText(/Still running/)).toBeInTheDocument();
  });
});
