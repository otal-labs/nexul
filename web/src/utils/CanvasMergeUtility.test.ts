import { expect, it } from "vitest";

import type { Canvas } from "@/models/Topology";
import { mergeCanvas } from "@/utils/CanvasMergeUtility";

const node = (id: string, x = 0, name = id) => ({ id, type: "external" as const, position: { x, y: 0 }, data: { name, label: "other" as const } });
const line = (id: string) => ({ id, source: "a", target: "b", type: "relation" as const, data: { kind: "depends_on" as const } });
const canvas = (nodes: Canvas["nodes"], edges: Canvas["edges"] = [], rest: Partial<Canvas> = {}): Canvas => ({ schema_version: 2, nodes, edges, ...rest });

const seen = canvas([node("a"), node("b")], [line("old")], { viewport: { x: 0, y: 0, zoom: 1 } });

it.each<[string, Canvas, Canvas, Canvas]>([
  ["takes the server's canvas when nothing was drawn here", seen, canvas([node("b", 5), node("c")]), canvas([node("b", 5), node("c")])],
  ["keeps a card moved here and the name somebody else gave it", canvas([node("a", 9), node("b")], seen.edges), canvas([node("a", 0, "renamed"), node("b", 5)], seen.edges), canvas([node("a", 9, "renamed"), node("b", 5)], seen.edges)],
  ["keeps a line drawn here and one drawn by somebody else", canvas(seen.nodes, [line("old"), line("mine")]), canvas(seen.nodes, [line("old"), line("theirs")]), canvas(seen.nodes, [line("old"), line("theirs"), line("mine")])],
  ["leaves out what was removed here or there", canvas([node("a")], seen.edges), canvas([node("b")], []), canvas([], [])],
  ["keeps the camera moved here", { ...seen, viewport: { x: 3, y: 3, zoom: 2 } }, seen, { ...seen, viewport: { x: 3, y: 3, zoom: 2 } }],
])("%s", (_, mine, theirs, shown) => {
  const server = theirs.viewport ? theirs : { ...theirs, viewport: seen.viewport };
  expect(mergeCanvas(seen, { viewport: seen.viewport, ...mine }, server)).toEqual({ viewport: seen.viewport, ...shown });
});
