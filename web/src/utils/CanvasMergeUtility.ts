import type { Canvas } from "@/models/Topology";

const same = (a: unknown, b: unknown) => a === b || JSON.stringify(a) === JSON.stringify(b);

// What this tab changed since `seen` stays; the rest is as the server has it now.
const pick = <T>(seen: T, mine: T, theirs: T): T => (same(seen, mine) ? theirs : mine);

const mergeList = <T extends { id: string }>(seen: T[], mine: T[], theirs: T[], merge: (seen: T, mine: T, theirs: T) => T): T[] => {
  const before = new Map(seen.map((item) => [item.id, item]));
  const drawn = new Map(mine.map((item) => [item.id, item]));
  const served = new Set(theirs.map((item) => item.id));
  const kept = theirs.flatMap((item) => {
    const was = before.get(item.id);
    const now = drawn.get(item.id);
    if (!was) return [item];
    return now ? [merge(was, now, item)] : [];
  });
  return [...kept, ...mine.filter((item) => !served.has(item.id) && !before.has(item.id))];
};

// The canvas to show when the server answers `theirs` while this tab has changes the answer may not hold: `seen` is what
// the server had when `mine` was last in step with it.
export const mergeCanvas = (seen: Canvas, mine: Canvas, theirs: Canvas): Canvas => {
  const nodes = mergeList(seen.nodes, mine.nodes, theirs.nodes, (was, now, item) =>
    ({ ...item, position: pick(was.position, now.position, item.position), data: pick(was.data, now.data, item.data) }) as typeof item);
  const ids = new Set(nodes.map((node) => node.id));
  return {
    schema_version: 2,
    viewport: pick(seen.viewport, mine.viewport, theirs.viewport),
    layout: pick(seen.layout, mine.layout, theirs.layout),
    nodes,
    // The server refuses the whole canvas for one line whose card is gone.
    edges: mergeList(seen.edges, mine.edges, theirs.edges, pick).filter((edge) => ids.has(edge.source) && ids.has(edge.target)),
  };
};
