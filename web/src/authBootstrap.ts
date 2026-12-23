/**
 * Single-use #code bootstrap extraction (D-18, RT-01).
 * MUST execute synchronously BEFORE React mounts or any fetch runs so
 * the one-time 256-bit code never lingers in window.location.hash, history,
 * or Referer/error telemetry.
 */
export interface LocationLike {
  hash: string;
  pathname: string;
  search: string;
}

export interface HistoryLike {
  replaceState: (data: unknown, unused: string, url?: string | URL | null) => void;
}

export function extractAndStripAuthCode(
  loc: LocationLike,
  hist: HistoryLike,
): string | null {
  const rawHash = loc.hash ?? "";
  if (!rawHash || rawHash === "#") {
    return null;
  }

  const fragment = rawHash.startsWith("#") ? rawHash.slice(1) : rawHash;
  const params = new URLSearchParams(fragment);
  const code = params.get("code");

  // Always strip the #code fragment immediately via replaceState before any async work.
  if (code !== null) {
    const cleanUrl = `${loc.pathname || "/"}${loc.search || ""}`;
    hist.replaceState(null, "", cleanUrl);
    const trimmed = code.trim();
    return trimmed.length > 0 ? trimmed : null;
  }

  return null;
}
