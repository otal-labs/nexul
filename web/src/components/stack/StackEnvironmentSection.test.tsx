import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { DeployStrategy } from "@nexul/client-core/deployStates";

import { StackEnvironmentSection } from "@/components/stack/StackEnvironmentSection";
import type { Stack } from "@/models/Stack";
import { useWorkspaceStore } from "@/stores/workspaceStore";

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), patch: vi.fn(), held: ["stacks:write", "deploys:write"] as string[] }));

vi.mock("@/api/client", () => ({ api: { get: mocks.get, post: mocks.post, patch: mocks.patch }, errorMessage: (e: Error) => e.message }));

const stack: Stack = {
  id: "stack-1",
  project_id: "proj-1",
  name: "api",
  slug: "api",
  machine: "instance",
  strategy: DeployStrategy.Compose,
  build_source: { repo_owner: "acme", repo_name: "api", branch: "main" },
  env: { DATABASE_URL: "postgres://acme:hunter2@db.example.com/app", LOG_LEVEL: "info", OLD_FLAG: "1" },
  managed: true,
  created_at: "2026-10-01T09:00:00Z",
  updated_at: "2026-10-01T09:00:00Z",
};

// The actions wait for the viewer's permissions, so a test settles every read before asserting what is absent.
const renderSection = async (value: Stack = stack) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const section = (shown: Stack) => (
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <StackEnvironmentSection stack={shown} image={undefined} />
      </MemoryRouter>
    </QueryClientProvider>
  );
  const { rerender } = render(section(value));
  await vi.waitFor(() => expect(client.isFetching()).toBe(0));
  await act(() => Promise.resolve());
  return { changedBySomeoneElse: (change: Partial<Stack>) => rerender(section({ ...value, updated_at: "2026-10-01T09:05:00Z", ...change })) };
};

