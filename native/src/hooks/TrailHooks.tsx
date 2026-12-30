import { useMutation, useQueries, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import type { PlayRunStats } from "@nexul/client-core/playRunStats";
import type { AnswerValue } from "@nexul/client-core/question";
import { requires } from "@nexul/client-core/requires";
import { isTrailActive, mergeLiveSteps, type TrailState } from "@nexul/client-core/trail";

import { api } from "@/api/client";
import { meQuery, useFetchMe } from "@/hooks/AuthHooks";
import { useActionState } from "@/hooks/useActionState";
import { only, type Parts } from "@/lib/keptParts";
import { defineQuery } from "@/lib/liveQuery";
import { ascending } from "@/lib/order";
import { queryClient } from "@/lib/queryClient";
import { shownAtOnce } from "@/lib/shownAtOnce";
import type { PlayType, WorkspacePlay } from "@/models/Play";
import { applyRunFrame, type PlayRun, type PlayRunsPage, type RunFrame, type Trail } from "@/models/Trail";
import { useRunNoticeStore } from "@/stores/runNoticeStore";

export const getTrailsKey = "getTrails";
export const getTrailKey = "getTrail";
export const getPlayRunsKey = "getPlayRuns";
export const getPlayRunStatsKey = "getPlayRunStats";

// The last state each run's frame carried, so one frame answers "did the state move" the same for every query it reaches.
const seenStates = new Map<string, TrailState>();
const verdicts = new WeakMap<RunFrame, boolean>();

// A run's first frame counts as a move, since nothing says what its state was before.
export const runStateChanged = (frame: RunFrame): boolean => {
  const known = verdicts.get(frame);
  if (known !== undefined) return known;
  const changed = seenStates.get(frame.trail_id) !== frame.state;
  seenStates.set(frame.trail_id, frame.state);
  verdicts.set(frame, changed);
  return changed;
};

// A list row keeps only its newest step, which is all it shows.
const patchRow = <T extends Trail>(row: T, frame: RunFrame): T =>
  applyRunFrame(row, frame, frame.activity ? [frame.activity] : row.activity);

// A frame for a run the list holds patches that row alone; a run it doesn't hold yet refetches the list for its order.
const patchTargetRuns = (client: QueryClient, frame: RunFrame) => {
  const queryKey = [getTrailsKey, frame.target_type, frame.target_id];
  const runs = client.getQueryData<Trail[]>(queryKey);
  if (!runs) return;
  if (!runs.some((run) => run.id === frame.trail_id)) return void client.invalidateQueries({ queryKey, exact: true });
  client.setQueryData<Trail[]>(queryKey, runs.map((run) => (run.id === frame.trail_id ? patchRow(run, frame) : run)));
};

// A list shows a step's one line; its detail is the raw arguments or output of a tool, and the inputs are what somebody typed.
const runParts: Parts<Trail> = {
  id: true, notice: true, workspace_id: true, play_id: true, play_label: true, target_type: true, target_id: true, project_id: true, starter_id: true,
  custom_instructions: true, state: true, started_at: true, ended_at: true, last_error: true, question: true, teammates_steer: true, toolset: true, masked: true, usage: true,
  activity: { kind: true, call_id: true, tool: true, summary: true, detail: false, at: true },
  inputs: false,
};

const endedRuns = only<Trail[]>(runParts);

// A ticket's or doc's runs, newest first, each with its newest step.
export const targetRunsQuery = defineQuery({
  key: getTrailsKey,
  fetch: (targetType: PlayType, targetId: string) => api.get<Trail[]>(`/api/plays/runs?target_type=${targetType}&target_id=${targetId}&steps=last`),
  refreshes: { "play.run": { patch: patchTargetRuns } },
  // One still going would be said to be working long after it ended.
  kept: (runs) => endedRuns(runs.filter((run) => !isTrailActive(run.state))),
});

// A waiting notice names the run's target and goes to its starter alone; offline or failing it gives up at once, unretried.
export const fetchOwnWaitingRun = async (targetType: PlayType, targetId: string): Promise<Trail | undefined> => {
  const options = { retry: false, networkMode: "always" } as const;
  const runs = await queryClient.fetchQuery({ ...targetRunsQuery.options(targetType, targetId), ...options });
  const me = await queryClient.ensureQueryData({ ...meQuery.options(), ...options });
  return runs.find((run) => run.starter_id === me.user.id && run.state === "waiting" && run.question && !run.question.answer);
};

export const useFetchTargetRuns = (targetType: PlayType, targetId: string) =>
  useQuery({ ...targetRunsQuery.options(targetType, targetId), enabled: targetId !== "" });

// The run's screen follows its frames alone: each carries the newest step, the state, the question and how it ended.
export const trailQuery = defineQuery({
  key: getTrailKey,
  fetch: (trailId: string) => api.get<Trail>(`/api/plays/runs/${trailId}`),
  refreshes: {
    "play.run": {
      patch: (client, frame) =>
        void client.setQueryData<Trail>([getTrailKey, frame.trail_id], (trail) => trail && applyRunFrame(trail, frame, mergeLiveSteps(trail.activity, [frame.changed, frame.activity].filter((step) => !!step)))),
    },
  },
  kept: false,
});

export const useFetchTrail = (trailId: string | undefined) => useQuery({ ...trailQuery.options(trailId ?? ""), enabled: !!trailId });

// A page keeps its identity unless it holds the run, so a frame re-renders that run's row alone.
const patchPage = (page: PlayRunsPage | undefined, frame: RunFrame): PlayRunsPage | undefined => {
  if (!page?.items.some((run) => run.id === frame.trail_id)) return page;
  return { ...page, items: page.items.map((run) => (run.id === frame.trail_id ? patchRow(run, frame) : run)) };
};

// A state move can take a run into or out of a page (a new run, an answer given), so it refetches that play's pages; a step patches its row.
const patchPlayRuns = (client: QueryClient, frame: RunFrame) => {
  const queryKey = [getPlayRunsKey, frame.play_id];
  if (runStateChanged(frame)) return void client.invalidateQueries({ queryKey });
  client.setQueriesData<PlayRunsPage>({ queryKey }, (page) => patchPage(page, frame));
};

// One play's runs on every target, newest first, or only those waiting on an answer, oldest first.
const playRunsQuery = defineQuery({
  key: getPlayRunsKey,
  fetch: (playId: string, waiting: boolean, limit: number) =>
    api.get<PlayRunsPage>(`/api/plays/runs?play_id=${playId}&limit=${limit}${waiting ? "&state=waiting" : ""}`),
  refreshes: { "play.run": { patch: patchPlayRuns } },
  kept: false,
});

// A longer page keeps the rows it already shows while it is on its way.
export const useFetchPlayRuns = (playId: string, waiting: boolean, limit: number) =>
  useQuery({
    ...playRunsQuery.options(playId, waiting, limit),
    enabled: playId !== "",
    placeholderData: (page, query) => (query?.queryKey[1] === playId ? page : undefined),
  });

// A state move can add a run or settle one, so it refetches the play's figures; a step leaves them be.
const playRunStatsQuery = defineQuery({
  key: getPlayRunStatsKey,
  fetch: (workspaceId: string, playId: string) =>
    api.get<PlayRunStats>(`/api/workspaces/${encodeURIComponent(workspaceId)}/plays/${encodeURIComponent(playId)}/stats`),
  refreshes: {
    "play.run": {
      patch: (client, frame) => {
        if (runStateChanged(frame)) void client.invalidateQueries({ queryKey: [getPlayRunStatsKey, frame.workspace_id, frame.play_id], exact: true });
      },
    },
  },
});

export const useFetchPlayRunStats = (workspaceId: string, playId: string) => useQuery(playRunStatsQuery.options(workspaceId, playId));

// shortcut: a running run older than the newest 20 of its play is left out; a workspace-wide active-runs route would lift it.
const NOW_PAGE = 20;

const byNewest = (a: PlayRun, b: PlayRun) => ascending(b.started_at, a.started_at);

// What runs across the workspace now: each busy play's newest runs and those waiting on an answer, only the ones still going.
export const useNowRuns = (plays: WorkspacePlay[]) =>
  useQueries({
    queries: plays.flatMap((play) => [
      ...(play.running > 0 ? [playRunsQuery.options(play.id, false, NOW_PAGE)] : []),
      ...(play.waiting > 0 ? [playRunsQuery.options(play.id, true, NOW_PAGE)] : []),
    ]),
    combine: (results) => {
      const runs = new Map<string, PlayRun>();
      results.forEach((result) => result.data?.items.forEach((run) => isTrailActive(run.state) && runs.set(run.id, run)));
      return { runs: [...runs.values()].sort(byNewest), isPending: results.some((result) => result.isPending) };
    },
  });

// What the bar's mark says: how many runs are going, and how many of the viewer's own wait for an answer.
export const useNowCounts = (plays: WorkspacePlay[]) => {
  const { data: me } = useFetchMe(true);
  const waiting = useQueries({
    queries: plays.filter((play) => play.waiting > 0).map((play) => playRunsQuery.options(play.id, true, NOW_PAGE)),
    combine: (results) => results.reduce((n, result) => n + (result.data?.items.filter((run) => run.state === "waiting" && run.starter_id === me?.user.id).length ?? 0), 0),
  });
  return { running: plays.reduce((n, play) => n + play.running, 0), waiting };
};

// The run's starter, or a plays:write holder, may answer, stop or continue it; anyone else reads it.
export const useCanActOnRun = (trail: Pick<Trail, "starter_id" | "project_id">): boolean => {
  const { data: me } = useFetchMe(true);
  const canWrite = useActionState({ permission: "plays:write", projectId: trail.project_id }).state === "live";
  return trail.starter_id === me?.user.id || canWrite;
};

// What the run's own record and its target's list hold after a write that answers with the run.
const settleRun = (client: QueryClient, trail: Trail) => {
  client.setQueryData([getTrailKey, trail.id], trail);
  return client.invalidateQueries({ queryKey: [getTrailsKey, trail.target_type, trail.target_id], exact: true });
};

export interface RunPlayInput {
  target_type: PlayType;
  target_id: string;
  custom_instructions: string;
  // By input name, as text; the server checks each against its type.
  inputs?: Record<string, string>;
  // The failed deploy a stack run looks into; its log goes with the run.
  deploy_id?: string;
}

// Left without a computer, provider or model, the run goes to the starter's first ready computer with their defaults.
export const useRunPlay = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("plays:run", ({ playId, input }: { playId: string; input: RunPlayInput }) =>
      api.post<Trail>(`/api/plays/${playId}/run`, { ...input, memory_ids: [], model_options: [] }),
    ),
    onSuccess: (trail) => {
      if (trail.notice) useRunNoticeStore.getState().note(trail.id, trail.notice);
      return settleRun(client, trail);
    },
  });
};

