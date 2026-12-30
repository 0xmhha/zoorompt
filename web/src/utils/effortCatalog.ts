/**
 * Runner-aware reasoning effort catalog, normalization, and Antigravity
 * suffixed-model synchronization utilities (S1B-Models-Effort, F-07).
 */

export type EffortLevel =
  | "minimal"
  | "low"
  | "medium"
  | "high"
  | "xhigh"
  | "max";

export interface EffortOption {
  value: EffortLevel;
  label: string;
  shortLabel: string;
  description: string;
}

export const ALL_EFFORT_LEVELS: readonly EffortLevel[] = [
  "minimal",
  "low",
  "medium",
  "high",
  "xhigh",
  "max",
] as const;

export const EFFORT_OPTIONS: Readonly<Record<EffortLevel, EffortOption>> = {
  minimal: {
    value: "minimal",
    label: "Minimal",
    shortLabel: "min",
    description: "최소 추론 · 초고속 즉답",
  },
  low: {
    value: "low",
    label: "Low",
    shortLabel: "low",
    description: "빠른 응답 · 저지연 검증",
  },
  medium: {
    value: "medium",
    label: "Medium",
    shortLabel: "med",
    description: "속도와 정확도 균형",
  },
  high: {
    value: "high",
    label: "High",
    shortLabel: "high",
    description: "심층 다단계 논리 분석",
  },
  xhigh: {
    value: "xhigh",
    label: "XHigh",
    shortLabel: "xhigh",
    description: "고난도 확장 추론 예산",
  },
  max: {
    value: "max",
    label: "Max",
    shortLabel: "max",
    description: "최대 추론 예산 정밀 검증",
  },
};

const RUNNER_EFFORT_LEVELS: Readonly<Record<string, readonly EffortLevel[]>> = {
  claudecode: ["low", "medium", "high", "max"],
  claudeapi: ["low", "medium", "high", "max"],
  codex: ["minimal", "low", "medium", "high", "xhigh"],
  openai: ["minimal", "low", "medium", "high", "xhigh"],
  antigravity: ["low", "medium", "high", "xhigh", "max"],
  agy: ["low", "medium", "high", "xhigh", "max"],
  ollama: ["low", "medium", "high"],
  huggingface: ["low", "medium", "high"],
};

const DEFAULT_EFFORT_LEVELS: readonly EffortLevel[] = ["low", "medium", "high"];

const ANTIGRAVITY_MODEL_EFFORT_SUFFIX_RE =
  /^(.+)-(low|medium|high|xhigh|max)$/;

function normalizeRunnerKey(runnerId: string): string {
  return runnerId.trim().toLowerCase();
}

function isAntigravityRunner(runnerId: string): boolean {
  const key = normalizeRunnerKey(runnerId);
  return key === "antigravity" || key === "agy";
}

function getSupportedEffortLevelList(runnerId: string): readonly EffortLevel[] {
  const key = normalizeRunnerKey(runnerId);
  return RUNNER_EFFORT_LEVELS[key] ?? DEFAULT_EFFORT_LEVELS;
}

export function isEffortLevel(value: unknown): value is EffortLevel {
  return (
    typeof value === "string" &&
    (ALL_EFFORT_LEVELS as readonly string[]).includes(value)
  );
}

export function getSupportedEffortsForRunner(runnerId: string): EffortOption[] {
  return getSupportedEffortLevelList(runnerId).map((level) => ({
    ...EFFORT_OPTIONS[level],
  }));
}

export function normalizeEffortForRunner(
  runnerId: string,
  effort: EffortLevel,
): EffortLevel {
  const supported = getSupportedEffortLevelList(runnerId);
  if (supported.includes(effort)) {
    return effort;
  }

  if (effort === "minimal") {
    return supported.includes("low") ? "low" : supported[0];
  }

  if (effort === "xhigh") {
    if (supported.includes("max")) {
      return "max";
    }
    if (supported.includes("high")) {
      return "high";
    }
  }

  if (effort === "max") {
    if (supported.includes("xhigh")) {
      return "xhigh";
    }
    if (supported.includes("high")) {
      return "high";
    }
  }

  return supported.includes("high") ? "high" : supported[supported.length - 1];
}

export function formatShortEffort(effort: EffortLevel): string {
  switch (effort) {
    case "minimal":
      return "min";
    case "low":
      return "low";
    case "medium":
      return "med";
    case "high":
      return "high";
    case "xhigh":
      return "xhigh";
    case "max":
      return "max";
    default:
      return String(effort);
  }
}

export function inferEffortFromModel(
  runnerId: string,
  modelId: string,
): EffortLevel | null {
  if (!isAntigravityRunner(runnerId)) {
    return null;
  }
  const match = ANTIGRAVITY_MODEL_EFFORT_SUFFIX_RE.exec(modelId.trim());
  if (!match) {
    return null;
  }
  return match[2] as EffortLevel;
}

export function resolveModelForEffortChange(
  runnerId: string,
  currentModel: string,
  nextEffort: EffortLevel,
  availableModelIds: string[],
): string {
  if (!isAntigravityRunner(runnerId)) {
    return currentModel;
  }
  const trimmedModel = currentModel.trim();
  const match = ANTIGRAVITY_MODEL_EFFORT_SUFFIX_RE.exec(trimmedModel);
  if (!match) {
    return currentModel;
  }

  const prefix = match[1];
  const candidateWithEffort = `${prefix}-${nextEffort}`;
  if (availableModelIds.includes(candidateWithEffort)) {
    return candidateWithEffort;
  }
  if (availableModelIds.includes(prefix)) {
    return prefix;
  }
  return currentModel;
}
