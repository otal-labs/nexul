import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { McpServer, McpServerList } from "@nexul/client-core/mcpServers";

import { McpServerRow } from "@/components/mcp/McpServerRow";
import { McpToolsDialog } from "@/components/mcp/McpToolsDialog";
import { PlayMcpServers } from "@/components/mcp/PlayMcpServers";
import type { Play } from "@/models/Play";

const mocks = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn(), confirm: vi.fn() }));
vi.mock("@/api/client", () => ({ api: { get: mocks.get, put: mocks.put, post: mocks.post }, errorMessage: (e: unknown) => String(e) }));

vi.mock("@/hooks/useConfirmationDialog", () => ({ useConfirmationDialog: () => ({ open: mocks.confirm }) }));
vi.mock("@/hooks/useActionState", async () => (await import("@/test/liveActions")).liveActions);

const schema = { type: "object" };
const server: McpServer = {
  id: "s-1",
  workspace_id: "ws-1",
  name: "sentry",
  host: "mcp.example.com",
  header: "Authorization",
  has_key: true,
  enabled: true,
  problem: "",
  tools_on: 1,
  to_review: 2,
  left_out: 0,
  last_error: "",
  checked_at: null,
  sign_in: false,
  tools: [
    { name: "close", agent_name: "outside_sentry_close", on: false, state: "seen", hash: "h-close", description: "Closes one.", input_schema: schema },
    { name: "find", agent_name: "outside_sentry_find", on: false, state: "changed", hash: "h-find", title: "Find now", description: "Finds more.", input_schema: schema, before: { title: "Find", description: "Finds.", input_schema: schema } },
    { name: "wipe", agent_name: "outside_sentry_wipe", on: false, state: "new", hash: "h-wipe", description: "Deletes all.", input_schema: schema },
  ],
};

const show = (ui: React.ReactNode) => render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>);

beforeEach(() => vi.clearAllMocks());

describe("McpToolsDialog", () => {
  it("shows a changed tool's two texts, titles too, opens new ones off, and saves the texts that were read", async () => {
    const user = userEvent.setup();
    mocks.put.mockResolvedValue({ data: server });
    show(<McpToolsDialog server={server} onClose={vi.fn()} />);
    const rows = within(screen.getByRole("list", { name: "sentry's tools" })).getAllByRole("listitem");
    expect(rows.map((r) => within(r).getByRole("switch").getAttribute("aria-label"))).toEqual(["Let runs use find", "Let runs use wipe", "Let runs use close"]);
    expect(screen.getByText("Finds.")).toBeInTheDocument();
    expect(screen.getByText("Title: Find")).toBeInTheDocument();
    expect(screen.getByText("Title: Find now")).toBeInTheDocument();
    for (const name of ["find", "wipe", "close"]) expect(screen.getByRole("switch", { name: `Let runs use ${name}` })).not.toBeChecked();

    await user.click(screen.getByRole("switch", { name: "Let runs use find" }));
    await user.click(screen.getByRole("button", { name: "Save with 1 on" }));
    await waitFor(() =>
      expect(mocks.put).toHaveBeenCalledWith("/api/mcp-servers/s-1/tools", {
        tools: [
          { name: "close", on: false, hash: "h-close" },
          { name: "find", on: true, hash: "h-find" },
          { name: "wipe", on: false, hash: "h-wipe" },
        ],
      }),
    );
  });
});

describe("PlayMcpServers", () => {
  it("lists a removed server until it is unticked, and says what a tick costs", async () => {
    const user = userEvent.setup();
    const list: McpServerList = { servers: [server], ticks: [{ play_id: "p-1", server_id: "s-0", name: "linear" }], can_manage: true };
    mocks.get.mockResolvedValue({ data: list });
    mocks.put.mockResolvedValue({ data: [] });
    show(<PlayMcpServers play={{ id: "p-1", workspace_id: "ws-1" } as Play} disabled={false} />);

    await user.click(await screen.findByRole("switch", { name: /linear/ }));
    expect(mocks.put).toHaveBeenCalledWith("/api/workspaces/ws-1/mcp-servers/plays/p-1", { server_ids: [] });
    expect(screen.getByText(/works with Claude and Codex only/)).toBeInTheDocument();
  });
});

describe("McpServerRow", () => {
  it("sends a typed client secret to another authorization server only once the person agrees", async () => {
    const user = userEvent.setup();
    mocks.post.mockResolvedValue({ data: { moved_from: "https://login.example.com", moved_to: "https://other.example.com" } });
    mocks.confirm.mockResolvedValue(false);
    const gone: McpServer = { ...server, sign_in: true, signed_in_by: "u-1", signed_in_name: "Bob", signed_in_gone: true };
    show(<McpServerRow server={gone} playCount={1} onTools={vi.fn()} />);
    expect(screen.getByText(/Bob can no longer use this workspace/)).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Sign in" }));
    await waitFor(() => expect(mocks.confirm).toHaveBeenCalledWith(expect.objectContaining({ message: expect.stringContaining("https://other.example.com") })));
    expect(mocks.post).toHaveBeenCalledTimes(1);

    mocks.confirm.mockResolvedValueOnce(true);
    await user.click(screen.getByRole("button", { name: "Sign in" }));
    await waitFor(() => expect(mocks.post).toHaveBeenLastCalledWith("/api/mcp-servers/s-1/sign-in", { agreed: "https://other.example.com" }));
  });
});