describe("StackEnvironmentSection", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
    mocks.held = ["stacks:write", "deploys:write"];
    mocks.get.mockImplementation(async (url: string) => {
      if (url === "/api/permissions/explain") return { data: { effective: [] } };
      if (url === "/api/runners" || url === "/api/machines/deployable" || url.startsWith("/api/chat/conversations")) return { data: [] };
      if (url.endsWith("/nexul-access")) return { data: { enabled: false, variable: "NEXUL_STACK_TOKEN", rights: [], tokens: [] } };
      return { data: { role_name: "Member", permissions: [], projects: [{ project_id: "proj-1", actions: mocks.held }] } };
    });
    mocks.patch.mockResolvedValue({ data: stack });
  });

  it.each([
    ["a role that cannot change stacks", { env: { DATABASE_URL: "", LOG_LEVEL: "" }, env_masked: true }, []],
    ["a stack rule that took the change away from a role that holds it", { env: { DATABASE_URL: "", LOG_LEVEL: "" }, env_masked: true }, ["stacks:write"]],
    ["a branch deployment", { derived_from: "stack-0" }, ["stacks:write"]],
  ])("lists only the names for %s", async (_name, change, held) => {
    mocks.held = held;
    await renderSection({ ...stack, ...change });

    expect(screen.getByText("DATABASE_URL")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Add variable" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Reveal values/ })).not.toBeInTheDocument();
    expect(screen.queryByDisplayValue(/hunter2/)).not.toBeInTheDocument();
  });

  it("keeps the values hidden until revealed, then saves a removed key and a blanked value", async () => {
    const user = userEvent.setup();
    await renderSection();

    const value = screen.getByLabelText("Value of DATABASE_URL");
    expect(value).toHaveAttribute("type", "password");
    await user.click(screen.getByRole("button", { name: "Reveal values" }));
    expect(value).toHaveAttribute("type", "text");
    expect(value).toHaveValue("postgres://acme:hunter2@db.example.com/app");

    await user.click(screen.getByRole("button", { name: "Remove OLD_FLAG" }));
    await user.clear(screen.getByLabelText("Value of LOG_LEVEL"));
    await user.click(screen.getByRole("button", { name: "Save" }));

    expect(mocks.patch).toHaveBeenCalledWith("/api/stacks/stack-1", {
      ...stack,
      expected_updated_at: stack.updated_at,
      env: { DATABASE_URL: "postgres://acme:hunter2@db.example.com/app", LOG_LEVEL: "" },
    });
  });

  it("keeps unsaved edits when someone else changes the stack, and saves both people's changes", async () => {
    const user = userEvent.setup();
    const { changedBySomeoneElse } = await renderSection();
    await user.click(screen.getByRole("button", { name: "Add variable" }));
    await user.type(screen.getByLabelText("Name of new variable"), "API_KEY");
    await user.type(screen.getByLabelText("Value of API_KEY"), "k-1");
    await user.type(screen.getByLabelText("Value of LOG_LEVEL"), "x");

    const theirs = { ANALYTICS_URL: "https://example.com", DATABASE_URL: "postgres://db2.example.com/app", LOG_LEVEL: "info" };
    changedBySomeoneElse({ name: "api 2", env: theirs });
    expect(screen.getByLabelText("Value of API_KEY")).toHaveValue("k-1");
    await user.click(screen.getByRole("button", { name: "Save" }));

    expect(mocks.patch).toHaveBeenCalledWith("/api/stacks/stack-1", expect.objectContaining({ name: "api 2", env: { ...theirs, LOG_LEVEL: "infox", API_KEY: "k-1" } }));
  });

  it("shows someone else's variables while nothing is being edited, and after a discard", async () => {
    const user = userEvent.setup();
    const { changedBySomeoneElse } = await renderSection();
    changedBySomeoneElse({ env: { LOG_LEVEL: "warn" } });
    expect(screen.getByLabelText("Value of LOG_LEVEL")).toHaveValue("warn");
    expect(screen.queryByLabelText("Value of OLD_FLAG")).not.toBeInTheDocument();

    await user.type(screen.getByLabelText("Value of LOG_LEVEL"), "x");
    changedBySomeoneElse({ env: { LOG_LEVEL: "debug" } });
    await user.click(screen.getByRole("button", { name: "Discard" }));
    expect(screen.getByLabelText("Value of LOG_LEVEL")).toHaveValue("debug");
  });

  it("keeps what is typed while a save is on its way", async () => {
    const user = userEvent.setup();
    let answer = () => {};
    mocks.patch.mockImplementation((_url: string, sent: Stack) => new Promise((resolve) => (answer = () => resolve({ data: sent }))));
    await renderSection();
    await user.type(screen.getByLabelText("Value of LOG_LEVEL"), "x");
    await user.click(screen.getByRole("button", { name: "Save" }));
    await user.type(screen.getByLabelText("Value of OLD_FLAG"), "2");
    await act(async () => answer());

    expect(await screen.findByRole("button", { name: "Save" })).toBeEnabled();
    expect(screen.getByLabelText("Value of OLD_FLAG")).toHaveValue("12");
  });

  it("tags a value that is a secret reference, not a URL, and shows a refused one under its row", async () => {
    const user = userEvent.setup();
    await renderSection({ ...stack, env: { DATABASE_URL: "postgres://db.example.com/app", API_KEY: "op://acme/api/key", BAD: "op://acme" } });

    expect(screen.getAllByText("1Password")).toHaveLength(1);
    expect(screen.getByLabelText("Value of API_KEY").parentElement).toHaveTextContent("1Password");

    mocks.patch.mockRejectedValue(new Error("BAD is not a valid secret reference; it must read op://vault/item/field"));
    await user.type(screen.getByLabelText("Value of DATABASE_URL"), "x");
    await user.click(screen.getByRole("button", { name: "Save" }));

    expect(await screen.findByRole("alert")).toHaveTextContent("BAD is not a valid secret reference");
    expect(screen.getByLabelText("Value of BAD")).toBeInvalid();
  });

  it("adds a variable and refuses a name that is already set", async () => {
    const user = userEvent.setup();
    await renderSection();

    await user.click(screen.getByRole("button", { name: "Add variable" }));
    await user.type(screen.getByLabelText("Name of new variable"), "LOG_LEVEL");
    await user.click(screen.getByRole("button", { name: "Save" }));

    expect(await screen.findByText("Already set above.")).toBeInTheDocument();
    expect(mocks.patch).not.toHaveBeenCalled();
  });

  it("deploys the branch once the changes are saved, and not before", async () => {
    mocks.post.mockResolvedValue({ data: { id: "d-1", stack_id: "stack-1" } });
    const user = userEvent.setup();
    await renderSection();

    expect(screen.getByRole("button", { name: "Deploy now" })).toBeEnabled();
    await user.type(screen.getByLabelText("Value of LOG_LEVEL"), "x");
    expect(screen.getByRole("button", { name: "Deploy now" })).toBeDisabled();
    await user.click(screen.getByRole("button", { name: "Discard" }));
    await user.click(screen.getByRole("button", { name: "Deploy now" }));

    expect(mocks.post).toHaveBeenCalledWith("/api/deploys", { stack_id: "stack-1", ref: "main" });
  });
});
