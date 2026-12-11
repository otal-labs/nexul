import { requires } from "@nexul/client-core/requires";
import { socketAddress, type MintSocketTicket } from "@nexul/client-core/socketAddress";

import { api } from "@/api/client";

// The phone sends its session token in the header, as on every request, and gets back a ticket for one socket.
export const mintSocketTicket: MintSocketTicket = requires("none", async () => (await api.post<{ ticket: string }>("/api/auth/socket-tickets")).ticket);

export const wsBase = (host: string): string => host.replace(/^http/i, "ws");

// The phone reaches its instance by the host it signed in to; each connect spends a fresh ticket.
export const liveAddress = (host: string) => socketAddress(`${wsBase(host)}/ws/events`, {}, mintSocketTicket);
