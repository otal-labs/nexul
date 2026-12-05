import { expect } from "playwright/test";
import { afterAll, describe, it } from "vitest";

import { E2E_WORKSPACE_PATH } from "../helpers";
import { authedPage, closeBrowser } from "./browser";

afterAll(closeBrowser);

describe("board / tickets (web)", () => {
  it("creates a ticket from the board", async () => {
    const title = `e2e-ticket-${Date.now()}`;
    const page = await authedPage(`${E2E_WORKSPACE_PATH}/board`);
    await page.waitForLoadState("networkidle");

    // Ticket creation is per-status-column ("New ticket in {status}"), not one page-level button; the seeded board's first column is Backlog.
    await page.getByRole("button", { name: "New ticket in Backlog" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel(/title/i).fill(title);
    await dialog.getByRole("button", { name: /create/i }).click();

    await expect(page.getByText(title)).toBeVisible();
  });
});
