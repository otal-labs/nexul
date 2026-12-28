import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo } from "react";
import { toast } from "sonner";
import { useShallow } from "zustand/react/shallow";

import type { Conversation } from "@nexul/client-core/chat";
import type { PlayRunStats } from "@nexul/client-core/playRunStats";
import { requires } from "@nexul/client-core/requires";
import { isTrailActive, mergeLiveSteps, type TrailState } from "@nexul/client-core/trail";

import { api, errorMessage } from "@/api/client";
import { getWorkspacePlaysKey, useApplicableTicketPlays } from "@/hooks/PlayHooks";
import { useFetchTicket } from "@/hooks/TicketHooks";
import { lanesMoved } from "@/hooks/TicketLaneHooks";
import { invalidateProjectLinks } from "@/hooks/PairingProjectHooks";
import { conversationPlayTarget } from "@/models/Chat";
import { isNeedsLocationRefusal } from "@/models/Pairing";
import { DECISIONS_CHECK_KEY, type PlayType } from "@/models/Play";
import type { QuestionAnswers } from "@/models/Question";
import { isMemoryRead, latestRunOf, type ActivityEntry, type LatestChoices, type RunFrame, type RunPlace, type RunPlayInput, type Trail, type TrailQuestion } from "@/models/Trail";
import { targetKey, usePlayRunStore, type PlayRunStore } from "@/stores/playRunStore";
import { threadTrailBlocks, type ThreadTrailBlocks } from "@/utils/ThreadTrailUtility";
import type { LiveFollower } from "@/lib/live";

export const getTrailsKey = "getTrails";
export const getTrailKey = "getTrail";
export const getActiveTrailsKey = "getActiveTrails";
export const getLatestChoicesKey = "getLatestChoices";
export const getPlayRunsKey = "getPlayRuns";
export const getRunningByWorkspaceKey = "getRunningByWorkspace";

// Each run with only its newest step, which is all a row shows; a thread reads every step with useFetchTrailsWithSteps.
export const useFetchTrails = (targetType: PlayType, targetId: string) =>
  useQuery({
    queryKey: [getTrailsKey, targetType, targetId],
    queryFn: async () =>
      (await api.get<Trail[]>("/api/plays/runs", { params: { target_type: targetType, target_id: targetId, steps: "last" } })).data,
    enabled: targetId !== "",
  });

// Every step of every run, for a thread that places each run's turns; keyed under the list, so what refreshes one refreshes both.
const useFetchTrailsWithSteps = (targetType: PlayType, targetId: string) =>
  useQuery({
    queryKey: [getTrailsKey, targetType, targetId, "steps"],
    queryFn: async () =>
      (await api.get<Trail[]>("/api/plays/runs", { params: { target_type: targetType, target_id: targetId } })).data,
    enabled: targetId !== "",
  });

// How a play's runs went over 7 and 30 days; keyed under its runs so a run's state change refetches it.
export const useFetchPlayRunStats = (workspaceId: string, playId: string) =>
  useQuery({
    queryKey: [getPlayRunsKey, playId, "stats", workspaceId],
    queryFn: async () => (await api.get<PlayRunStats>(`/api/workspaces/${workspaceId}/plays/${playId}/stats`)).data,
  });

export const useFetchTrail = (trailId: string | null) =>
  useQuery({
    queryKey: [getTrailKey, trailId],
    queryFn: async () => (await api.get<Trail>(`/api/plays/runs/${trailId}`)).data,
    enabled: trailId !== null && trailId !== "",
  });

export const useFetchLatestChoices = (playId: string, projectId: string) =>
  useQuery({
    queryKey: [getLatestChoicesKey, playId, projectId],
    queryFn: async () =>
      (await api.get<LatestChoices>("/api/plays/latest-choices", { params: { play_id: playId, project_id: projectId } })).data,
    enabled: playId !== "" && projectId !== "",
  });

