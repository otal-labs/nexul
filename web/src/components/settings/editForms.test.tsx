import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { ReactElement } from "react";
import { ContextAwareConfirmation } from "react-confirm";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { PlayEditor } from "@/components/agent/PlayEditor";
import { CategoryEditForm } from "@/components/project/CategoryEditForm";
import { ProjectName } from "@/components/project/ProjectName";
import { StatusRow } from "@/components/settings/StatusRow";
import { TicketTypeRow } from "@/components/settings/TicketTypeRow";
import { WorkspaceGeneralSection } from "@/components/settings/WorkspaceGeneralSection";
import type { Category } from "@/models/Category";
import type { Play } from "@/models/Play";
import type { Project } from "@/models/Project";
import type { BoardStatus } from "@/models/Status";
import type { Workspace } from "@/models/Workspace";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { InDataRouter } from "@/test/InDataRouter";
import { pickOption } from "@/test/pickOption";
import { renderWithClient } from "@/test/renderWithClient";
import { ticketCounts } from "@/test/ticketCounts";
import { asOwner } from "@/test/viewer";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  errorMessage: (e: Error) => e.message,
}));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const onRename = vi.fn(async () => undefined);
const play = (label: string) =>
  ({
    id: "pl-1", workspace_id: "ws-1", label, type: "ticket", description: "", instructions: "Fix it", enabled: true, show_when_stage: "backlog",
    excluded_project_ids: [], repository: "app", needs: [], toolset: "full", inputs: [], builtin_key: "", created_by: "u-1", created_at: "", updated_at: "",
  }) as Play;

const type = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });
const press = (name: string | RegExp) => fireEvent.click(screen.getByRole("button", { name }));

const pressSave = async () => {
  const save = await screen.findByRole("button", { name: "Save" });
  await waitFor(() => expect(save).toBeEnabled());
  fireEvent.click(save);
};

interface EditForm {
  name: string;
  form: (recordName: string) => ReactElement;
  open?: () => void;
  edit?: () => void;
  save: () => unknown;
  sent: Record<string, unknown>;
}

const forms: EditForm[] = [
  {
    name: "the workspace's address",
    form: (name) => <WorkspaceGeneralSection workspace={{ id: "ws-1", name, slug: "acme" } as Workspace} />,
    edit: () => type("URL", "acme-ltd"),
    save: pressSave,
    sent: { slug: "acme-ltd" },
  },
  {
    name: "a category's days",
    form: (name) => <CategoryEditForm category={{ id: "c-1", project_id: "p-1", name, color: "", starts_on: "", ends_on: "" } as Category} onDone={vi.fn()} />,
    edit: () => {
      type("Cycle start", "2026-12-01");
      type("Cycle end", "2026-12-08");
    },
    save: pressSave,
    sent: { starts_on: "2026-12-01", ends_on: "2026-12-08" },
  },
  {
    name: "a play's instructions",
    form: (name) => <PlayEditor play={play(name)} onClose={vi.fn()} onHistory={vi.fn()} />,
    edit: () => fireEvent.change(screen.getByRole("textbox", { name: "Instructions" }), { target: { value: "Fix it well" } }),
    save: pressSave,
    sent: { label: "Theirs", instructions: "Fix it well" },
  },
];

const inlineRenames: Omit<EditForm, "sent">[] = [
  {
    name: "a project's name",
    form: (name) => <ProjectName project={{ id: "p-1", name, prefix: "ACM", workspace_id: "ws-1" } as Project} onRename={onRename} />,
    open: () => press("Rename project"),
    save: () => fireEvent.blur(screen.getByLabelText("Project name")),
  },
  {
    name: "a status's name",
    form: (name) => <StatusRow projectId="p-1" status={{ id: "s-1", name, position: 0, kind: "progress", icon: "" } as BoardStatus} first last onMoveUp={vi.fn()} onMoveDown={vi.fn()} />,
    open: () => {
      press("Actions for Mine");
      press("Rename");
    },
    save: () => fireEvent.blur(screen.getByLabelText("Status name")),
  },
  {
    name: "a ticket type's name",
    form: (name) => <TicketTypeRow projectId="p-1" type={{ id: "t-1", name, color: "", body_template: "", position: 0, created_at: "", updated_at: "" }} />,
    open: () => {
      press("Actions for Mine");
      press("Rename");
    },
    save: () => fireEvent.blur(screen.getByLabelText("Ticket type name")),
  },
];

// Opens the form on a record named "Mine", which someone else then renames to "Theirs".
const renamedWhileOpen = async ({ form, open }: Pick<EditForm, "form" | "open">) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const page = (recordName: string) => (
    <QueryClientProvider client={client}>
      <InDataRouter>
        <ContextAwareConfirmation.ConfirmationRoot />
        {form(recordName)}
      </InDataRouter>
    </QueryClientProvider>
  );
  const { rerender } = render(page("Mine"));
  await waitFor(() => expect(client.isFetching()).toBe(0));
  open?.();
  rerender(page("Theirs"));
};

