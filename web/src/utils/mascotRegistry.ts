/**
 * Zoo Mascot Registry, Sanitizer & Persistence Helpers (S1B-FE-ZooMascot).
 *
 * Security & CSP Invariants (N-10):
 * - Zero external image/GIF URLs; pure inline vector silhouettes (`viewBox="0 0 40 24"`).
 * - Strict SVG `<path d="...">` grammar allow-list (`SAFE_SVG_PATH_RE`) blocking
 *   quotes, angle brackets, colons, URLs, event handlers, and script payloads.
 */

export type BuiltinMascotId =
  | "lion-cub"
  | "rabbit"
  | "corgi"
  | "horse"
  | "tiger-cub";

export type MascotSelectionId = BuiltinMascotId | "custom" | "off";

export type MascotPace = "idle" | "active" | "turbo";

export interface MascotSvgGeometry {
  bodyPath: string;
  legFrontPath?: string;
  legBackPath?: string;
  tailPath?: string;
  detailPath?: string;
}

export interface MascotPreset {
  id: BuiltinMascotId;
  nameKo: string;
  nameEn: string;
  tagline: string;
  geometry: MascotSvgGeometry;
}

export interface CustomMascotConfig {
  name: string;
  bodyPath: string;
  legFrontPath?: string;
  legBackPath?: string;
  tailPath?: string;
}

export interface StoredMascotPreference {
  selection: MascotSelectionId;
  custom: CustomMascotConfig | null;
}

export const DEFAULT_MASCOT_ID: BuiltinMascotId = "lion-cub";

export const MASCOT_STORAGE_KEY = "zoorompt_mascot_v1";

/**
 * 5 built-in running animal silhouettes in `viewBox="0 0 40 24"` (facing right).
 * Joint coordinates align with CSS keyframe pivot origins:
 * - tail: (10, 13)
 * - leg-back: (14, 16)
 * - body: (20, 14)
 * - leg-front: (24, 16)
 */
