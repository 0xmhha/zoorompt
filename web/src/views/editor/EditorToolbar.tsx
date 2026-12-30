import React, { useState } from "react";
import type { InstalledPluginDTO } from "../../api/schemas";
import { StatusBadge } from "../../components/atoms";
import { IconSparkles } from "../../components/Icons";

export interface EditorToolbarProps {
  projectName: string;
  filePaths: string[];
  currentFilePath: string;
  activeVersionId?: string;
  hasUnsavedChanges: boolean;
  diagnosticsCount: number;
  diagnosticsOpen: boolean;
  activeLinters: InstalledPluginDTO[];
  optimizeOpen: boolean;
  versionsCount: number;
  versionLabel: string;
  saveBusy: boolean;
  onSelectFile: (path: string) => void;
  onAddFile: (path: string) => void;
  onToggleDiagnostics: () => void;
  onInvokePlugin: (
    installId: string,
    method: "linter/check" | "formatter/format",
  ) => void;
  onToggleOptimize: () => void;
  onJumpToABCompare?: () => void;
  onOpenImportVersion: () => void;
  onVersionLabelChange: (label: string) => void;
  onSaveVersion: () => void;
}

interface PluginQuickAction {
  key: string;
  installId: string;
  method: "linter/check" | "formatter/format";
  label: string;
}

