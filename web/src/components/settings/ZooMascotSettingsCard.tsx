import React, { useState } from "react";
import {
  BUILTIN_MASCOTS,
  DEFAULT_MASCOT_ID,
  type MascotPace,
  parseCustomMascotJson,
  SAMPLE_CUSTOM_MASCOT_JSON,
  sanitizeCustomMascotConfig,
  type StoredMascotPreference,
} from "../../utils/mascotRegistry";
import { ZooMascotRunner } from "../topbar/ZooMascotRunner";

export interface ZooMascotSettingsCardProps {
  preference: StoredMascotPreference;
  onChangePreference: (next: StoredMascotPreference) => void;
}

const PACE_PREVIEW_OPTIONS: ReadonlyArray<{
  pace: MascotPace;
  label: string;
}> = [
  { pace: "idle", label: "Idle" },
  { pace: "active", label: "Active" },
  { pace: "turbo", label: "Turbo" },
];

/**
 * Settings → Appearance sections for:
 * 1) Zoo 러닝 마스코트 (Top-Right Runner Mascot) picker, live speed preview & custom SVG path importer.
 * 2) 커스텀 테마 플러그인 색상 규칙 안내 (Theme Authoring Guide) quick-reference card.
 *
 * N-10 CSP: Zero inline `style=` attributes; zero external image URLs.
 */