export const BUILTIN_MASCOTS: readonly MascotPreset[] = [
  {
    id: "lion-cub",
    nameKo: "아기 사자",
    nameEn: "Baby Lion",
    tagline: "기본 마스코트 · zoorompt의 용감한 아기 사자",
    geometry: {
      bodyPath:
        "M 11.2 11.2 C 14.6 9.8 18.8 9.8 22.0 9.5 C 21.6 6.8 23.6 4.8 25.8 5.2 C 26.2 3.2 28.8 3.0 29.6 4.8 C 31.8 4.6 33.8 6.2 34.2 8.2 C 36.4 8.6 37.4 10.0 37.0 11.4 C 36.6 12.6 35.0 13.0 33.6 12.9 C 33.1 15.0 30.9 16.4 28.5 16.0 C 26.8 16.4 25.2 15.8 24.4 15.4 C 21.2 16.5 15.4 16.5 11.6 15.4 C 9.9 14.8 9.7 12.0 11.2 11.2 Z M 30.8 8.8 A 0.8 0.8 0 1 0 32.4 8.8 A 0.8 0.8 0 1 0 30.8 8.8 Z",
      detailPath:
        "M 23.2 4.8 C 24.0 3.0 26.3 3.0 26.9 4.8 C 25.0 5.5 23.3 7.3 22.8 9.8 C 21.3 8.3 21.7 5.9 23.2 4.8 Z",
      tailPath:
        "M 11.2 12.2 C 9.0 11.4 7.8 9.8 7.4 7.6 C 7.9 6.7 7.8 5.4 6.9 4.7 C 5.9 3.9 4.5 4.5 4.6 5.8 C 4.6 6.9 5.5 7.6 6.3 7.9 C 6.9 10.2 8.7 12.2 11.0 13.4 Z",
      legFrontPath:
        "M 22.8 15.0 L 25.8 14.8 L 29.4 20.0 C 30.3 20.2 30.6 21.3 29.7 21.7 L 27.1 21.7 C 26.4 21.7 26.0 21.1 25.7 20.3 L 22.8 16.0 Z",
      legBackPath:
        "M 12.6 14.8 L 15.8 15.0 L 13.6 19.0 L 11.4 21.5 C 10.9 22.0 9.0 21.9 8.7 21.2 C 8.4 20.6 9.0 19.9 9.9 19.8 L 11.6 17.8 L 12.4 15.6 Z",
    },
  },
  {
    id: "rabbit",
    nameKo: "아기 토끼",
    nameEn: "Baby Rabbit",
    tagline: "긴 귀를 펄럭이며 빠르게 깡충 뛰는 토끼",
    geometry: {
      bodyPath:
        "M 11.2 13.2 C 11.5 9.6 16.6 8.4 22.0 9.4 C 23.2 8.8 24.4 8.2 25.5 7.6 C 22.8 5.4 20.4 3.4 21.0 2.2 C 21.6 1.2 24.3 2.2 27.5 5.8 C 28.2 6.4 28.8 6.8 29.5 6.8 C 32.6 6.8 35.2 8.6 35.4 10.8 C 35.5 12.6 33.6 13.9 30.9 13.9 C 29.4 13.9 27.8 14.8 26.4 15.6 C 23.2 17.0 15.8 17.0 12.2 15.8 C 11.2 15.3 11.0 14.2 11.2 13.2 Z M 30.5 9.4 A 0.8 0.8 0 1 0 32.1 9.4 A 0.8 0.8 0 1 0 30.5 9.4 Z",
      detailPath:
        "M 25.9 6.8 C 24.1 3.8 23.3 1.8 24.3 1.4 C 25.3 1.0 27.5 3.2 29.1 6.6 Z",
      tailPath:
        "M 7.6 13.0 A 2.2 2.2 0 1 0 12.0 13.0 A 2.2 2.2 0 1 0 7.6 13.0 Z",
      legFrontPath:
        "M 23.2 15.0 L 25.8 14.8 L 29.6 19.4 C 30.2 19.8 30.1 20.8 29.3 21.0 L 27.1 20.8 L 23.2 16.0 Z",
      legBackPath:
        "M 12.6 14.8 L 16.4 15.2 L 14.8 19.4 L 17.2 20.4 C 18.0 20.7 17.8 21.7 16.8 21.7 L 10.4 21.7 C 9.6 21.7 9.4 20.7 10.2 20.3 L 12.4 19.2 L 12.4 15.8 Z",
    },
  },
  {
    id: "corgi",
    nameKo: "웰시 코기",
    nameEn: "Corgi",
    tagline: "Colab 오마주 · 짧은 다리로 힘차게 달리는 코기",
    geometry: {
      bodyPath:
        "M 10.2 11.6 C 13.5 10.0 20.8 10.0 25.2 9.6 L 26.0 4.2 C 26.2 3.0 27.4 3.0 28.2 4.2 L 29.6 6.8 C 30.6 6.8 31.6 7.2 32.4 8.0 L 36.5 8.8 C 37.5 9.0 37.7 10.2 37.1 11.0 C 36.3 11.9 34.3 12.2 32.5 12.0 C 32.0 14.4 30.1 16.4 27.4 16.8 C 22.4 17.2 14.0 17.0 10.6 16.0 C 9.1 15.4 8.9 12.4 10.2 11.6 Z M 31.1 8.8 A 0.75 0.75 0 1 0 32.6 8.8 A 0.75 0.75 0 1 0 31.1 8.8 Z",
      detailPath:
        "M 29.0 6.8 L 30.4 3.4 C 30.8 2.5 31.8 2.7 32.0 3.8 L 32.0 7.6 Z",
      tailPath:
        "M 10.4 12.6 C 8.5 12.2 7.3 10.6 7.8 9.3 C 8.3 8.2 9.9 8.7 10.8 10.8 Z",
      legFrontPath:
        "M 23.0 15.4 L 25.8 15.4 L 28.6 20.2 C 29.2 20.5 29.0 21.5 28.1 21.5 L 25.7 21.5 L 23.0 16.6 Z",
      legBackPath:
        "M 12.2 15.2 L 15.6 15.5 L 12.8 20.5 C 12.4 21.4 10.5 21.6 10.1 20.8 C 9.8 20.2 10.3 19.5 11.0 19.2 L 12.2 16.0 Z",
    },
  },
  {
    id: "horse",
    nameKo: "조랑말",
    nameEn: "Pony",
    tagline: "갈기를 날리며 시원하게 질주하는 조랑말",
    geometry: {
      bodyPath:
        "M 11.6 10.4 C 15.0 9.2 20.6 9.6 24.0 8.8 C 25.8 6.8 27.5 4.5 29.0 3.4 L 29.6 1.8 L 31.0 3.4 C 32.5 4.0 34.7 5.6 36.7 6.8 C 37.5 7.3 37.5 8.6 36.5 9.1 C 35.3 9.7 33.3 9.2 31.7 8.4 C 30.4 10.4 28.9 13.0 27.0 15.0 C 22.8 16.0 16.2 15.8 12.0 14.8 C 10.3 14.2 10.1 11.2 11.6 10.4 Z M 31.3 5.4 A 0.65 0.65 0 1 0 32.6 5.4 A 0.65 0.65 0 1 0 31.3 5.4 Z",
      detailPath:
        "M 29.0 3.2 C 26.4 3.0 23.6 4.4 21.6 6.6 C 23.2 6.6 24.4 6.4 25.2 6.0 C 23.4 7.4 22.2 8.6 21.8 9.6 C 24.2 9.2 26.6 7.0 29.0 3.2 Z",
      tailPath:
        "M 11.4 11.0 C 8.6 10.0 5.6 11.2 3.8 13.8 C 5.5 13.6 6.9 13.0 7.9 12.4 C 6.3 14.0 5.3 15.4 5.1 16.4 C 7.9 15.6 10.2 13.8 11.4 12.4 Z",
      legFrontPath:
        "M 23.0 14.2 L 25.6 14.0 L 29.8 18.0 L 33.0 20.8 C 33.6 21.3 33.0 22.1 32.0 21.9 L 28.5 18.9 L 23.0 15.4 Z",
      legBackPath:
        "M 12.4 14.2 L 15.4 14.6 L 12.6 18.4 L 9.2 21.6 C 8.6 22.1 7.4 21.7 7.8 20.8 L 10.8 17.6 L 12.2 15.2 Z",
    },
  },
  {
    id: "tiger-cub",
    nameKo: "아기 호랑이",
    nameEn: "Tiger Cub",
    tagline: "날렵하게 탐색하는 줄무늬 아기 호랑이",
    geometry: {
      bodyPath:
        "M 11.2 11.0 C 15.0 9.4 21.4 9.4 25.8 9.2 C 26.4 7.6 27.2 5.8 28.4 5.4 C 29.2 5.2 30.0 6.0 30.4 7.0 C 32.0 7.0 33.6 7.6 34.6 8.6 L 36.5 9.4 C 37.3 9.8 37.3 11.0 36.5 11.6 C 35.5 12.4 33.9 12.6 32.5 12.4 C 31.6 14.0 29.8 15.2 27.8 15.4 C 23.4 16.3 15.6 16.2 11.6 15.2 C 10.0 14.6 9.8 11.6 11.2 11.0 Z M 14.8 9.7 L 16.2 9.7 L 15.5 13.0 Z M 18.4 9.5 L 19.9 9.5 L 19.1 13.4 Z M 22.0 9.4 L 23.4 9.4 L 22.7 13.0 Z M 31.4 9.0 A 0.7 0.7 0 1 0 32.8 9.0 A 0.7 0.7 0 1 0 31.4 9.0 Z",
      detailPath: "M 26.4 7.0 C 26.2 5.2 27.2 4.6 28.2 5.6 Z",
      tailPath:
        "M 11.2 11.8 C 8.4 12.2 6.2 10.8 5.2 8.4 C 4.8 7.6 3.6 8.0 4.0 9.2 C 5.2 12.2 8.0 13.8 11.2 13.4 Z",
      legFrontPath:
        "M 23.0 14.6 L 25.8 14.4 L 30.4 19.8 C 31.2 20.1 31.2 21.3 30.2 21.6 L 27.4 21.6 L 23.0 15.8 Z",
      legBackPath:
        "M 12.2 14.4 L 15.6 14.8 L 12.6 19.0 L 9.8 21.6 C 9.2 22.1 7.6 21.7 8.0 20.8 L 10.8 18.0 L 12.0 15.4 Z",
    },
  },
];

