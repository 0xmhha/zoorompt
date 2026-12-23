import {
  WSClientAuthMessageSchema,
  WSClientResumeMessageSchema,
  WSEventEnvelopeSchema,
  type WSEventEnvelope,
} from "./schemas";

export type WSConnectionState =
  | "idle"
  | "connecting"
  | "authenticating"
  | "connected"
  | "reconnecting"
  | "closed";

export interface WSClientOptions {
  wsUrl: string;
  fetchFreshTicket: () => Promise<string>;
  onEvent: (event: WSEventEnvelope) => void;
  onResyncRequired?: (info: {
    reason: string;
    oldestAvailableSeq: number;
    latestSeq: number;
  }) => void;
  onStateChange?: (state: WSConnectionState) => void;
  onProtocolError?: (reason: string) => void;
  WebSocketImpl?: typeof WebSocket;
}

const MAX_BACKOFF_MS = 10_000;
const BASE_BACKOFF_MS = 500;

/**
 * Authenticated local WebSocket client (D-11, D-18, RT-01).
 * - Sends {"type":"auth","ticket":...} immediately on open (within 2,000 ms server window).
 * - Never puts tickets or session tokens in query strings.
 * - Validates every incoming server event against strict WSEventEnvelopeSchema.
 * - Tracks monotonic seq and sends {"type":"resume","lastSeq":N} after reconnect auth_ok.
 */
export class ZooromptWSClient {
  private readonly opts: WSClientOptions;
  private readonly WSClass: typeof WebSocket;
  private socket: WebSocket | null = null;
  private state: WSConnectionState = "idle";
  private lastSeq = 0;
  private hasAuthedOnce = false;
  private reconnectAttempts = 0;
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private closedByCaller = false;

  constructor(opts: WSClientOptions) {
    this.opts = opts;
    this.WSClass = opts.WebSocketImpl ?? globalThis.WebSocket;
  }

  get currentState(): WSConnectionState {
    return this.state;
  }

  get currentLastSeq(): number {
    return this.lastSeq;
  }

  connect(initialTicket: string): void {
    this.closedByCaller = false;
    this.openWithTicket(initialTicket, false);
  }

  close(): void {
    this.closedByCaller = true;
    if (this.reconnectTimer !== null) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
    if (this.socket) {
      this.socket.onopen = null;
      this.socket.onmessage = null;
      this.socket.onerror = null;
      this.socket.onclose = null;
      try {
        this.socket.close(1000, "client_shutdown");
      } catch {
        // Ignore already-closed socket error.
      }
      this.socket = null;
    }
    this.setState("closed");
  }

  private setState(next: WSConnectionState): void {
    if (this.state !== next) {
      this.state = next;
      this.opts.onStateChange?.(next);
    }
  }

  private openWithTicket(ticket: string, isReconnect: boolean): void {
    this.setState(isReconnect ? "reconnecting" : "connecting");

    const ws = new this.WSClass(this.opts.wsUrl);
    this.socket = ws;

    ws.onopen = () => {
      if (this.socket !== ws) return;
      this.setState("authenticating");
      const authFrame = WSClientAuthMessageSchema.parse({
        type: "auth",
        ticket,
      });
      ws.send(JSON.stringify(authFrame));
    };

    ws.onmessage = (ev: MessageEvent) => {
      if (this.socket !== ws) return;
      const raw = typeof ev.data === "string" ? ev.data : "";
      let parsed: unknown;
      try {
        parsed = JSON.parse(raw);
      } catch {
        this.opts.onProtocolError?.("Malformed non-JSON WebSocket frame");
        return;
      }

      const result = WSEventEnvelopeSchema.safeParse(parsed);
      if (!result.success) {
        this.opts.onProtocolError?.(
          `Schema violation on WS frame: ${result.error.issues[0]?.message ?? "unknown"}`,
        );
        return;
      }

      const event = result.data;
      if (event.seq > this.lastSeq) {
        this.lastSeq = event.seq;
      }

      if (event.type === "auth_ok") {
        this.reconnectAttempts = 0;
        this.setState("connected");
        const shouldResume = this.hasAuthedOnce && this.lastSeq > 0;
        this.hasAuthedOnce = true;
        if (shouldResume) {
          const resumeFrame = WSClientResumeMessageSchema.parse({
            type: "resume",
            lastSeq: this.lastSeq,
          });
          ws.send(JSON.stringify(resumeFrame));
        }
      } else if (event.type === "resync_required") {
        this.opts.onResyncRequired?.(event.payload);
      }

      this.opts.onEvent(event);
    };

    ws.onerror = () => {
      // Close handler manages reconnect schedule deterministically.
    };

    ws.onclose = (ev: CloseEvent) => {
      if (this.socket !== ws) return;
      this.socket = null;
      if (this.closedByCaller) {
        this.setState("closed");
        return;
      }
      if (ev.code === 4401) {
        this.opts.onProtocolError?.("WebSocket auth rejected (4401)");
      }
      this.scheduleReconnect();
    };
  }

  private scheduleReconnect(): void {
    if (this.closedByCaller) return;
    this.setState("reconnecting");
    const delay = Math.min(
      MAX_BACKOFF_MS,
      BASE_BACKOFF_MS * Math.pow(2, this.reconnectAttempts),
    );
    this.reconnectAttempts += 1;
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null;
      if (this.closedByCaller) return;
      void this.opts
        .fetchFreshTicket()
        .then((ticket) => {
          if (!this.closedByCaller) {
            this.openWithTicket(ticket, true);
          }
        })
        .catch(() => {
          this.scheduleReconnect();
        });
    }, delay);
  }
}

export function buildLocalWSUrl(loc: Pick<Location, "protocol" | "host">): string {
  const wsProto = loc.protocol === "https:" ? "wss:" : "ws:";
  return `${wsProto}//${loc.host}/ws`;
}
