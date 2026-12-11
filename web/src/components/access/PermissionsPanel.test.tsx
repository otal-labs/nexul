import { useState } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ContextAwareConfirmation } from "react-confirm";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { usePermissionsDialog } from "@/hooks/usePermissionsDialog";
import type { PermissionAnswer, PermissionSource } from "@/models/Permission";
import type { PanelEntity } from "@/models/PermissionPanel";
import { loadPermissionsPanel } from "@/utils/loadAccessDialogs";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), put: vi.fn(), post: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  errorMessage: vi.fn(),
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

// The panel loads on first open; compiling it cold inside the first test's wait outlasts it on a busy machine.
await loadPermissionsPanel();

const actions = ["docs:read", "docs:write", "docs:delete", "permissions:write"];
const catalog = [
  { value: "docs:read", label: "Read docs", domain: "docs", action: "read", area: "project" },
  { value: "docs:write", label: "Create and update docs", domain: "docs", action: "write", area: "project" },
  { value: "docs:delete", label: "Delete docs", domain: "docs", action: "delete", area: "project" },
];
const person = (login: string) => ({ user_id: login, login, display_name: "", avatar_url: "https://example.com/a.png" });
// lena signed in with Discord, so her login is her email.
const people = ["alice", "bob", "lena", "sam"].map(person).map((p) => (p.login === "lena" ? { ...p, login: "lena@example.com", display_name: "lena", providers: ["discord"], usernames: { discord: "lena_d" } } : p));

const source = (over: Partial<PermissionSource>): PermissionSource => ({
  kind: "role", entity_type: "workspace", entity_id: "ws-1", target_type: "role", target_id: "r-dev", state: "allow",
  entity_name: "Acme", target_name: "Developer", sentence: "Allowed by role Developer", ...over,
});
const byRole = { allowed: true, source: source({}) };
const answer = (action: string, verdict = byRole, fallback = byRole): PermissionAnswer => ({ action, ...verdict, fallback });
const explain = (effective: PermissionAnswer[]) => ({ data: { resource_type: "doc", resource_id: "doc-1", user_id: "", effective } });
const role = (id: string, name: string, owner = false) => ({ id, workspace_id: "ws-1", name, permissions: [], is_owner_role: owner, created_at: "", updated_at: "" });
const roles = [role("r-owner", "Owner", true), role("r-dev", "Developer"), role("r-client", "Client"), role("r-ops", "Ops")];
const notListed = { allowed: false, source: source({ kind: "not_in_project", entity_type: "project", entity_id: "p-1", target_type: "role", target_id: "r-client", state: "deny", entity_name: "Storefront", target_name: "Client", sentence: "Not listed on project Storefront" }) };

const bobDenied = { allowed: false, source: source({ kind: "rule", entity_type: "doc", entity_id: "doc-1", target_type: "person", target_id: "bob", state: "deny", entity_name: "Pricing", target_name: "bob", sentence: "Denied on doc Pricing for bob" }) };
const samOutside = { allowed: false, source: source({ kind: "not_in_project", entity_type: "project", target_type: "person", target_id: "sam", state: "deny", entity_name: "Storefront", target_name: "sam", sentence: "Not found: sam isn't in project Storefront" }) };
const explanations: Record<string, PermissionAnswer[]> = {
  "": actions.map((a) => answer(a, a === "docs:delete" ? { allowed: false, source: source({ state: "deny", sentence: "Not allowed: role Developer doesn't grant it" }) } : byRole)),
  bob: actions.map((a) => answer(a, a === "docs:write" ? bobDenied : byRole)),
  lena: actions.map((a) => answer(a)),
  alice: actions.map((a) => answer(a)),
  sam: actions.map((a) => answer(a, samOutside, samOutside)),
};

