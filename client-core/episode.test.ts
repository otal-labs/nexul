// @vitest-environment node
import { describe, expect, it } from "vitest";

import { deployMovesEpisode, type Episode, type EpisodeLine } from "@nexul/client-core/episode";

const outage = { id: "out-1", stack_id: "s-1", service: "web", container: "web-1", started_at: "2026-10-01T10:00:00Z", exit_code: 1, oom: false, restart_count: 0 };
const open: Episode = { kind: "outage", outage };
const deployLine: EpisodeLine = { at: "2026-10-01T10:05:00Z", kind: "deploy", id: "d-1", title: "abc1234", status: "running" };
const page = (episode: Episode, lines: EpisodeLine[] = [deployLine]) => [{ episode, lines }];

describe("deployMovesEpisode", () => {
  it.each([
    ["a listed deploy whose status moved", page(open), { id: "d-1", status: "healthy" }, true],
    ["a listed deploy whose status is the same", page(open), { id: "d-1", status: "running" }, false],
    ["an unlisted deploy started during the episode", page(open), { id: "d-2", status: "pending", created_at: "2026-10-01T10:10:00Z" }, true],
    ["an unlisted deploy started before it", page(open), { id: "d-2", status: "pending", created_at: "2026-10-01T09:00:00Z" }, false],
    ["any deploy once the episode ended", page({ kind: "outage", outage: { ...outage, ended_at: "2026-10-01T11:00:00Z" } }), { id: "d-1", status: "healthy" }, false],
    ["a page not loaded yet", undefined, { id: "d-1", status: "healthy" }, false],
  ])("%s", (_, pages, frame, moves) => {
    expect(deployMovesEpisode(pages, frame)).toBe(moves);
  });
});
