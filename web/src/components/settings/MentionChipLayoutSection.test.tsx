import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { MentionChipLayoutSection } from "@/components/settings/MentionChipLayoutSection";
import type { Workspace } from "@/models/Workspace";

const mocks = vi.hoisted(() => ({ patch: vi.fn() }));

vi.mock("@/api/client", () => ({
  api: { patch: mocks.patch },
  errorMessage: vi.fn(),
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const workspace: Workspace = {
  id: "ws-1",
  name: "Acme",
  slug: "acme",
  mention_chip_template: "{ticket.Ticket} {ticket.Status}",
  mention_chip_template_edited: false,
  created_at: "",
  updated_at: "",
};

const renderSection = (overrides: Partial<Workspace> = {}) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MentionChipLayoutSection workspace={{ ...workspace, ...overrides }} />
    </QueryClientProvider>,
  );
};

describe("MentionChipLayoutSection", () => {
  beforeEach(() => {
    mocks.patch.mockReset();
  });

  it("round-trips edits through the input into the live preview", async () => {
    const user = userEvent.setup();
    renderSection();

    const input = screen.getByLabelText("Format");
    await user.clear(input);
    await user.type(input, "{{ticket.Project} {{ticket.Ticket}");

    expect(screen.getAllByText("ERF-1 · Fix login redirect loop")).toHaveLength(2);
  });

  it("Enter saves a changed format once, and an unchanged one not at all", async () => {
    mocks.patch.mockReturnValue(new Promise(() => {}));
    const user = userEvent.setup();
    renderSection();
    await user.type(screen.getByLabelText("Format"), "{Enter}");
    expect(mocks.patch).not.toHaveBeenCalled();

    await user.type(screen.getByLabelText("Format"), "!{Enter>5/}");
    expect(mocks.patch).toHaveBeenCalledTimes(1);
  });

  it("inserts a token at the end of the input via the token button", async () => {
    const user = userEvent.setup();
    renderSection({ mention_chip_template: "" });

    await user.click(screen.getByRole("button", { name: "Add {ticket.Developer}" }));
    expect(screen.getByLabelText("Format")).toHaveValue("{ticket.Developer}");
  });

  it("saves the template via PATCH on submit", async () => {
    mocks.patch.mockResolvedValue({ data: { mention_chip_template: "{ticket.Status}" } });
    const user = userEvent.setup();
    renderSection();

    const input = screen.getByLabelText("Format");
    await user.clear(input);
    await user.type(input, "{{ticket.Status}");
    await user.click(screen.getByRole("button", { name: /^save$/i }));

    expect(mocks.patch).toHaveBeenCalledWith("/api/workspaces/ws-1/mention-chip-template", {
      mention_chip_template: "{ticket.Status}",
    });
  });
});