const BUILTIN_MASCOT_MAP: ReadonlyMap<BuiltinMascotId, MascotPreset> = new Map(
  BUILTIN_MASCOTS.map((preset) => [preset.id, preset]),
);

/**
 * Strict SVG `<path d="...">` character & length allow-list (`N-10`).
 * Only standard SVG path commands, digits, decimal points, commas, whitespace,
 * and `+/-` signs are permitted (4..2048 chars).
 */
export const SAFE_SVG_PATH_RE = /^[MmLlHhVvCcSsQqTtAaZz0-9.,\s+-]{4,2048}$/;

// biome-ignore lint/suspicious/noControlCharactersInRegex: intentional ASCII control character rejection
const CONTROL_CHAR_RE = /[\x00-\x1F\x7F]/;
const FORBIDDEN_NAME_CHARS_RE = /[<>"'`\\;{}]/;
const FORBIDDEN_TOKEN_PATTERNS = [
  "javascript:",
  "vbscript:",
  "data:",
  "url(",
  "expression(",
  "@import",
  "http://",
  "https://",
] as const;

export const SAMPLE_CUSTOM_MASCOT_JSON: string = JSON.stringify(
  {
    name: "아기 여우 (Baby Fox)",
    bodyPath:
      "M 11.6 11.4 C 15.2 9.8 21.2 10.0 25.2 9.4 L 26.4 3.6 L 29.2 7.0 C 31.2 7.2 33.2 8.2 36.6 9.4 C 37.4 9.7 37.4 10.7 36.4 11.1 C 34.0 12.0 32.0 12.0 30.6 11.8 C 29.6 14.2 27.6 15.8 25.0 16.2 C 20.2 16.6 14.8 16.2 11.8 15.2 C 10.3 14.6 10.2 12.0 11.6 11.4 Z",
    tailPath:
      "M 11.4 12.4 C 8.6 10.2 5.0 10.2 3.2 12.6 C 5.0 15.4 8.8 15.8 11.4 14.0 Z",
    legFrontPath:
      "M 23.0 15.0 L 25.6 15.0 L 29.2 20.8 L 26.8 21.4 L 23.0 16.0 Z",
    legBackPath:
      "M 12.4 14.6 L 15.2 15.0 L 11.8 21.2 L 9.6 20.8 L 12.2 15.4 Z",
  },
  null,
  2,
);

export function isBuiltinMascotId(value: unknown): value is BuiltinMascotId {
  return (
    typeof value === "string" &&
    BUILTIN_MASCOT_MAP.has(value as BuiltinMascotId)
  );
}

export function isMascotSelectionId(
  value: unknown,
): value is MascotSelectionId {
  return value === "custom" || value === "off" || isBuiltinMascotId(value);
}

export function getBuiltinMascot(id: BuiltinMascotId): MascotPreset {
  const found = BUILTIN_MASCOT_MAP.get(id);
  if (found) return found;
  return BUILTIN_MASCOTS[0];
}

export function isSafeSvgPath(d: string): boolean {
  if (typeof d !== "string" || d.length > 2048) {
    return false;
  }
  const trimmed = d.trim();
  if (!SAFE_SVG_PATH_RE.test(trimmed)) {
    return false;
  }
  return /^[Mm]/.test(trimmed) && /[0-9]/.test(trimmed);
}

function hasForbiddenSubstring(value: string): boolean {
  const lower = value.toLowerCase();
  return FORBIDDEN_TOKEN_PATTERNS.some((pattern) => lower.includes(pattern));
}

function validateMascotName(
  rawName: unknown,
): { ok: true; name: string } | { ok: false; error: string } {
  if (typeof rawName !== "string") {
    return {
      ok: false,
      error: "name 필드는 1~32자의 문자열이어야 합니다.",
    };
  }
  if (CONTROL_CHAR_RE.test(rawName)) {
    return {
      ok: false,
      error: "name 필드에 제어 문자를 포함할 수 없습니다.",
    };
  }
  const trimmed = rawName.trim();
  if (trimmed.length < 1 || trimmed.length > 32) {
    return {
      ok: false,
      error: "name 길이는 1자 이상 32자 이하여야 합니다.",
    };
  }
  if (FORBIDDEN_NAME_CHARS_RE.test(trimmed) || hasForbiddenSubstring(trimmed)) {
    return {
      ok: false,
      error: "name 필드에 허용되지 않는 특수문자 또는 예약어가 포함되어 있습니다.",
    };
  }
  return { ok: true, name: trimmed };
}

function validateOptionalPath(
  fieldName: "legFrontPath" | "legBackPath" | "tailPath",
  rawValue: unknown,
): { ok: true; path: string | undefined } | { ok: false; error: string } {
  if (rawValue === undefined || rawValue === null) {
    return { ok: true, path: undefined };
  }
  if (typeof rawValue !== "string") {
    return {
      ok: false,
      error: `${fieldName} 필드는 문자열이어야 합니다.`,
    };
  }
  const trimmed = rawValue.trim();
  if (trimmed.length === 0) {
    return { ok: true, path: undefined };
  }
  if (!isSafeSvgPath(trimmed)) {
    return {
      ok: false,
      error: `${fieldName} 값이 안전한 SVG Path 문법(SAFE_SVG_PATH_RE)을 만족하지 않습니다.`,
    };
  }
  return { ok: true, path: trimmed };
}

export function parseCustomMascotJson(
  raw: string,
): { ok: true; config: CustomMascotConfig } | { ok: false; error: string } {
  if (typeof raw !== "string" || raw.trim().length === 0) {
    return {
      ok: false,
      error: "커스텀 마스코트 JSON을 입력해 주세요.",
    };
  }
  if (raw.length > 16384) {
    return {
      ok: false,
      error: "JSON 입력 크기가 너무 큽니다 (최대 16KB).",
    };
  }

  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return {
      ok: false,
      error: "유효한 JSON 형식이 아닙니다.",
    };
  }

  if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) {
    return {
      ok: false,
      error: "최상위 JSON 값은 객체({ ... })여야 합니다.",
    };
  }

  const record = parsed as Record<string, unknown>;

  const nameResult = validateMascotName(record.name);
  if (!nameResult.ok) {
    return nameResult;
  }

  if (typeof record.bodyPath !== "string" || !isSafeSvgPath(record.bodyPath)) {
    return {
      ok: false,
      error:
        "bodyPath는 필수이며 안전한 SVG Path 명령(M/L/H/V/C/S/Q/T/A/Z 및 숫자, 4~2048자)만 허용됩니다.",
    };
  }

  const legFrontResult = validateOptionalPath(
    "legFrontPath",
    record.legFrontPath,
  );
  if (!legFrontResult.ok) return legFrontResult;

  const legBackResult = validateOptionalPath("legBackPath", record.legBackPath);
  if (!legBackResult.ok) return legBackResult;

  const tailResult = validateOptionalPath("tailPath", record.tailPath);
  if (!tailResult.ok) return tailResult;

  const config: CustomMascotConfig = {
    name: nameResult.name,
    bodyPath: record.bodyPath.trim(),
    ...(legFrontResult.path ? { legFrontPath: legFrontResult.path } : {}),
    ...(legBackResult.path ? { legBackPath: legBackResult.path } : {}),
    ...(tailResult.path ? { tailPath: tailResult.path } : {}),
  };

  return { ok: true, config };
}