const grants = [
  { resource_type: "doc", resource_id: "doc-1", target: "person", user_id: "lena", allow: ["docs:read"], deny: [], created_at: "2026-10-02", updated_at: "" },
  { resource_type: "doc", resource_id: "doc-1", target: "person", user_id: "bob", allow: [], deny: ["docs:write"], created_at: "2026-10-01", updated_at: "" },
  { resource_type: "doc", resource_id: "doc-1", target: "role", user_id: "", role_id: "r-client", allow: [], deny: ["docs:read"], created_at: "2026-10-03", updated_at: "" },
];

const everyMember = { allowed: true, source: source({ kind: "every_member", entity_type: "channel", entity_id: "c-1", target_type: "role", target_id: "r-client", entity_name: "#announce", target_name: "Client", sentence: "Read by every member" }) };
const clientMuted = { allowed: false, source: source({ kind: "rule", entity_type: "channel", entity_id: "c-1", target_type: "role", target_id: "r-client", state: "deny", entity_name: "#announce", target_name: "Client", sentence: "Denied on channel #announce for role Client" }) };
const channelAnswers = [answer("channels:read", everyMember, everyMember), answer("channels:post", clientMuted)];
const channelGrants = [
  { resource_type: "channel", resource_id: "c-1", target: "role", user_id: "", role_id: "r-client", allow: [], deny: ["channels:post"], created_at: "2026-10-03", updated_at: "" },
];

const clientSeeDenied = { allowed: false, source: source({ kind: "rule", entity_type: "play", entity_id: "play-1", target_type: "role", target_id: "r-client", state: "deny", entity_name: "Deploy prod", target_name: "Client", sentence: "Denied on play Deploy prod for role Client" }) };
const clientRuns = { allowed: true, source: source({ kind: "rule", entity_type: "play", entity_id: "play-1", target_type: "role", target_id: "r-client", state: "allow", entity_name: "Deploy prod", target_name: "Client", sentence: "Allowed on play Deploy prod for role Client" }) };
const playAnswers = [
  answer("plays:read", clientSeeDenied),
  { ...answer("plays:run", clientRuns), requires: { action: "plays:read", sentence: "Denied on play Deploy prod for role Client" } },
];
const playGrants = [
  { resource_type: "play", resource_id: "play-1", target: "role", user_id: "", role_id: "r-client", allow: ["plays:run"], deny: ["plays:read"], created_at: "2026-10-03", updated_at: "" },
];

const mockGet = (url: string, config?: { params?: Record<string, string> }) => {
  if (url === "/api/permissions?resource_type=channel&resource_id=c-1") return Promise.resolve({ data: { grants: channelGrants } });
  if (url === "/api/permissions?resource_type=play&resource_id=play-1") return Promise.resolve({ data: { grants: playGrants } });
  if (url === "/api/permissions/explain" && config?.params?.resource_type === "play") return Promise.resolve(explain(playAnswers));
  if (url === "/api/permissions/explain" && config?.params?.resource_type === "channel") return Promise.resolve(explain(channelAnswers));
  if (url === "/api/permissions?resource_type=doc&resource_id=doc-1") return Promise.resolve({ data: { grants } });
  if (url === "/api/permissions?resource_type=folder&resource_id=f-1") return Promise.resolve({ data: { grants: [] } });
  if (url === "/api/permissions?resource_type=stack&resource_id=st-1") return Promise.resolve({ data: { grants: [] } });
  if (url === "/api/permissions/explain" && config?.params?.role_id) return Promise.resolve(explain(actions.map((a) => answer(a, byRole, notListed))));
  if (url === "/api/permissions/explain") return Promise.resolve(explain(explanations[config?.params?.user_id ?? ""] ?? []));
  if (url === "/api/workspaces/ws-1/roles") return Promise.resolve({ data: roles });
  if (url === "/api/permissions/catalog") return Promise.resolve({ data: { permissions: catalog } });
  if (url === "/api/workspaces/ws-1/people") return Promise.resolve({ data: { people } });
  if (url === "/api/projects/p-1/people") return Promise.resolve({ data: { people: people.filter((p) => p.login !== "sam"), role_ids: ["r-dev", "r-client"] } });
  if (url === "/api/projects/p-1") return Promise.resolve({ data: { id: "p-1", name: "Storefront" } });
  if (url === "/api/docs/folders") return Promise.resolve({ data: [{ id: "f-1", name: "Sales" }] });
  return Promise.reject(new Error(`unexpected GET ${url}`));
};

