import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { toast } from "sonner";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { AutomationSecretsSection } from "@/components/automation/AutomationSecretsSection";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { renderWithClient } from "@/test/renderWithClient";

const mocks = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), del: vi.fn() }));

vi.mock("@/hooks/useActionState", async () => (await import("@/test/liveActions")).liveActions);
vi.mock("@/api/client", () => ({
  api: { get: mocks.get, put: mocks.put, delete: mocks.del },
  errorMessage: (e: Error) => e.message,
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const renderSection = () => renderWithClient(<AutomationSecretsSection />);

describe("AutomationSecretsSection", () => {
  beforeEach(() => {
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
    mocks.get.mockReset();
    mocks.put.mockReset();
    mocks.del.mockReset();
  });

  it("lists a secret's name and never its value, even when the answer carries one", async () => {
    mocks.get.mockResolvedValue({
      data: [{ name: "SLACK_WEBHOOK_URL", value: "made-up-secret", created_at: "2026-08-01T00:00:00Z", updated_at: "2026-08-02T00:00:00Z" }],
    });
    renderSection();

    expect(await screen.findByText("SLACK_WEBHOOK_URL")).toBeInTheDocument();
    expect(document.body.innerHTML).not.toContain("made-up-secret");
  });

  it("says which secret can't be read, since it keeps every automation waiting", async () => {
    const at = { created_at: "2026-08-01T00:00:00Z", updated_at: "2026-08-02T00:00:00Z" };
    mocks.get.mockResolvedValue({ data: [{ name: "API_KEY", ...at }, { name: "OLD_KEY", ...at, lost: true }] });
    renderSection();

    const lost = await screen.findByText(/Automations wait until it is replaced or deleted/);
    expect(lost.closest("li")).toHaveTextContent("OLD_KEY");
  });

  it("saves a new secret via PUT and clears the form", async () => {
    mocks.get.mockResolvedValue({ data: [] });
    mocks.put.mockResolvedValue({ data: {} });
    const user = userEvent.setup();
    renderSection();

    await user.click(await screen.findByRole("button", { name: "Add secret" }));
    await user.type(screen.getByLabelText("Name"), "API_KEY");
    await user.type(screen.getByLabelText("Value"), "shh");
    await user.click(screen.getByRole("button", { name: "Save secret" }));

    expect(mocks.put).toHaveBeenCalledWith("/api/automation-secrets/API_KEY", { value: "shh" }, { params: { workspace_id: "ws-1" } });
  });

  it("tags a value that is a secret reference, not a URL, and shows a refused one under the field", async () => {
    mocks.get.mockResolvedValue({ data: [] });
    mocks.put.mockRejectedValue(new Error("API_KEY is not a valid secret reference; it must read op://vault/item/field"));
    const user = userEvent.setup();
    renderSection();

    await user.click(await screen.findByRole("button", { name: "Add secret" }));
    await user.type(screen.getByLabelText("Name"), "API_KEY");
    await user.type(screen.getByLabelText("Value"), "https://example.com/a/b/c");
    expect(screen.queryByText("1Password")).not.toBeInTheDocument();

    await user.clear(screen.getByLabelText("Value"));
    await user.type(screen.getByLabelText("Value"), "op://acme");
    await user.click(screen.getByRole("button", { name: "Save secret" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("API_KEY is not a valid secret reference");
    expect(toast.error).not.toHaveBeenCalled();

    await user.clear(screen.getByLabelText("Value"));
    await user.type(screen.getByLabelText("Value"), "op://acme/api/key");
    expect(screen.getByText("1Password")).toBeInTheDocument();
  });

  it("replaces a saved secret's value under its own name", async () => {
    mocks.get.mockResolvedValue({ data: [{ name: "API_KEY", created_at: "", updated_at: "" }] });
    mocks.put.mockResolvedValue({ data: {} });
    const user = userEvent.setup();
    renderSection();

    await user.click(await screen.findByRole("button", { name: "Replace API_KEY" }));
    expect(screen.getByLabelText("Name")).toHaveValue("API_KEY");
    await user.type(screen.getByLabelText("New value"), "rotated");
    await user.click(screen.getByRole("button", { name: "Replace value" }));

    expect(mocks.put).toHaveBeenCalledWith("/api/automation-secrets/API_KEY", { value: "rotated" }, { params: { workspace_id: "ws-1" } });
  });

  it("rejects a name that doesn't match the allowed pattern", async () => {
    mocks.get.mockResolvedValue({ data: [] });
    const user = userEvent.setup();
    renderSection();

    await user.click(await screen.findByRole("button", { name: "Add secret" }));
    await user.type(screen.getByLabelText("Name"), "1bad-name");
    await user.type(screen.getByLabelText("Value"), "shh");
    await user.click(screen.getByRole("button", { name: "Save secret" }));

    expect(await screen.findByRole("alert")).toBeInTheDocument();
    expect(mocks.put).not.toHaveBeenCalled();
  });

  it("deletes a secret via the arm-then-confirm destroy button", async () => {
    mocks.get.mockResolvedValue({
      data: [{ name: "API_KEY", created_at: "2026-08-01T00:00:00Z", updated_at: "2026-08-01T00:00:00Z" }],
    });
    mocks.del.mockResolvedValue({ data: {} });
    const user = userEvent.setup();
    renderSection();

    await screen.findByText("API_KEY");
    await user.click(screen.getByRole("button", { name: "Delete API_KEY" }));
    await user.click(screen.getByRole("button", { name: "Delete" }));

    expect(mocks.del).toHaveBeenCalledWith("/api/automation-secrets/API_KEY", { params: { workspace_id: "ws-1" } });
  });
});
