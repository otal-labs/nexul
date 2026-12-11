import type { AxiosError } from "axios";

import { closeSocket, type LiveSocket } from "@nexul/client-core/liveSocket";

import { api, errorMessage } from "@/api/client";
import { logsAddress } from "@/lib/live";
import type { ContainerLogWireLine, LogStatus } from "@/models/ContainerLog";

const FIRST_TAIL = 200;
const RECONNECT_TAIL = 20;
const BASE_BACKOFF_MS = 500;
const MAX_BACKOFF_MS = 30_000;
const JITTER_MS = 250;

// Streams the server refused because no runner is connected; a runner.connected frame reopens them, not a timer.
const parked = new Set<ContainerLogStream>();
export const wakeParkedLogStreams = () => {
  for (const stream of [...parked]) stream.wake();
};

export interface ContainerLogStreamHandlers {
  onLines: (lines: ContainerLogWireLine[]) => void;
  onStatus: (status: LogStatus, reason?: string) => void;
}

// One viewer's tail of one container: the socket's lifetime is the stream's, so close() stops it on the host.
export class ContainerLogStream {
  private socket: WebSocket | null = null;
  private timer: ReturnType<typeof setTimeout> | null = null;
  private attempt = 0;
  private closed = false;
  private newest = "";

  constructor(
    private readonly path: string,
    private readonly handlers: ContainerLogStreamHandlers,
  ) {}

  open() {
    if (this.closed) return;
    // A reconnect replays a small tail; lines at or before the newest one already seen are the overlap.
    const seen = this.newest;
    logsAddress(this.path, seen ? RECONNECT_TAIL : FIRST_TAIL)().then(
      (url) => this.connect(url, seen),
      () => this.retry(undefined),
    );
  }

  private connect(url: string, seen: string) {
    if (this.closed) return;
    let opened = false;
    const ws = new WebSocket(url);
    this.socket = ws;
    ws.onopen = () => {
      opened = true;
      this.attempt = 0;
      this.handlers.onStatus("live");
    };
    ws.onmessage = (ev) => this.receive(String(ev.data), seen);
    ws.onclose = (ev) => {
      this.socket = null;
      if (!opened) {
        void this.explainRefusal();
        return;
      }
      if (ev.code === 1000) {
        this.handlers.onStatus("ended");
        return;
      }
      this.retry(ev.reason || undefined);
    };
  }

  // Reopens a parked stream at once, with a fresh backoff.
  wake() {
    if (!parked.delete(this) || this.closed) return;
    if (this.timer) clearTimeout(this.timer);
    this.timer = null;
    this.attempt = 0;
    this.open();
  }

  close() {
    this.closed = true;
    parked.delete(this);
    if (this.timer) clearTimeout(this.timer);
    this.timer = null;
    const socket = this.socket;
    this.socket = null;
    if (!socket) return;
    // Detach first, or the torn-down socket's close event schedules a reconnect.
    socket.onmessage = null;
    socket.onclose = null;
    closeSocket(socket as unknown as LiveSocket);
  }

  private receive(raw: string, seen: string) {
    try {
      const data = JSON.parse(raw) as { lines?: unknown };
      if (!Array.isArray(data.lines)) throw new Error("frame has no lines");
      const lines = data.lines as ContainerLogWireLine[];
      for (const l of lines) if (l.ts > this.newest) this.newest = l.ts;
      const fresh = seen ? lines.filter((l) => l.ts > seen) : lines;
      if (fresh.length > 0) this.handlers.onLines(fresh);
    } catch {
      console.warn("logs dropped malformed frame", { path: this.path });
    }
  }

  // A refused handshake reaches the socket as a bare close, so the snapshot route says why.
  private async explainRefusal() {
    try {
      await api.get(`/api${this.path}?tail=1`);
    } catch (error) {
      if (this.closed) return;
      const status = (error as AxiosError).response?.status;
      if (status === 403 || status === 404) {
        this.handlers.onStatus("forbidden");
        return;
      }
      if (status === 503) {
        this.park(errorMessage(error));
        return;
      }
      this.retry(errorMessage(error));
      return;
    }
    this.retry(undefined);
  }

  // The frame reaches only people who see the runner's machine, so the longest backoff stays as the fallback.
  private park(reason: string) {
    this.handlers.onStatus("offline", reason);
    parked.add(this);
    this.timer = setTimeout(() => this.wake(), MAX_BACKOFF_MS);
  }

  private retry(reason: string | undefined) {
    if (this.closed) return;
    this.handlers.onStatus("offline", reason);
    const delay = Math.min(MAX_BACKOFF_MS, BASE_BACKOFF_MS * 2 ** this.attempt) + Math.random() * JITTER_MS;
    this.attempt += 1;
    this.timer = setTimeout(() => this.open(), delay);
  }
}
