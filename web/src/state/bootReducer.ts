import type { CapabilitiesDTO } from "../api/schemas";

export type BootState =
  | {
      status: "boot_extract_code";
      hasCode: boolean;
    }
  | {
      status: "exchanging_cookie";
      attempt: number;
    }
  | {
      status: "ws_authenticating";
      wsTicket: string;
      serverVersion: string;
      capabilities: CapabilitiesDTO;
    }
  | {
      status: "ready";
      sessionId: string;
      serverVersion: string;
      capabilities: CapabilitiesDTO;
    }
  | {
      status: "reconnecting";
      sessionId: string;
      serverVersion: string;
      capabilities: CapabilitiesDTO;
      lastSeq: number;
      attempt: number;
    }
  | {
      status: "auth_error";
      code: string;
      message: string;
      recoverable: boolean;
    };

export type BootAction =
  | { type: "START_EXCHANGE" }
  | { type: "RESUME_EXISTING_COOKIE" }
  | {
      type: "EXCHANGE_SUCCEEDED";
      wsTicket: string;
      serverVersion: string;
      capabilities: CapabilitiesDTO;
    }
  | {
      type: "COOKIE_VALID_WS_TICKET";
      wsTicket: string;
      serverVersion: string;
      capabilities: CapabilitiesDTO;
    }
  | { type: "WS_AUTH_OK"; sessionId: string }
  | { type: "WS_DISCONNECTED"; lastSeq: number }
  | { type: "WS_RECONNECTED"; sessionId: string }
  | { type: "AUTH_FAILED"; code: string; message: string; recoverable?: boolean }
  | { type: "ENTER_LOCAL_PREVIEW"; capabilities: CapabilitiesDTO };

export function createInitialBootState(hasCode: boolean): BootState {
  return { status: "boot_extract_code", hasCode };
}

export function bootReducer(state: BootState, action: BootAction): BootState {
  switch (action.type) {
    case "START_EXCHANGE":
      return { status: "exchanging_cookie", attempt: 1 };

    case "RESUME_EXISTING_COOKIE":
      return {
        status: "exchanging_cookie",
        attempt: state.status === "exchanging_cookie" ? state.attempt + 1 : 1,
      };

    case "EXCHANGE_SUCCEEDED":
    case "COOKIE_VALID_WS_TICKET":
      return {
        status: "ws_authenticating",
        wsTicket: action.wsTicket,
        serverVersion: action.serverVersion,
        capabilities: action.capabilities,
      };

    case "WS_AUTH_OK":
      if (state.status === "ws_authenticating") {
        return {
          status: "ready",
          sessionId: action.sessionId,
          serverVersion: state.serverVersion,
          capabilities: state.capabilities,
        };
      }
      if (state.status === "reconnecting") {
        return {
          status: "ready",
          sessionId: action.sessionId,
          serverVersion: state.serverVersion,
          capabilities: state.capabilities,
        };
      }
      return state;

    case "WS_DISCONNECTED":
      if (state.status === "ready") {
        return {
          status: "reconnecting",
          sessionId: state.sessionId,
          serverVersion: state.serverVersion,
          capabilities: state.capabilities,
          lastSeq: action.lastSeq,
          attempt: 1,
        };
      }
      if (state.status === "reconnecting") {
        return {
          ...state,
          lastSeq: action.lastSeq,
          attempt: state.attempt + 1,
        };
      }
      return state;

    case "WS_RECONNECTED":
      if (state.status === "reconnecting") {
        return {
          status: "ready",
          sessionId: action.sessionId,
          serverVersion: state.serverVersion,
          capabilities: state.capabilities,
        };
      }
      return state;

    case "AUTH_FAILED":
      return {
        status: "auth_error",
        code: action.code,
        message: action.message,
        recoverable: action.recoverable ?? true,
      };

    case "ENTER_LOCAL_PREVIEW":
      return {
        status: "ready",
        sessionId: "01JF9Z0000PRV0000000000000",
        serverVersion: "0.1.0-preview",
        capabilities: action.capabilities,
      };

    default: {
      const _exhaustive: never = action;
      return _exhaustive;
    }
  }
}

export function isWorkspaceAuthorized(state: BootState): boolean {
  return state.status === "ready" || state.status === "reconnecting";
}
