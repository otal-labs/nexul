import { describe, expect, it } from "vitest";

import { withHeld } from "@/utils/HeldListUtility";

const held = { from: ["read", "write", "deploy"], to: ["read", "write", "delete"] };

describe("withHeld", () => {
  it("is the edited list, in its order, while the server's hasn't moved", () => {
    expect(withHeld(held, ["read", "write", "deploy"])).toEqual(["read", "write", "delete"]);
    expect(withHeld(undefined, ["read"])).toEqual(["read"]);
  });

  it("keeps what a colleague took off meanwhile taken off, and what they added", () => {
    expect(withHeld(held, ["read", "invite"])).toEqual(["read", "delete", "invite"]);
  });

  it("doubles nothing both of them added", () => {
    expect(withHeld(held, ["read", "write", "deploy", "delete"])).toEqual(["read", "write", "delete"]);
  });
});