export const useStopRun = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("plays:write", (trailId: string) => api.post<Trail>(`/api/plays/runs/${trailId}/stop`)),
    onSuccess: (trail) => settleRun(client, trail),
  });
};

export const useAnswerRun = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("plays:write", ({ trailId, requestId, answers }: { trailId: string; requestId: string; answers: Record<string, AnswerValue> }) =>
      api.post<Trail>(`/api/plays/runs/${trailId}/answer`, { request_id: requestId, answers }),
    ),
    onSuccess: (trail) => settleRun(client, trail),
    // A refused answer means the screen is behind: the run may ask something else by now.
    onError: (_, { trailId }) => client.invalidateQueries({ queryKey: [getTrailKey, trailId] }),
  });
};

// A steer goes into the running run between its steps; the run's frame brings it into the transcript.
export const useSteerRun = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", ({ trailId, message }: { trailId: string; message: string }) =>
      api.post<Trail>(`/api/plays/runs/${trailId}/steer`, { message }),
    ),
    onSuccess: (trail) => settleRun(client, trail),
  });
};

// Its starter lets teammates steer a running run, or stops; the starter or a plays:write holder may turn it off.
export const useSetTeammatesSteer = (trailId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("plays:write", (on: boolean) => api.patch<Trail>(`/api/plays/runs/${trailId}`, { teammates_steer: on })),
    ...shownAtOnce(client, [getTrailKey, trailId], (trail: Trail, on: boolean) => ({ ...trail, teammates_steer: on })),
    onSuccess: (trail) => settleRun(client, trail),
  });
};

// Answers with the run the message went to: the same one, or a new run when its T3 Code thread was deleted.
export const useContinueRun = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("plays:write", ({ trailId, message }: { trailId: string; message: string }) =>
      api.post<Trail>(`/api/plays/runs/${trailId}/continue`, { message }),
    ),
    onSuccess: (trail) => settleRun(client, trail),
  });
};
