import { reconnectDelay } from "@nexul/client-core/reconnectDelay";
import type { SocketAddress } from "@nexul/client-core/socketAddress";

// The reconnecting live-events socket both apps hold; each app decides when it is open and how it catches up.
export interface ServerFrame {
  topic: string;
  type: string;
  payload: unknown;
}

export interface LiveSocket {
  onopen: ((ev: unknown) => void) | null;
  onmessage: ((ev: { data: string }) => void) | null;
  onclose: ((ev: unknown) => void) | null;
  onerror: ((ev: unknown) => void) | null;
  send?: (data: string) => void;
  close: () => void;
  readyState?: number;
}

export type LiveEventsHandler = (frame: ServerFrame) => void;

export interface LiveEventsClientOptions {
  wsFactory?: (url: string) => LiveSocket;
  // Fired on each open that follows a drop or a failed try, never a first try that works, and when the server says frames
  // are missing: what was sent meanwhile is lost, so catch up.
  onReconnect?: () => void;
  // Fired whenever the socket drops on its own, before the retry: a server restarting can say how far it has got.
  onDrop?: () => void;
}


export const parseFrame = (raw: string): ServerFrame => {
  const data = JSON.parse(raw) as unknown;
  if (typeof data !== "object" || data === null) throw new Error("frame is not an object");
  const { topic, type, payload } = data as Record<string, unknown>;
  if (typeof topic !== "string" || typeof type !== "string") throw new Error("frame missing topic/type");
  return { topic, type, payload };
};

// WebSocket.CONNECTING, spelled out so the rule reads no global.
const CONNECTING = 0;

export const closeSocket = (socket: LiveSocket) => {
  if (socket.readyState === CONNECTING) {
    // Closing mid-handshake logs a Chrome warning, so let it finish opening, then close.
    socket.onopen = () => socket.close();
    return;
  }
  socket.onopen = null;
  socket.close();
};

export class LiveEventsClient {
  private socket: LiveSocket | null = null;
  private timer: ReturnType<typeof setTimeout> | null = null;
  private attempt = 0;
  private closed = false;
  private missedFrames = false;
  // Counts the tries to connect, so an address that resolves after a reopen opens no second socket.
  private turn = 0;
  private readonly handlers = new Set<LiveEventsHandler>();
  private readonly wsFactory: (url: string) => LiveSocket;
  private readonly onReconnect: (() => void) | undefined;
  private readonly onDrop: (() => void) | undefined;

  // url is fixed, or resolved anew on every connect (a ticket each time; see socketAddress).
  constructor(
    private readonly url: string | SocketAddress,
    opts: LiveEventsClientOptions = {},
  ) {
    this.wsFactory = opts.wsFactory ?? ((u) => new WebSocket(u) as unknown as LiveSocket);
    this.onReconnect = opts.onReconnect;
    this.onDrop = opts.onDrop;
  }

  connect() {
    if (this.closed) return;
    if (typeof this.url === "string") {
      this.open(this.url);
      return;
    }
    const turn = ++this.turn;
    this.url().then(
      (url) => turn === this.turn && this.open(url),
      () => turn === this.turn && this.scheduleReconnect(),
    );
  }

  // Opens a new socket at once in place of the one held, which a changed network or a sleep can leave dead without a close.
  reopen() {
    if (this.closed) return;
    if (this.timer) clearTimeout(this.timer);
    this.timer = null;
    this.letGo();
    this.attempt = 0;
    this.missedFrames = true;
    this.connect();
  }

  private open(url: string) {
    if (this.closed) return;
    const socket = this.wsFactory(url);
    this.socket = socket;
    socket.onopen = () => {
      this.attempt = 0;
      if (this.missedFrames) this.onReconnect?.();
      this.missedFrames = false;
    };
    socket.onmessage = (ev) => this.handleMessage(ev.data);
    // The URL may carry a ticket, so it stays out of the log; a drop is retried, so it warns.
    socket.onerror = () => console.warn("ws connection error");
    socket.onclose = () => {
      this.onDrop?.();
      this.scheduleReconnect();
    };
  }

  subscribe(handler: LiveEventsHandler): () => void {
    this.handlers.add(handler);
    return () => this.handlers.delete(handler);
  }

  close() {
    this.closed = true;
    if (this.timer) clearTimeout(this.timer);
    this.timer = null;
    this.letGo();
    this.handlers.clear();
  }

  private letGo() {
    const socket = this.socket;
    this.socket = null;
    if (!socket) return;
    // Detach handlers before closing, or a torn-down socket's error/close events fire and trigger a reconnect.
    socket.onmessage = null;
    socket.onerror = null;
    socket.onclose = null;
    closeSocket(socket);
  }

  private handleMessage(raw: string) {
    try {
      const frame = parseFrame(raw);
      // The server let go of frames this socket needed (live.missed), so it is caught up as after a reconnect.
      if (frame.type === "missed") {
        this.onReconnect?.();
        return;
      }
      this.handlers.forEach((handler) => handler(frame));
    } catch {
      console.warn("ws dropped malformed frame");
    }
  }

  private scheduleReconnect() {
    if (this.closed) return;
    this.missedFrames = true;
    const delay = reconnectDelay(this.attempt);
    this.attempt += 1;
    this.timer = setTimeout(() => {
      this.timer = null;
      this.connect();
    }, delay);
  }
}
