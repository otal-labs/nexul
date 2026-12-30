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
beforeAll(() => {
  for (const file of definers) jest.requireActual(path.join(src, file));
});

describe("the phone's live topics", () => {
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

// Everything else is written to the phone's disk (ADR 0612), so a query leaves or joins this list as a decision.
const notKept: Record<string, string> = {
  getAbout: "an upgraded server would still be refused as too old",
  getAccessReview: "read as pages outside its definition, and it lists every account",
  getActiveTickets: "an agent that finished would still stand on its ticket",
  getAttachmentTrace: "a run's raw tool output can hold whatever the tools printed",
  getAutoPlays: "a switch sends the whole row back, so an old one would undo a newer edit",
  getBackupSettings: "names the bucket and its access key",
  getBotwebhooks: "a bot's address is its credential",
  getCalendarFeed: "the feed's address is a credential",
  getDeployLog: "a live log",
  getDnsTrials: "a trial that ended would still ask to be confirmed",
  getDocShareLinks: "a link's address is a credential",
  getEpisode: "read as pages outside its definition",
  getFeedbackBoard: "its public address opens it to whoever holds it",
  getIntakeForm: "its public address opens it to whoever holds it",
  getMailPreference: "its sheet sends the address back with the level, so an old one would undo a newer change",
  getPlayRuns: "a run that ended would still be said to be going, or to wait for an answer",
  getProjectMailAddress: "whoever holds the address files tickets",
  getSecretFindings: "says where a leaked secret sits",
  getSessions: "who is signed in is asked to be true now, and it holds their IP addresses",
  getStackErrors: "holds the DSN that sends errors in, and the raw crash samples",
  getStatusPage: "its public address opens it to whoever holds it",
  getTokenApprovals: "an answered approval would ask again",
  getTrail: "a run's live transcript, with the raw arguments and output of its tools",
  getVoiceOccupancy: "would show a call that has ended",
  getWorkspacePlays: "a switch sends the whole row back, so an old one would undo a newer edit",
  searchWorkspace: "a search, one entry per word typed",
};

test("the queries left off the disk are the ones listed here, each for its reason", () => {
  const off = [...liveQueries()].filter((query) => !query.kept).map((query) => query.key);
  expect(off.sort()).toEqual(Object.keys(notKept).sort());
});