const pricing: PanelEntity = { type: "doc", id: "doc-1", name: "Pricing", workspaceId: "ws-1", projectId: "p-1", folderId: "f-1" };

const Harness = ({ entity }: { entity: PanelEntity }) => {
  const open = usePermissionsDialog();
  const [result, setResult] = useState("pending");
  return (
    <div>
      <button type="button" onClick={async () => setResult((await open(entity)).success ? "saved" : "cancelled")}>
        Open
      </button>
      <p>{result}</p>
    </div>
  );
};

let user = userEvent.setup();

const openPanel = async (entity = pricing) => {
  user = userEvent.setup();
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <ContextAwareConfirmation.ConfirmationRoot />
      <Harness entity={entity} />
    </QueryClientProvider>,
  );
  await user.click(screen.getByRole("button", { name: "Open" }));
  await screen.findByRole("navigation", { name: "Roles and people with rules" });
  return user;
};

const control = (label: string) => within(screen.getByRole("radiogroup", { name: label }));

// react-confirm keeps a dialog left open across tests, so each ends with the dialog settled.
afterEach(async () => {
  if (screen.queryByText("pending")) await user.keyboard("{Escape}");
  await waitFor(() => expect(screen.queryByText("pending")).not.toBeInTheDocument());
});

beforeEach(() => {
  vi.mocked(api.get).mockReset().mockImplementation(mockGet as typeof api.get);
  vi.mocked(api.put).mockReset().mockResolvedValue({ data: null });
});

