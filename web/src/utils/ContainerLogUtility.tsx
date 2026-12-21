import { formatLogTimestamp } from "@nexul/client-core/deployLog";

import {
  MAX_LOG_LINES,
  type ContainerLogLine,
  type ContainerLogs,
  type ContainerLogWireLine,
  type LogFilter,
} from "@/models/ContainerLog";

// Output has no levels, so this is a text match (a logfmt or JSON level carries the bare word); stderr is no signal, some programs write all to it.
const ERROR_WORDS = /\b(?:error|fatal|panic|critical)\b/i;
const STACK_TRACE_START = /^\s+at\s|goroutine \d+ \[|Traceback|Exception/;

export const looksLikeError = (text: string): boolean => ERROR_WORDS.test(text) || STACK_TRACE_START.test(text);

export type LogLevelTone = "warning" | "error";

export interface LogLineParts {
  // Leading spaces, as columns: the row indents by them so a wrapped continuation hangs under the message, not the margin.
  indent: number;
  level: string;
  tone: LogLevelTone | undefined;
  rest: string;
}

// A leading level word: .NET's "warn:" and "fail:", "WARN", "[ERROR]".
const LEADING_LEVEL = /^(\[?(?:warn(?:ing)?|err(?:or)?|fail|crit(?:ical)?|fatal|panic|info|dbug|debug|trce|trace)\]?:?)(?=\s|$)/i;
const WARNING_LEVEL = /^\[?warn/i;
const QUIET_LEVEL = /^\[?(?:info|dbug|debug|trce|trace)/i;

export const logLineParts = (text: string): LogLineParts => {
  const body = text.trimStart();
  const indent = text.slice(0, text.length - body.length).replace(/\t/g, "    ").length;
  const level = LEADING_LEVEL.exec(body)?.[1] ?? "";
  const rest = body.slice(level.length);
  if (!level || QUIET_LEVEL.test(level)) return { indent, level, tone: undefined, rest };
  return { indent, level, tone: WARNING_LEVEL.test(level) ? "warning" : "error", rest };
};

// A token too long for its line (a dotted type name, a URL) may break after a dot or slash rather than mid-word.
const LONG_TOKEN = /\S{32,}/;
export const breakableParts = (text: string): string[] => (LONG_TOKEN.test(text) ? text.split(/(?<=[./\\])/) : [text]);

export const filterLogLines = (lines: ContainerLogLine[], filter: LogFilter): ContainerLogLine[] =>
  filter === "errors" ? lines.filter((line) => looksLikeError(line.text)) : lines;

// Numbers new lines after the newest kept one and drops the oldest past the cap; seq never repeats within a view.
export const appendLogLines = (kept: ContainerLogLine[], incoming: ContainerLogWireLine[]): ContainerLogLine[] => {
  if (incoming.length === 0) return kept;
  let seq = (kept.at(-1)?.seq ?? -1) + 1;
  const added = incoming.map((l): ContainerLogLine => ({ seq: seq++, ts: l.ts, stream: l.stream, text: l.line }));
  return [...kept, ...added].slice(-MAX_LOG_LINES);
};

export interface EmptyLogMessage {
  text: string;
  /** The server's own words, kept for a reader who wants them when the text replaced them. */
  detail?: string;
}

const OFFLINE_MACHINE = /no runner is connected on machine "?([^"]+?)"?$/;
const SERVER_PLUMBING = /^(?:logs of [^:]+: )?(?:retryable: )?/;

const offlineMessage = (reason: string | undefined): EmptyLogMessage => {
  if (!reason) return { text: "The runner is offline, so live logs can't be read right now." };
  const machine = OFFLINE_MACHINE.exec(reason)?.[1];
  if (machine) return { text: `The runner on ${machine} is offline, so live logs can't be read right now.`, detail: reason };
  if (reason.includes("did not send the logs")) return { text: "The runner didn't send the logs in time, trying again.", detail: reason };
  const cleaned = reason.replace(SERVER_PLUMBING, "");
  return { text: `Live logs can't be read right now: ${cleaned}`, ...(cleaned !== reason && { detail: reason }) };
};

// What the block says in place of lines: the connection's state while nothing has arrived, else why the filter shows none.
export const emptyLogMessage = ({ lines, status, reason }: ContainerLogs, filter: LogFilter, forbidden: string): EmptyLogMessage => {
  if (status === "forbidden") return { text: reason ?? forbidden };
  if (lines.length > 0 && filter === "errors") return { text: "No error output" };
  if (status === "connecting") return { text: "Connecting…" };
  if (status === "offline") return offlineMessage(reason);
  return { text: "No output yet" };
};

// The daemon's own messages (a container that does not exist) arrive without a timestamp.
export const formatContainerLogTime = (line: ContainerLogLine): string => {
  const ms = Date.parse(line.ts);
  return Number.isNaN(ms) ? "" : formatLogTimestamp(ms);
};

export const containerLogToText = (lines: ContainerLogLine[]): string =>
  lines.map((line) => `${formatContainerLogTime(line)}  ${line.text}`).join("\n");

export const saveTextFile = (filename: string, text: string, type = "text/plain") => {
  const url = URL.createObjectURL(new Blob([text], { type }));
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  a.click();
  // Revoked on the next tick: revoking inside the click handler can cancel the download in some browsers.
  setTimeout(() => URL.revokeObjectURL(url), 0);
};

const CHUNK_LINES = 50;

// Buckets by seq, not by position, so trimming the oldest line or filtering never reshuffles the chunks in between.
export const chunkLogLines = (lines: ContainerLogLine[]): [number, ContainerLogLine[]][] => {
  const chunks = new Map<number, ContainerLogLine[]>();
  for (const line of lines) {
    const bucket = Math.floor(line.seq / CHUNK_LINES);
    const chunk = chunks.get(bucket);
    if (chunk) chunk.push(line);
    if (!chunk) chunks.set(bucket, [line]);
  }
  return [...chunks];
};
