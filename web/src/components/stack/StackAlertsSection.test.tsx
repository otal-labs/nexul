import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { DeployStrategy } from "@nexul/client-core/deployStates";

import { StackAlertsSection } from "@/components/stack/StackAlertsSection";
import type { Stack } from "@/models/Stack";
import { useWorkspaceStore } from "@/stores/workspaceStore";

const mocks = vi.hoisted(() => ({ get: vi.fn(), patch: vi.fn(), put: vi.fn(), held: ["stacks:write"] as string[] }));

vi.mock("@/api/client", () => ({ api: { get: mocks.get, patch: mocks.patch, put: mocks.put }, errorMessage: () => "boom" }));

const stack: Stack = {
  id: "stack-1",
  project_id: "proj-1",
  name: "api",
  slug: "api",
  machine: "instance",
  strategy: DeployStrategy.Compose,
  env: { LOG_LEVEL: "info" },
  managed: true,
  created_at: "2026-10-01T09:00:00Z",
  updated_at: "2026-10-01T09:00:00Z",
};

const SWITCH = "Open a ticket when a service crashes";

const ownership = {
  stack_id: "stack-1",
  owner: "alice",
  rules: [{ service: "web", owner: "bob" }],
  codeowners: true,
  codeowners_file: {
    repository: "acme/api",
    found: true,
    lines: [{ line: 2, pattern: "/src/api/", owners: ["@alice-gh", "@acme/web"] }],
    mapped: { "@alice-gh": "alice" },
    unmapped: ["@acme/web"],
  },
};

const conversations = [
  { id: "c-eng", workspace_id: "ws-1", kind: "channel", name: "eng", created_by: "u-1", created_at: "", updated_at: "", private: false },
  { id: "c-dm", workspace_id: "ws-1", kind: "dm", created_by: "u-1", created_at: "", updated_at: "", private: false },
];

// The actions wait for the viewer's permissions, so a test settles every read before asserting what is locked.
const renderSection = async (value: Stack = stack) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <StackAlertsSection stack={value} />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  await vi.waitFor(() => expect(client.isFetching()).toBe(0));
  await act(() => Promise.resolve());
};

