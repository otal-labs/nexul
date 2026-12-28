import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ContextAwareConfirmation } from "react-confirm";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { StackBranchDeploySection } from "@/components/stack/StackBranchDeploySection";
import { asOwner } from "@/test/viewer";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import type { BranchDeployRule, StackWithBranches } from "@/models/Stack";
import { makeStack } from "@/test/makeStack";

const mocks = vi.hoisted(() => ({ get: vi.fn(), patch: vi.fn(), _delete: vi.fn() }));

vi.mock("@/api/client", () => ({
  api: { get: mocks.get, patch: mocks.patch, delete: mocks._delete },
  errorMessage: (e: Error) => e.message,
}));

const stack: StackWithBranches = makeStack({
  id: "stack-1",
  name: "api",
  slug: "api",
  branch_deploy_rules: [
    { pattern: "main", docker_network: "prod-net" },
    { pattern: "feature/*", docker_network: "qa-net", overrides: { DATABASE_URL: "postgres://qa", REDIS_URL: "redis://qa" } },
  ],
});

// The actions wait for the viewer's permissions, so the section is drawn once Add rule is.
const renderSection = async (s: StackWithBranches = stack) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const section = (shown: StackWithBranches) => (
    <QueryClientProvider client={client}>
      <ContextAwareConfirmation.ConfirmationRoot />
      <StackBranchDeploySection stack={shown} />
    </QueryClientProvider>
  );
  const { rerender } = render(section(s));
  await screen.findByRole("button", { name: "Add rule" });
  return { changedBySomeoneElse: (rules: BranchDeployRule[]) => rerender(section({ ...s, branch_deploy_rules: rules })) };
};

const patchedRules = () => mocks.patch.mock.calls[0]?.[1].branch_deploy_rules;

