import { hashKey, matchQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import { AppState, type AppStateStatus } from "react-native";

import { cancelBursts } from "@nexul/client-core/afterBurst";
import { createLiveReplay } from "@nexul/client-core/liveReplay";
import { LiveEventsClient, type ServerFrame } from "@nexul/client-core/liveSocket";
import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";

import { liveAddress } from "@/api/events";
import { getMeKey } from "@/hooks/AuthHooks";
import { getMyRoleKey } from "@/hooks/WorkspaceHooks";
import { dropAnswers } from "@/lib/keptAnswers";
import { applyRefresh, liveQueries } from "@/lib/liveQuery";
import type { MeResponse } from "@/models/User";
import { readSessionToken, useSessionStore } from "@/stores/sessionStore";

// Topics that can change what the person named as user_id, or the holders of the role named as role_id, may do.
export const permissionTopics = new Set([
  "workspace.member.added",
  "workspace.member.removed",
  "workspace.member.updated",
  "access.grant.changed",
]);

// Once the viewer's own access moves every open read refetches, so a project taken away turns its open screen revoked.
const isViewersAccessChange = (client: QueryClient, frame: ServerFrame) => {
  if (!permissionTopics.has(frame.topic)) return false;
  const { user_id: userID, role_id: roleID, resource_type: type } = (frame.payload ?? {}) as { user_id?: string; role_id?: string; resource_type?: string };
  if (userID) return userID === client.getQueryData<MeResponse>([getMeKey])?.user.id;
  // A save of the Access page can move any member's projects, so it reaches only that workspace's members.
  if (type === "workspace") return true;
  if (!roleID) return false;
  // A role rule also reaches people who manage the entity; only its holders' access moved.
  return client
    .getQueriesData<MyWorkspaceInfo>({ queryKey: [getMyRoleKey] })
    .some(([, info]) => info?.roles?.some((role) => role.id === roleID));
};

// Each query's definition names the topics that refresh it and how (ADR 0136); a frame reaches exactly those.
export const dispatch = (client: QueryClient, again = false) => (frame: ServerFrame) => {
  if (isViewersAccessChange(client, frame)) {
    // What was kept may be of a project they no longer see; the open reads are kept again as they answer.
    if (!again) dropAnswers(client);
    void client.invalidateQueries();
    return;
  }
  for (const query of liveQueries()) {
    const refresh = query.refreshes[frame.topic];
    if (refresh) applyRefresh(client, query.key, refresh, frame.payload, again);
  }
};

// A burst is followed as one, so each query it touches is read once; the viewer's own access goes last, since it reads
// everything again. A frame that can't be followed never costs the others.
const dispatchBurst = (client: QueryClient, again: boolean, frames: ServerFrame[]) => {
  const own = frames.filter((frame) => isViewersAccessChange(client, frame));
  for (const frame of frames) {
    if (own.includes(frame)) continue;
    try {
      dispatch(client, again)(frame);
    } catch {
      console.warn(`live frame ${frame.topic} could not be followed`);
    }
  }
  if (own[0]) dispatch(client, again)(own[0]);
};

// One socket for the signed-in instance: open while the app is in front, closed in the background.
export const useLiveEvents = () => {
  const client = useQueryClient();
  const host = useSessionStore((s) => (s.signedIn ? s.host : null));

  useEffect(() => {
    if (!host) return;
    let events: LiveEventsClient | null = null;
    const replay = createLiveReplay(client, { hashKey, matchQuery });
    // Each frame is its own task, so a burst is gathered until the tasks already waiting have run.
    let burst: ServerFrame[] = [];
    let flushing: ReturnType<typeof setTimeout> | undefined;
    const gather = (frame: ServerFrame) => {
      burst.push(frame);
      flushing ??= setTimeout(() => {
        const frames = burst;
        burst = [];
        flushing = undefined;
        replay.follow((live, again) => dispatchBurst(live, again, frames));
      }, 0);
    };
    const open = () => {
      const token = readSessionToken();
      if (events || !token) return;
      // Frames sent while it was down are lost, so every open read refetches; the focus manager covers a foreground whose first try works.
      events = new LiveEventsClient(liveAddress(host), { onReconnect: () => replay.follow((live) => live.invalidateQueries()) });
      events.subscribe(gather);
      events.connect();
    };
    const close = () => {
      events?.close();
      events = null;
    };
    const onAppState = (status: AppStateStatus) => {
      if (status === "active") {
        open();
        return;
      }
      close();
    };
    onAppState(AppState.currentState);
    const subscription = AppState.addEventListener("change", onAppState);
    return () => {
      subscription.remove();
      close();
      clearTimeout(flushing);
      replay.stop();
      cancelBursts();
    };
  }, [host, client]);
};
