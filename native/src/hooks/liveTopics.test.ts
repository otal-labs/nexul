import { readdirSync, readFileSync } from "node:fs";
import path from "node:path";

import pushed from "@nexul/client-core/liveTopics.generated.json";

import { permissionTopics } from "@/hooks/useLiveEvents";
import { liveQueries } from "@/lib/liveQuery";

// Every module that defines a query, so each definition registers before the topics are read.
const src = path.resolve(__dirname, "..");
const definers = readdirSync(src, { recursive: true, encoding: "utf8" })
  .filter((file) => /\.tsx?$/.test(file) && !/\.test\.tsx?$/.test(file) && !file.startsWith("lib/liveQuery"))
  .filter((file) => readFileSync(path.join(src, file), "utf8").includes("defineQuery("));

// The server's audience rules generate liveTopics.generated.json (make live-topics); a topic without a rule reaches
// nobody, so a query refreshed by one compiles, passes its own test, and stays stale in the app.
describe("the phone's live topics", () => {
  beforeAll(() => {
    for (const file of definers) jest.requireActual(path.join(src, file));
  });

  it("refresh on no topic the server never pushes", () => {
    const named = [...liveQueries()].flatMap((query) => Object.keys(query.refreshes)).concat([...permissionTopics]);
    // play.run is the one frame the server pushes itself, outside the rules (directLiveTopics in server/cmd).
    expect([...new Set(named)].filter((topic) => topic !== "play.run" && !pushed.includes(topic))).toEqual([]);
  });

  it("read every definition", () => {
    // A scan that registered nothing would pass the check above; 100 is far below today's count.
    expect([...liveQueries()].length).toBeGreaterThan(100);
  });
});
