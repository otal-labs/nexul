import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { Backup, BackupSettings } from "@nexul/client-core/backups";

import { BackupsSection } from "@/components/backups/BackupsSection";

vi.mock("@/hooks/useActionState", async () => (await import("@/test/liveActions")).liveActions);

const mocks = vi.hoisted(() => ({
  get: vi.fn(),
  put: vi.fn(),
  post: vi.fn(),
  delete: vi.fn(),
  errorMessage: vi.fn((err: unknown) => (err as Error).message),
  toast: { success: vi.fn(), error: vi.fn() },
}));

vi.mock("@/api/client", () => ({
  api: { get: mocks.get, put: mocks.put, post: mocks.post, delete: mocks.delete },
  errorMessage: mocks.errorMessage,
}));

vi.mock("sonner", () => ({ toast: mocks.toast }));

const NAME = "nexul-v1.0.0-20260301T020000.db";

const saved: BackupSettings = {
  enabled: true,
  endpoint: "https://s3.example.com",
  region: "",
  bucket: "acme-backups",
  prefix: "nexul/production",
  access_key_id: "AKIAEXAMPLE",
  secret_access_key_set: true,
  keep: 7,
};

const checked: Backup = {
  id: "b1",
  name: NAME,
  status: "completed",
  origin: "schedule",
  size_bytes: 4_200_000,
  started_at: "2026-03-01T02:00:00Z",
  verified_at: "2026-03-01T02:00:05Z",
};

const failed: Backup = { id: "b1", name: NAME, status: "failed", origin: "schedule", size_bytes: 0, started_at: "2026-03-01T02:00:00Z", error: "upload the copy: Access Denied." };

const serve = (settings: BackupSettings, items: Backup[]) =>
  mocks.get.mockImplementation((url: string) =>
    Promise.resolve({ data: url.endsWith("/settings") ? settings : { items, total: items.length, has_more: false } }),
  );

const renderSection = () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <BackupsSection />
      </MemoryRouter>
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  vi.clearAllMocks();
});

describe("BackupsSection", () => {
  it("sends a restore only once the backup's own name is typed back", async () => {
    const user = userEvent.setup();
    serve(saved, [checked]);
    mocks.post.mockResolvedValue({ data: { name: NAME, state: "preparing", at: "2026-03-02T10:00:00Z" } });
    renderSection();

    await user.click(await screen.findByRole("button", { name: `Restore ${NAME}` }));
    const dialog = await screen.findByRole("dialog");
    const confirm = within(dialog).getByRole("button", { name: "Restore this backup" });
    expect(confirm).toBeDisabled();
    await user.type(within(dialog).getByLabelText("Type the backup's name to confirm"), "restore");
    expect(confirm).toBeDisabled();
    expect(mocks.post).not.toHaveBeenCalled();

    await user.clear(within(dialog).getByLabelText("Type the backup's name to confirm"));
    await user.type(within(dialog).getByLabelText("Type the backup's name to confirm"), NAME);
    await user.click(confirm);

    await waitFor(() => expect(mocks.post).toHaveBeenCalledWith("/api/instance/backups/b1/restore", { confirm: NAME }));
  });

  it("keeps the dialog open with the server's reason when a restore is refused", async () => {
    const user = userEvent.setup();
    serve(saved, [checked]);
    mocks.post.mockRejectedValue(new Error("a backup or a restore is already running; wait for it to finish"));
    renderSection();

    await user.click(await screen.findByRole("button", { name: `Restore ${NAME}` }));
    const dialog = await screen.findByRole("dialog");
    await user.type(within(dialog).getByLabelText("Type the backup's name to confirm"), NAME);
    await user.click(within(dialog).getByRole("button", { name: "Restore this backup" }));

    expect(await within(dialog).findByRole("alert")).toHaveTextContent("already running");
  });

  it("checking a bucket in its dialog never saves the schedule still being edited behind it", async () => {
    const user = userEvent.setup();
    serve(saved, [checked]);
    mocks.post.mockResolvedValue({ data: {} });
    mocks.put.mockResolvedValue({ data: { ...saved, keep: 3 } });
    renderSection();
    const keep = await screen.findByLabelText("Keep");
    await user.clear(keep);
    await user.type(keep, "3");

    await user.click(screen.getByRole("button", { name: "Change bucket" }));
    const dialog = await screen.findByRole("dialog");
    await user.click(within(dialog).getByRole("button", { name: "Verify" }));

    expect(await within(dialog).findByRole("button", { name: "Confirm" })).toBeInTheDocument();
    expect(mocks.put).not.toHaveBeenCalled();
  });

  it("closing the bucket dialog drops the key typed in it", async () => {
    const user = userEvent.setup();
    serve(saved, [checked]);
    renderSection();
    await user.click(await screen.findByRole("button", { name: "Change bucket" }));
    await user.type(await screen.findByLabelText("Secret access key"), "s3cret");
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());

    await user.click(screen.getByRole("button", { name: "Change bucket" }));

    expect(await screen.findByLabelText("Secret access key")).toHaveValue("");
  });

  it("offers no restore for a backup that failed, and says why it failed", async () => {
    serve(saved, [failed]);
    renderSection();

    expect(await screen.findByText("upload the copy: Access Denied.")).toBeInTheDocument();
    expect(screen.getByText("Last backup failed")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: `Restore ${NAME}` })).not.toBeInTheDocument();
  });

  it("keeps the nightly switch off and offers no backup until a bucket is saved", async () => {
    serve({ ...saved, enabled: false, endpoint: "", bucket: "", prefix: "", access_key_id: "", secret_access_key_set: false }, []);
    renderSection();

    expect(await screen.findByRole("switch", { name: "Back up every night" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Set up a bucket" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Back up now" })).not.toBeInTheDocument();
  });
});
