import { describe, expect, it } from "vitest";

import { labelFollower } from "@/hooks/LabelHooks";
import { projectFollower } from "@/hooks/ProjectHooks";
import { followFrame, isStale, seeded } from "@/test/followFrame";

const keys = [["getAllLabels", "p-1"], ["getAllLabels", undefined], ["getAllLabels", "p-2"]];
const lists = () => seeded(keys.map((key) => [key, ["backend"]]));
const labelled = (...labels: string[]) => ({ ticket: { id: "t-1", project_id: "p-1", labels } });

describe("the label follower", () => {
  it.each(["ticket.created", "ticket.labels_changed"])("rereads on %s the lists that lack the label, the ticket's project's and everyone's", async (topic) => {
    const client = lists();
    await followFrame(labelFollower, topic, labelled("backend", "urgent"), client);
    expect(keys.map((key) => isStale(client, key))).toEqual([true, true, false]);
  });

  it("asks for nothing when every label is known, so a busy board pays nothing for labelling", async () => {
    const client = lists();
    await followFrame(labelFollower, "ticket.labels_changed", labelled("backend"), client);
    expect(keys.map((key) => isStale(client, key))).toEqual([false, false, false]);
  });
});

describe("a project's settings", () => {
  const settings = () => seeded([[["getProjectImpact", "p-1"], {}], [["getProjectTicketCounts", "p-1"], {}]]);
  const stale = (client: ReturnType<typeof settings>) => [isStale(client, ["getProjectImpact", "p-1"]), isStale(client, ["getProjectTicketCounts", "p-1"])];

  it.each([
    ["ticket.deleted", [true, true]],
    ["ticket.created", [true, true]],
    ["ticket.labels_changed", [false, true]],
    ["doc.trashed", [true, false]],
    ["service.deleted", [true, false]],
  ])("reread their size and their rows' ticket counts on %s only as it changes them", async (topic, expected) => {
    const client = settings();
    await followFrame(projectFollower, topic, {}, client);
    expect(stale(client)).toEqual(expected);
  });
});