export function sanitizeCustomMascotConfig(
  candidate: unknown,
): CustomMascotConfig | null {
  if (
    typeof candidate !== "object" ||
    candidate === null ||
    Array.isArray(candidate)
  ) {
    return null;
  }
  const record = candidate as Record<string, unknown>;
  const nameResult = validateMascotName(record.name);
  if (!nameResult.ok) return null;
  if (typeof record.bodyPath !== "string" || !isSafeSvgPath(record.bodyPath)) {
    return null;
  }
  const legFrontResult = validateOptionalPath(
    "legFrontPath",
    record.legFrontPath,
  );
  if (!legFrontResult.ok) return null;
  const legBackResult = validateOptionalPath("legBackPath", record.legBackPath);
  if (!legBackResult.ok) return null;
  const tailResult = validateOptionalPath("tailPath", record.tailPath);
  if (!tailResult.ok) return null;

  return {
    name: nameResult.name,
    bodyPath: record.bodyPath.trim(),
    ...(legFrontResult.path ? { legFrontPath: legFrontResult.path } : {}),
    ...(legBackResult.path ? { legBackPath: legBackResult.path } : {}),
    ...(tailResult.path ? { tailPath: tailResult.path } : {}),
  };
}

export function loadMascotPreference(): StoredMascotPreference {
  const fallback: StoredMascotPreference = {
    selection: DEFAULT_MASCOT_ID,
    custom: null,
  };
  try {
    const storage = globalThis.localStorage;
    if (!storage || typeof storage.getItem !== "function") {
      return fallback;
    }
    const raw = storage.getItem(MASCOT_STORAGE_KEY);
    if (!raw) {
      return fallback;
    }
    const parsed: unknown = JSON.parse(raw);
    if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) {
      return fallback;
    }
    const record = parsed as Record<string, unknown>;
    const custom = sanitizeCustomMascotConfig(record.custom);
    const rawSelection = record.selection;
    if (!isMascotSelectionId(rawSelection)) {
      return { selection: DEFAULT_MASCOT_ID, custom };
    }
    if (rawSelection === "custom" && !custom) {
      return { selection: DEFAULT_MASCOT_ID, custom: null };
    }
    return {
      selection: rawSelection,
      custom,
    };
  } catch {
    return fallback;
  }
}

