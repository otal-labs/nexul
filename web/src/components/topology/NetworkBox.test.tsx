import { describe, expect, it } from "vitest";
import { ServiceStatus, type TopologyNode } from "@/models/Topology";
import { buildNetworkRects, footprintOf } from "@/utils/TopologyLayout";

const makeService = (id: string, position: { x: number; y: number }): TopologyNode => ({
  id,
  type: "service",
  position,
  data: { service_id: id, name: id, status: ServiceStatus.Healthy },
});

describe("buildNetworkRects", () => {
  it("wraps a network's members with room for the label", () => {
    const rects = buildNetworkRects(
      [{ name: "app-net", memberIds: ["api", "db"] }],
      [makeService("api", { x: 100, y: 100 }), makeService("db", { x: 400, y: 100 })],
    );
    const { w, h } = footprintOf(makeService("db", { x: 0, y: 0 }));
    expect(rects).toEqual([{ name: "app-net", x: 76, y: 52, width: 400 + w - 100 + 48, height: h + 48 + 24, count: 2 }]);
  });

  it("skips a network none of whose members are on the canvas", () => {
    expect(buildNetworkRects([{ name: "ghost", memberIds: ["missing"] }], [])).toEqual([]);
  });
});