export const EditorToolbar: React.FC<EditorToolbarProps> = ({
  projectName,
  filePaths,
  currentFilePath,
  activeVersionId,
  hasUnsavedChanges,
  diagnosticsCount,
  diagnosticsOpen,
  activeLinters,
  optimizeOpen,
  versionsCount,
  versionLabel,
  saveBusy,
  onSelectFile,
  onAddFile,
  onToggleDiagnostics,
  onInvokePlugin,
  onToggleOptimize,
  onJumpToABCompare,
  onOpenImportVersion,
  onVersionLabelChange,
  onSaveVersion,
}) => {
  const [addFileOpen, setAddFileOpen] = useState(false);
  const [newFileName, setNewFileName] = useState("");

  const pluginActions: PluginQuickAction[] = [];
  for (const plg of activeLinters) {
    if (plg.extensionPoints.includes("linter")) {
      pluginActions.push({
        key: `${plg.installId}::linter/check`,
        installId: plg.installId,
        method: "linter/check",
        label: `Lint: ${plg.name}`,
      });
    }
    if (plg.extensionPoints.includes("formatter")) {
      pluginActions.push({
        key: `${plg.installId}::formatter/format`,
        installId: plg.installId,
        method: "formatter/format",
        label: `Format: ${plg.name}`,
      });
    }
  }

  const handleSubmitNewFile = (e: React.FormEvent) => {
    e.preventDefault();
    const cleaned = newFileName.trim().replace(/^\/+/, "");
    if (!cleaned || cleaned.includes("..") || cleaned.startsWith("private/")) {
      return;
    }
    onAddFile(cleaned);
    setNewFileName("");
    setAddFileOpen(false);
  };

  return (
    <>
      <header
        className="editor-colab-toolbar editor-toolbar"
        data-testid="editor-toolbar"
      >
        <div className="editor-colab-toolbar-group minw-0">
          <span
            className="zone-header-badge"
            data-zone="editor"
            title={`프로젝트: ${projectName}`}
          >
            Editor
          </span>

          <select
            aria-label="편집 파일 선택"
            data-testid="editor-file-select"
            className="select-control select-compact mono editor-file-select"
            title={`${projectName} / ${currentFilePath}`}
            value={currentFilePath}
            onChange={(e) => onSelectFile(e.target.value)}
          >
            {filePaths.map((path) => (
              <option key={path} value={path}>
                {path}
              </option>
            ))}
          </select>

          <button
            type="button"
            className={`btn btn-sm${addFileOpen ? " active" : ""}`}
            data-testid="editor-add-file-toggle"
            aria-expanded={addFileOpen}
            title="새 파일 추가"
            onClick={() => setAddFileOpen((v) => !v)}
          >
            <span>+ File</span>
          </button>

          {hasUnsavedChanges ? (
            <StatusBadge
              tone="warn"
              dot
              mono
              testId="editor-dirty-badge"
              title="저장되지 않은 수정사항이 있습니다 (실행 시 자동 저장)"
            >
              미저장 수정됨
            </StatusBadge>
          ) : (
            <StatusBadge
              tone="pass"
              dot
              mono
              testId="editor-saved-badge"
              title={
                activeVersionId
                  ? `불변 버전 ${activeVersionId.slice(0, 8)} 저장됨`
                  : "저장됨"
              }
            >
              저장됨
            </StatusBadge>
          )}

          <button
            type="button"
            className={`btn btn-sm${diagnosticsOpen ? " active" : ""}`}
            data-testid="editor-diagnostics-toggle"
            aria-expanded={diagnosticsOpen}
            title="정적 진단 및 후보 수정 목록 열기/닫기"
            onClick={onToggleDiagnostics}
          >
            {diagnosticsCount > 0 && (
              <span className="dot dot-warn" aria-hidden="true" />
            )}
            <span>진단 ({diagnosticsCount})</span>
          </button>
        </div>

        <div className="editor-colab-toolbar-group editor-toolbar-actions">
        {pluginActions.length > 0 && (
          <select
            aria-label="린터 및 포매터 플러그인 실행"
            data-testid="editor-plugin-select"
            className="select-control select-compact editor-plugin-select"
            title="승인된 로컬 린터/포매터 플러그인 즉시 실행"
            value=""
            onChange={(e) => {
              const selected = pluginActions.find(
                (item) => item.key === e.target.value,
              );
              if (selected) {
                onInvokePlugin(selected.installId, selected.method);
              }
            }}
          >
            <option value="">린트/포맷 ({pluginActions.length})</option>
            {pluginActions.map((act) => (
              <option key={act.key} value={act.key}>
                {act.label}
              </option>
            ))}
          </select>
        )}

        <button
          type="button"
          className={`btn btn-sm${optimizeOpen ? " btn-primary" : ""}`}
          data-testid="toggle-optimize-panel-btn"
          aria-expanded={optimizeOpen}
          title="현재 파일과 실행 근거를 바탕으로 AI 개선안 생성"
          onClick={onToggleOptimize}
        >
          <IconSparkles size={13} />
          <span>AI 개선</span>
        </button>

        {versionsCount >= 2 && onJumpToABCompare && (
          <button
            type="button"
            className="btn btn-sm"
            data-testid="editor-goto-playground-btn"
            title="A/B 비교 실험실로 이동"
            onClick={onJumpToABCompare}
          >
            <span>A/B 비교</span>
          </button>
        )}

        <button
          type="button"
          className="btn btn-sm"
          data-testid="editor-import-btn"
          title="파일 또는 폴더에서 새 버전 가져오기"
          onClick={onOpenImportVersion}
        >
          <span>Import</span>
        </button>

        <input
          type="text"
          className="input-control select-compact mono editor-version-label-input"
          aria-label="New immutable version label"
          title="저장할 새 불변 버전 라벨"
          value={versionLabel}
          onChange={(e) => onVersionLabelChange(e.target.value)}
          placeholder="v2-edit"
        />

        <button
          type="button"
          className="btn btn-sm btn-primary"
          data-testid="editor-save-version-btn"
          disabled={saveBusy}
          title="현재 편집 내용을 새 불변 버전으로 저장"
          onClick={onSaveVersion}
        >
          {hasUnsavedChanges && <span className="dot dot-warn" />}
          <span>{saveBusy ? "Saving..." : "Save Version"}</span>
        </button>
      </div>
      </header>

      {addFileOpen && (
        <form
          className="editor-add-file-popover"
          data-testid="editor-add-file-popover"
          onSubmit={handleSubmitNewFile}
        >
          <div className="row-inline">
            <input
              type="text"
              className="input-control select-compact mono editor-add-file-input"
              data-testid="editor-add-file-input"
              aria-label="Add relative file path"
              placeholder="prompt.md"
              value={newFileName}
              onChange={(e) => setNewFileName(e.target.value)}
            />
            <button
              type="submit"
              className="btn btn-sm btn-primary"
              data-testid="editor-add-file-submit"
              disabled={!newFileName.trim()}
            >
              <span>Add</span>
            </button>
          </div>
          <button
            type="button"
            className="btn btn-sm btn-ghost"
            onClick={() => setAddFileOpen(false)}
          >
            <span>닫기</span>
          </button>
        </form>
      )}
    </>
  );
};
