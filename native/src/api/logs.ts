import { socketAddress } from "@nexul/client-core/socketAddress";

import { mintSocketTicket, wsBase } from "@/api/events";
import type { ContainerLogLine } from "@/models/Stack";

export const logsAddress = (host: string, stackId: string, service: string, tail: number) =>
  socketAddress(`${wsBase(host)}/ws/stacks/${stackId}/services/${encodeURIComponent(service)}/logs`, { tail }, mintSocketTicket);

// Every socket message is one batch: {lines: [{ts, stream, line}]}.
export const parseLogFrame = (raw: string): ContainerLogLine[] => {
  const data = JSON.parse(raw) as { lines?: unknown };
  if (!Array.isArray(data.lines)) throw new Error("frame has no lines");
  return data.lines as ContainerLogLine[];
};
