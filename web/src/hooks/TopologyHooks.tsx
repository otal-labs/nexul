import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import type { AxiosRequestConfig } from "axios";
import { useEffect } from "react";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { CanvasFrameSchema, type Canvas, type TopologyNode } from "@/models/Topology";
import { useFlowStore } from "@/stores/flowStore";
import { useSessionStore } from "@/stores/sessionStore";
import { useViewAsStore } from "@/stores/viewAsStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import type { LiveFollower } from "@/lib/live";

const getTopologyKey = "getTopology";

const topologyKey = (workspaceId: string) => [getTopologyKey, workspaceId];

class SignInChanged extends Error {}

// Counts the sign-ins and views this tab has had. What one of them drew or read is never sent or shown under the next.
let signIn = 0;
const sameSignIn = async <T,>(answer: Promise<T>): Promise<T> => {
  const asked = signIn;
  const value = await answer;
  if (asked !== signIn) throw new SignInChanged();
  return value;
};

const tell = (error: unknown) => {
  if (!(error instanceof SignInChanged)) toast.error(errorMessage(error));
};

// A workspace's reads and changes go one at a time, so every answer is newer than the one before it.
const lastRequest = new Map<string, Promise<unknown>>();
const inTurn = <T,>(workspaceId: string, request: () => Promise<T>): Promise<T> => {
  const mine = sameSignIn(lastRequest.get(workspaceId) ?? Promise.resolve()).then(request);
  lastRequest.set(workspaceId, mine.catch(() => undefined));
  return mine;
};

// One that still waits for its turn also serves whoever asks for the same meanwhile.
const waitingReads = new Map<string, Promise<Canvas>>();
const waitingSaves = new Map<string, Promise<Canvas>>();
const shared = (waiting: Map<string, Promise<Canvas>>, workspaceId: string, request: () => Promise<Canvas>) => {
  const already = waiting.get(workspaceId);
  if (already) return already;
  const mine = inTurn(workspaceId, () => {
    waiting.delete(workspaceId);
    return request();
  });
  waiting.set(workspaceId, mine);
  return mine;
};

// The store takes a read before the next request is built, not in an effect after it, or a waiting save would miss what it brought.
const readCanvas = async (workspaceId: string) => {
  const { data } = await sameSignIn(api.get<Canvas>("/api/topology", { params: { workspace: workspaceId } }));
  useFlowStore.getState().takeAnswer(data, workspaceId);
  return data;
};

const putCanvas = requires("topology:write", async ({ workspaceId, canvas, options }: { workspaceId: string; canvas: Canvas; options?: AxiosRequestConfig }) =>
  (await api.put<Canvas>("/api/topology", canvas, { params: { workspace: workspaceId }, ...options })).data);

// The raw canvas query of the selected workspace, no flow-store side effect; useFetchTopology feeds the store.
export const useFetchCanvas = () => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  return useQuery({
    queryKey: topologyKey(workspaceId),
    queryFn: () => shared(waitingReads, workspaceId, () => readCanvas(workspaceId)),
    enabled: !!workspaceId,
  });
};

// Pending until the store holds this workspace's canvas, so nothing lays out or saves the previous one's nodes.
export const useFetchTopology = () => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const setCanvas = useFlowStore((s) => s.setCanvas);
  const loadedFor = useFlowStore((s) => s.workspaceId);
  const query = useFetchCanvas();

  // In an effect, not during render: the store is the editable canvas React Flow renders and patches live.
  useEffect(() => {
    if (query.data) setCanvas(query.data, workspaceId);
  }, [query.data, setCanvas, workspaceId]);

  return { ...query, isPending: query.isPending || (!!query.data && loadedFor !== workspaceId) };
};

// Gives the answer to the open canvas, which keeps what was drawn since, and to the query, so reopening the page starts from it.
const takeAnswer = (client: QueryClient, workspaceId: string, canvas: Canvas, sent?: Canvas) => {
  useFlowStore.getState().takeAnswer(canvas, workspaceId, sent);
  client.setQueryData<Canvas>(topologyKey(workspaceId), canvas);
};

const useChangeNodes = <Input,>(change: (input: Input, params: { workspace: string }) => Promise<{ data: Canvas }>) => {
  const client = useQueryClient();
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  return useMutation({
    mutationFn: async (input: Input) => {
      const { data } = await inTurn(workspaceId, () => sameSignIn(change(input, { workspace: workspaceId })));
      takeAnswer(client, workspaceId, data);
    },
    onError: tell,
  });
};

export const useAddTopologyNode = () =>
  useChangeNodes(requires("topology:write", (node: TopologyNode, params) => api.post<Canvas>("/api/topology/nodes", node, { params })));

export const useRemoveTopologyNode = () =>
  useChangeNodes(requires("topology:delete", (nodeId: string, params) => api.delete<Canvas>(`/api/topology/nodes/${nodeId}`, { params })));

// Closing the tab would drop a save that still waits for its turn; the browser finishes a keepalive request by itself.
const sentOnLeaving = new Set<string>();
const sendWaiting = () => {
  for (const workspaceId of waitingSaves.keys()) {
    sentOnLeaving.add(workspaceId);
    const canvas = useFlowStore.getState().toCanvas(workspaceId);
    void putCanvas({ workspaceId, canvas, options: { adapter: "fetch", fetchOptions: { keepalive: true } } }).catch(() => undefined);
  }
};

const SAVES_WAIT_MS = 3_000;

// Before signing out or viewing as somebody else, which drop what still waits.
export const finishTopologySaves = () => Promise.race([Promise.all(lastRequest.values()), new Promise((resolve) => setTimeout(resolve, SAVES_WAIT_MS))]);

const startAgain = () => {
  signIn += 1;
  for (const waiting of [lastRequest, waitingReads, waitingSaves, sentOnLeaving]) waiting.clear();
  useFlowStore.setState(useFlowStore.getInitialState());
};
useSessionStore.subscribe((now, before) => now.token !== before.token && startAgain());
useViewAsStore.subscribe((now, before) => now.target !== before.target && startAgain());

// The server merges auto-managed service nodes back in, so a client save can never delete or rename them. It saves
// to the workspace the store's canvas came from, never one switched to since, and sends the canvas as it is when its turn comes.
export const useSaveTopology = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async () => {
      window.addEventListener("pagehide", sendWaiting);
      const workspaceId = useFlowStore.getState().workspaceId;
      await shared(waitingSaves, workspaceId, async () => {
        // It went out when the page was left, and the page came back: others may have changed the canvas in between.
        if (sentOnLeaving.has(workspaceId)) await readCanvas(workspaceId).then(() => sentOnLeaving.delete(workspaceId));
        // Somebody changed the canvas and that read is behind this save: without it the save would take their change out.
        if (waitingReads.has(workspaceId)) await sameSignIn(readCanvas(workspaceId).catch(() => undefined));
        const sent = useFlowStore.getState().toCanvas(workspaceId);
        const canvas = await sameSignIn(putCanvas({ workspaceId, canvas: sent }));
        takeAnswer(client, workspaceId, canvas, sent);
        return canvas;
      });
    },
    onError: tell,
  });
};

// A frame says a workspace's canvas changed and carries none: each reader's canvas holds only the stacks they may read,
// so an open canvas reads its own again.
export const topologyFollower: LiveFollower = {
  topology: (payload: unknown, { client }) => {
    const parsed = CanvasFrameSchema.safeParse(payload);
    return parsed.success && client.invalidateQueries({ queryKey: topologyKey(parsed.data.workspace_id) });
  },
};
