import { expect, it } from "vitest";

import { accountConfirm } from "./accessReview";

const said = (left: { names: string[]; others: number }) =>
  accountConfirm("disable", "Alice", 1, { workspaces: left.names.map((name) => ({ id: name, name })), others: left.others }).message.split("pieces ends.")[1];

it("names the workspaces an account leaves without an Owner, and counts those the viewer can't see", () => {
  expect(said({ names: [], others: 0 })).toBe("");
  expect(said({ names: ["Acme"], others: 0 })).toBe(" This leaves Acme without an active Owner.");
  expect(said({ names: ["Acme", "Globex", "Initech"], others: 0 })).toBe(" This leaves Acme, Globex and Initech without an active Owner.");
  expect(said({ names: [], others: 1 })).toBe(" This leaves 1 workspace you can't see without an active Owner.");
  expect(accountConfirm("reactivate", "Alice", 1).message).not.toContain("Owner");
});

it("names the notification destinations that stop, before anything else that follows", () => {
  const asked = (stopping: Parameters<typeof accountConfirm>[4]) => accountConfirm("disable", "Alice", 1, { workspaces: [], others: 0 }, stopping).message.split("pieces ends.")[1];
  const ops = { id: "d-1", name: "#ops", workspace_id: "w-1", workspace_name: "Acme" };
  expect(asked({ destinations: [], others: 0 })).toBe("");
  expect(asked({ destinations: [ops], others: 0 })).toBe(" This notification destination stops: #ops (Acme).");
  expect(asked({ destinations: [ops, { ...ops, name: "alerts" }], others: 2 })).toBe(" These notification destinations stop: #ops (Acme), alerts (Acme) and 2 you can't see.");
  expect(asked("unread")).toContain("Couldn't check");
  expect(accountConfirm("reactivate", "Alice", 1, undefined, { destinations: [ops], others: 0 }).message).not.toContain("#ops");
});