describe("StackAlertsSection", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
    mocks.held = ["stacks:write"];
    mocks.get.mockImplementation(async (url: string) => {
      if (url === "/api/permissions/explain") return { data: { effective: [] } };
      if (url === "/api/chat/conversations") return { data: conversations };
      if (url === "/api/stacks/stack-1/checks") return { data: { checks: [], hostnames: [] } };
      if (url === "/api/stacks/stack-1/ownership") return { data: ownership };
      if (url === "/api/workspaces/ws-1/roles") return { data: [{ id: "r-web", name: "Web team" }] };
      if (url === "/api/projects/proj-1/people") return { data: { people: [{ user_id: "u-a", login: "alice", display_name: "Alice", avatar_url: "" }] } };
      if (url === "/api/conversations/c-eng/botwebhooks") return { data: [{ id: "bot-1", conversation_id: "c-eng", name: "Alerts", created_by: "u-1", created_at: "", updated_at: "", post_count: 0 }] };
      return { data: { role_name: "Member", permissions: [], projects: [{ project_id: "proj-1", actions: mocks.held }] } };
    });
    mocks.patch.mockResolvedValue({ data: stack });
  });

  it("starts off, explains what it does, and saves the whole stack with the switch on", async () => {
    const user = userEvent.setup();
    await renderSection();

    const toggle = screen.getByRole("switch", { name: SWITCH });
    expect(toggle).not.toBeChecked();
    expect(screen.getByText(/One ticket per service in the project's first stage/)).toBeInTheDocument();

    await user.click(toggle);

    expect(mocks.patch).toHaveBeenCalledWith("/api/stacks/stack-1", { ...stack, expected_updated_at: stack.updated_at, crash_tickets: true });
  });

  it("switches off a stack that has it on", async () => {
    const user = userEvent.setup();
    await renderSection({ ...stack, crash_tickets: true });

    await user.click(screen.getByRole("switch", { name: SWITCH }));

    expect(mocks.patch).toHaveBeenCalledWith("/api/stacks/stack-1", { ...stack, expected_updated_at: stack.updated_at, crash_tickets: false });
  });

  it.each([
    ["an instance stack with no project", { project_id: "" }, ["stacks:write"], "Needs a project"],
    ["a reader whose variables were withheld", { env: { LOG_LEVEL: "" }, env_masked: true }, ["stacks:write"], "Your role can't see this stack's variables"],
  ])("is disabled for %s", async (_name, change, held, reason) => {
    mocks.held = held;
    const user = userEvent.setup();
    await renderSection({ ...stack, ...change });

    const toggle = screen.getByRole("switch", { name: SWITCH });
    expect(toggle).toBeDisabled();
    expect(within(screen.getByRole("region", { name: "Crash tickets" })).getByText(reason)).toBeInTheDocument();
    await user.click(toggle);
    expect(mocks.patch).not.toHaveBeenCalled();
  });

  it("shows the state but does not flip for someone without stacks:write", async () => {
    mocks.held = [];
    const user = userEvent.setup();
    await renderSection({ ...stack, crash_tickets: true });

    const toggle = screen.getByRole("switch", { name: SWITCH });
    expect(toggle).toBeChecked();
    await user.click(toggle);
    expect(mocks.patch).not.toHaveBeenCalled();
  });

  it("names a channel from its channels only, then a bot of it, saving the whole stack each time", async () => {
    const user = userEvent.setup();
    await renderSection();

    expect(screen.queryByRole("combobox", { name: "Post as" })).not.toBeInTheDocument();
    await user.click(screen.getByRole("combobox", { name: "Channel" }));
    expect((await screen.findAllByRole("option")).map((o) => o.textContent)).toEqual(["Off", "#eng"]);
    await user.click(screen.getByRole("option", { name: "#eng" }));
    expect(mocks.patch).toHaveBeenLastCalledWith("/api/stacks/stack-1", { ...stack, expected_updated_at: stack.updated_at, crash_notice_conversation_id: "c-eng", crash_notice_bot_id: "" });
  });

  it("posts as a bot of the named channel, and Off clears both", async () => {
    const user = userEvent.setup();
    const aimed = { ...stack, crash_notice_conversation_id: "c-eng" };
    await renderSection(aimed);

    await user.click(screen.getByRole("combobox", { name: "Post as" }));
    await user.click(await screen.findByRole("option", { name: "Alerts" }));
    expect(mocks.patch).toHaveBeenLastCalledWith("/api/stacks/stack-1", { ...aimed, expected_updated_at: aimed.updated_at, crash_notice_bot_id: "bot-1" });

    await user.click(screen.getByRole("combobox", { name: "Channel" }));
    await user.click(await screen.findByRole("option", { name: "Off" }));
    expect(mocks.patch).toHaveBeenLastCalledWith("/api/stacks/stack-1", { ...aimed, expected_updated_at: aimed.updated_at, crash_notice_conversation_id: "", crash_notice_bot_id: "" });
  });

  it("can't name a channel for a stack outside every project", async () => {
    await renderSection({ ...stack, project_id: "" });

    expect(screen.getByRole("combobox", { name: "Channel" })).toBeDisabled();
    expect(within(screen.getByRole("region", { name: "Crash notices" })).getByText("Needs a project")).toBeInTheDocument();
  });

  it("shows each CODEOWNERS owner mapped or unmapped, and saves a new rule last so it wins", async () => {
    const user = userEvent.setup();
    mocks.put.mockResolvedValue({ data: ownership });
    await renderSection();

    const file = screen.getByRole("list", { name: "CODEOWNERS rules" });
    expect(within(file).getByText(/→ alice/)).toBeInTheDocument();
    expect(within(file).getByText("unmapped")).toBeInTheDocument();

    await user.type(screen.getByRole("textbox", { name: "Service name" }), "worker");
    await user.click(screen.getByRole("button", { name: "Rule owner" }));
    await user.click(await screen.findByRole("button", { name: /Alice/ }));
    await user.click(screen.getByRole("button", { name: "Add rule" }));

    expect(mocks.put).toHaveBeenCalledWith("/api/stacks/stack-1/ownership", {
      owner: "alice",
      owner_role: "",
      codeowners: true,
      rules: [{ service: "web", owner: "bob" }, { service: "worker", owner: "alice" }],
    });
  });
  it("shows someone without stacks:write who owns the stack, with nothing to pick and no rule to fill in", async () => {
    mocks.held = [];
    await renderSection();
    expect(await screen.findByRole("button", { name: "Stack owner" })).toBeDisabled();
    expect(screen.getByRole("list", { name: "Owner rules" })).toBeInTheDocument();
    expect(screen.queryByRole("textbox", { name: "Service name" })).not.toBeInTheDocument();
  });

  it("gives the stack to a role instead of the person who owned it", async () => {
    const user = userEvent.setup();
    mocks.put.mockResolvedValue({ data: { ...ownership, owner: "", owner_role: "r-web", roles: [{ id: "r-web", name: "Web team", on_now: "bob" }] } });
    await renderSection();

    await user.click(screen.getByRole("button", { name: "Stack owner" }));
    await user.click(await screen.findByRole("button", { name: "Web team" }));

    expect(mocks.put).toHaveBeenCalledWith("/api/stacks/stack-1/ownership", { owner: "", owner_role: "r-web", codeowners: true, rules: ownership.rules });
    expect(await screen.findByText("Web team (bob this week)")).toBeInTheDocument();
  });
  it("names a role in use while the workspace's roles can't be read", async () => {
    const answer = mocks.get.getMockImplementation();
    mocks.get.mockImplementation(async (url: string) => {
      if (url === "/api/workspaces/ws-1/roles") throw new Error("roles down");
      if (url === "/api/stacks/stack-1/ownership") return { data: { ...ownership, owner: "", owner_role: "r-web", roles: [{ id: "r-web", name: "Web team", on_now: "bob" }] } };
      return answer?.(url);
    });
    await renderSection();

    expect(screen.getByRole("button", { name: "Stack owner" })).toHaveTextContent("Web team");
  });
});