describe("StackBranchDeploySection overrides", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
    mocks.get.mockImplementation(asOwner());
    mocks.patch.mockImplementation((_url: string, body: unknown) => Promise.resolve({ data: body }));
  });

  it("lists override keys on the rule row, never their values", async () => {
    await renderSection();
    expect(screen.getByText("overrides DATABASE_URL, REDIS_URL")).toBeInTheDocument();
    expect(screen.queryByText(/postgres:\/\/qa/)).not.toBeInTheDocument();
  });

  it("puts the keyboard in the pattern of a rule being added", async () => {
    await renderSection();
    await userEvent.click(screen.getByRole("button", { name: "Add rule" }));
    expect(screen.getByLabelText("Branch pattern")).toHaveFocus();
  });

  it("offers overrides only on a rule that deploys its own copy", async () => {
    await renderSection();
    expect(screen.getAllByRole("button", { name: "Overrides" })).toHaveLength(1);
  });

  it("removing an override line saves the rule without it", async () => {
    const user = userEvent.setup();
    await renderSection();
    await user.click(screen.getByRole("button", { name: "Overrides" }));
    const field = screen.getByRole("textbox", { name: "Overrides" });
    expect(field).toHaveValue("DATABASE_URL=postgres://qa\nREDIS_URL=redis://qa");
    await user.clear(field);
    await user.type(field, "DATABASE_URL=postgres://staging");
    await user.click(screen.getByRole("button", { name: "Save overrides" }));

    expect(mocks.patch).toHaveBeenCalledWith("/api/stacks/stack-1", expect.anything());
    expect(patchedRules()).toEqual([
      { pattern: "main", docker_network: "prod-net" },
      { pattern: "feature/*", docker_network: "qa-net", overrides: { DATABASE_URL: "postgres://staging" } },
    ]);
  });

  it("reads pasted .env lines as the wizard does, without their quotes or export", async () => {
    const user = userEvent.setup();
    await renderSection();
    await user.click(screen.getByRole("button", { name: "Overrides" }));
    const field = screen.getByRole("textbox", { name: "Overrides" });
    await user.clear(field);
    await user.paste('DATABASE_URL="postgres://staging"\nexport API_KEY=\'k 1\'');
    await user.click(screen.getByRole("button", { name: "Save overrides" }));

    expect(patchedRules()?.[1]?.overrides).toEqual({ DATABASE_URL: "postgres://staging", API_KEY: "k 1" });
  });

  it("names a line that is not KEY=value instead of dropping it, and keeps a saved value of several lines", async () => {
    const user = userEvent.setup();
    const pem = "-----BEGIN KEY-----\nabc\n-----END KEY-----";
    await renderSection({ ...stack, branch_deploy_rules: [{ pattern: "feature/*", docker_network: "qa-net", overrides: { PEM: pem } }] });
    await user.click(screen.getByRole("button", { name: "Overrides" }));
    const field = screen.getByRole("textbox", { name: "Overrides" });
    await user.type(field, "{Enter}oops");
    await user.click(screen.getByRole("button", { name: "Save overrides" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Line 4 isn't KEY=value");
    expect(mocks.patch).not.toHaveBeenCalled();

    await user.type(field, "=1");
    await user.click(screen.getByRole("button", { name: "Save overrides" }));
    await waitFor(() => expect(patchedRules()?.[0]?.overrides).toEqual({ PEM: pem, oops: "1" }));
  });

  it("changes one override and takes another out, though the server takes names a shell would not", async () => {
    const user = userEvent.setup();
    await renderSection({ ...stack, branch_deploy_rules: [{ pattern: "feature/*", docker_network: "qa-net", overrides: { "a.b": "1", "MY-KEY": "2", C: "3" } }] });
    await user.click(screen.getByRole("button", { name: "Overrides" }));
    const field = screen.getByRole("textbox", { name: "Overrides" });
    await user.clear(field);
    await user.paste("MY-KEY=9\nC=3");
    await user.click(screen.getByRole("button", { name: "Save overrides" }));

    await waitFor(() => expect(patchedRules()?.[0]?.overrides).toEqual({ "MY-KEY": "9", C: "3" }));
  });

  it("keeps typed overrides when someone else removes the rule above, and saves both people's changes", async () => {
    const user = userEvent.setup();
    const { changedBySomeoneElse } = await renderSection();
    await user.click(screen.getByRole("button", { name: "Overrides" }));
    await user.type(screen.getByRole("textbox", { name: "Overrides" }), "{Enter}API_KEY=k-1");
    const theirs = { DATABASE_URL: "postgres://qa2", REDIS_URL: "redis://qa" };
    changedBySomeoneElse([{ pattern: "feature/*", docker_network: "qa-net", overrides: theirs }]);

    await user.click(screen.getByRole("button", { name: "Save overrides" }));
    expect(patchedRules()).toEqual([{ pattern: "feature/*", docker_network: "qa-net", overrides: { ...theirs, API_KEY: "k-1" } }]);
  });

  it("a rejected save keeps the overrides open without an unhandled rejection", async () => {
    mocks.patch.mockRejectedValue(new Error("Request failed with status code 400"));
    const user = userEvent.setup();
    await renderSection();
    await user.click(screen.getByRole("button", { name: "Overrides" }));
    await user.click(screen.getByRole("button", { name: "Save overrides" }));

    expect(mocks.patch).toHaveBeenCalled();
    expect(screen.getByRole("textbox", { name: "Overrides" })).toBeInTheDocument();
  });

  it("tags an override that is a secret reference, not a URL, and shows a refused one under the field", async () => {
    const user = userEvent.setup();
    await renderSection();
    await user.click(screen.getByRole("button", { name: "Overrides" }));
    const field = screen.getByRole("textbox", { name: "Overrides" });
    await user.clear(field);
    await user.type(field, "DATABASE_URL=postgres://qa{Enter}API_KEY=op://acme/api/key");

    expect(screen.getAllByText("1Password")).toHaveLength(1);
    expect(screen.getByText("API_KEY")).toBeInTheDocument();

    mocks.patch.mockRejectedValue(new Error("API_KEY is not a valid secret reference; it must read op://vault/item/field"));
    await user.click(screen.getByRole("button", { name: "Save overrides" }));

    expect(await screen.findByRole("alert")).toHaveTextContent("API_KEY is not a valid secret reference");
  });

  it("clearing every override drops the overrides from the rule", async () => {
    const user = userEvent.setup();
    await renderSection();
    await user.click(screen.getByRole("button", { name: "Overrides" }));
    await user.clear(screen.getByRole("textbox", { name: "Overrides" }));
    await user.click(screen.getByRole("button", { name: "Save overrides" }));

    expect(patchedRules()?.[1]).toEqual({ pattern: "feature/*", docker_network: "qa-net" });
  });

  it("a new wildcard rule saves its overrides; an in-place one never shows the field", async () => {
    const user = userEvent.setup();
    await renderSection({ ...stack, branch_deploy_rules: [] });
    await user.click(screen.getByRole("button", { name: "Add rule" }));
    await user.type(screen.getByLabelText("Branch pattern"), "main");
    expect(screen.queryByLabelText("Overrides (optional)")).not.toBeInTheDocument();

    await user.clear(screen.getByLabelText("Branch pattern"));
    await user.type(screen.getByLabelText("Branch pattern"), "feature/*");
    await user.type(screen.getByLabelText("Docker network"), "qa-net");
    await user.type(screen.getByLabelText("Overrides (optional)"), "DATABASE_URL=postgres://qa");
    await user.click(screen.getByRole("button", { name: "Save rule" }));

    expect(patchedRules()).toEqual([
      { pattern: "feature/*", docker_network: "qa-net", overrides: { DATABASE_URL: "postgres://qa" } },
    ]);
  });
});

describe("StackBranchDeploySection removals", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
    mocks.get.mockImplementation(asOwner());
    mocks.patch.mockImplementation((_url: string, body: unknown) => Promise.resolve({ data: body }));
    mocks._delete.mockResolvedValue({ data: undefined });
  });

  it("tears a live branch deployment down only once confirmed", async () => {
    const user = userEvent.setup();
    const deployment = { ...stack, id: "stack-feat", name: "api-feature-x", branch: "feature/x", branch_deploy_rules: [] };
    await renderSection({ ...stack, branch_deployments: [deployment] });

    await user.click(screen.getByRole("button", { name: "Tear down" }));
    expect(mocks._delete).not.toHaveBeenCalled();
    await user.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Tear down" }));
    expect(mocks._delete).toHaveBeenCalledWith("/api/stacks/stack-feat");
  });

  it("locks Tear down with the base stack's rule sentence, and tears nothing down", async () => {
    const sentence = "Denied on stack api for bob";
    mocks.get.mockImplementation(async (url: string) => {
      if (url === "/api/permissions/explain") return { data: { effective: [{ action: "stacks:delete", allowed: false, source: { sentence } }] } };
      if (/^\/api\/workspaces\/[^/]+\/me$/.test(url)) return { data: { role_name: "Developer", roles: [], permissions: [], show_locked_actions: true } };
      return { data: [] };
    });
    const user = userEvent.setup();
    const deployment = { ...stack, id: "stack-feat", name: "api-feature-x", branch: "feature/x", derived_from: "stack-1", branch_deploy_rules: [] };
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <ContextAwareConfirmation.ConfirmationRoot />
        <StackBranchDeploySection stack={{ ...stack, branch_deployments: [deployment] }} />
      </QueryClientProvider>,
    );

    const teardown = await screen.findByRole("button", { name: "Tear down" });
    await waitFor(() => expect(teardown).toHaveAttribute("aria-disabled", "true"));
    expect(teardown).toHaveAccessibleDescription(sentence);
    await user.click(teardown);
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(mocks._delete).not.toHaveBeenCalled();
  });

  it("removes a rule only once confirmed", async () => {
    const user = userEvent.setup();
    await renderSection();

    await user.click(screen.getAllByRole("button", { name: "Remove" })[0]!);
    expect(mocks.patch).not.toHaveBeenCalled();
    await user.click(await screen.findByRole("button", { name: "Remove rule" }));
    expect(patchedRules()).toEqual([stack.branch_deploy_rules![1]]);
  });

  it("offers a hostname for every service only on a copy that has one, and links the copy's hostnames", async () => {
    const user = userEvent.setup();
    const qa = { pattern: "feature/*", docker_network: "qa-net", hostname_template: "{branch}.example.com", port: 80 };
    await renderSection({
      ...stack,
      branch_deploy_rules: [{ pattern: "main", docker_network: "prod-net", hostname_template: "app.example.com", port: 80 }, qa],
      branch_deployments: [{ ...makeStack({ id: "s-x", name: "api-feature-x", branch: "feature/x" }), hostnames: ["x.example.com", "x-api.example.com"] }],
    });
    expect(screen.getByRole("link", { name: "x-api.example.com" })).toHaveAttribute("href", "https://x-api.example.com");
    await user.click(screen.getByRole("switch", { name: "A hostname for every exposed service for feature/*" }));
    expect(patchedRules()[1]).toEqual({ ...qa, expose_all: true });
  });

  it("lets the copies of a rule with a hostname sleep, four hours at first, and offers it on no rule in place", async () => {
    const user = userEvent.setup();
    const rules: BranchDeployRule[] = [
      { pattern: "main", docker_network: "prod-net", hostname_template: "api.example.com", port: 80 },
      { pattern: "feature/*", docker_network: "qa-net", hostname_template: "{branch}.example.com", port: 80 },
    ];
    await renderSection({ ...stack, branch_deploy_rules: rules });
    expect(screen.queryByRole("switch", { name: "Sleep when idle for main" })).not.toBeInTheDocument();
    await user.click(await screen.findByRole("switch", { name: "Sleep when idle for feature/*" }));
    expect(patchedRules()).toEqual([rules[0], { ...rules[1], sleep_after_minutes: 240 }]);
  });

  it("marks the copies that are asleep", async () => {
    const copy = makeStack({ id: "copy-1", name: "api-x", branch: "feature/x", derived_from: "stack-1" });
    const awake = makeStack({ id: "copy-2", name: "api-y", branch: "feature/y", derived_from: "stack-1" });
    await renderSection({ ...stack, branch_deployments: [{ ...copy, sleep: { after_minutes: 240, asleep: true } }, { ...awake, sleep: { after_minutes: 240, asleep: false } }] });
    expect(screen.getAllByText("Asleep")).toHaveLength(1);
  });

  it("closes a rule's copies at once, and asks before opening them to anyone", async () => {
    const user = userEvent.setup();
    const qa = { pattern: "feature/*", docker_network: "qa-net", hostname_template: "{branch}.example.com", port: 80 };
    const name = "Require a Nexul sign-in for feature/*";
    const { changedBySomeoneElse } = await renderSection({ ...stack, branch_deploy_rules: [qa] });
    await user.click(screen.getByRole("switch", { name }));
    expect(patchedRules()).toEqual([{ ...qa, require_login: true }]);

    changedBySomeoneElse([{ ...qa, require_login: true }]);
    mocks.patch.mockClear();
    await user.click(screen.getByRole("switch", { name }));
    expect(mocks.patch).not.toHaveBeenCalled();
    await user.click(await screen.findByRole("button", { name: "Open to anyone" }));
    expect(patchedRules()).toEqual([{ ...qa, require_login: false }]);
  });
});
