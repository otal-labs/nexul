import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { requires } from "@nexul/client-core/requires";

import { api, requestJSON } from "@/api/client";
import { defineQuery } from "@/lib/liveQuery";
import type { Session } from "@/models/User";
import { clearPushToken } from "@/push/pushToken";
import { readSessionToken, useSessionStore } from "@/stores/sessionStore";

export const getSessionsKey = "getSessions";

const sessionsQuery = defineQuery({
  key: getSessionsKey,
  fetch: () => api.get<{ sessions: Session[] }>("/api/auth/sessions"),
  refreshes: {},
});

export const useListSessions = () => useQuery(sessionsQuery.options());

export const useSignOutSession = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", (id: string) => api.delete(`/api/auth/sessions/${id}`)),
    onSuccess: () => client.invalidateQueries({ queryKey: [getSessionsKey] }),
  });
};

export const useSignOutOtherSessions = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", () => api.delete("/api/auth/sessions/others")),
    onSuccess: () => client.invalidateQueries({ queryKey: [getSessionsKey] }),
  });
};

// Signs this phone out first, so no connection can hold it up, then ends the session on the server with the token it kept.
export const useSignOut = () =>
  useMutation({
    networkMode: "always",
    mutationFn: requires("none", async () => {
      const { host, signOut } = useSessionStore.getState();
      const token = readSessionToken();
      signOut();
      if (!host || !token) return;
      await clearPushToken(host, token);
      await requestJSON(`${host}/api/auth/sessions/current`, { method: "DELETE", token });
    }),
  });