describe("a form over a record someone else renames while it is open", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
    vi.mocked(api.get).mockImplementation(
      asOwner((url) => {
        if (url.endsWith("/ticket-counts")) return ticketCounts({});
        if (url.endsWith("/stats")) throw new Error("no runs yet");
        if (url === "/api/plays/cases") return { items: [], total: 0 };
        if (url.endsWith("/mcp-servers")) return { servers: [], ticks: [] };
        return [];
      }) as never,
    );
    vi.mocked(api.patch).mockImplementation(async (_url, body) => ({ data: { name: "Theirs", slug: "acme", ...(body as object) } }));
  });

  it.each(forms)("saves $name and leaves the new name alone", async ({ edit, save, sent, ...form }) => {
    await renamedWhileOpen(form);
    edit?.();
    await save();
    await waitFor(() => expect(api.patch).toHaveBeenCalled());
    const body = vi.mocked(api.patch).mock.calls[0]?.[1] as Record<string, unknown>;
    expect(body).toMatchObject(sent);
    expect(Object.values(body)).not.toContain("Mine");
  });

  it.each(inlineRenames)("closing $name untouched renames nothing", async ({ save, ...form }) => {
    await renamedWhileOpen(form);
    await save();
    // Closed once the row shows the name again; a rename would have gone out before that.
    await screen.findByText("Theirs");
    expect(api.patch).not.toHaveBeenCalled();
    expect(onRename).not.toHaveBeenCalled();
  });

  it("says so when the text being edited is a play's instructions, before Save puts theirs away, and loads theirs when asked", async () => {
    const said = "Someone else saved this text while you were editing";
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const page = (instructions: string) => (
      <QueryClientProvider client={client}>
        <InDataRouter>
          <PlayEditor play={{ ...play("Mine"), instructions }} onClose={vi.fn()} onHistory={vi.fn()} />
        </InDataRouter>
      </QueryClientProvider>
    );
    const { rerender } = render(page("Fix it"));
    await waitFor(() => expect(client.isFetching()).toBe(0));
    const field = screen.getByRole("textbox", { name: "Instructions" });
    fireEvent.change(field, { target: { value: "Fix it well" } });
    expect(screen.queryByText(said)).not.toBeInTheDocument();

    rerender(page("Fix it, then write a test"));
    expect(await screen.findByText(said)).toBeInTheDocument();
    expect(field).toHaveValue("Fix it well");
    press("Load theirs");
    await waitFor(() => expect(field).toHaveValue("Fix it, then write a test"));
    expect(screen.queryByText(said)).not.toBeInTheDocument();
  });

  it("saves a play's own model as one value, and clears it back to the project's", async () => {
    const user = userEvent.setup();
    const models = [{ slug: "claude-opus-5-6", name: "Claude Opus 5.6", options: [{ id: "effort", label: "Effort", type: "select", choices: [{ id: "high", label: "High", is_default: true }, { id: "medium", label: "Medium" }] }] }];
    const rest = vi.mocked(api.get).getMockImplementation()!;
    vi.mocked(api.get).mockImplementation(async (url, config) => {
      if (url === "/api/pairing/computers") return { data: { computers: [{ id: "c-1", name: "laptop", token_expires_at: "2099-01-01T00:00:00Z" }] } };
      if (url === "/api/pairing/presence") return { data: { computers: { "c-1": "connected" } } };
      if (url === "/api/pairing/computers/c-1/providers") return { data: { providers: [{ id: "claudeAgent", driver: "claudeAgent", name: "Claude", models }] } };
      return rest(url, config);
    });
    const save = async (shown: Play, change: () => Promise<void>) => {
      vi.mocked(api.patch).mockClear();
      const { unmount } = renderWithClient(
        <InDataRouter>
          <PlayEditor play={shown} onClose={vi.fn()} onHistory={vi.fn()} />
        </InDataRouter>,
      );
      await change();
      await pressSave();
      await waitFor(() => expect(api.patch).toHaveBeenCalled());
      unmount();
      return vi.mocked(api.patch).mock.calls[0]?.[1];
    };

    const opus = { provider: "claudeAgent", model: "claude-opus-5-6", options: [{ id: "effort", value: "medium" }] };
    const set = await save(play("Review"), async () => {
      await pickOption(user, "Model", "Claude Opus 5.6");
      await user.click(screen.getByRole("button", { name: "Model options" }));
      await user.click(await screen.findByRole("menuitemradio", { name: "Medium" }));
    });
    expect(set).toMatchObject({ model: opus });

    const cleared = await save({ ...play("Review"), model: opus }, () => pickOption(user, "Model", "Same as the project"));
    expect(cleared).toMatchObject({ model: { provider: "", model: "", options: [] } });
  });
});
