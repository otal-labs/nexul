// A gateway or exposure created on trial: removed at the deadline unless a person confirms it (GET /api/dns/trials).
export interface DnsTrial {
  id: string;
  gateway_id?: string;
  exposure_id?: string;
  label: string;
  actor_id?: string;
  state: "pending" | "reverting" | "confirmed" | "reverted" | "failed";
  deadline: string;
  created_at: string;
  // What a failed revert left in place.
  left?: string[];
}

// "1:05" left before the server reverts, never below 0:00.
export const trialCountdown = (ms: number): string => {
  const s = Math.max(0, Math.ceil(ms / 1000));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
};