// Target id to trail id; waiting holds the subset stopped on a question to the user, started each run's start time,
// queued the targets with a run waiting in the queue, to its queue item id, background the tickets whose thread has
// harness work running past its turn, background_since when that work started, and play_labels the play acting on each.
export interface ActiveTargets {
  active: Record<string, string>;
  waiting: Record<string, string>;
  started: Record<string, string>;
  queued: Record<string, string>;
  background: Record<string, boolean>;
  background_since: Record<string, string>;
  play_labels: Record<string, string>;
}

// One request per project and target type, named by the project so the URL stays one size however big the board.
const useFetchActiveTargets = (targetType: PlayType, projectId: string | undefined) =>
  useQuery({
    queryKey: [getActiveTrailsKey, targetType, projectId],
    queryFn: async (): Promise<ActiveTargets> => {
      const { data } = await api.get<Partial<ActiveTargets>>("/api/plays/runs/active", { params: { target_type: targetType, project_id: projectId } });
      return { active: data.active ?? {}, waiting: data.waiting ?? {}, started: data.started ?? {}, queued: data.queued ?? {}, background: data.background ?? {}, background_since: data.background_since ?? {}, play_labels: data.play_labels ?? {} };
    },
    enabled: !!projectId,
  });

export const useFetchActiveTrails = (projectId: string | undefined) => useFetchActiveTargets("ticket", projectId);

export const useFetchActiveDocTrails = (projectId: string) => useFetchActiveTargets("doc", projectId);

// The workspace switcher's spinners: how many runs are going in each workspace, by workspace id.
export const useFetchRunningByWorkspace = () =>
  useQuery({
    queryKey: [getRunningByWorkspaceKey],
    queryFn: async () => (await api.get<{ workspaces: Record<string, number> }>("/api/plays/runs/running")).data.workspaces,
  });

// Errors render inside the run dialog, so no toast here.
export const useRunPlay = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("plays:run", async ({ playId, input }: { playId: string; input: RunPlayInput }) =>
      (await api.post<Trail>(`/api/plays/${playId}/run`, input)).data),
    onSettled: async (_trail, _error, { input }) => {
      if (input.harness_project_id) await invalidateProjectLinks(client);
    },
    onSuccess: async (trail) => {
      client.setQueryData<Trail[]>([getTrailsKey, trail.target_type, trail.target_id], (old) => [
        trail,
        ...(old ?? []).filter((t) => t.id !== trail.id),
      ]);
      await client.invalidateQueries({ queryKey: [getTrailsKey, trail.target_type, trail.target_id] });
      await client.invalidateQueries({ queryKey: [getActiveTrailsKey] });
      await client.invalidateQueries({ queryKey: [getLatestChoicesKey, trail.play_id, trail.project_id] });
      toast.success(`${trail.play_label} started`);
      if (trail.notice) toast.warning(trail.notice);
    },
  });
};

