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

/**
 * Extracts a single-use bootstrap code from user input that may be either:
 * - a full Bootstrap URL (`http://127.0.0.1:54321/#code=<hex>`)
 * - a hash fragment (`#code=<hex>` or `code=<hex>`)
 * - the raw hex bootstrap code (`<hex>`)
 */
export function parseBootstrapCodeInput(rawInput: string): string | null {
  const trimmed = rawInput.trim();
  if (!trimmed) {
    return null;
  }
  const hashIdx = trimmed.indexOf("#");
  if (hashIdx >= 0) {
    const fragment = trimmed.slice(hashIdx + 1);
    const params = new URLSearchParams(fragment);
    const code = params.get("code")?.trim() ?? "";
    return code.length > 0 ? code : null;
  }
  if (trimmed.toLowerCase().startsWith("code=")) {
    const params = new URLSearchParams(trimmed);
    const code = params.get("code")?.trim() ?? "";
    return code.length > 0 ? code : null;
  }
  if (/^[0-9a-fA-F]{16,}$/.test(trimmed)) {
    return trimmed;
  }
  return null;
}
