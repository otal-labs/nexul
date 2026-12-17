import { describe, expect, it } from "vitest";

import { nextDeployOffset, type DeployPage } from "@nexul/client-core/deployPages";

const page = (ids: number, total: number): DeployPage<number> => ({ items: Array.from({ length: ids }, (_, i) => i), total, last_healthy: null });

describe("nextDeployOffset", () => {
  it("starts the next window after every row loaded so far, and stops once the total is in", () => {
    expect(nextDeployOffset([page(25, 60)])).toBe(25);
    expect(nextDeployOffset([page(25, 60), page(25, 60)])).toBe(50);
    expect(nextDeployOffset([page(25, 60), page(25, 60), page(10, 60)])).toBeUndefined();
    expect(nextDeployOffset([page(0, 0)])).toBeUndefined();
  });

  it("stops at an empty window even when the total says more, so deletes between windows never loop", () => {
    expect(nextDeployOffset([page(25, 60), page(0, 60)])).toBeUndefined();
  });
});
