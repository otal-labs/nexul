import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { BackupProposal, BackupSettings } from "@nexul/client-core/backups";

import { BackupsSection } from "@/components/backups/BackupsSection";
import { getBackupSettingsKey } from "@/hooks/BackupHooks";

vi.mock("@/hooks/useActionState", async () => (await import("@/test/liveActions")).liveActions);
vi.mock("@/hooks/usePersonNamer", () => ({ usePersonNamer: () => () => "Alice" }));

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), delete: vi.fn(), toast: { success: vi.fn(), error: vi.fn() } }));

vi.mock("@/api/client", () => ({
  api: { get: mocks.get, post: mocks.post, delete: mocks.delete },
  errorMessage: (err: unknown) => (err as Error).message,
}));
vi.mock("sonner", () => ({ toast: mocks.toast }));

const proposal: BackupProposal = {
  id: "p-1",
  endpoint: "https://s3.elsewhere.example.com",
  secret_reference: "op://acme/backups/secret",
  keep: 7,
  proposed_by: "u-alice",
  token_name: "laptop",
  proposed_at: "2026-03-01T02:00:00Z",
  settings_revision: "r-1",
};

const settled: BackupSettings = {
  enabled: true,
  endpoint: "https://s3.example.com",
  region: "",
  bucket: "acme-backups",
  prefix: "nexul/production",
  access_key_id: "AKIAEXAMPLE",
  secret_access_key_set: true,
  keep: 7,
};
const saved: BackupSettings = { ...settled, proposal };

let settings: BackupSettings;
let client: QueryClient;

const renderSection = async () => {
  mocks.get.mockImplementation((url: string) => Promise.resolve({ data: url.endsWith("/settings") ? settings : { items: [], total: 0, has_more: false } }));
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <BackupsSection />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return screen.findByRole("region", { name: "A change waits for your approval" });
};

beforeEach(() => {
  vi.clearAllMocks();
  settings = saved;
});

describe("BackupProposalPanel", () => {
  it("shows each value in full beside the one saved now, and which stay", async () => {
    const panel = await renderSection();

    const row = (name: string) => within(panel).getByRole("rowheader", { name }).closest("tr");
    expect(row("Endpoint")).toHaveTextContent("https://s3.example.comChanges to https://s3.elsewhere.example.com");
    expect(row("Secret access key")).toHaveTextContent("Saved, never shownChanges to op://acme/backups/secret");
    expect(row("Bucket")).toHaveTextContent("acme-backupsStays acme-backups");
    expect(row("Keep")).toHaveTextContent("7Stays 7");
    expect(row("Region")).toHaveTextContent("EmptyStays —Empty");
    expect(panel).toHaveTextContent("Proposed for Alice with the token “laptop”");
  });

  it("marks each space in a changed value, which a wrapped line would hide", async () => {
    settings = { ...saved, proposal: { ...proposal, secret_reference: "op://acme/two  spaces/key" } };
    const panel = await renderSection();

    expect(within(panel).getByText("op://acme/two␣␣spaces/key")).toBeVisible();
  });

  it("asks to read again, and approves nothing, once the proposal is replaced under the pointer", async () => {
    const user = userEvent.setup();
    const panel = await renderSection();
    settings = { ...saved, proposal: { ...proposal, id: "p-2", endpoint: "https://s3.third.example.com" } };
    await client.invalidateQueries({ queryKey: [getBackupSettingsKey] });

    expect(await within(panel).findByText("This changed while you had it open")).toBeVisible();
    expect(within(panel).getByText("https://s3.third.example.com")).toBeVisible();
    expect(within(panel).queryByRole("button", { name: "Approve" })).not.toBeInTheDocument();

    mocks.post.mockResolvedValue({ data: settled });
    await user.click(within(panel).getByRole("button", { name: "I have read it" }));
    await user.click(within(panel).getByRole("button", { name: "Approve" }));
    expect(mocks.post).toHaveBeenCalledWith("/api/instance/backups/proposals/p-2/approve", { settings_revision: "r-1" });
    await waitFor(() => expect(panel).not.toBeInTheDocument());
  });

  it("asks to read a proposal that takes the place of one that went away", async () => {
    await renderSection();
    settings = settled;
    await client.invalidateQueries({ queryKey: [getBackupSettingsKey] });
    await waitFor(() => expect(screen.queryByRole("button", { name: "Approve" })).not.toBeInTheDocument());
    settings = { ...saved, proposal: { ...proposal, id: "p-2" } };
    await client.invalidateQueries({ queryKey: [getBackupSettingsKey] });

    expect(await screen.findByRole("button", { name: "I have read it" })).toBeVisible();
    expect(screen.queryByRole("button", { name: "Approve" })).not.toBeInTheDocument();
  });

  it("offers only Dismiss, and says why, once the proposer lost their access", async () => {
    settings = { ...saved, proposal: { ...proposal, blocked: "the token that proposed this was revoked" } };
    const panel = await renderSection();

    expect(panel).toHaveTextContent("Because the token that proposed this was revoked.");
    expect(within(panel).queryByRole("button", { name: "Approve" })).not.toBeInTheDocument();
    expect(within(panel).getByRole("button", { name: "Dismiss" })).toBeEnabled();
  });

  it("says why an approval was refused and shows what the settings are now", async () => {
    const user = userEvent.setup();
    const panel = await renderSection();
    mocks.post.mockRejectedValue(new Error("the settings changed"));
    settings = { ...saved, bucket: "acme-new", proposal: { ...proposal, settings_revision: "r-2" } };

    await user.click(within(panel).getByRole("button", { name: "Approve" }));

    expect(await within(panel).findAllByText("acme-new")).not.toHaveLength(0);
    expect(mocks.toast.error).toHaveBeenCalledWith("the settings changed");
  });

  it("dismisses the proposal it shows", async () => {
    const user = userEvent.setup();
    const panel = await renderSection();
    mocks.delete.mockResolvedValue({ data: settled });

    await user.click(within(panel).getByRole("button", { name: "Dismiss" }));

    expect(mocks.delete).toHaveBeenCalledWith("/api/instance/backups/proposals/p-1");
    await waitFor(() => expect(panel).not.toBeInTheDocument());
  });
});
