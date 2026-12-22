import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";
import { ContextAwareConfirmation } from "react-confirm";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, it, vi } from "vitest";

import { AutomationDeleteButton } from "@/components/automation/AutomationDeleteButton";
import { AutomationDryRunDialog } from "@/components/automation/AutomationDryRunDialog";
import { AutomationRow } from "@/components/automation/AutomationRow";
import { AutomationSecretsSection } from "@/components/automation/AutomationSecretsSection";
import { AutomationTokenSection } from "@/components/automation/AutomationTokenSection";
import { AutomationVersionDiff } from "@/components/automation/AutomationVersionDiff";
import { AutomationHistoryFooter } from "@/components/automation/AutomationHistoryFooter";
import { NewAutomationDialog } from "@/components/automation/NewAutomationDialog";
import { AutomationHostsSection } from "@/components/automationHost/AutomationHostsSection";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { AutomationKind, AutomationVersionStatus } from "@/enums/Automation";
import { AutomationState, type Automation } from "@/models/Automation";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { expectWriteControls, type WriteControl } from "@/test/gates";
import { asReader } from "@/test/viewer";

const mocks = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock("@/api/client", () => ({ api: { get: mocks.get }, errorMessage: () => "error" }));

const automation: Automation = {
  id: "a1",
  workspace_id: "ws-1",
  name: "Ticket finished",
  description: "",
  kind: AutomationKind.Custom,
  enabled: true,
  subscriptions: [],
  config_schema: {},
  config_values: {},
  scopes: [],
  token_prefix: "ab12",
  host_id: null,
  created_at: "",
  updated_at: "",
};

const version = { id: "v2", automation_id: "a1", sequence: 2, code: "b", pusher_id: "u1", message: "", status: AutomationVersionStatus.Pending, created_at: "" };

const history = { version: 1, created_at: "", name: "", editor_ids: [], via: "", current: false };

const rest = (url: string) => {
  if (url === "/api/automation-secrets") return [{ name: "API_KEY", created_at: "", updated_at: "" }];
  if (url === "/api/automation-hosts") return [{ id: "h1", name: "builder", machine: "m", version: "1", connected: true, last_seen: "", managers: [] }];
  if (url === "/api/team") return { people: [] };
  if (url.startsWith("/api/automations/a1/versions/")) return { version: 1, body: "return true;" };
  return [];
};

const reason = (what: string) => `Your role can't ${what}`;

// What a reader is offered on every automations surface, one row per surface.
const surfaces: { name: string; ui: React.ReactElement; controls: WriteControl[] }[] = [
  { name: "a row", ui: <AutomationRow item={{ automation, state: AutomationState.On, attention: null }} />, controls: [{ role: "switch", name: "Disable Ticket finished", reason: reason("switch automations on or off") }] },
  { name: "Dry run", ui: <AutomationDryRunDialog automationId="a1" />, controls: [{ role: "button", name: "Dry run", reason: reason("dry run automations") }] },
  { name: "New automation", ui: <NewAutomationDialog />, controls: [{ role: "button", name: "New automation", reason: reason("create automations") }] },
  {
    name: "the token",
    ui: <AutomationTokenSection automation={automation} />,
    controls: [
      { role: "button", name: "Revoke", reason: reason("revoke automation tokens") },
      { role: "button", name: "Rotate", reason: reason("rotate automation tokens") },
    ],
  },
  {
    name: "the secrets",
    ui: <AutomationSecretsSection />,
    controls: [
      { role: "button", name: "Add secret", reason: reason("add automation secrets") },
      { role: "button", name: "Replace API_KEY", reason: reason("replace automation secrets") },
      { role: "button", name: "Delete API_KEY", reason: reason("delete automation secrets") },
    ],
  },
  {
    name: "the pending version",
    ui: <AutomationVersionDiff automationId="a1" pending={version} active={null} />,
    controls: [{ role: "button", name: /^Merge/, reason: reason("merge automation versions") }],
  },
  {
    name: "the history",
    ui: (
      <Dialog open>
        <DialogContent>
          <DialogTitle>History</DialogTitle>
          <AutomationHistoryFooter automationId="a1" version={{ ...history, id: "v1", status: AutomationVersionStatus.Inactive }} onDone={() => {}} />
        </DialogContent>
      </Dialog>
    ),
    controls: [{ role: "button", name: /Roll back/, reason: reason("roll back automations") }],
  },
  {
    name: "the hosts",
    ui: <AutomationHostsSection />,
    // Remove sits in the row's menu; AutomationHostMenu.test covers its lock.
    controls: [{ role: "button", name: "Add host", reason: reason("add automations hosts") }],
  },
  { name: "the danger zone", ui: <AutomationDeleteButton automationId="a1" onDeleted={() => {}} />, controls: [{ role: "button", name: "Delete automation", reason: reason("delete automations") }] },
];

beforeEach(() => {
  mocks.get.mockReset();
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

describe.each([
  { who: "a reader", showLocked: false },
  { who: "a reader whose role shows locked actions", showLocked: true },
])("automations for $who", ({ showLocked }) => {
  it.each(surfaces)("$name", async ({ ui, controls }) => {
    mocks.get.mockImplementation(asReader({ showLocked, permissions: [] }, rest));
    render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <ContextAwareConfirmation.ConfirmationRoot />
        <MemoryRouter>{ui}</MemoryRouter>
      </QueryClientProvider>,
    );
    await expectWriteControls(controls, showLocked);
  });
});