export const useRunDecisionsCheck = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("plays:run", async (ticketId: string) => (await api.post<Trail>("/api/plays/decisions-check", { ticket_id: ticketId })).data),
    onSuccess: async (trail) => {
      client.setQueryData<Trail[]>([getTrailsKey, trail.target_type, trail.target_id], (old) => [
        trail,
        ...(old ?? []).filter((t) => t.id !== trail.id),
      ]);
      await client.invalidateQueries({ queryKey: [getTrailsKey, trail.target_type, trail.target_id] });
      await client.invalidateQueries({ queryKey: [getActiveTrailsKey] });
      toast.success("Decisions check started");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// The ticket's latest decisions check when it failed and the viewer may run it again; trails come newest first.
export const useMissedDecisionsCheck = (ticketId: string): Trail | undefined => {
  const { data: trails } = useFetchTrails("ticket", ticketId);
  const { data: ticket } = useFetchTicket(ticketId);
  const { data: plays } = useApplicableTicketPlays(ticket);
  const check = plays?.find((p) => p.builtin_key === DECISIONS_CHECK_KEY);
  const latest = check && latestRunOf(trails, check.id);
  const liveState = usePlayRunStore((s) => (latest ? s.frames[latest.id]?.state : undefined));
  if (!latest || (liveState ?? latest.state) !== "failed") return undefined;
  return latest;
};

export const useStopTrail = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("plays:write", async (trailId: string) => (await api.post<Trail>(`/api/plays/runs/${trailId}/stop`)).data),
    onSuccess: async (trail) => {
      client.setQueryData<Trail[]>([getTrailsKey, trail.target_type, trail.target_id], (old) =>
        (old ?? []).map((t) => (t.id === trail.id ? trail : t)),
      );
      await client.invalidateQueries({ queryKey: [getTrailsKey, trail.target_type, trail.target_id] });
      await client.invalidateQueries({ queryKey: [getTrailKey, trail.id] });
      await client.invalidateQueries({ queryKey: [getActiveTrailsKey] });
      toast.success("Run stopped");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// The answer continues the run on the same trail; the live frame then flips the state before the refetch lands.
export const useAnswerTrail = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("plays:write", async ({ trailId, requestId, answers }: { trailId: string; requestId: string; answers: QuestionAnswers }) =>
      (await api.post<Trail>(`/api/plays/runs/${trailId}/answer`, { request_id: requestId, answers })).data),
    onSuccess: async (trail) => {
      client.setQueryData<Trail>([getTrailKey, trail.id], trail);
      await client.invalidateQueries({ queryKey: [getTrailsKey, trail.target_type, trail.target_id] });
      await client.invalidateQueries({ queryKey: [getTrailKey, trail.id] });
      toast.success("Answer sent");
    },
    onError: async (error, { trailId }) => {
      toast.error(errorMessage(error));
      // A refused answer means the page is behind: the run may ask something else by now.
      await client.invalidateQueries({ queryKey: [getTrailKey, trailId] });
      await client.invalidateQueries({ queryKey: [getTrailsKey] });
    },
  });
};

// Continue answers with the trail the message went to: the same run, or a new one when its harness thread was deleted.
export const useContinueTrail = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("plays:write", async ({ trailId, message }: { trailId: string; message: string }) =>
      (await api.post<Trail>(`/api/plays/runs/${trailId}/continue`, { message })).data),
    onSuccess: async (trail, { trailId }) => {
      client.setQueryData<Trail>([getTrailKey, trail.id], trail);
      await client.invalidateQueries({ queryKey: [getTrailsKey, trail.target_type, trail.target_id] });
      await client.invalidateQueries({ queryKey: [getTrailKey, trailId] });
      await client.invalidateQueries({ queryKey: [getActiveTrailsKey] });
      if (trail.id !== trailId) {
        toast.info("Its T3 Code thread is gone, so the play started as a new run");
        return;
      }
      toast.success("Sent to the run");
    },
    onError: (error) => {
      // Starting the play again may need a location, which the form asks for instead.
      if (isNeedsLocationRefusal(error)) return;
      toast.error(errorMessage(error));
    },
  });
};

