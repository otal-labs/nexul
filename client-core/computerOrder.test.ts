// @vitest-environment node
import { describe, expect, it } from "vitest";

import { agentComputerPick, orderComputers } from "@nexul/client-core/computerOrder";

const c = (id: string, position: number, extra: object = {}) => ({ id, position, ...extra });

describe("orderComputers", () => {
  it("keeps the finished own computers and the shared ones added, by position, own first on a tie", () => {
    const list = [c("shared-in", 0, { shared: { in_order: true } }), c("b", 1), c("a", 0), c("setup", 2, { unfinished: true }), c("shared-out", 3, { shared: {} })];
    expect(orderComputers(list).map((x) => x.id)).toEqual(["a", "shared-in", "b"]);
  });
});

describe("agentComputerPick", () => {
  it("reads a pick that left the list, or none, as the run order", () => {
    const list = [c("a", 0), c("b", 1)];
    expect(agentComputerPick(list, "b")).toBe("b");
    expect(agentComputerPick(list, "gone")).toBe("");
    expect(agentComputerPick(list, undefined)).toBe("");
    expect(agentComputerPick(undefined, "b")).toBe("");
  });
});