export const ZooMascotSettingsCard: React.FC<ZooMascotSettingsCardProps> = ({
  preference,
  onChangePreference,
}) => {
  const validCustom = sanitizeCustomMascotConfig(preference.custom);
  const [previewPace, setPreviewPace] = useState<MascotPace>("active");
  const [customDraft, setCustomDraft] = useState<string>(() =>
    validCustom ? JSON.stringify(validCustom, null, 2) : "",
  );
  const [validationFeedback, setValidationFeedback] = useState<
    { ok: true; message: string } | { ok: false; message: string } | null
  >(null);

  const handleLoadSampleFox = () => {
    setCustomDraft(SAMPLE_CUSTOM_MASCOT_JSON);
    setValidationFeedback({
      ok: true,
      message:
        "예시 아기 여우(Baby Fox) JSON을 불러왔습니다. '검증 및 적용'을 눌러 적용하세요.",
    });
  };

  const handleValidateAndApply = () => {
    const result = parseCustomMascotJson(customDraft);
    if (!result.ok) {
      setValidationFeedback({ ok: false, message: result.error });
      return;
    }
    onChangePreference({
      selection: "custom",
      custom: result.config,
    });
    setValidationFeedback({
      ok: true,
      message: `'${result.config.name}' 커스텀 마스코트가 안전성 검증을 통과하여 적용되었습니다.`,
    });
  };

  const handleResetDefault = () => {
    setCustomDraft("");
    setValidationFeedback({
      ok: true,
      message: "기본 아기 사자(Baby Lion) 마스코트로 복원되었습니다.",
    });
    onChangePreference({
      selection: DEFAULT_MASCOT_ID,
      custom: null,
    });
  };

  return (
    <div className="stack-md" data-testid="zoo-mascot-settings-bundle">
      {/* a) Zoo 러닝 마스코트 (Top-Right Runner Mascot) */}
      <section
        className="ui-card stack-sm"
        data-testid="zoo-mascot-settings-card"
      >
        <div className="row-between">
          <div className="stack-xs">
            <h3 className="type-heading">
              Zoo 러닝 마스코트 (Top-Right Runner Mascot)
            </h3>
            <span className="type-micro muted">
              워크벤치 실행 부하(대기 · 단일 실행 · 다중 A/B 실험)에 연동해 우측
              상단에서 달리는 동물을 선택합니다.
            </span>
          </div>

          <div
            className="row-inline"
            role="group"
            aria-label="마스코트 속도 미리보기"
          >
            <span className="type-micro mono muted">속도 미리보기:</span>
            {PACE_PREVIEW_OPTIONS.map((opt) => {
              const isCurrentPace = previewPace === opt.pace;
              return (
                <button
                  key={opt.pace}
                  type="button"
                  className={`filter-chip${isCurrentPace ? " active" : ""}`}
                  aria-pressed={isCurrentPace}
                  data-testid={`mascot-pace-pill-${opt.pace}`}
                  onClick={() => setPreviewPace(opt.pace)}
                >
                  {opt.label}
                </button>
              );
            })}
          </div>
        </div>

        <div
          className="zoo-mascot-settings-grid"
          role="group"
          aria-label="Zoo 마스코트 프리셋 목록"
        >
          {BUILTIN_MASCOTS.map((preset) => {
            const isSelected = preference.selection === preset.id;
            return (
              <button
                key={preset.id}
                type="button"
                className={`zoo-mascot-card${isSelected ? " active" : ""}`}
                aria-pressed={isSelected}
                data-mascot-option={preset.id}
                data-testid={`mascot-option-${preset.id}`}
                onClick={() =>
                  onChangePreference({
                    selection: preset.id,
                    custom: validCustom,
                  })
                }
              >
                <div className="row-between">
                  <strong className="type-heading">{preset.nameKo}</strong>
                  <span className="badge-mono">
                    {isSelected
                      ? "적용 중 ✓"
                      : preset.id === DEFAULT_MASCOT_ID
                        ? "기본"
                        : preset.nameEn}
                  </span>
                </div>

                <div
                  className="zoo-mascot-preview-stage"
                  data-pace={previewPace}
                >
                  <ZooMascotRunner
                    selection={preset.id}
                    pace={previewPace}
                    interactive={false}
                    testId={`mascot-preview-${preset.id}`}
                  />
                </div>

                <span className="type-micro muted">{preset.tagline}</span>
              </button>
            );
          })}

          {validCustom && (
            <button
              type="button"
              className={`zoo-mascot-card${preference.selection === "custom" ? " active" : ""}`}
              aria-pressed={preference.selection === "custom"}
              data-mascot-option="custom"
              data-testid="mascot-option-custom"
              onClick={() =>
                onChangePreference({
                  selection: "custom",
                  custom: validCustom,
                })
              }
            >
              <div className="row-between">
                <strong className="type-heading">{validCustom.name}</strong>
                <span className="badge-mono">
                  {preference.selection === "custom" ? "적용 중 ✓" : "커스텀"}
                </span>
              </div>

              <div className="zoo-mascot-preview-stage" data-pace={previewPace}>
                <ZooMascotRunner
                  selection="custom"
                  customMascot={validCustom}
                  pace={previewPace}
                  interactive={false}
                  testId="mascot-preview-custom"
                />
              </div>

              <span className="type-micro muted">
                사용자 정의 안전 SVG Path 실루엣 (0 0 40 24)
              </span>
            </button>
          )}

          <button
            type="button"
            className={`zoo-mascot-card${preference.selection === "off" ? " active" : ""}`}
            aria-pressed={preference.selection === "off"}
            data-mascot-option="off"
            data-testid="mascot-option-off"
            onClick={() =>
              onChangePreference({
                selection: "off",
                custom: validCustom,
              })
            }
          >
            <div className="row-between">
              <strong className="type-heading">숨기기</strong>
              <span className="badge-mono">
                {preference.selection === "off" ? "적용 중 ✓" : "Off"}
              </span>
            </div>

            <div className="zoo-mascot-preview-stage" data-pace="idle">
              <span className="badge-mono muted">OFF</span>
            </div>

            <span className="type-micro muted">
              상단 바 우측 마스코트 애니메이션을 표시하지 않습니다.
            </span>
          </button>
        </div>

        <details
          className="zoo-mascot-custom-box"
          data-testid="zoo-mascot-custom-box"
        >
          <summary className="type-heading">
            커스텀 동물 SVG Path 등록하기
          </summary>

          <p className="type-micro secondary">
            고정 <code className="mono">viewBox=&quot;0 0 40 24&quot;</code>{" "}
            좌표계 내에서 안전한 SVG Path 명령(
            <code className="mono">M L H V C S Q T A Z</code>)만 허용되며, 외부
            이미지 URL 및 인라인 스크립트는 차단됩니다 (N-10 CSP).
          </p>

          <div className="field-group">
            <label
              className="field-label"
              htmlFor="zoo-custom-mascot-json-input"
            >
              커스텀 동물 JSON (필수: name, bodyPath / 선택: legFrontPath,
              legBackPath, tailPath)
            </label>
            <textarea
              id="zoo-custom-mascot-json-input"
              data-testid="zoo-custom-mascot-textarea"
              className="textarea-control mono"
              rows={5}
              placeholder={SAMPLE_CUSTOM_MASCOT_JSON}
              value={customDraft}
              onChange={(e) => {
                setCustomDraft(e.target.value);
                if (validationFeedback && !validationFeedback.ok) {
                  setValidationFeedback(null);
                }
              }}
            />
          </div>

          <div className="row-between">
            <div className="row-inline">
              <button
                type="button"
                className="btn btn-sm btn-secondary"
                data-testid="zoo-load-sample-fox-btn"
                onClick={handleLoadSampleFox}
              >
                <span>예시 불러오기 (Load Sample Fox)</span>
              </button>
              <button
                type="button"
                className="btn btn-sm btn-primary"
                data-testid="zoo-validate-apply-btn"
                onClick={handleValidateAndApply}
              >
                <span>검증 및 적용</span>
              </button>
            </div>

            <button
              type="button"
              className="btn btn-sm btn-secondary"
              data-testid="zoo-reset-lion-btn"
              onClick={handleResetDefault}
            >
              <span>기본 아기 사자로 복원</span>
            </button>
          </div>

          {validationFeedback && (
            <div
              className={`banner-notice ${validationFeedback.ok ? "pass" : "fail"}`}
              role={validationFeedback.ok ? "status" : "alert"}
              data-testid={
                validationFeedback.ok
                  ? "zoo-custom-feedback-pass"
                  : "zoo-custom-feedback-error"
              }
            >
              {validationFeedback.message}
            </div>
          )}
        </details>
      </section>

      {/* b) 커스텀 테마 플러그인 색상 규칙 안내 (Theme Authoring Guide) */}
      <section
        className="ui-card theme-authoring-card"
        data-testid="theme-authoring-guide-card"
      >
        <div className="row-between">
          <div className="stack-xs">
            <h3 className="type-heading">
              커스텀 테마 플러그인 색상 규칙 안내 (Theme Authoring Guide)
            </h3>
            <span className="type-micro muted">
              90 / 8 / 2 색채 예산 및 이중 토큰 검증(Go SanitizeThemeTokens +
              Browser Nonce Sheet) 핵심 기준
            </span>
          </div>
          <span className="badge-mono">theme/getTokens</span>
        </div>

        <div className="theme-authoring-rules-grid">
          <div className="theme-authoring-rule">
            <strong>1. 59-Token OKLCH 허용 목록</strong>
            <span>
              허용된 시맨틱 토큰만 재정의할 수 있습니다: <code>--bg-*</code>,{" "}
              <code>--text-*</code>, <code>--zone-*</code>,{" "}
              <code>--state-*</code>, <code>--seg-*</code>,{" "}
              <code>--diff-*</code>, <code>--radius-*</code> (<code>0–24px</code>
              ).
            </span>
          </div>

          <div className="theme-authoring-rule">
            <strong>2. 대비 안전 기준 (RT-10)</strong>
            <span>
              본문 텍스트와 배경 쌍은 OKLCH{" "}
              <code>|L_bg - L_fg| &gt;= 0.42</code> 또는 WCAG{" "}
              <code>4.5:1</code> 이상을 충족하고 <code>alpha &gt;= 0.85</code>
              여야 합니다.
            </span>
          </div>

          <div className="theme-authoring-rule">
            <strong>3. 보안 불변 토큰 잠금 (N-10)</strong>
            <span>
              프라이버시 배지 위장 방지를 위해 <code>--state-privacy-bg</code>,{" "}
              <code>--state-privacy-fg</code> 및 폰트·레이아웃·외부{" "}
              <code>url()</code> 오버라이드는 금지됩니다.
            </span>
          </div>

          <div className="theme-authoring-rule">
            <strong>4. 제작자 상세 가이드 문서</strong>
            <span>
              stdio JSON-RPC <code>theme/getTokens</code> 스키마 및 체크리스트:{" "}
              <code>docs/guides/theme-plugin-authoring.md</code>
            </span>
          </div>
        </div>
      </section>
    </div>
  );
};
