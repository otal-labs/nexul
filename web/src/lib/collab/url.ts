import { socketAddress } from "@nexul/client-core/socketAddress";

import { resolveWSBase } from "@/api/client";
import { mintSocketTicket } from "@/lib/live";

// room is the path below /ws/collab: a doc's id, or notes/<message id> for a note's file.
export const collabAddress = (room: string, mode: "edit" | "view") =>
  socketAddress(import.meta.env.VITE_WS_URL || `${resolveWSBase()}/ws/collab/${room}`, { mode }, mintSocketTicket);
