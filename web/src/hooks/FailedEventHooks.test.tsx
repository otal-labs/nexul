// @vitest-environment node
import { expect, it } from "vitest";

import { failedEventFollower } from "@/hooks/FailedEventHooks";
import { followFrame, isStale, seeded } from "@/test/followFrame";

it.each(["automation.event_skipped", "instance.failed_events_changed"])("reads the failed events again on %s", async (topic) => {
  const client = seeded([[["getFailedEvents"], {}]]);
  await followFrame(failedEventFollower, topic, { workspace_id: "ws-1", automation_id: "a-1" }, client);
  expect(isStale(client, ["getFailedEvents"])).toBe(true);
});
