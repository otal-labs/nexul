import { expect, it, vi } from "vitest";

import { changesBetween, sendChanges } from "@/lib/changes";

const meeting = { title: "Standup", starts_at: "10:00", ends_at: "10:30", invitee_ids: ["u-bob"] };

it("keeps only the fields that differ, and sends fields named together as one", () => {
  expect(changesBetween(meeting, { ...meeting, invitee_ids: ["u-bob"], title: "Retro" })).toEqual({ title: "Retro" });
  expect(changesBetween(meeting, { ...meeting, ends_at: "11:00" }, [["starts_at", "ends_at"]])).toEqual({ starts_at: "10:00", ends_at: "11:00" });
});

it("sends nothing when nothing was edited", async () => {
  const send = vi.fn(async () => "saved");
  expect(await sendChanges(meeting, { ...meeting }, send)).toBeUndefined();
  expect(send).not.toHaveBeenCalled();
});
