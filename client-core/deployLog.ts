// "" is a line outside any phase (the final "deploy failed: …"); it belongs to whichever phase was last active.
export type DeployPhase = "checkout" | "build" | "deploy" | "";

// One line of GET /api/deploys/{id}/log, oldest first; ts is unix milliseconds.
export interface DeployLogLine {
  seq: number;
  ts: number;
  phase: DeployPhase;
  text: string;
}

// A deploy log line as both apps hold it: seq is the server's insert order, ts the runner's unix milliseconds.
interface LogLine {
  seq: number;
  ts: number;
}

// The newest line a cached log holds; the next batch is fetched as the lines after it.
export const lastLogSeq = (lines: readonly LogLine[]): number => lines.reduce((max, line) => Math.max(max, line.seq), 0);

// The cached log with a fetched batch merged in, in the server's order (time, then seq); a line fetched twice is kept once.
export const appendLogLines = <T extends LogLine>(lines: T[], added: readonly T[]): T[] => {
  const held = new Set(lines.map((line) => line.seq));
  const fresh = added.filter((line) => !held.has(line.seq));
  if (fresh.length === 0) return lines;
  return [...lines, ...fresh].sort((a, b) => a.ts - b.ts || a.seq - b.seq);
};

// Newest deploy by creation time; the API's order is not part of its contract.
export const latestDeploy = <D extends { created_at: string }>(deploys: D[] | undefined): D | undefined =>
  deploys?.reduce<D | undefined>((best, d) => (!best || d.created_at > best.created_at ? d : best), undefined);

const pad = (n: number, width = 2): string => String(n).padStart(width, "0");

// Local wall-clock time at millisecond precision, matching what the operator sees on the runner host.
export const formatLogTimestamp = (ts: number): string => {
  const d = new Date(ts);
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}.${pad(d.getMilliseconds(), 3)}`;
};
