// @vitest-environment node
import { describe, expect, it } from "vitest";

import { episodeFollower } from "@/hooks/EpisodeHooks";
import { followFrame, isStale, seeded } from "@/test/followFrame";

const page = (id: string, endedAt: string | undefined, deploys: { id: string; status: string }[] = [], retro?: string) => ({
  pages: [
    {
      ...(retro && { retrospective_doc_id: retro }),
      episode: { kind: "outage", outage: { id, stack_id: "s-1", started_at: "2026-12-01T10:00:00Z", ...(endedAt && { ended_at: endedAt }) } },
      lines: deploys.map((d) => ({ kind: "deploy", id: d.id, status: d.status, at: "2026-12-01T10:05:00Z", title: "" })),
    },
  ],
  pageParams: [""],
});

const episodes = () =>
  seeded([
    [["getEpisode", "s-1", "o-open"], page("o-open", undefined, [{ id: "d-1", status: "running" }])],
    [["getEpisode", "s-1", "o-closed"], page("o-closed", "2026-12-01T10:30:00Z", [], "doc-retro")],
    [["getEpisode", "s-2", "o-other"], page("o-other", undefined)],
  ]);

const stale = (client: ReturnType<typeof episodes>) => [
  isStale(client, ["getEpisode", "s-1", "o-open"]),
  isStale(client, ["getEpisode", "s-1", "o-closed"]),
  isStale(client, ["getEpisode", "s-2", "o-other"]),
];

describe("the episode follower", () => {
  it("refetches only the episode whose retrospective was trashed", async () => {
    const client = episodes();
    await followFrame(episodeFollower, "doc.trashed", { id: "doc-retro", project_id: "p-1" }, client);
    expect(stale(client)).toEqual([false, true, false]);
  });

  it("refetches only the outage a crash or recovery frame names", async () => {
    const client = episodes();
    await followFrame(episodeFollower, "service.container_recovered", { stack_id: "s-1", outage_id: "o-closed" }, client);
    expect(stale(client)).toEqual([false, true, false]);
  });

  it("refetches an open episode of the deploy's stack when its deploy's status moves, and leaves a closed one", async () => {
    const client = episodes();
    await followFrame(episodeFollower, "deploy.updated", { id: "d-1", status: "failed", stack_id: "s-1" }, client);
    expect(stale(client)).toEqual([true, false, false]);
  });

  it("leaves an open episode alone for a deploy started before it, which its page never lists", async () => {
    const client = episodes();
    await followFrame(episodeFollower, "deploy.updated", { id: "d-started-before", status: "running", stack_id: "s-1", created_at: "2026-12-01T09:50:00Z" }, client);
    expect(stale(client)).toEqual([false, false, false]);
  });

  it("refetches an open episode for a deploy started during it that it does not list yet", async () => {
    const client = episodes();
    await followFrame(episodeFollower, "deploy.updated", { id: "d-new", status: "pending", stack_id: "s-1", created_at: "2026-12-01T10:20:00Z" }, client);
    expect(stale(client)).toEqual([true, false, false]);
  });

  it("leaves every episode alone for a log batch, which keeps the deploy's status", async () => {
    const client = episodes();
    await followFrame(episodeFollower, "deploy.updated", { id: "d-1", status: "running", stack_id: "s-1" }, client);
    expect(stale(client)).toEqual([false, false, false]);
  });
});
