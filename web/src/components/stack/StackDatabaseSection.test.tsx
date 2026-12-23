import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ContextAwareConfirmation } from "react-confirm";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { StackDatabaseSection } from "@/components/stack/StackDatabaseSection";
import { type DatabaseDump, dumpState, leftBehind, type StackDatabase } from "@/models/StackDatabase";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { makeStack } from "@/test/makeStack";
import { renderWithClient } from "@/test/renderWithClient";
import { asOwner, asReader } from "@/test/viewer";

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), patch: vi.fn(), _delete: vi.fn() }));

vi.mock("@/api/client", () => ({ api: { get: mocks.get, post: mocks.post, patch: mocks.patch, delete: mocks._delete }, errorMessage: () => "boom" }));

const stack = makeStack({ name: "shop-db", template: "postgres" });

const dump = (over: Partial<DatabaseDump> = {}): DatabaseDump => ({
  id: "d-1", machine: "box", file: "shop-db.sql.gz", in_bucket: false, origin: "schedule", status: "succeeded", size_bytes: 2048,
  started_at: "2026-12-10T03:04:00Z", ...over,
});

const database = (over: Partial<StackDatabase> = {}): StackDatabase => ({
  engine: "postgres", title: "PostgreSQL", name: "app", machine: "box", folder: "stacks/shop-db/dumps", enabled: true, keep: 7, failing: false,
  bucket: false, dumps: [dump()], ...over,
});

describe("StackDatabaseSection", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
    mocks.get.mockImplementation(
      asOwner((url: string) => {
        if (url.endsWith("/database/users")) return { stacks: [{ id: "s-2", name: "shop" }], more: 1 };
        if (url.endsWith("/database/connection")) return { inside: "postgresql://app:pw@postgres:5432/app", network: "shop-db_default", machine: "box" };
        return [];
      }),
    );
    mocks.post.mockResolvedValue({ data: {} });
  });

  it("restores only once the stack's name is typed, naming who it cuts off", async () => {
    const user = userEvent.setup();
    renderWithClient(<StackDatabaseSection stack={stack} database={database()} />);
    await user.click(await screen.findByRole("button", { name: /^Restore the backup/ }));
    const dialog = within(await screen.findByRole("dialog"));
    expect(await dialog.findByText(/shop, 1 more you can't see can go on working/)).toBeInTheDocument();
    const press = dialog.getByRole("button", { name: "Restore" });
    await user.type(dialog.getByLabelText("Type shop-db to confirm"), "shop");
    expect(press).toBeDisabled();
    await user.type(dialog.getByLabelText("Type shop-db to confirm"), "-db");
    await user.click(press);
    await waitFor(() => expect(mocks.post).toHaveBeenCalledWith(`/api/stacks/${stack.id}/database/dumps/d-1/restore`, { confirm: "shop-db" }));
  });

  it("locks what the stack's machine refuses, and still shows the string to whoever may read it", async () => {
    const refused = { effective: [{ action: "stacks:write", allowed: true, source: { sentence: "" } }, { action: "deploys:write", allowed: false, source: { sentence: "No Deploy to on machine box" } }] };
    const get = asReader({ showLocked: true, permissions: ["stacks:read", "stacks:write", "deploys:write"] });
    mocks.get.mockImplementation((url: string) => (url === "/api/permissions/explain" ? Promise.resolve({ data: refused }) : get(url)));
    renderWithClient(<StackDatabaseSection stack={stack} database={database()} />);
    for (const name of ["Back up now", /^Restore the backup/, "Connect an app"]) {
      expect(await screen.findByRole("button", { name })).toHaveAccessibleDescription("No Deploy to on machine box");
    }
    expect(screen.getByRole("switch", { name: "Back up every night" })).toHaveAccessibleDescription("No Deploy to on machine box");
    expect(screen.getByRole("combobox", { name: "Keep" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Show" })).not.toHaveAccessibleDescription();
  });

  it("asks for the connection string on a press alone", async () => {
    const user = userEvent.setup();
    renderWithClient(<StackDatabaseSection stack={stack} database={database()} />);
    const show = await screen.findByRole("button", { name: "Show" });
    expect(mocks.get.mock.calls.flat()).not.toContain(`/api/stacks/${stack.id}/database/connection`);
    await user.click(show);
    expect(await screen.findByText("postgresql://app:pw@postgres:5432/app")).toBeInTheDocument();
  });

  it("says a backup on the database's own machine alone is no safe place", async () => {
    renderWithClient(<StackDatabaseSection stack={stack} database={database()} />);
    expect(await screen.findByText("These backups are on the database's own machine")).toBeInTheDocument();
    expect(dumpState(dump({ bucket_error: "the bucket did not work" }), true)).toMatchObject({ tone: "warning", label: "Only on its machine" });
    expect(dumpState(dump(), true)).toMatchObject({ tone: "warning", detail: "nightly, only on box" });
  });

  it("shows what a restore that broke off left, and removes it only once confirmed", async () => {
    const user = userEvent.setup();
    mocks._delete.mockResolvedValue({ data: {} });
    renderWithClient(
      <>
        <ContextAwareConfirmation.ConfirmationRoot />
        <StackDatabaseSection stack={stack} database={database({ leftovers: [{ name: "nexul_replaced_ab12cd34", bytes: 5 * 1024 * 1024 }] })} />
      </>,
    );
    expect(await screen.findByText("nexul_replaced_ab12cd34")).toBeInTheDocument();
    await user.click(await screen.findByRole("button", { name: "Remove it" }));
    expect(mocks._delete).not.toHaveBeenCalled();
    await user.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Remove" }));
    await waitFor(() => expect(mocks._delete).toHaveBeenCalledWith(`/api/stacks/${stack.id}/database/leftovers/nexul_replaced_ab12cd34`));
  });

  it("counts the good backups a deleted stack leaves", () => {
    const left = leftBehind(database({ dumps: [dump({ in_bucket: true }), dump({ id: "d-2" }), dump({ id: "d-3", status: "failed" })] }));
    expect(left).toContain("2 backups of its database stay for 30 days in stacks/shop-db/dumps");
    expect(left).toContain("in the instance's backup bucket");
    expect(leftBehind(database({ dumps: [] }))).toBe(" Its database has no backup.");
  });
});
