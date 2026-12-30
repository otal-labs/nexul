import type { EventPayloads } from "@otal-labs/nexul-sdk/events";

import { normalRunOn } from "@nexul/client-core/autoPlayText";
import type { PlayInput, PlayRunHealth, PlayStage, PlayToolset } from "@nexul/client-core/plays";

// An interview play runs on a project's Interview page, which the phone doesn't have; a stack play runs on a stack.
export type PlayType = "ticket" | "doc" | "interview" | "stack";

export interface Play {
  id: string;
  workspace_id: string;
  label: string;
  type: PlayType;
  description: string;
  instructions: string;
  enabled: boolean;
  show_when_stage: PlayStage | null;
  excluded_project_ids: string[];
  repository: "app" | "tests";
  // Absent from an older server, whose plays ask for nothing.
  inputs?: PlayInput[];
  // The Nexul tools its runs get; absent from an older server, which serves every tool.
  toolset?: PlayToolset;
  // How many of its auto plays are switched on; the list sends it only to someone who reads auto plays.
  auto_plays_on?: number;
  builtin_key: string;
}

// A play as a list hands it to one person: can_run is whether its own rules and their roles let them run it.
export interface ListedPlay extends Play {
  can_run: boolean;
}

export interface WorkspacePlay extends ListedPlay, PlayRunHealth {}

// The full replace the play's PATCH takes, so a switch keeps every other field as it is.
export const playRequest = (play: Play, enabled: boolean) => ({
  label: play.label,
  type: play.type,
  description: play.description,
  instructions: play.instructions,
  enabled,
  show_when_stage: play.show_when_stage,
  excluded_project_ids: play.excluded_project_ids,
  repository: play.repository,
});

export type AutoPlay = EventPayloads["auto_play.updated"]["auto_play"];

// The full replace an auto play's PATCH takes; no run_as_me keeps its person.
export const autoPlayRequest = (autoPlay: AutoPlay, enabled: boolean) => ({
  enabled,
  moment: autoPlay.moment,
  moment_stage: autoPlay.moment_stage,
  schedule: autoPlay.schedule,
  conditions: autoPlay.conditions,
  priority: autoPlay.priority,
  once_within_minutes: autoPlay.once_within_minutes,
  run_on: normalRunOn(autoPlay.run_on),
  memory_ids: autoPlay.memory_ids,
  one_at_a_time: autoPlay.one_at_a_time,
  resource: autoPlay.resource,
});

export type PlayQueueItem = EventPayloads["play.queued"];

// One play's loop breaker on one target; tripped, its automatic runs there stop until someone resets it.
export type PlayBreaker = EventPayloads["auto_play.breaker_tripped"];

// Mirrors internal/plays.Queue: a target's auto runs, newest first, and its tripped loop breakers.
export interface PlayQueue {
  items: PlayQueueItem[];
  // Absent from a server older than the loop breaker.
  breakers?: PlayBreaker[];
}

// Waiting to start, as opposed to decided (started, skipped, didn't run, cancelled).
export const isQueued = (item: Pick<PlayQueueItem, "status">) => item.status === "queued" || item.status === "dispatching";

// A run opens on the stack of the tab it was found in: the Board's for a ticket's run, More's for the rest.
export type RunTab = "board" | "more";

export const runRoute = (tab: RunTab, trailId: string) => (tab === "board" ? (`/board/run/${trailId}` as const) : (`/more/runs/${trailId}` as const));

// Stands for the viewer's own run that waits on a target, which its screen finds: the notice names the target, not the run.
export const WAITING_RUN = "waiting";

// Where a run's target opens: a ticket under the Board tab only for whoever has that tab, which is where its runs open too.
export const runTargetRoute = (tab: RunTab, type: PlayType, id: string) => {
  if (type === "ticket" && tab === "board") return `/board/ticket/${id}` as const;
  if (type === "doc") return `/more/docs/${id}` as const;
  if (type === "stack") return `/deploys/stack/${id}` as const;
  return undefined;
};

// The run sheet sits on the root stack, under the URL of the tab it opens from; the stage finds the play in its target's list again.
export const runSheetRoute = (
  tab: RunTab,
  play: { id: string; label: string },
  target: { type: PlayType; id: string; projectId: string; stage: PlayStage | undefined },
) =>
  `/${tab === "board" ? "board" : "more/docs"}/run-play?playId=${play.id}&label=${encodeURIComponent(play.label)}&targetType=${target.type}&targetId=${target.id}&projectId=${target.projectId}&stage=${target.stage ?? ""}` as const;
