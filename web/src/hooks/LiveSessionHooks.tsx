import { useQuery } from "@tanstack/react-query";

import { api } from "@/api/client";
import type { LiveSessions } from "@/models/LiveSession";
import { notViewing } from "@/stores/viewAsStore";

export const getLiveSessionsKey = "getLiveSessions";

// The pairing follower reads it again when a session begins, ends or waits, and when a computer connects or drops;
// teammates' sessions also when the reader's or a teammate's access may have moved.
export const useFetchLiveSessions = () =>
  useQuery({
    queryKey: [getLiveSessionsKey],
    queryFn: async () => (await api.get<LiveSessions>("/api/pairing/sessions")).data,
    enabled: notViewing,
  });
