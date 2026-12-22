import { useQuery } from "@tanstack/react-query";

import { api } from "@/api/client";
import type { ComputerSessions } from "@/models/LiveSession";
import { notViewing } from "@/stores/viewAsStore";

export const getLiveSessionsKey = "getLiveSessions";

// The pairing follower reads it again when a session begins, ends or waits, and when a computer connects or drops.
export const useFetchLiveSessions = () =>
  useQuery({
    queryKey: [getLiveSessionsKey],
    queryFn: async () => (await api.get<{ computers: ComputerSessions[] }>("/api/pairing/sessions")).data.computers,
    enabled: notViewing,
  });
