import { expect, it } from "vitest";

import { accountConfirm } from "./accessReview";

const said = (left: { names: string[]; others: number }) =>
  accountConfirm("disable", "Alice", 1, { workspaces: left.names.map((name) => ({ id: name, name })), others: left.others }).message.split("disconnected.")[1];

it("names the workspaces an account leaves without an Owner, and counts those the viewer can't see", () => {
  expect(said({ names: [], others: 0 })).toBe("");
  expect(said({ names: ["Acme"], others: 0 })).toBe(" This leaves Acme without an active Owner.");
  expect(said({ names: ["Acme", "Globex", "Initech"], others: 0 })).toBe(" This leaves Acme, Globex and Initech without an active Owner.");
  expect(said({ names: [], others: 1 })).toBe(" This leaves 1 workspace you can't see without an active Owner.");
  expect(accountConfirm("reactivate", "Alice", 1).message).not.toContain("Owner");
});