// A steer goes into the running run between its steps; the trail shows it once the frame or refetch lands.
export const useSteerTrail = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async ({ trailId, message }: { trailId: string; message: string }) =>
      (await api.post<Trail>(`/api/plays/runs/${trailId}/steer`, { message })).data),
    onSuccess: (trail) => {
      client.setQueryData<Trail>([getTrailKey, trail.id], trail);
      toast.success("Sent to the run");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// Its starter lets teammates steer a live run, or stops; the starter or a plays:write holder may turn it off.
export const useSetTeammatesSteer = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("plays:write", async ({ trailId, on }: { trailId: string; on: boolean }) =>
      (await api.patch<Trail>(`/api/plays/runs/${trailId}`, { teammates_steer: on })).data),
    onSuccess: (trail) => client.setQueryData<Trail>([getTrailKey, trail.id], trail),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// Whether a run takes teammates' steers, the live frame winning over the fetched row as for its state.
export const useLiveTeammatesSteer = (trail: Trail | undefined) =>
  usePlayRunStore((s) => (trail && s.frames[trail.id]?.teammates_steer) ?? trail?.teammates_steer ?? false);

// A trail's state as the page should show it: the live frame wins over the fetched row until the refetch lands.
export const useLiveTrailState = (trail: Trail) =>
  usePlayRunStore((s) => s.frames[trail.id]?.state ?? trail.state);

export const useLiveTrailActivity = (trail: Trail) =>
  usePlayRunStore((s) => s.frames[trail.id]?.activity ?? null);

export const useLiveTrailQuestion = (trail: Trail): TrailQuestion | null =>
  usePlayRunStore((s) => s.frames[trail.id]?.question ?? trail.question ?? null);

// A stable empty list, so a trail with no live steps never hands the selector a fresh array per render.
const NO_STEPS: ActivityEntry[] = [];

// Every step of a trail as the page should show it: the fetched list plus the steps the frames carried since.
export const useLiveTrailSteps = (trail: Trail): ActivityEntry[] => {
  const live = usePlayRunStore((s) => s.steps[trail.id] ?? NO_STEPS);
  return useMemo(() => mergeLiveSteps(trail.activity, live), [trail.activity, live]);
};

// A thread's inline runs, each selected by trail id so a frame for another target never re-renders it.
export const useThreadTrailBlocks = (conversation: Conversation): ThreadTrailBlocks => {
  const target = conversationPlayTarget(conversation);
  const { data: fetched } = useFetchTrailsWithSteps(target?.type ?? "ticket", target?.id ?? "");
  const trails = useMemo(() => (fetched ?? []).filter((t) => t.conversation_id === conversation.id), [fetched, conversation.id]);
  const frames = usePlayRunStore(useShallow((s) => trails.map((t) => s.frames[t.id])));
  const steps = usePlayRunStore(useShallow((s) => trails.map((t) => s.steps[t.id] ?? NO_STEPS)));
  return useMemo(
    () =>
      threadTrailBlocks(
        trails.map((t, i) => ({
          trail: t,
          steps: mergeLiveSteps(t.activity, steps[i] ?? NO_STEPS),
          state: frames[i]?.state ?? t.state,
          question: frames[i]?.question ?? t.question ?? null,
        })),
      ),
    [trails, frames, steps],
  );
};

// The one trail occupying the target; the selector returns it as fetched, so only this target's own state flips re-render.
export const useActiveTrail = (targetType: PlayType, targetId: string): Trail | undefined => {
  const { data: trails } = useFetchTrails(targetType, targetId);
  return usePlayRunStore((s) => trails?.find((t) => isTrailActive(s.frames[t.id]?.state ?? t.state)));
};

// Whether a run of the play has finished on the doc, so what the doc holds is notes and no longer the bare list.
export const useNotesDrafted = (docId: string, playId: string | undefined): boolean => {
  const { data: trails } = useFetchTrails("doc", docId);
  return usePlayRunStore((s) => trails?.some((t) => t.play_id === playId && (s.frames[t.id]?.state ?? t.state) === "done") ?? false);
};

// Joins the on-load batch answer with live frames so a start, a question, or an end flips it without a refetch.
const runStateOf = (s: PlayRunStore, targetType: PlayType, targetId: string, known: ActiveTargets | undefined): TrailState | undefined => {
  const trailId = s.activeByTarget[targetKey(targetType, targetId)] ?? known?.active[targetId];
  if (!trailId) return undefined;
  const state = s.frames[trailId]?.state ?? (known?.waiting[targetId] === trailId ? "waiting" : "running");
  return isTrailActive(state) ? state : undefined;
};

// The board passes its own batch answer, so its cards hold no query of their own.
export const useRunState = (targetType: PlayType, targetId: string, known: ActiveTargets | undefined): TrailState | undefined =>
  usePlayRunStore((s) => runStateOf(s, targetType, targetId, known));

// A ticket page's question: no run, a run going, or a run waiting on an answer.
export const useTicketRunState = (projectId: string, ticketId: string): TrailState | undefined =>
  useRunState("ticket", ticketId, useFetchActiveTrails(projectId).data);

// A swimlane header's question: how many of its tickets have a run going, and how many wait on an answer.
export const useTicketRunCounts = (projectId: string | undefined, ticketIds: string[]) => {
  const known = useFetchActiveTrails(projectId).data;
  return usePlayRunStore(
    useShallow((s) => {
      const states = ticketIds.map((id) => runStateOf(s, "ticket", id, known));
      return {
        running: states.filter((state) => state !== undefined && state !== "waiting").length,
        waiting: states.filter((state) => state === "waiting").length,
      };
    }),
  );
};

// The board's Playing filter: which of these tickets have a run going or waiting on an answer.
export const useTicketsWithActiveRun = (projectId: string | undefined, ticketIds: string[]): string[] => {
  const known = useFetchActiveTrails(projectId).data;
  return usePlayRunStore(useShallow((s) => ticketIds.filter((id) => runStateOf(s, "ticket", id, known) !== undefined)));
};

// The board's Needs answer filter: which of these tickets have a run stopped on a question.
export const useTicketsWaitingOnAnswer = (projectId: string | undefined, ticketIds: string[]): string[] => {
  const known = useFetchActiveTrails(projectId).data;
  return usePlayRunStore(useShallow((s) => ticketIds.filter((id) => runStateOf(s, "ticket", id, known) === "waiting")));
};

// The docs overview's question: each listed doc's run, in the order given.
export const useDocRunStates = (projectId: string, docIds: string[]): (TrailState | undefined)[] => {
  const known = useFetchActiveDocTrails(projectId).data;
  return usePlayRunStore(useShallow((s) => docIds.map((id) => runStateOf(s, "doc", id, known))));
};

// The doc list row's question.
export const useDocRunState = (projectId: string, docId: string): TrailState | undefined =>
  useRunState("doc", docId, useFetchActiveDocTrails(projectId).data);

export const trailFollower: LiveFollower = {
  // Activity only moves the store, and a memory read refetches the run too; a state change refetches the run, its target's
  // and its play's runs, its project's active set, the switcher's running counts, and the plays list whose rows read the play's run health.
  "play.run": (run: RunFrame & RunPlace, { client, again }) => {
    const previous = usePlayRunStore.getState().frames[run.trail_id]?.state;
    // The store took this frame the first time and may hold a later one, so a second follow only refetches.
    if (!again) usePlayRunStore.getState().applyFrame(run);
    const sameState = !again && previous === run.state;
    const readMemory = [run.activity, run.changed].some((step) => step && isMemoryRead(step));
    if (sameState && readMemory) return client.invalidateQueries({ queryKey: [getTrailKey, run.trail_id], exact: true });
    if (sameState) return;
    return Promise.all([
      client.invalidateQueries({ queryKey: [getTrailsKey, run.target_type, run.target_id] }),
      client.invalidateQueries({ queryKey: [getTrailKey, run.trail_id], exact: true }),
      client.invalidateQueries({ queryKey: [getActiveTrailsKey, run.target_type, run.project_id], exact: true }),
      client.invalidateQueries({ queryKey: [getPlayRunsKey, run.play_id] }),
      client.invalidateQueries({ queryKey: [getWorkspacePlaysKey, run.workspace_id], exact: true }),
      client.invalidateQueries({ queryKey: [getRunningByWorkspaceKey], exact: true }),
      run.target_type === "ticket" && lanesMoved(client, run.project_id, run.workspace_id),
    ]);
  },
};
