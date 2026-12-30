import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import {
  ExecutionOptionsPopover,
  formatShortEffort as reExportedFormatShortEffort,
} from "../components/topbar/ExecutionOptionsPopover";
import {
  createInitialWorkspaceState,
  workspaceReducer,
  type EffortLevel as ReExportedEffortLevel,
} from "../state/workspaceReducer";
import {
  ALL_EFFORT_LEVELS,
  formatShortEffort,
  getSupportedEffortsForRunner,
  inferEffortFromModel,
  isEffortLevel,
  normalizeEffortForRunner,
  resolveModelForEffortChange,
  type EffortLevel,
} from "./effortCatalog";

describe("effortCatalog — Runner-Aware Reasoning Effort Catalog (S1B-FE-Effort-Catalog)", () => {
  it("returns exact supported effort tiers per runner with complete metadata", () => {
    const extractValues = (runnerId: string) =>
      getSupportedEffortsForRunner(runnerId).map((opt) => opt.value);

    // Claude Code & Claude API: low, medium, high, max
    expect(extractValues("claudecode")).toEqual([
      "low",
      "medium",
      "high",
      "max",
    ]);
    expect(extractValues("claudeapi")).toEqual([
      "low",
      "medium",
      "high",
      "max",
    ]);

    // Codex & OpenAI: minimal, low, medium, high, xhigh
    expect(extractValues("codex")).toEqual([
      "minimal",
      "low",
      "medium",
      "high",
      "xhigh",
    ]);
    expect(extractValues("openai")).toEqual([
      "minimal",
      "low",
      "medium",
      "high",
      "xhigh",
    ]);

    // Antigravity & agy alias: low, medium, high, xhigh, max
    expect(extractValues("antigravity")).toEqual([
      "low",
      "medium",
      "high",
      "xhigh",
      "max",
    ]);
    expect(extractValues("agy")).toEqual([
      "low",
      "medium",
      "high",
      "xhigh",
      "max",
    ]);

    // Ollama, Hugging Face & unknown fallback: low, medium, high
    expect(extractValues("ollama")).toEqual(["low", "medium", "high"]);
    expect(extractValues("huggingface")).toEqual(["low", "medium", "high"]);
    expect(extractValues("custom-local-runner")).toEqual([
      "low",
      "medium",
      "high",
    ]);

    // Case/whitespace tolerance & defensive copy guarantee
    const claudeCopy = getSupportedEffortsForRunner("  ClaudeCode ");
    expect(claudeCopy.map((o) => o.value)).toEqual([
      "low",
      "medium",
      "high",
      "max",
    ]);
    for (const opt of claudeCopy) {
      expect(opt.label.length).toBeGreaterThan(0);
      expect(opt.shortLabel).toBe(formatShortEffort(opt.value));
      expect(opt.description.length).toBeGreaterThan(0);
    }
    claudeCopy.pop();
    expect(getSupportedEffortsForRunner("claudecode")).toHaveLength(4);
  });

  it("normalizes unsupported effort values cleanly across runners (xhigh <-> max, minimal -> low, fallback -> high)", () => {
    // Supported values remain untouched
    expect(normalizeEffortForRunner("claudecode", "max")).toBe("max");
    expect(normalizeEffortForRunner("codex", "minimal")).toBe("minimal");
    expect(normalizeEffortForRunner("codex", "xhigh")).toBe("xhigh");
    expect(normalizeEffortForRunner("antigravity", "xhigh")).toBe("xhigh");
    expect(normalizeEffortForRunner("antigravity", "max")).toBe("max");

    // xhigh <-> max cross-runner mapping
    expect(normalizeEffortForRunner("claudecode", "xhigh")).toBe("max");
    expect(normalizeEffortForRunner("claudeapi", "xhigh")).toBe("max");
    expect(normalizeEffortForRunner("codex", "max")).toBe("xhigh");
    expect(normalizeEffortForRunner("openai", "max")).toBe("xhigh");

    // minimal -> low on runners without minimal
    expect(normalizeEffortForRunner("claudecode", "minimal")).toBe("low");
    expect(normalizeEffortForRunner("claudeapi", "minimal")).toBe("low");
    expect(normalizeEffortForRunner("antigravity", "minimal")).toBe("low");
    expect(normalizeEffortForRunner("agy", "minimal")).toBe("low");
    expect(normalizeEffortForRunner("ollama", "minimal")).toBe("low");
    expect(normalizeEffortForRunner("huggingface", "minimal")).toBe("low");

    // xhigh / max / unrecognized fallback -> high on ollama / huggingface / default
    expect(normalizeEffortForRunner("ollama", "xhigh")).toBe("high");
    expect(normalizeEffortForRunner("ollama", "max")).toBe("high");
    expect(normalizeEffortForRunner("huggingface", "xhigh")).toBe("high");
    expect(normalizeEffortForRunner("huggingface", "max")).toBe("high");
    expect(normalizeEffortForRunner("unknown-runner", "xhigh")).toBe("high");
    expect(normalizeEffortForRunner("unknown-runner", "max")).toBe("high");
    expect(
      normalizeEffortForRunner("ollama", "unexpected" as EffortLevel),
    ).toBe("high");
  });

  it("formats short effort labels for all 6 effort levels and validates type guard", () => {
    expect(ALL_EFFORT_LEVELS).toEqual([
      "minimal",
      "low",
      "medium",
      "high",
      "xhigh",
      "max",
    ]);
    expect(formatShortEffort("minimal")).toBe("min");
    expect(formatShortEffort("low")).toBe("low");
    expect(formatShortEffort("medium")).toBe("med");
    expect(formatShortEffort("high")).toBe("high");
    expect(formatShortEffort("xhigh")).toBe("xhigh");
    expect(formatShortEffort("max")).toBe("max");

    for (const level of ALL_EFFORT_LEVELS) {
      expect(isEffortLevel(level)).toBe(true);
    }
    expect(isEffortLevel("turbo")).toBe(false);
    expect(isEffortLevel(null)).toBe(false);
  });

  it("infers effort from Antigravity suffixed models and ignores unsuffixed or non-Antigravity models", () => {
    expect(inferEffortFromModel("antigravity", "gemini-4-neon-low")).toBe(
      "low",
    );
    expect(inferEffortFromModel("antigravity", "gemini-4-neon-medium")).toBe(
      "medium",
    );
    expect(inferEffortFromModel("antigravity", "gemini-4-neon-high")).toBe(
      "high",
    );
    expect(inferEffortFromModel("antigravity", "gemini-4-neon-xhigh")).toBe(
      "xhigh",
    );
    expect(inferEffortFromModel("agy", "gemini-4-helium-max")).toBe("max");

    // Unsuffixed Antigravity base / orchestrator models -> null
    expect(inferEffortFromModel("antigravity", "gemini-4-neon")).toBeNull();
    expect(inferEffortFromModel("antigravity", "orchestrator-neon")).toBeNull();
    expect(inferEffortFromModel("agy", "-high")).toBeNull();

    // Non-Antigravity runners -> always null even if model string ends with -high/-low
    expect(inferEffortFromModel("claudecode", "claude-opus-4-6")).toBeNull();
    expect(inferEffortFromModel("openai", "ft:gpt-4.1:custom-high")).toBeNull();
    expect(inferEffortFromModel("codex", "o4-mini")).toBeNull();
  });

  it("resolves sibling or base-family Antigravity models on effort change and preserves non-Antigravity models", () => {
    const agyCatalog = [
      "gemini-4-neon-xhigh",
      "gemini-4-neon-high",
      "gemini-4-neon-medium",
      "gemini-4-neon-low",
      "gemini-4-neon",
      "gemini-4-carbon-high",
      "gemini-4-carbon-medium",
      "gemini-4-carbon-low",
      "orchestrator-neon",
    ];

    // Direct sibling resolution: gemini-4-neon-high + xhigh -> gemini-4-neon-xhigh
    expect(
      resolveModelForEffortChange(
        "antigravity",
        "gemini-4-neon-high",
        "xhigh",
        agyCatalog,
      ),
    ).toBe("gemini-4-neon-xhigh");
    expect(
      resolveModelForEffortChange(
        "agy",
        "gemini-4-neon-xhigh",
        "medium",
        agyCatalog,
      ),
    ).toBe("gemini-4-neon-medium");

    // Fallback to base family when exact suffixed variant (e.g. -max) is absent but base exists
    expect(
      resolveModelForEffortChange(
        "antigravity",
        "gemini-4-neon-high",
        "max",
        agyCatalog,
      ),
    ).toBe("gemini-4-neon");

    // Keep currentModel if neither suffixed sibling nor base family exists in availableModelIds
    expect(
      resolveModelForEffortChange(
        "antigravity",
        "gemini-4-carbon-high",
        "xhigh",
        agyCatalog,
      ),
    ).toBe("gemini-4-carbon-high");

    // Unsuffixed Antigravity models stay unchanged
    expect(
      resolveModelForEffortChange(
        "antigravity",
        "orchestrator-neon",
        "xhigh",
        agyCatalog,
      ),
    ).toBe("orchestrator-neon");
    expect(
      resolveModelForEffortChange(
        "antigravity",
        "gemini-4-neon",
        "high",
        agyCatalog,
      ),
    ).toBe("gemini-4-neon");

    // Non-Antigravity runners always preserve currentModel
    expect(
      resolveModelForEffortChange("claudecode", "sonnet", "max", [
        "sonnet",
        "opus",
      ]),
    ).toBe("sonnet");
    expect(
      resolveModelForEffortChange("openai", "ft:gpt-4.1-high", "xhigh", [
        "ft:gpt-4.1-xhigh",
        "ft:gpt-4.1",
      ]),
    ).toBe("ft:gpt-4.1-high");
  });

  it("normalizes effort inside workspaceReducer SET_RUNNER and preserves backward-compatible type & helper re-exports", () => {
    const levelCheck: ReExportedEffortLevel = "xhigh";
    expect(levelCheck).toBe("xhigh");
    expect(reExportedFormatShortEffort).toBe(formatShortEffort);

    let s = createInitialWorkspaceState();
    expect(s.selectedRunner).toBe("claudecode");
    expect(s.selectedEffort).toBe("medium");

    // Switch to codex with minimal effort
    s = workspaceReducer(s, {
      type: "SET_RUNNER",
      runner: "codex",
      model: "gpt-5.3-codex",
      effort: "minimal",
    });
    expect(s.selectedRunner).toBe("codex");
    expect(s.selectedEffort).toBe("minimal");

    // Switch to antigravity without specifying effort -> minimal normalizes to low
    s = workspaceReducer(s, {
      type: "SET_RUNNER",
      runner: "antigravity",
      model: "gemini-4-neon-low",
    });
    expect(s.selectedEffort).toBe("low");

    // Set xhigh on antigravity, then switch to claudecode -> normalizes to max
    s = workspaceReducer(s, {
      type: "SET_RUNNER",
      runner: "antigravity",
      effort: "xhigh",
    });
    expect(s.selectedEffort).toBe("xhigh");

    s = workspaceReducer(s, {
      type: "SET_RUNNER",
      runner: "claudecode",
      model: "opus",
    });
    expect(s.selectedEffort).toBe("max");

    // Switch from claudecode (max) to codex -> normalizes to xhigh
    s = workspaceReducer(s, {
      type: "SET_RUNNER",
      runner: "codex",
      model: "o3",
    });
    expect(s.selectedEffort).toBe("xhigh");

    // Switch from codex (xhigh) to ollama -> normalizes to high
    s = workspaceReducer(s, {
      type: "SET_RUNNER",
      runner: "ollama",
      model: "llama3.2:latest",
    });
    expect(s.selectedEffort).toBe("high");
  });

  it("renders runner-specific effort options dynamically in ExecutionOptionsPopover with zero inline style= (N-10)", () => {
    const codexHtml = renderToStaticMarkup(
      React.createElement(ExecutionOptionsPopover, {
        selectedRunner: "codex",
        selectedMode: "harness",
        selectedEffort: "xhigh",
        layoutPreset: "default",
        spentUsd: 0,
        costCap: 1.0,
        onChangeMode: vi.fn(),
        onChangeEffort: vi.fn(),
        onApplyLayoutPreset: vi.fn(),
        defaultOpen: true,
      }),
    );

    expect(codexHtml).toContain("harness · xhigh");
    expect(codexHtml).toContain('value="minimal"');
    expect(codexHtml).toContain('value="xhigh"');
    expect(codexHtml).not.toContain('value="max"');
    expect(codexHtml).not.toContain('style="');

    const agyHtml = renderToStaticMarkup(
      React.createElement(ExecutionOptionsPopover, {
        selectedRunner: "antigravity",
        selectedMode: "harness",
        selectedEffort: "max",
        layoutPreset: "default",
        spentUsd: 0,
        costCap: 1.0,
        onChangeMode: vi.fn(),
        onChangeEffort: vi.fn(),
        onApplyLayoutPreset: vi.fn(),
        defaultOpen: true,
      }),
    );

    expect(agyHtml).toContain("harness · max");
    expect(agyHtml).not.toContain('value="minimal"');
    expect(agyHtml).toContain('value="xhigh"');
    expect(agyHtml).toContain('value="max"');
    expect(agyHtml).not.toContain('style="');
  });
});
