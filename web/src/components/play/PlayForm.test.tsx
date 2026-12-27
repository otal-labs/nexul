import { useState } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ContextAwareConfirmation } from "react-confirm";
import { toast } from "sonner";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { PlayForm } from "@/components/play/PlayForm";
import { useFormDialog } from "@/hooks/useFormDialog";
import { SavePlayFormSchema, type SavePlayFormData } from "@/models/Play";
import { useWorkspaceStore } from "@/stores/workspaceStore";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  errorMessage: vi.fn(),
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const PlayHarness = () => {
  const { open } = useFormDialog();
  const [result, setResult] = useState("pending");
  const defaults: SavePlayFormData = {
    label: "",
    type: "ticket",
    description: "",
    instructions: "",
    enabled: true,
    show_when_stage: "progress",
    excluded_project_ids: [],
    repository: "app",
    needs: [],
    toolset: "full",
    writes_memories: false,
    inputs: [],
    model: { provider: "", model: "", options: [] },
  };
  return (
    <div>
      <button
        type="button"
        onClick={async () => {
          const outcome = await open<SavePlayFormData>({
            title: "New play",
            schema: SavePlayFormSchema,
            okLabel: "Create play",
            form: <PlayForm workspaceId="ws-1" />,
            formOptions: { defaultValues: defaults },
          });
          setResult(outcome.success ? "saved" : "cancelled");
        }}
      >
        Open
      </button>
      <span>{result}</span>
    </div>
  );
};

const renderHarness = () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <ContextAwareConfirmation.ConfirmationRoot />
      <PlayHarness />
    </QueryClientProvider>,
  );
};

// The viewer's role-wide permissions and the play's own answers (none set).
const serve = () =>
  vi.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/workspaces/ws-1/me") return { data: { role_name: "Member", permissions: ["plays:write"], show_locked_actions: true } };
    if (url === "/api/permissions/explain") return { data: { effective: [] } };
    return { data: [] };
  });

beforeEach(() => {
  vi.mocked(api.get).mockReset();
  vi.mocked(api.post).mockReset();
  vi.mocked(api.patch).mockReset();
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  serve();
});

describe("PlayForm", () => {
  it("creates a ticket play with its show-when stage", async () => {
    const user = userEvent.setup();
    vi.mocked(api.post).mockResolvedValue({ data: { id: "play-1" } });
    renderHarness();

    await user.click(screen.getByRole("button", { name: "Open" }));
    await user.type(screen.getByLabelText("Label"), "Fix with AI");
    await user.click(screen.getByRole("button", { name: "Create play" }));

    expect(api.post).toHaveBeenCalledWith("/api/workspaces/ws-1/plays", expect.objectContaining({
      label: "Fix with AI",
      type: "ticket",
      show_when_stage: "progress",
    }));
  });

  it("offers memory writes only to a play whose runs could make them", async () => {
    const user = userEvent.setup();
    vi.mocked(api.post).mockResolvedValue({ data: { id: "play-1" } });
    renderHarness();

    await user.click(screen.getByRole("button", { name: "Open" }));
    await user.type(screen.getByLabelText("Label"), "Keep notes");
    expect(screen.queryByRole("switch", { name: /Writes memories/ })).not.toBeInTheDocument();
    await user.click(screen.getByLabelText("Nexul tools"));
    await user.click(await screen.findByRole("option", { name: "Tickets and docs" }));
    await user.click(screen.getByRole("switch", { name: /Writes memories/ }));
    await user.click(screen.getByRole("button", { name: "Create play" }));

    expect(api.post).toHaveBeenCalledWith("/api/workspaces/ws-1/plays", expect.objectContaining({ toolset: "tickets_docs", writes_memories: true }));
  });

  it("saves the labels a computer needs, lowercased, and takes one back out", async () => {
    const user = userEvent.setup();
    vi.mocked(api.post).mockResolvedValue({ data: { id: "play-1" } });
    renderHarness();

    await user.click(screen.getByRole("button", { name: "Open" }));
    await user.type(screen.getByLabelText("Label"), "Test on Windows");
    await user.type(screen.getByLabelText("Needs"), "Windows-VM{Enter}");
    await user.type(screen.getByLabelText("Needs"), "gpu{Enter}");
    await user.click(screen.getByRole("button", { name: "Remove gpu" }));
    await user.click(screen.getByRole("button", { name: "Create play" }));

    expect(api.post).toHaveBeenCalledWith("/api/workspaces/ws-1/plays", expect.objectContaining({ needs: ["windows-vm"] }));
  });

  it("rejects an empty label", async () => {
    const user = userEvent.setup();
    renderHarness();

    await user.click(screen.getByRole("button", { name: "Open" }));
    await user.click(screen.getByRole("button", { name: "Create play" }));

    expect(await screen.findByText("Label is required")).toBeInTheDocument();
    expect(api.post).not.toHaveBeenCalled();
    await user.keyboard("{Escape}");
  });

  it("rejects a ticket play with no show-when stage", async () => {
    const user = userEvent.setup();
    renderHarness();

    await user.click(screen.getByRole("button", { name: "Open" }));
    await user.type(screen.getByLabelText("Label"), "Fix with AI");
    await user.click(screen.getByLabelText("Show when"));
    await user.click(screen.getByRole("option", { name: "No stage" }));
    await user.click(screen.getByRole("button", { name: "Create play" }));

    expect(await screen.findByText(/needs one show-when stage/)).toBeInTheDocument();
    expect(api.post).not.toHaveBeenCalled();
    await user.keyboard("{Escape}");
  });

  it("does not show a show-when field for a doc play", async () => {
    const user = userEvent.setup();
    vi.mocked(api.post).mockResolvedValue({ data: { id: "play-1" } });
    renderHarness();

    await user.click(screen.getByRole("button", { name: "Open" }));
    await user.type(screen.getByLabelText("Label"), "To tickets via AI");
    await user.click(screen.getByLabelText("Type"));
    await user.click(screen.getByRole("option", { name: "Doc" }));
    expect(screen.queryByLabelText("Show when")).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Create play" }));
    expect(api.post).toHaveBeenCalledWith(
      "/api/workspaces/ws-1/plays",
      expect.objectContaining({ type: "doc", show_when_stage: null }),
    );
  });

  it("shows a taken label on the label field", async () => {
    const user = userEvent.setup();
    vi.mocked(api.post).mockRejectedValue({
      response: {
        status: 409,
        data: { message: "taken", code: "CONFLICT", errors: { label: ['a play named "Fix with AI" already exists in this workspace'] } },
      },
    });
    renderHarness();

    await user.click(screen.getByRole("button", { name: "Open" }));
    await user.type(screen.getByLabelText("Label"), "Fix with AI");
    await user.click(screen.getByRole("button", { name: "Create play" }));

    expect(await screen.findByText('a play named "Fix with AI" already exists in this workspace')).toBeInTheDocument();
    expect(screen.getByLabelText("Label")).toHaveAttribute("aria-invalid", "true");
    expect(toast.error).not.toHaveBeenCalled();
    expect(screen.getByText("pending")).toBeInTheDocument();
    await user.keyboard("{Escape}");
  });
});
