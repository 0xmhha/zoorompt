import React, { useEffect, useState } from "react";
import type { WorkspaceCheckResultDTO } from "../../api/schemas";
import { HelpTip } from "../HelpTip";
import { IconPluginStorage } from "../Icons";

export interface WorkspaceConfigBarProps {
  workspaceDir: string;
  onSaveWorkspaceDir: (nextPath: string) => Promise<void>;
  onCheckWorkspace: (
    path: string,
    createIfMissing?: boolean,
  ) => Promise<WorkspaceCheckResultDTO>;
  busy?: boolean;
}

const DEFAULT_WORKSPACE_DIR = "~/.zoorompt";

export const WorkspaceConfigBar: React.FC<WorkspaceConfigBarProps> = ({
  workspaceDir,
  onSaveWorkspaceDir,
  onCheckWorkspace,
  busy = false,
}) => {
  const effectiveDefault = workspaceDir.trim() || DEFAULT_WORKSPACE_DIR;
  const [draftPath, setDraftPath] = useState<string>(effectiveDefault);
  const [checking, setChecking] = useState<boolean>(false);
  const [saving, setSaving] = useState<boolean>(false);
  const [checkResult, setCheckResult] =
    useState<WorkspaceCheckResultDTO | null>(null);
  const [statusError, setStatusError] = useState<string | null>(null);
  const [savedMessage, setSavedMessage] = useState<string | null>(null);

  useEffect(() => {
    setDraftPath(workspaceDir.trim() || DEFAULT_WORKSPACE_DIR);
  }, [workspaceDir]);

  const isBusy = busy || checking || saving;
  const normalizedDraft = draftPath.trim() || DEFAULT_WORKSPACE_DIR;

  const handleCheck = async () => {
    setChecking(true);
    setStatusError(null);
    setSavedMessage(null);
    try {
      const res = await onCheckWorkspace(normalizedDraft, false);
      setCheckResult(res);
    } catch (err) {
      setCheckResult(null);
      setStatusError(
        err instanceof Error
          ? err.message
          : "워크스페이스 경로를 확인할 수 없습니다.",
      );
    } finally {
      setChecking(false);
    }
  };

  const handleCreateAndSave = async () => {
    setSaving(true);
    setStatusError(null);
    setSavedMessage(null);
    try {
      const res = await onCheckWorkspace(normalizedDraft, true);
      setCheckResult(res);
      if (!res.exists || !res.writable) {
        setStatusError(
          res.statusNote ||
            "폴더를 생성하거나 쓰기 권한을 확보하지 못했습니다.",
        );
        return;
      }
      await onSaveWorkspaceDir(res.configuredPath || normalizedDraft);
      setSavedMessage(
        res.created
          ? `새 워크스페이스 폴더를 생성하고 저장했습니다 (${res.resolvedPath}).`
          : `프롬프트 워크스페이스 경로를 저장했습니다 (${res.resolvedPath}).`,
      );
    } catch (err) {
      setStatusError(
        err instanceof Error
          ? err.message
          : "워크스페이스 생성 및 저장에 실패했습니다.",
      );
    } finally {
      setSaving(false);
    }
  };

  const statusTone = statusError
    ? "fail"
    : checkResult
      ? checkResult.exists && checkResult.writable
        ? "pass"
        : "warn"
      : "neutral";

  return (
    <section
      className="workspace-config-bar stack-xs"
      aria-label="프롬프트 워크스페이스 폴더 설정"
      data-testid="workspace-config-bar"
    >
      <div className="row-between">
        <div className="row minw-0">
          <IconPluginStorage size={15} />
          <h3 className="type-heading">프롬프트 워크스페이스 폴더</h3>
          <span className="pill mono type-micro">workspaceDir</span>
          <HelpTip
            title="프롬프트 워크스페이스 vs 에이전트 설정 홈"
            body="프롬프트 워크스페이스 폴더(기본값 ~/.zoorompt)는 사용자가 작성·실험하는 프롬프트/스킬 작업 디렉터리입니다. Claude Code(~/.claude), Codex(~/.codex), Antigravity(~/.gemini)의 에이전트 설정 홈(Client Home)과는 완전히 분리됩니다."
            impact="워크스페이스 경로를 변경하면 기존 연결 검증이 자동으로 무효화되며, 다시 연결 테스트를 수행해야 합니다."
            align="left"
          />
        </div>
        <span className="mono type-micro muted">
          기본값: {DEFAULT_WORKSPACE_DIR}
        </span>
      </div>

      <p className="prose type-micro muted">
        프롬프트·스킬 작성용 작업 폴더입니다. 각 CLI의{" "}
        <strong>에이전트 설정 홈(Client Home)</strong> (<code>~/.claude</code>,{" "}
        <code>~/.codex</code>, <code>~/.gemini</code>) 및 내부 앱 데이터
        디렉터리와 분리되어 관리됩니다.
      </p>

      <div className="workspace-config-controls row">
        <label htmlFor="workspace-dir-input" className="sr-only">
          프롬프트 워크스페이스 경로
        </label>
        <input
          id="workspace-dir-input"
          type="text"
          className="input-control mono workspace-dir-input"
          placeholder={DEFAULT_WORKSPACE_DIR}
          value={draftPath}
          disabled={isBusy}
          onChange={(e) => {
            setDraftPath(e.target.value);
            setSavedMessage(null);
            setStatusError(null);
          }}
          data-testid="workspace-dir-input"
        />
        <button
          type="button"
          className="btn btn-secondary btn-sm"
          disabled={isBusy}
          onClick={() => void handleCheck()}
          data-testid="workspace-check-btn"
        >
          <span>{checking ? "확인 중..." : "경로 확인"}</span>
        </button>
        <button
          type="button"
          className="btn btn-primary btn-sm"
          disabled={isBusy}
          onClick={() => void handleCreateAndSave()}
          data-testid="workspace-create-btn"
        >
          <span>{saving ? "저장 중..." : "생성 및 저장"}</span>
        </button>
      </div>

      <div
        className={`workspace-check-status ${statusTone}`}
        role="status"
        data-testid="workspace-check-status"
      >
        {statusError ? (
          <div className="row type-micro">
            <span className="dot dot-fail" />
            <span>{statusError}</span>
          </div>
        ) : savedMessage ? (
          <div className="row type-micro">
            <span className="dot dot-pass" />
            <span>{savedMessage}</span>
          </div>
        ) : checkResult ? (
          <div className="row-between type-micro mono">
            <div className="row minw-0">
              <span
                className={`dot ${
                  checkResult.exists && checkResult.writable
                    ? "dot-pass"
                    : "dot-warn"
                }`}
              />
              <span>
                {checkResult.exists && checkResult.writable
                  ? "사용 가능"
                  : checkResult.exists
                    ? "쓰기 권한 없음"
                    : "폴더 미생성"}
              </span>
              <span className="muted">· {checkResult.resolvedPath}</span>
            </div>
            {checkResult.statusNote && (
              <span className="muted">{checkResult.statusNote}</span>
            )}
          </div>
        ) : (
          <div className="row type-micro muted mono">
            <span>현재 설정: {effectiveDefault}</span>
            <span>· &lsquo;경로 확인&rsquo;으로 존재/쓰기 권한을 검사하세요.</span>
          </div>
        )}
      </div>
    </section>
  );
};
