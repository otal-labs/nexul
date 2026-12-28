import { describe, expect, it } from "vitest";

import pushed from "@nexul/client-core/liveTopics.generated.json";
import { followedTopics as followed } from "@/hooks/useLiveEvents";

// Topics the server pushes that the browser leaves alone on purpose, each with why.
const ignoredTopics: Record<string, string> = {
  "ticket.assignee_changed": "a deprecated alias published beside ticket.developer_changed, which the browser follows",
  "pipeline.gate_waiting": "makes a notice, whose own frame the browser follows; pipeline.run_updated goes with it",
  "pipeline.sent_back": "makes a notice, whose own frame the browser follows; pipeline.run_updated goes with it",
  "stack.on_call_assigned": "makes a notice, whose own frame the browser follows",
  "stack.on_call_empty": "makes a notice, whose own frame the browser follows",
  "stack.on_call_over": "makes a notice, whose own frame the browser follows; the page follows service.container_recovered",
  "stack.crash_notices_lost": "makes a notice, whose own frame the browser follows; the Alerts settings read the channel from the conversation list",
  "stack.database_backup_failed": "makes a notice, whose own frame the browser follows; stack.database_changed goes with it",
  "stack.database_restored": "makes a notice, whose own frame the browser follows; stack.database_changed goes with it",
  "auto_play.limits_updated": "no longer sent now that the daily cap is gone; the topic stays in the published contract",
  "play.queue_resumed": "no longer sent now that the daily cap is gone; the topic stays in the published contract",
};

// The server's audience rules generate liveTopics.generated.json (make live-topics); a topic without a rule reaches
// nobody, so the followers only work while they and the server agree.
describe("the live topic contract", () => {
  it("follows no topic the server never pushes", () => {
    expect([...followed].filter((topic) => !pushed.includes(topic))).toEqual([]);
  });

  it("follows every pushed topic, or lists it as ignored", () => {
    expect(pushed.filter((topic) => !followed.has(topic) && !(topic in ignoredTopics))).toEqual([]);
  });

  it("ignores only topics that are pushed and followed nowhere", () => {
    expect(Object.keys(ignoredTopics).filter((topic) => followed.has(topic) || !pushed.includes(topic))).toEqual([]);
  });
});