export function saveMascotPreference(pref: StoredMascotPreference): void {
  try {
    const storage = globalThis.localStorage;
    if (!storage || typeof storage.setItem !== "function") {
      return;
    }
    const custom = sanitizeCustomMascotConfig(pref.custom);
    const selection: MascotSelectionId =
      isMascotSelectionId(pref.selection) &&
      (pref.selection !== "custom" || custom !== null)
        ? pref.selection
        : DEFAULT_MASCOT_ID;
    const payload: StoredMascotPreference = { selection, custom };
    storage.setItem(MASCOT_STORAGE_KEY, JSON.stringify(payload));
  } catch {
    // Ignore storage quota or private-browsing security errors.
  }
}

export function computeMascotPace(input: {
  activeRun?: { totalRuns: number } | null;
  pluginProgress?: unknown | null;
  busy?: boolean;
}): MascotPace {
  const hasActiveRun = Boolean(input.activeRun);
  const hasPluginProgress = Boolean(input.pluginProgress);
  if (
    (input.activeRun && input.activeRun.totalRuns > 1) ||
    (hasActiveRun && hasPluginProgress)
  ) {
    return "turbo";
  }
  if (hasActiveRun || hasPluginProgress || Boolean(input.busy)) {
    return "active";
  }
  return "idle";
}