describe("PermissionsPanel", () => {
  it("names the doc and where it sits, and lists its people in the order their rules were made", async () => {
    await openPanel();
    expect(await screen.findByText("in Storefront › Sales", { exact: false })).toBeInTheDocument();
    const rows = within(screen.getByRole("navigation", { name: "Roles and people with rules" })).getAllByRole("listitem");
    expect(rows.map((r) => r.textContent)).toEqual(["Client1 rule", "bob1 rule", "lena1 rule"]);
  });

  it("opens a person's rules with their saved states and what applies under each Fallback", async () => {
    await openPanel();
    await user.click(await screen.findByRole("button", { name: /^bob/ }));
    expect(await screen.findByText("Person · holds Developer")).toBeInTheDocument();
    expect(control("Create and update docs").getByRole("radio", { name: "Deny" })).toBeChecked();
    expect(control("Read docs").getByRole("radio", { name: "Fallback" })).toBeChecked();
    // Three rows sit at Fallback and say what applies there; the Deny row says nothing.
    expect(screen.getAllByText((_, el) => el?.tagName === "P" && el.textContent === "Allowed by role Developer")).toHaveLength(3);
    expect(control("Manage this doc's access").getByRole("radio", { name: "Fallback" })).toBeChecked();
  });

  it("locks Allow on a permission the giver doesn't hold, and leaves Deny open", async () => {
    await openPanel();
    await user.click(await screen.findByRole("button", { name: /^lena/ }));
    const locked = await screen.findByRole("radio", { name: "Allow: You can't allow a permission you don't hold" });
    expect(locked).toBeDisabled();
    expect(control("Delete docs").getByRole("radio", { name: "Deny" })).toBeEnabled();
  });

  it("saves one request per person and state, and nothing else", async () => {
    await openPanel();
    await user.click(await screen.findByRole("button", { name: /^bob/ }));
    await user.click(await control("Create and update docs").findByRole("radio", { name: "Allow" }));
    await user.click(await screen.findByRole("button", { name: /^lena/ }));
    await user.click(await control("Read docs").findByRole("radio", { name: "Deny" }));
    await user.click(control("Delete docs").getByRole("radio", { name: "Deny" }));
    await user.click(screen.getByRole("button", { name: "Save" }));

    expect(await screen.findByText("saved")).toBeInTheDocument();
    expect(api.put).toHaveBeenCalledTimes(2);
    expect(api.put).toHaveBeenCalledWith("/api/permissions", { doc_ids: ["doc-1"], user_ids: ["bob"], actions: ["docs:write"], state: "allow" });
    expect(api.put).toHaveBeenCalledWith("/api/permissions", { doc_ids: ["doc-1"], user_ids: ["lena"], actions: ["docs:read", "docs:delete"], state: "deny" });
  });

  it("removes a person on the second press of their remove button, setting each of their rules to Fallback on Save", async () => {
    await openPanel();
    await user.click(await screen.findByRole("button", { name: /^bob/ }));
    await user.click(await screen.findByRole("button", { name: "Remove bob" }));
    expect(screen.getByRole("heading", { name: "bob" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Confirm removing bob" }));
    expect(screen.getByText("Pick a role or person, or add one, to set rules on Pricing.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^bob/ })).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith("/api/permissions", { doc_ids: ["doc-1"], user_ids: ["bob"], actions: ["docs:write"], state: "fallback" }),
    );
  });

  it("adds a member to the list, and refuses a role or person who isn't in the doc's project", async () => {
    await openPanel();
    await user.click(screen.getByRole("button", { name: "Add role or person" }));
    expect(await screen.findByText("Add sam to Storefront first")).toBeInTheDocument();
    expect(screen.getByText("Add Ops to Storefront first")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^sam/ })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Owner/ })).not.toBeInTheDocument();
    await user.click(await screen.findByRole("button", { name: /^alice/ }));
    expect(await screen.findByRole("heading", { name: "alice" })).toBeInTheDocument();
    expect(within(screen.getByRole("navigation", { name: "Roles and people with rules" })).getByText("alice")).toBeInTheDocument();
  });

  it("on a folder, names it in its project, refuses who isn't in the project, and saves its rules for the folder", async () => {
    await openPanel({ type: "folder", id: "f-1", name: "Sales", workspaceId: "ws-1", projectId: "p-1", folderId: "f-1" });
    expect(await screen.findByText("in Storefront", { exact: false })).toHaveTextContent("folder Sales in Storefront");
    await user.click(screen.getByRole("button", { name: "Add role or person" }));
    expect(await screen.findByText("Add sam to Storefront first")).toBeInTheDocument();
    await user.click(await screen.findByRole("button", { name: /^lena/ }));
    expect(await control("Manage this folder's access").findByRole("radio", { name: "Fallback" })).toBeChecked();
    await user.click(control("Read docs").getByRole("radio", { name: "Deny" }));
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith("/api/permissions", { resource_type: "folder", resource_ids: ["f-1"], user_ids: ["lena"], actions: ["docs:read"], state: "deny" }),
    );
  });

  it("on a stack, names it in its project, refuses who isn't in the project, and saves its rules for the stack", async () => {
    await openPanel({ type: "stack", id: "st-1", name: "production", workspaceId: "ws-1", projectId: "p-1", folderId: "" });
    expect(await screen.findByText("in Storefront", { exact: false })).toHaveTextContent("stack production in Storefront");
    await user.click(screen.getByRole("button", { name: "Add role or person" }));
    expect(await screen.findByText("Add sam to Storefront first")).toBeInTheDocument();
    await user.click(await screen.findByRole("button", { name: /^lena/ }));
    await user.click((await control("Read docs").findAllByRole("radio", { name: "Deny" }))[0]!);
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith("/api/permissions", { resource_type: "stack", resource_ids: ["st-1"], user_ids: ["lena"], actions: ["docs:read"], state: "deny" }),
    );
  });

  it("on a channel, sets who sees it and who posts in it, by role, and saves them for the channel", async () => {
    await openPanel({ type: "channel", id: "c-1", name: "#announce", workspaceId: "ws-1", projectId: "", folderId: "" });
    expect(await screen.findByText("#announce")).toBeInTheDocument();
    await user.click(await screen.findByRole("button", { name: /^Client/ }));
    expect(await control("Post in this channel").findByRole("radio", { name: "Deny" })).toBeChecked();
    expect(control("See this channel").getByRole("radio", { name: "Fallback" })).toBeChecked();
    expect(screen.getByText("Read by every member")).toBeInTheDocument();

    await user.click(control("See this channel").getByRole("radio", { name: "Deny" }));
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith("/api/permissions", { resource_type: "channel", resource_ids: ["c-1"], role_ids: ["r-client"], actions: ["channels:read"], state: "deny" }),
    );
  });

  it("on a play, keeps Run's own state and says it can't run while See is denied, with See's source", async () => {
    await openPanel({ type: "play", id: "play-1", name: "Deploy prod", workspaceId: "ws-1", projectId: "", folderId: "" });
    await user.click(await screen.findByRole("button", { name: /^Client/ }));
    expect(await control("Run").findByRole("radio", { name: "Allow" })).toBeChecked();
    expect(control("See this play").getByRole("radio", { name: "Deny" })).toBeChecked();
    expect(screen.getAllByText("Can't run while See this play is denied · Denied on play Deploy prod for role Client")).toHaveLength(1);
  });

  it("sets a role's rules, says what applies under each Fallback without them, and saves them for the role", async () => {
    await openPanel();
    await user.click(await screen.findByRole("button", { name: /^Client/ }));
    expect(await screen.findByText("Role")).toBeInTheDocument();
    expect(control("Read docs").getByRole("radio", { name: "Deny" })).toBeChecked();
    expect(screen.getAllByText((_, el) => el?.tagName === "P" && el.textContent === "Not listed on project Storefront")).toHaveLength(3);
    expect(api.get).toHaveBeenCalledWith("/api/permissions/explain", { params: { resource_type: "doc", resource_id: "doc-1", role_id: "r-client" } });

    await user.click(control("Read docs").getByRole("radio", { name: "Fallback" }));
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith("/api/permissions", { doc_ids: ["doc-1"], role_ids: ["r-client"], actions: ["docs:read"], state: "fallback" }),
    );
  });

  it("selects a role a source sentence names", async () => {
    await openPanel();
    await user.click(await screen.findByRole("button", { name: /^bob/ }));
    const [link] = await screen.findAllByRole("button", { name: "Developer" });
    await user.click(link!);
    expect(await screen.findByRole("heading", { name: "Developer" })).toBeInTheDocument();
  });

  it("names each person to check by their sign-in username and its mark, never an email login", async () => {
    await openPanel();
    await user.click(screen.getByRole("radio", { name: "Check access" }));
    const column = within(await screen.findByRole("navigation", { name: "People to check" }));
    const lena = column.getByRole("button", { name: /^lena/ });
    expect(within(lena).getByText("lena_d")).toBeInTheDocument();
    expect(within(lena).getByRole("img", { name: "Discord" })).toBeInTheDocument();
    expect(column.queryByText(/@example\.com/)).not.toBeInTheDocument();
  });

  it("checks a person's answers with the source of each, and a person outside the project once", async () => {
    await openPanel();
    await user.click(screen.getByRole("radio", { name: "Check access" }));
    await user.click(await screen.findByRole("button", { name: /^bob/ }));
    expect(await screen.findByRole("heading", { name: "What bob can do" })).toBeInTheDocument();
    expect(screen.getAllByText((_, el) => el?.textContent === "Denied on doc Pricing for bob").length).toBeGreaterThan(0);

    await user.click(await screen.findByRole("button", { name: /^sam/ }));
    expect(await screen.findAllByText((_, el) => el?.tagName === "P" && el.textContent === "Not found: sam isn't in project Storefront")).toHaveLength(1);
    expect(screen.queryByRole("heading", { name: "Docs" })).not.toBeInTheDocument();
  });
});
