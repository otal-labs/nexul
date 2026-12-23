// @vitest-environment node
import { expect, it } from "vitest";

import { stackDatabaseFollower } from "@/hooks/StackDatabaseHooks";
import { followFrame, isStale, seeded } from "@/test/followFrame";

const databases = () => seeded([[["getStackDatabase", "s-1"], {}], [["getStackDatabase", "s-2"], {}]]);

it("reads every open database again when the instance's backup bucket changes, and one stack's for its own", async () => {
  const client = databases();
  const stale = () => ["s-1", "s-2"].filter((id) => isStale(client, ["getStackDatabase", id]));
  await followFrame(stackDatabaseFollower, "stack.database_changed", { stack_id: "s-1" }, client);
  expect(stale()).toEqual(["s-1"]);
  await followFrame(stackDatabaseFollower, "instance.backup_settings_changed", {}, client);
  expect(stale()).toEqual(["s-1", "s-2"]);
});
